import asyncio
import json
import os
import subprocess
import sys
from datetime import UTC, datetime
from uuid import uuid4

import pytest
from redis.asyncio import Redis

from app.llm import usage
from app.streams.consumer import Consumer, ConsumerConfig
from app.streams.models import DEAD_LETTERS, JDRequestEnvelope, decode
from app.streams.publish import publish


def envelope():
    job_id = str(uuid4())
    return {
        "event_id": str(uuid4()),
        "event_type": "jd.analysis_requested",
        "aggregate_id": job_id,
        "occurred_at": datetime.now(UTC).isoformat().replace("+00:00", "Z"),
        "schema_version": 1,
        "correlation_id": str(uuid4()),
        "payload": {
            "job_id": job_id,
            "title": "Backend Intern",
            "company_name": "Example",
            "location": "",
            "is_remote": True,
            "employment_type": "internship",
            "description": "Work on Go services.",
            "source_url": "https://jobs.example.test/1",
        },
    }


def test_jd_request_validation():
    event = envelope()
    assert isinstance(decode(json.dumps(event).encode()), JDRequestEnvelope)
    event["payload"]["is_remote"] = "true"
    with pytest.raises(ValueError):
        decode(json.dumps(event).encode())
    event["payload"]["is_remote"] = True
    event["aggregate_id"] = str(uuid4())
    with pytest.raises(ValueError):
        decode(json.dumps(event).encode())


def test_python_consumer_recovers_pending_messages():
    url = os.getenv("JOBPILOT_TEST_REDIS_URL")
    if not url:
        pytest.skip("set JOBPILOT_TEST_REDIS_URL to exercise Redis Streams")
    asyncio.run(exercise_redis(url))


def test_model_usage_counts_requests_and_tokens(monkeypatch):
    url = os.getenv("JOBPILOT_TEST_REDIS_URL")
    if not url:
        pytest.skip("set JOBPILOT_TEST_REDIS_URL to exercise usage tracking")
    namespace = f"jobpilot:test:usage:{uuid4()}"
    monkeypatch.setattr(usage, "REQUESTS", f"{namespace}:requests")
    monkeypatch.setattr(usage, "TOTALS", f"{namespace}:totals")

    async def exercise():
        async with Redis.from_url(url, decode_responses=True) as client:
            recorder = usage.UsageRecorder(client)
            try:
                await recorder.record("local", "resume_import", None)
                await recorder.record("local", "resume_import", {"prompt_tokens": True})
                await asyncio.gather(
                    recorder.record(
                        "local",
                        "resume_import",
                        {"prompt_tokens": 12, "completion_tokens": 5},
                    ),
                    recorder.record(
                        "local",
                        "job_analysis",
                        {"prompt_tokens": 8, "completion_tokens": 3},
                    ),
                )
                rows = await client.xrange(usage.REQUESTS)
                assert {row["operation"] for _, row in rows} == {
                    "resume_import",
                    "job_analysis",
                }
                assert len(rows) == 2
                assert await client.hgetall(usage.TOTALS) == {
                    "requests": "2",
                    "input_tokens": "20",
                    "output_tokens": "8",
                }
            finally:
                await client.delete(usage.REQUESTS, usage.TOTALS)

    asyncio.run(exercise())


async def exercise_redis(url):
    async with Redis.from_url(url) as client:
        cfg = ConsumerConfig(
            stream=f"stream:jobpilot:test:{uuid4()}",
            group="ai",
            name="replacement",
            max_attempts=2,
            claim_idle=0.35,
            handler_timeout=0.08,
            initial_backoff=0.01,
            max_backoff=0.02,
        )
        worker = Consumer(client, cfg)
        await worker.ensure_group()
        good = decode(json.dumps(envelope()).encode())
        bad = decode(json.dumps(envelope()).encode())
        original_id = await publish(client, cfg.stream, good)
        assert await publish(client, cfg.stream, good) == original_id
        delivered = await client.xreadgroup("ai", "stopped", {cfg.stream: ">"}, count=1)
        assert delivered[0][1][0][0] == original_id
        callbacks = []

        async def handle(event):
            callbacks.append(event.event_id)
            if event.event_id == bad.event_id:
                raise ValueError("retry test")

        async def wait_for_dead_letter():
            while True:
                entries = await client.xrange(DEAD_LETTERS)
                for _, record in entries:
                    if record[b"source_stream"] == cfg.stream.encode():
                        return record
                await asyncio.sleep(0.05)

        async def wait_for_success():
            while good.event_id not in callbacks:
                await asyncio.sleep(0.05)

        task = asyncio.create_task(worker.run(handle))
        try:
            async with asyncio.timeout(8):
                await wait_for_success()
                await client.xadd(cfg.stream, {"event": good.model_dump_json()})
                await publish(client, cfg.stream, bad)
                record = await wait_for_dead_letter()
            assert record[b"delivery_count"] == b"2"
            assert callbacks.count(good.event_id) == 1
            assert callbacks.count(bad.event_id) == 2
            assert (await client.xpending(cfg.stream, cfg.group))["pending"] == 0
        finally:
            task.cancel()
            with pytest.raises(asyncio.CancelledError):
                await task


def test_worker_process_crash_recovers_pending_message():
    url = os.getenv("JOBPILOT_TEST_REDIS_URL")
    if not url:
        pytest.skip("set JOBPILOT_TEST_REDIS_URL to exercise a worker process crash")
    asyncio.run(crash_worker(url))


async def crash_worker(url):
    stream = f"stream:jobpilot:crash-test:{uuid4()}"
    marker = f"{stream}:started"
    program = """
import asyncio
import os
import sys
from redis.asyncio import Redis
from app.streams.consumer import Consumer, ConsumerConfig

async def main():
    stream, marker = sys.argv[1:]
    async with Redis.from_url(os.environ["JOBPILOT_TEST_REDIS_URL"]) as cache:
        worker = Consumer(cache, ConsumerConfig(
            stream, "crash", "first", claim_idle=1.2, handler_timeout=0.8,
            initial_backoff=0.01, max_backoff=0.02,
        ))
        async def handle(event):
            await cache.set(marker, str(event.event_id), ex=20)
            await asyncio.sleep(60)
        await worker.run(handle)

asyncio.run(main())
"""
    async with Redis.from_url(url) as client:
        event = decode(json.dumps(envelope()).encode())
        await publish(client, stream, event)
        worker = subprocess.Popen([sys.executable, "-c", program, stream, marker])
        try:
            async with asyncio.timeout(10):
                while not await client.get(marker):
                    if worker.poll() is not None:
                        pytest.fail(
                            "the first worker exited before starting its handler"
                        )
                    await asyncio.sleep(0.02)
                worker.terminate()
                await asyncio.to_thread(worker.wait, 5)
        finally:
            if worker.poll() is None:
                worker.kill()
                await asyncio.to_thread(worker.wait, 5)
        recovered = asyncio.Event()
        replacement = Consumer(
            client,
            ConsumerConfig(
                stream,
                "crash",
                "replacement",
                claim_idle=1.2,
                handler_timeout=0.8,
                initial_backoff=0.01,
                max_backoff=0.02,
            ),
        )

        async def handle(received):
            assert received.event_id == event.event_id
            recovered.set()

        task = asyncio.create_task(replacement.run(handle))
        try:
            async with asyncio.timeout(8):
                await recovered.wait()
                while (await client.xpending(stream, "crash"))["pending"]:
                    await asyncio.sleep(0.02)
        finally:
            task.cancel()
            with pytest.raises(asyncio.CancelledError):
                await task
