import json
from dataclasses import dataclass, field
from typing import Any, Literal, Protocol

import httpx
from pydantic import SecretStr

from app.llm.embedding import Embedder, TokenEmbedder
from app.llm.usage import Operation, UsageRecorder

Tier = Literal["extraction", "generation"]


class ModelUnavailable(Exception):
    """The model provider failed or returned no usable completion."""


class Provider(Protocol):
    async def generate_json(
        self,
        *,
        model: str,
        system: str,
        user: str,
        schema: dict[str, Any],
        operation: Operation,
    ) -> str: ...


@dataclass(frozen=True)
class Router:
    provider: Provider
    extraction_model: str
    generation_model: str
    embedder: Embedder = field(default_factory=TokenEmbedder)

    def embed(self, text: str) -> list[float]:
        return self.embedder.encode(text)

    async def generate_json(
        self,
        *,
        tier: Tier,
        system: str,
        user: str,
        schema: dict[str, Any],
        operation: Operation,
    ) -> str:
        model = self.extraction_model if tier == "extraction" else self.generation_model
        if not model:
            raise ModelUnavailable("Model tier is not configured")
        return await self.provider.generate_json(
            model=model, system=system, user=user, schema=schema, operation=operation
        )


@dataclass(frozen=True)
class ChatCompletionsProvider:
    client: httpx.AsyncClient
    endpoint: str
    api_key: SecretStr | None
    use_json_schema: bool = False
    usage: UsageRecorder | None = None

    async def generate_json(
        self,
        *,
        model: str,
        system: str,
        user: str,
        schema: dict[str, Any],
        operation: Operation,
    ) -> str:
        headers = {}
        if self.api_key is not None:
            headers["Authorization"] = f"Bearer {self.api_key.get_secret_value()}"
        response_format: dict[str, Any] = {"type": "json_object"}
        if self.use_json_schema:
            response_format = {
                "type": "json_schema",
                "json_schema": {
                    "name": "jobpilot_response",
                    "schema": schema,
                    "strict": True,
                },
            }
        try:
            async with self.client.stream(
                "POST",
                self.endpoint,
                headers=headers,
                json={
                    "model": model,
                    "response_format": response_format,
                    "messages": [
                        {"role": "system", "content": system},
                        {"role": "user", "content": user},
                    ],
                },
            ) as response:
                response.raise_for_status()
                received = bytearray()
                async for chunk in response.aiter_bytes():
                    received.extend(chunk)
                    if len(received) > 1024 * 1024:
                        raise ModelUnavailable("Model response exceeded its size limit")
            completion = json.loads(received)
            if isinstance(completion, dict) and self.usage is not None:
                await self.usage.record(model, operation, completion.get("usage"))
            choice = completion["choices"][0]
            message = choice["message"]
            content = message["content"]
            if (
                choice["finish_reason"] != "stop"
                or message.get("refusal")
                or not isinstance(content, str)
                or not content.strip()
            ):
                raise ModelUnavailable("Model did not return a complete JSON response")
            return content
        except (httpx.HTTPError, ValueError, KeyError, IndexError, TypeError) as error:
            raise ModelUnavailable("Model request failed") from error
