import hashlib
import re
from typing import Protocol

DIMENSIONS = 128
WORD = re.compile(r"[a-z0-9][a-z0-9+#]*")
ALIASES = {
    "golang": "go",
    "postgres": "postgresql",
    "k8s": "kubernetes",
    "ts": "typescript",
    "reactjs": "react",
    "js": "javascript",
    "nodejs": "node",
    "apis": "api",
    "microservices": "microservice",
}


class Embedder(Protocol):
    def encode(self, text: str) -> list[float]: ...


class TokenEmbedder:
    """Version 1 token embedding shared with the Go matcher."""

    def encode(self, text: str) -> list[float]:
        vector = [0.0] * DIMENSIONS
        for token in WORD.findall(text.lower()):
            token = ALIASES.get(token, token)
            digest = hashlib.sha256(token.encode("ascii")).digest()
            index = int.from_bytes(digest[:2], "big") % DIMENSIONS
            vector[index] += 1.0
        return vector
