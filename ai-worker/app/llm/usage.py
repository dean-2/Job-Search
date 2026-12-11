import asyncio
import logging
from typing import Literal

from redis.asyncio import Redis
from redis.exceptions import RedisError

Operation = Literal["resume_import", "job_analysis", "resume_generation"]

LOG = logging.getLogger(__name__)
REQUESTS = "jobpilot:usage:requests"
TOTALS = "jobpilot:usage:totals"


class UsageRecorder:
    def __init__(self, cache: Redis):
        self.cache = cache

    async def record(self, model: str, operation: Operation, usage: object) -> None:
        if not isinstance(usage, dict):
            return
        input_tokens = usage.get("prompt_tokens")
        output_tokens = usage.get("completion_tokens")
        if not all(
            type(count) is int and 0 <= count < (1 << 63)
            for count in (input_tokens, output_tokens)
        ):
            return
        try:
            async with (
                asyncio.timeout(1),
                self.cache.pipeline(transaction=True) as pipe,
            ):
                pipe.xadd(
                    REQUESTS,
                    {
                        "model": model,
                        "operation": operation,
                        "input_tokens": input_tokens,
                        "output_tokens": output_tokens,
                    },
                )
                pipe.hincrby(TOTALS, "requests", 1)
                pipe.hincrby(TOTALS, "input_tokens", input_tokens)
                pipe.hincrby(TOTALS, "output_tokens", output_tokens)
                await pipe.execute()
        except (RedisError, OSError, TimeoutError):
            LOG.warning("Could not record model token usage")
