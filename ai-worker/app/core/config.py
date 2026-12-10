from pathlib import Path
from urllib.parse import urlsplit

from pydantic import Field, HttpUrl, SecretStr, field_validator, model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(hide_input_in_errors=True, env_ignore_empty=True)

    internal_token: SecretStr = Field(validation_alias="AI_WORKER_INTERNAL_TOKEN")
    llm_endpoint: HttpUrl | None = None
    llm_api_key: SecretStr | None = None
    llm_extraction_model: str = ""
    llm_generation_model: str = ""
    llm_timeout_seconds: float = Field(default=20, ge=1, le=110)
    redis_url: str = ""
    document_root: Path | None = None
    resume_template_path: Path = (
        Path(__file__).resolve().parents[2]
        / "templates"
        / "latex"
        / "v1"
        / "resume.tex"
    )
    pdflatex_binary: str = "pdflatex"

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
