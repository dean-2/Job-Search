import asyncio
import logging
import socket
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager, suppress

from redis.asyncio import Redis
from redis.exceptions import RedisError

from app.analyzer.service import Analyzer
from app.core.config import Settings
from app.generator.compiler import Compiler
from app.generator.models import REQUEST
from app.generator.service import Generator
from app.llm.router import Router
from app.storage.documents import LocalStorage
from app.storage.s3 import S3Storage
from app.streams.consumer import Consumer, ConsumerConfig, Handler
from app.streams.models import REQUESTS

LOG = logging.getLogger(__name__)


@asynccontextmanager
async def analysis_worker(settings: Settings, router: Router) -> AsyncIterator[None]:
    if not settings.redis_url:
        yield
        return
    async with Redis.from_url(
        settings.redis_url,
        socket_connect_timeout=3,
        socket_timeout=5,
    ) as cache:
        consumer = Consumer(
            cache,
            ConsumerConfig(
                REQUESTS,
                "jobpilot-ai",
                socket.gethostname(),
                claim_idle=150,
                handler_timeout=125,
            ),
        )
        analyzer = Analyzer(router, cache)
        generator = None
        if settings.storage_backend == "s3" or settings.document_root is not None:
            storage = (
                S3Storage(settings)
                if settings.storage_backend == "s3"
                else LocalStorage(settings.document_root)
            )
            generator = Generator(
                router,
                cache,
                Compiler(settings.pdflatex_binary),
                storage,
                settings.resume_template_path,
            )

        async def handle(envelope):
            if envelope.event_type == REQUEST and generator is not None:
                await generator.process(envelope)
            else:
                await analyzer.process(envelope)

        task = asyncio.create_task(run_worker(consumer, handle))
        try:
            yield
        finally:
            task.cancel()
            with suppress(asyncio.CancelledError):
                await task


async def run_worker(consumer: Consumer, handler: Handler) -> None:
    while True:
        try:
            await consumer.run(handler)
        except (RedisError, RuntimeError):
            LOG.warning("JD stream connection failed; retrying")
            await asyncio.sleep(1)
