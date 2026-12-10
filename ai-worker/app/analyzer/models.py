from typing import Annotated, Literal
from uuid import UUID

from pydantic import Field, model_validator

from app.streams.models import Envelope, EventModel

Skill = Annotated[str, Field(min_length=1, max_length=120)]
Responsibility = Annotated[str, Field(min_length=1, max_length=1000)]
Blocker = Annotated[str, Field(min_length=1, max_length=500)]
Years = Annotated[float, Field(ge=0, le=60, allow_inf_nan=False)]
Dimension = Annotated[float, Field(ge=0, le=100_000, allow_inf_nan=False)]


class ExtractedRequirements(EventModel):
    mandatory_skills: Annotated[list[Skill], Field(max_length=80)]
    preferred_skills: Annotated[list[Skill], Field(max_length=80)]
    min_experience_years: Years | None
    max_experience_years: Years | None
    eligible_for_fresher: bool
    eligible_for_internship: bool
    student_only: bool
    employment_kind: Literal["internship", "full_time", "other", "unknown"]
    location_eligibility: Literal["india", "global_remote", "ineligible", "unknown"]
    role_category: Literal["backend", "software", "systems", "blockchain", "other"]
    responsibilities: Annotated[list[Responsibility], Field(max_length=50)]
    eligibility_blockers: Annotated[list[Blocker], Field(max_length=30)]

    @model_validator(mode="after")
    def check_experience_range(self):
        minimum, maximum = self.min_experience_years, self.max_experience_years
        if minimum is not None and maximum is not None and minimum > maximum:
            raise ValueError("minimum experience exceeds maximum experience")
        return self


class Requirements(ExtractedRequirements):
    embedding: Annotated[list[Dimension], Field(min_length=128, max_length=128)]


class AnalysisSuccess(EventModel):
    job_id: UUID
    model: Annotated[str, Field(min_length=1, max_length=200)]
    requirements: Requirements


class AnalysisFailure(EventModel):
    job_id: UUID
    reason: Literal["extraction_failed"] = "extraction_failed"


class AnalyzedEnvelope(Envelope):
    event_type: Literal["jd.analyzed"] = "jd.analyzed"
    payload: AnalysisSuccess


class FailedEnvelope(Envelope):
    event_type: Literal["jd.analysis_failed"] = "jd.analysis_failed"
    payload: AnalysisFailure
