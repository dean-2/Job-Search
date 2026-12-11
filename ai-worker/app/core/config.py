from pathlib import Path
from typing import Literal
from urllib.parse import urlsplit

from pydantic import Field, HttpUrl, SecretStr, field_validator, model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(hide_input_in_errors=True, env_ignore_empty=True)

    internal_token: SecretStr = Field(validation_alias="AI_WORKER_INTERNAL_TOKEN")
    llm_endpoint: HttpUrl | None = None
    llm_api_key: SecretStr | None = None
    llm_use_json_schema: bool = False
    llm_extraction_model: str = ""
    llm_generation_model: str = ""
    llm_timeout_seconds: float = Field(default=20, ge=1, le=110)
    redis_url: str = ""
    document_root: Path | None = None
    storage_backend: Literal["local", "s3"] = "local"
    s3_endpoint: str = ""
    s3_bucket: str = ""
    s3_region: str = "us-east-1"
    s3_access_key: SecretStr = SecretStr("")
    s3_secret_key: SecretStr = SecretStr("")
    s3_session_token: SecretStr = SecretStr("")
    s3_allow_http: bool = False
    resume_template_path: Path = (
        Path(__file__).resolve().parents[2]
        / "templates"
        / "latex"
        / "v1"
        / "resume.tex"
    )
    pdflatex_binary: str = "pdflatex"

    @model_validator(mode="after")
    def validate_storage(self):
        if self.storage_backend == "local":
            return self
        endpoint = urlsplit(self.s3_endpoint)
        if (
            (
                endpoint.scheme != "https"
                and not (endpoint.scheme == "http" and self.s3_allow_http)
            )
            or not endpoint.hostname
            or endpoint.username is not None
            or endpoint.path not in {"", "/"}
            or endpoint.query
            or endpoint.fragment
            or not self.s3_bucket
            or not self.s3_access_key.get_secret_value()
            or not self.s3_secret_key.get_secret_value()
        ):
            raise ValueError("invalid S3 document storage settings")
        return self

    @field_validator("redis_url")
    @classmethod
    def validate_redis_url(cls, value: str) -> str:
        if value:
            url = urlsplit(value)
            if url.scheme not in {"redis", "rediss"} or not url.hostname:
                raise ValueError("REDIS_URL must be a Redis URL")
        return value

    @model_validator(mode="after")
    def validate_provider(self):
        if self.llm_endpoint is None:
            if (
                self.llm_extraction_model
                or self.llm_generation_model
                or self.llm_api_key
            ):
                raise ValueError("LLM_ENDPOINT is required for model configuration")
            return self
        if not self.llm_extraction_model.strip():
            raise ValueError("LLM_EXTRACTION_MODEL is required with LLM_ENDPOINT")
        if self.llm_endpoint.username or self.llm_endpoint.password:
            raise ValueError("LLM_ENDPOINT must not contain credentials")
        if self.llm_api_key and self.llm_endpoint.scheme != "https":
            raise ValueError("A model endpoint with an API key must use HTTPS")
        return self

    @field_validator("internal_token")
    @classmethod
    def validate_token(cls, value: SecretStr) -> SecretStr:
        secret = value.get_secret_value()
        if len(secret) < 32 or any(not 33 <= ord(char) <= 126 for char in secret):
            raise ValueError(
                "internal token must contain at least 32 printable ASCII characters"
            )
        return value
