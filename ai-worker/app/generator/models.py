from typing import Annotated, Any, Literal
from uuid import UUID

from pydantic import Field

from app.streams.models import Envelope, EventModel

REQUEST = "resume.generation_requested"
GENERATED = "resume.generated"
FAILED = "resume.validation_failed"


class Identity(EventModel):
    resume_id: UUID
    job_id: UUID
    candidate_id: UUID
    profile_version_id: UUID


class Claim(EventModel):
    section: Literal[
        "contact",
        "summary",
        "skills",
        "experience",
        "education",
        "projects",
        "achievements",
    ]
    evidence_source_type: Literal[
        "candidate",
        "skill",
        "experience",
        "education",
        "project",
        "project_evidence",
        "achievement",
    ]
    evidence_source_id: UUID
    claim_text: Annotated[str, Field(min_length=1, max_length=5000)]


class Request(Identity):
    job_title: Annotated[str, Field(min_length=1, max_length=300)]
    company_name: Annotated[str, Field(min_length=1, max_length=250)]
    template_version: Literal["v1"]
    profile_snapshot: dict[str, Any]
    job_requirements: dict[str, Any]
    evidence: Annotated[list[Claim], Field(min_length=1, max_length=300)]
    include_cover_letter: bool


class ValidationReport(EventModel):
    page_count: Annotated[int, Field(ge=0)] = 0
    overfull_hbox_max_pt: Annotated[float, Field(ge=0, allow_inf_nan=False)] = 0.0
    text_readable: bool = False
    links_valid: bool = False
    failure_reason: Annotated[str, Field(max_length=120)] = ""


class Failure(Identity):
    attempt_count: Annotated[int, Field(ge=1, le=3)]
    validation_report: ValidationReport


class Generated(Failure):
    tex_storage_key: Annotated[str, Field(min_length=1, max_length=200)]
    pdf_storage_key: Annotated[str, Field(min_length=1, max_length=200)]
    generated_by_model: Annotated[str, Field(min_length=1, max_length=200)]
    claims: Annotated[list[Claim], Field(min_length=1, max_length=35)]
    cover_letter: Annotated[str, Field(max_length=15_000)]


class GeneratedEnvelope(Envelope):
    event_type: Literal["resume.generated"] = GENERATED
    payload: Generated


class FailureEnvelope(Envelope):
    event_type: Literal["resume.validation_failed"] = FAILED
    payload: Failure


class Selection(EventModel):
    index: Annotated[int, Field(ge=0, lt=300)]
    claim_text: Annotated[str, Field(min_length=1, max_length=5000)]


class Draft(EventModel):
    bullets: Annotated[list[Selection], Field(min_length=1, max_length=20)]
    letter_bullets: Annotated[list[Selection], Field(max_length=3)]
