from pydantic import Field, SecretStr, field_validator
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(hide_input_in_errors=True)

    internal_token: SecretStr = Field(validation_alias="AI_WORKER_INTERNAL_TOKEN")

    @field_validator("internal_token")
    @classmethod
    def validate_token(cls, value: SecretStr) -> SecretStr:
        secret = value.get_secret_value()
        if len(secret) < 32 or any(not 33 <= ord(char) <= 126 for char in secret):
            raise ValueError(
                "internal token must contain at least 32 printable ASCII characters"
            )
        return value
