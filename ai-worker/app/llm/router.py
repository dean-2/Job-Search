import json
from dataclasses import dataclass, field
from typing import Literal, Protocol

import httpx
from pydantic import SecretStr

from app.llm.embedding import Embedder, TokenEmbedder

Tier = Literal["extraction", "generation"]


class ModelUnavailable(Exception):
    """The model provider failed or returned no usable completion."""


class Provider(Protocol):
    async def generate_json(self, *, model: str, system: str, user: str) -> str: ...


@dataclass(frozen=True)
class Router:
    provider: Provider
    extraction_model: str
    generation_model: str
    embedder: Embedder = field(default_factory=TokenEmbedder)

    def embed(self, text: str) -> list[float]:
        return self.embedder.encode(text)

    async def generate_json(self, *, tier: Tier, system: str, user: str) -> str:
        model = self.extraction_model if tier == "extraction" else self.generation_model
        if not model:
            raise ModelUnavailable("Model tier is not configured")
        return await self.provider.generate_json(model=model, system=system, user=user)


@dataclass(frozen=True)
class ChatCompletionsProvider:
    client: httpx.AsyncClient
    endpoint: str
    api_key: SecretStr | None

    async def generate_json(self, *, model: str, system: str, user: str) -> str:
        headers = {}
        if self.api_key is not None:
            headers["Authorization"] = f"Bearer {self.api_key.get_secret_value()}"
        try:
            async with self.client.stream(
                "POST",
                self.endpoint,
                headers=headers,
                json={
                    "model": model,
                    "response_format": {"type": "json_object"},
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
            choice = json.loads(received)["choices"][0]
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
