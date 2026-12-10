import asyncio
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from secrets import token_hex

from redis.asyncio import Redis
from redis.exceptions import ResponseError

from app.streams.models import DEAD_LETTERS, MAX_EVENT_BYTES, Envelope, decode

RETENTION_MS = 7 * 24 * 60 * 60 * 1000

RELEASE = """
if redis.call('GET', KEYS[1]) == ARGV[1] then
    return redis.call('DEL', KEYS[1])
end
return 0
"""

FINISH = """
if redis.call('GET', KEYS[2]) ~= ARGV[3] then return 0 end
redis.call('SET', KEYS[2], 'done', 'PX', ARGV[4])
return redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
"""

DEAD = """
local pending = redis.call('XPENDING', KEYS[1], ARGV[1], ARGV[2], ARGV[2], 1)
if #pending == 0 then return 0 end
redis.call('XADD', KEYS[2], '*', 'source_stream', KEYS[1], 'consumer_group', ARGV[1],
    'message_id', ARGV[2], 'reason', ARGV[3], 'event', ARGV[4],
    'delivery_count', ARGV[5])
return redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
"""

Handler = Callable[[Envelope], Awaitable[None]]


@dataclass(frozen=True)
class ConsumerConfig:
    stream: str
    group: str
    name: str
    max_attempts: int = 5
    claim_idle: float = 75.0
    handler_timeout: float = 45.0
    initial_backoff: float = 0.25
    max_backoff: float = 10.0

    def __post_init__(self):
        if (
            not all((self.stream, self.group, self.name))
            or self.max_attempts < 1
            or not 0 < self.initial_backoff <= self.max_backoff
            or self.handler_timeout <= 0
            or self.claim_idle <= self.handler_timeout + self.max_backoff
        ):
            raise ValueError("invalid Redis consumer configuration")


@dataclass(frozen=True)
class Consumer:
    client: Redis
    config: ConsumerConfig

    async def ensure_group(self) -> None:
        cfg = self.config
        try:
            await self.client.xgroup_create(
                cfg.stream, cfg.group, id="0", mkstream=True
            )
        except ResponseError as error:
            if not str(error).startswith("BUSYGROUP"):
                raise

    async def run(self, handler: Handler) -> None:
        await self.ensure_group()
        cfg = self.config
        loop = asyncio.get_running_loop()
        cursor = b"0-0"
        next_claim = 0.0
        while True:
            if loop.time() >= next_claim:
                result = await self.client.xautoclaim(
                    cfg.stream,
                    cfg.group,
                    cfg.name,
                    int(cfg.claim_idle * 1000),
                    start_id=cursor,
                    count=1,
                )
                cursor, messages = result[:2]
                if cursor == b"0-0":
                    next_claim = loop.time() + min(1.0, cfg.claim_idle / 2)
                for message_id, values in messages:
                    await self._process(message_id, values, handler)
            result = await self.client.xreadgroup(
                cfg.group, cfg.name, {cfg.stream: ">"}, count=1, block=200
            )
            for _, messages in result:
                for message_id, values in messages:
                    await self._process(message_id, values, handler)

    async def _process(self, message_id: bytes, values: dict, handler: Handler) -> None:
        cfg = self.config
        pending = await self.client.xpending_range(
            cfg.stream, cfg.group, min=message_id, max=message_id, count=1
        )
        if not pending:
            return
        attempts = pending[0]["times_delivered"]
        body = values.get(b"event", b"")
        try:
            envelope = decode(body)
        except ValueError:
            await self._dead(message_id, body, "invalid event", attempts)
            return
        state = f"{cfg.stream}:processed:{cfg.group}:{envelope.event_id}"
        lease = token_hex(16)
        acquired = await self.client.set(
            state, lease, nx=True, px=int(cfg.claim_idle * 1000)
        )
        if not acquired:
            if await self.client.get(state) == b"done":
                await self.client.xack(cfg.stream, cfg.group, message_id)
            return
        if attempts > cfg.max_attempts:
            await self._dead(message_id, body, "delivery attempts exhausted", attempts)
            await self.client.eval(RELEASE, 1, state, lease)
            return
        if attempts > 1:
            await asyncio.sleep(
                min(cfg.initial_backoff * 2 ** min(attempts - 2, 32), cfg.max_backoff)
            )
        try:
            async with asyncio.timeout(cfg.handler_timeout):
                await handler(envelope)
        except Exception:
            if attempts >= cfg.max_attempts:
                await self._dead(
                    message_id, body, "handler attempts exhausted", attempts
                )
            await self.client.eval(RELEASE, 1, state, lease)
        else:
            acknowledged = await self.client.eval(
                FINISH,
                2,
                cfg.stream,
                state,
                cfg.group,
                message_id,
                lease,
                RETENTION_MS,
            )
            if acknowledged != 1:
                raise RuntimeError("lost event lease before acknowledgement")

    async def _dead(
        self, message_id: bytes, body: bytes, reason: str, count: int
    ) -> None:
        cfg = self.config
        await self.client.eval(
            DEAD,
            2,
            cfg.stream,
            DEAD_LETTERS,
            cfg.group,
            message_id,
            reason,
            body if len(body) <= MAX_EVENT_BYTES else b"",
            count,
        )
