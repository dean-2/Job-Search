import asyncio
import logging
import socket
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager, suppress

from redis.asyncio import Redis
from redis.exceptions import RedisError

from app.analyzer.service import Analyzer
from app.llm.router import Router
from app.streams.consumer import Consumer, ConsumerConfig
from app.streams.models import REQUESTS

LOG = logging.getLogger(__name__)


@asynccontextmanager
async def analysis_worker(redis_url: str, router: Router) -> AsyncIterator[None]:
    if not redis_url:
        yield
        return
    async with Redis.from_url(
        redis_url,
        socket_connect_timeout=3,
        socket_timeout=5,
    ) as cache:
        consumer = Consumer(
            cache, ConsumerConfig(REQUESTS, "jobpilot-ai", socket.gethostname())
        )
        analyzer = Analyzer(router, cache)
        task = asyncio.create_task(run_worker(consumer, analyzer))
        try:
            yield
        finally:
            task.cancel()
            with suppress(asyncio.CancelledError):
                await task


async def run_worker(consumer: Consumer, analyzer: Analyzer) -> None:
    while True:
        try:
            await consumer.run(analyzer.process)
        except (RedisError, RuntimeError):
            LOG.warning("JD stream connection failed; retrying")
            await asyncio.sleep(1)
