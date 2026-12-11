from os import link
from pathlib import Path, PurePosixPath
from tempfile import NamedTemporaryFile
from typing import Protocol


class DocumentStorage(Protocol):
    def put(self, key: str, content: bytes) -> None: ...

    def delete(self, key: str) -> None: ...


def document_key(key: str) -> bool:
    return (
        key != "."
        and not any(char in key for char in "\\:\x00")
        and all(part not in {"", ".", ".."} for part in key.split("/"))
        and not any(part.startswith(".jobpilot-") for part in key.split("/"))
    )


class LocalStorage:
    def __init__(self, root: Path):
        self.root = root.resolve(strict=True)

    def _target(self, key: str) -> Path:
        relative = PurePosixPath(key)
        if not document_key(key) or relative.is_absolute():
            raise ValueError("invalid document key")
        path = self.root.joinpath(*relative.parts).resolve()
        if not path.is_relative_to(self.root):
            raise ValueError("invalid document key")
        return path

    def put(self, key: str, content: bytes) -> None:
        target = self._target(key)
        target.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
        with NamedTemporaryFile(
            dir=target.parent, prefix=".jobpilot-", delete=False
        ) as staging:
            try:
                staging.write(content)
                staging.close()
                link(staging.name, target)
            finally:
                Path(staging.name).unlink(missing_ok=True)

    def delete(self, key: str) -> None:
        self._target(key).unlink(missing_ok=True)
