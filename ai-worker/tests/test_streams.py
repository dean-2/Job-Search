import asyncio
import json
import os
from datetime import UTC, datetime
from uuid import uuid4

import pytest
from redis.asyncio import Redis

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
