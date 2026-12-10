from datetime import date
from typing import Annotated, Literal

from pydantic import BaseModel, BeforeValidator, ConfigDict, Field


def iso_date(value: object) -> date:
    if isinstance(value, str) and len(value) == 10:
        result = date.fromisoformat(value)
        if result.isoformat() == value:
            return result
    raise ValueError("expected a YYYY-MM-DD date")


StrictDate = Annotated[date, BeforeValidator(iso_date)]


class ContractModel(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True, hide_input_in_errors=True)


class Candidate(ContractModel):
    full_name: Annotated[str, Field(max_length=200)]
    email: Annotated[str, Field(max_length=254)]
    phone: Annotated[str, Field(max_length=64)]
    location: Annotated[str, Field(max_length=200)]
    links: Annotated[list[Annotated[str, Field(max_length=2048)]], Field(max_length=25)]
    summary: Annotated[str, Field(max_length=5000)]
    target_roles: Annotated[
        list[Annotated[str, Field(max_length=120)]], Field(max_length=25)
    ]


class Education(ContractModel):
    institution: Annotated[str, Field(max_length=250)]
    degree: Annotated[str, Field(max_length=200)]
    field_of_study: Annotated[str, Field(max_length=200)]
    start_date: StrictDate | None
    end_date: StrictDate | None
    gpa: Annotated[str, Field(max_length=50)]
    highlights: Annotated[
        list[Annotated[str, Field(max_length=1500)]], Field(max_length=30)
    ]


class Skill(ContractModel):
    name: Annotated[str, Field(max_length=120)]
    category: Annotated[str, Field(max_length=120)]
    proficiency: Annotated[str, Field(max_length=120)]


class Experience(ContractModel):
    organization: Annotated[str, Field(max_length=250)]
    role: Annotated[str, Field(max_length=200)]
    location: Annotated[str, Field(max_length=200)]
    employment_type: Annotated[str, Field(max_length=100)]
    start_date: StrictDate | None
    end_date: StrictDate | None
    is_current: bool
    highlights: Annotated[
        list[Annotated[str, Field(max_length=1500)]], Field(max_length=30)
    ]
    technologies: Annotated[
        list[Annotated[str, Field(max_length=120)]], Field(max_length=50)
    ]


class Evidence(ContractModel):
    claim_text: Annotated[str, Field(max_length=1500)]
    metric_value: Annotated[str, Field(max_length=120)]
    evidence_type: Annotated[str, Field(max_length=120)]


class Project(ContractModel):
    title: Annotated[str, Field(max_length=250)]
    tagline: Annotated[str, Field(max_length=500)]
    repo_url: Annotated[str, Field(max_length=2048)]
    live_url: Annotated[str, Field(max_length=2048)]
    start_date: StrictDate | None
    end_date: StrictDate | None
    technologies: Annotated[
        list[Annotated[str, Field(max_length=120)]], Field(max_length=50)
    ]
    summary: Annotated[str, Field(max_length=5000)]
    evidence: Annotated[list[Evidence], Field(max_length=30)]


class Achievement(ContractModel):
    title: Annotated[str, Field(max_length=250)]
    issuer: Annotated[str, Field(max_length=200)]
    achieved_at: StrictDate | None
    description: Annotated[str, Field(max_length=1500)]
    proof_url: Annotated[str, Field(max_length=2048)]


class ParseRequest(ContractModel):
    media_type: Literal[
        "application/pdf",
        "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
    ]
    content_base64: Annotated[str, Field(min_length=4, max_length=6990508)]


class ParseResponse(ContractModel):
    candidate: Candidate
    education: Annotated[list[Education], Field(max_length=100)]
    skills: Annotated[list[Skill], Field(max_length=100)]
    experiences: Annotated[list[Experience], Field(max_length=100)]
    projects: Annotated[list[Project], Field(max_length=100)]
    achievements: Annotated[list[Achievement], Field(max_length=100)]
