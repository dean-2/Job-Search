import re
from datetime import datetime
from typing import Annotated, Any, Literal
from urllib.parse import urlsplit
from uuid import UUID

from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

REQUESTS = "stream:ai:requests"
RESULTS = "stream:ai:results"
DEAD_LETTERS = "stream:ai:dlq"
JD_ANALYSIS_REQUESTED = "jd.analysis_requested"
MAX_EVENT_BYTES = 1024 * 1024

UUID_FORMAT = re.compile(
    r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", re.IGNORECASE
)


class EventModel(BaseModel):
    model_config = ConfigDict(strict=True, extra="forbid", hide_input_in_errors=True)


class JDRequest(EventModel):
    job_id: UUID
    title: Annotated[str, Field(min_length=1, max_length=300)]
    company_name: Annotated[str, Field(min_length=1, max_length=250)]
    location: Annotated[str, Field(max_length=350)]
    is_remote: bool
    employment_type: Annotated[str, Field(max_length=100)]
    description: Annotated[str, Field(min_length=1, max_length=50_000)]
    source_url: Annotated[str, Field(max_length=2048)]

    @field_validator("job_id", mode="before")
    @classmethod
    def check_job_id(cls, value: object) -> object:
        return check_id(value)

    @field_validator("title", "company_name", "description")
    @classmethod
    def check_nonblank(cls, value: str) -> str:
        if not value.strip():
            raise ValueError("value cannot be blank")
        return value

    @field_validator("source_url")
    @classmethod
    def check_url(cls, value: str) -> str:
        parsed = urlsplit(value)
        if not value.startswith("https://") or not parsed.hostname or parsed.username:
            raise ValueError("expected an HTTPS URL")
        return value


def check_id(value: object) -> object:
    if isinstance(value, UUID):
        return value
    if not isinstance(value, str) or not UUID_FORMAT.fullmatch(value):
        raise ValueError("expected a hyphenated UUID")
    return UUID(value)


class Envelope(EventModel):
    event_id: UUID
    event_type: Annotated[str, Field(pattern=r"^[a-z]+\.[a-z][a-z_]+$")]
    aggregate_id: UUID
    occurred_at: datetime
    schema_version: Literal[1]
    correlation_id: UUID
    payload: dict[str, Any]

    @field_validator("event_id", "aggregate_id", "correlation_id", mode="before")
    @classmethod
    def check_event_id(cls, value: object) -> object:
        return check_id(value)

    @field_validator("schema_version", mode="before")
    @classmethod
    def check_version(cls, value: object) -> object:
        if type(value) is not int or value != 1:
            raise ValueError("unsupported schema version")
        return value

    @field_validator("occurred_at", mode="before")
    @classmethod
    def check_utc(cls, value: object) -> object:
        if isinstance(value, datetime) and value.utcoffset() is not None:
            if value.utcoffset().total_seconds() == 0:
                return value
        if isinstance(value, str) and re.fullmatch(
            r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z", value
        ):
            return datetime.fromisoformat(value)
        raise ValueError("occurred_at must use UTC")


class JDRequestEnvelope(Envelope):
    event_type: Literal["jd.analysis_requested"]
    payload: JDRequest

    @model_validator(mode="after")
    def verify_aggregate(self):
        if self.aggregate_id != self.payload.job_id:
            raise ValueError("job ID must match aggregate ID")
        return self


def decode(data: bytes) -> Envelope:
    if len(data) > MAX_EVENT_BYTES:
        raise ValueError("event exceeded size limit")
    envelope = Envelope.model_validate_json(data)
    if envelope.event_type == JD_ANALYSIS_REQUESTED:
        return JDRequestEnvelope.model_validate_json(data)
    return envelope
