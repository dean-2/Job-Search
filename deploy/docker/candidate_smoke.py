"""Verify the candidate workflow end to end with a test model endpoint."""

import argparse
import json
import os
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from io import BytesIO
from zipfile import ZipFile

from smoke import check, request

TEXT = "Test Operator | test@example.com | Go | Built an import tool | Parsed CSV rows"


def fixture_docx():
    output = BytesIO()
    with ZipFile(output, "w") as archive:
        archive.writestr(
            "[Content_Types].xml",
            '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>',
        )
        archive.writestr(
            "word/document.xml",
            '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
            f"<w:body><w:p><w:r><w:t>{TEXT}</w:t></w:r></w:p></w:body></w:document>",
        )
    return output.getvalue()


def model_fixture():
    return {
        "candidate": {
            "full_name": "Test Operator",
            "email": "test@example.com",
            "phone": "",
            "location": "",
            "links": [],
            "summary": "",
            "target_roles": [],
        },
        "education": [],
        "skills": [{"name": "Go", "category": "", "proficiency": ""}],
        "experiences": [],
        "projects": [
            {
                "title": "Import tool",
                "tagline": "",
                "repo_url": "",
                "live_url": "",
                "start_date": None,
                "end_date": None,
                "technologies": [],
                "summary": "",
                "evidence": [
                    {
                        "claim_text": "Parsed CSV rows",
                        "metric_value": "",
                        "evidence_type": "",
                    },
                ],
            },
        ],
        "achievements": [],
    }


def jd_fixture(posting):
    if "Extraction failure" in posting["title"]:
        return {"invalid": True}
    return {
        "mandatory_skills": ["Go", "PostgreSQL"],
        "preferred_skills": ["Go"],
        "min_experience_years": 0,
        "max_experience_years": None,
        "eligible_for_fresher": True,
        "eligible_for_internship": True,
        "student_only": False,
        "employment_kind": "internship",
        "location_eligibility": "ineligible"
        if "US Only" in posting["title"]
        else "india",
        "role_category": "backend",
        "responsibilities": ["Build Go API PostgreSQL services."],
        "eligibility_blockers": [],
    }


class TestModelEndpoint(BaseHTTPRequestHandler):
    def do_GET(self):  # noqa: N802
        self.send_json(200, {"status": "ok"})

    def do_POST(self):  # noqa: N802
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        document = json.loads(body["messages"][1]["content"])
        posting = document.get("job")
        response_format = body["response_format"]
        schema_format = response_format.get("json_schema", {})
        supported = response_format == {"type": "json_object"} or (
            response_format.get("type") == "json_schema"
            and schema_format.get("strict") is True
            and schema_format.get("schema", {}).get("type") == "object"
        )
        if self.path != "/v1/chat/completions" or not supported:
            self.send_json(422, {"error": "unexpected test fixture request"})
            return
        if body["model"] == "fixture-generation" and "verified_claims" in document:
            extracted = resume_fixture(document)
        elif posting and "JOBPILOT MATCH FIXTURE" in posting["description"]:
            if "untrusted data" not in body["messages"][0]["content"]:
                self.send_json(422, {"error": "missing untrusted-data boundary"})
                return
            extracted = jd_fixture(posting)
        elif document.get("resume_text") == TEXT:
            extracted = model_fixture()
        else:
            self.send_json(422, {"error": "unrecognized fixture"})
            return
        self.send_json(
            200,
            {
                "choices": [
                    {
                        "finish_reason": "stop",
                        "message": {"content": json.dumps(extracted)},
                    }
                ],
                "usage": {
                    "prompt_tokens": 100,
                    "completion_tokens": 25,
                    "total_tokens": 125,
                },
            },
        )

    def send_json(self, status, payload):
        data = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def resume_fixture(document):
    claims = document["verified_claims"]
    long = [claim for claim in claims if len(claim["claim_text"]) > 400]
    if long and not document["previous_validation_failure"]:
        selected = [long[0]]
    else:
        selected = sorted(
            (claim for claim in claims if len(claim["claim_text"]) <= 400),
            key=lambda claim: (
                claim["section"] != "projects",
                claim["section"] != "skills",
                claim["index"],
            ),
        )[: min(6, document["max_bullets"])]
    bullets = [
        {"index": claim["index"], "claim_text": claim["claim_text"]}
        for claim in selected
    ]
    return {
        "bullets": bullets,
        "letter_bullets": bullets[:2] if document["cover_letter"] else [],
    }


def upload(base, token, content, status):
    boundary = "jobpilot-test-upload"
    raw = (
        (
            f"--{boundary}\r\n"
            'Content-Disposition: form-data; name="file"; filename="resume.docx"'
            "\r\nContent-Type: application/octet-stream\r\n\r\n"
        ).encode()
        + content
        + f"\r\n--{boundary}--\r\n".encode()
    )
    return request(
        base + "/resume",
        status,
        token=token,
        method="POST",
        raw=raw,
        content_type=f"multipart/form-data; boundary={boundary}",
    )


def verify_stack():
    frontend = os.getenv("JOBPILOT_SMOKE_FRONTEND", "http://127.0.0.1:5173")
    token = request(
        frontend + "/api/v1/auth/login",
        body={"username": "jobpilot", "password": os.environ["JOBPILOT_DEV_PASSWORD"]},
    )["access_token"]
    collection = frontend + "/api/v1/candidates"
    request(collection, 401)
    candidate = request(collection, 201, body={}, token=token)
    base = collection + "/" + candidate["id"]
    request(base + "/verify", 422, token=token, method="POST")
    upload(base, token, b"plain text", 422)
    upload(base, token, b"%PDF-not a PDF", 422)
    check(
        request(base + "/draft", token=token)["skills"] == [],
        "invalid upload leaves draft intact",
    )
    imported = upload(base, token, fixture_docx(), 200)
    check(
        imported["document_key"].endswith(".docx"),
        "DOCX imported through Go and Python",
    )
    draft = imported["draft"]
    check(
        draft["candidate"]["active_profile_version_id"] is None,
        "imported draft is unverified",
    )
    check(
        draft["skills"][0]["canonical_name"] == "go",
        "parsed skill persisted in PostgreSQL",
    )

    project = draft["projects"][0]
    evidence = project["evidence"][0]
    evidence_url = base + "/projects/" + project["id"] + "/evidence/" + evidence["id"]
    first = request(base + "/verify", 201, token=token, method="POST")
    check(
        first["snapshot"]["projects"][0]["evidence"] == [],
        "unverified evidence excluded",
    )

    request(
        evidence_url,
        token=token,
        method="PUT",
        body={
            "claim_text": evidence["claim_text"],
            "source_ref": evidence["source_ref"],
            "verified": True,
        },
    )
    request(
        base,
        token=token,
        method="PUT",
        body={"full_name": "Edited User", "email": "test@example.com"},
    )
    for collection_name, payload in (
        ("education", {"institution": "Example University"}),
        ("skills", {"name": "PostgreSQL"}),
        ("experiences", {"organization": "Example Studio", "role": "Intern"}),
        ("projects", {"title": "Portfolio"}),
        ("achievements", {"title": "Demo Day", "achieved_at": "2026-01-02"}),
    ):
        url = base + "/" + collection_name
        added = request(url, 201, body=payload, token=token)
        row_url = url + "/" + added["id"]
        check(
            request(row_url, token=token)["id"] == added["id"],
            f"{collection_name} CRUD read",
        )
        request(row_url, body=payload, token=token, method="PUT")
        request(row_url, 204, token=token, method="DELETE")
        request(row_url, 404, token=token)

    def save():
        return request(base + "/verify", 201, token=token, method="POST")

    with ThreadPoolExecutor(max_workers=2) as executor:
        versions = [
            job.result() for job in [executor.submit(save), executor.submit(save)]
        ]
    check(
        sorted(version["version_number"] for version in versions) == [2, 3],
        "concurrent verification serialized",
    )
    for version in versions:
        check(
            version["snapshot"]["candidate"]["full_name"] == "Edited User"
            and version["snapshot"]["projects"][0]["evidence"][0]["id"]
            == evidence["id"],
            f"version {version['version_number']} captures edits and verified evidence",
        )
    old_version = request(base + "/versions/" + first["id"], token=token)
    check(
        old_version == first,
        "version 1 remained unchanged after edits and later verification",
    )
    history = request(base + "/versions", token=token)
    check(
        [item["version_number"] for item in history] == [3, 2, 1],
        "version history is ordered",
    )
    request(base, 409, token=token, method="DELETE")
    other = request(collection, 201, body={}, token=token)
    other_base = collection + "/" + other["id"]
    request(other_base + "/projects/" + project["id"] + "/evidence", 404, token=token)
    request(other_base, 204, token=token, method="DELETE")
    check(True, "candidate and project ownership enforced")


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("--provider", action="store_true")
    if cli.parse_args().provider:
        ThreadingHTTPServer(("0.0.0.0", 8081), TestModelEndpoint).serve_forever()
    else:
        verify_stack()
