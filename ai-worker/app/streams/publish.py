from redis.asyncio import Redis

from app.streams.consumer import RETENTION_MS
from app.streams.models import MAX_EVENT_BYTES, Envelope, decode

PUBLISH = """
local existing = redis.call('GET', KEYS[2])
if existing then return existing end
local message = redis.call('XADD', KEYS[1], '*', 'event', ARGV[1])
redis.call('SET', KEYS[2], message, 'PX', ARGV[2])
return message
"""


async def publish(client: Redis, stream: str, envelope: Envelope) -> bytes:
    body = envelope.model_dump_json().encode()
    if len(body) > MAX_EVENT_BYTES:
        raise ValueError("event exceeded size limit")
    decode(body)
    return await client.eval(
        PUBLISH,
        2,
        stream,
        f"{stream}:published:{envelope.event_id}",
        body,
        RETENTION_MS,
    )
