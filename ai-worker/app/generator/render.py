import re
from collections import defaultdict
from pathlib import Path
from urllib.parse import urlsplit

from app.generator.models import Claim, Request

LATEX = str.maketrans(
    {
        "\\": r"\textbackslash{}",
        "&": r"\&",
        "%": r"\%",
        "$": r"\$",
        "#": r"\#",
        "_": r"\_",
        "{": r"\{",
        "}": r"\}",
        "~": r"\textasciitilde{}",
        "^": r"\textasciicircum{}",
    }
)
PLACEHOLDER = re.compile(r"@@(NAME|CONTACT|BODY)@@")
SECTIONS = {
    "summary": "Summary",
    "skills": "Technical Skills",
    "experience": "Experience",
    "education": "Education",
    "projects": "Projects",
    "achievements": "Achievements",
}


def escape(value: str) -> str:
    return " ".join(value.split()).translate(LATEX)


def valid_link(value: str) -> bool:
    try:
        parts = urlsplit(value)
    except ValueError:
        return False
    return (
        parts.scheme in {"http", "https"}
        and bool(parts.hostname)
        and parts.username is None
        and not any(character.isspace() or ord(character) < 32 for character in value)
    )


def render(
    template: Path, request: Request, claims: list[Claim]
) -> tuple[str, str, list[str]]:
    contact = request.profile_snapshot["candidate"]
    name = contact["full_name"].strip()
    lines = [
        escape(contact.get(field, ""))
        for field in ("email", "phone", "location")
        if contact.get(field, "").strip()
    ]
    links = [value.strip() for value in contact.get("links", []) if value.strip()]
    if not all(valid_link(link) for link in links):
        raise ValueError("invalid verified profile link")
    for link in links:
        label = urlsplit(link).hostname or link
        lines.append(r"\href{" + escape(link) + "}{" + escape(label) + "}")
    grouped = defaultdict(list)
    for claim in claims:
        grouped[claim.section].append(claim.claim_text)
    sections = []
    for key, title in SECTIONS.items():
        if grouped[key]:
            sections.append(r"\resumeHeading{" + title + "}")
            sections.extend(
                r"\resumeItem{" + escape(text) + "}" for text in grouped[key]
            )
    values = {
        "NAME": escape(name),
        "CONTACT": r" \enspace | \enspace ".join(lines),
        "BODY": "\n".join(sections),
    }
    source = PLACEHOLDER.sub(
        lambda item: values[item.group(1)], template.read_text("utf-8")
    )
    return source, name, links


def cover_letter(request: Request, claims: list[Claim]) -> str:
    name = request.profile_snapshot["candidate"]["full_name"].strip()
    organization = request.company_name
    role = request.job_title
    evidence = "\n".join(f"- {claim.claim_text}" for claim in claims)
    return (
        f"Dear Hiring Team,\n\nI am applying for the {role} role at {organization}.\n\n"
        f"Here are a few relevant details from my background:\n{evidence}\n\n"
        f"Thank you for considering my application.\n\n{name}\n"
    )
