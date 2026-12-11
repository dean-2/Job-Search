import asyncio
import json
from base64 import b64encode
from io import BytesIO

import httpx
import pytest
from fastapi.testclient import TestClient
from pypdf import PdfWriter
from pypdf.generic import (
    DecodedStreamObject,
    DictionaryObject,
    NameObject,
)

from app.api.main import create_app
from app.core.config import Settings
from app.llm.router import ChatCompletionsProvider, Router
from app.parser.documents import PDF
from app.parser.service import ResumeParser

TOKEN = "resume-test-token-with-strong-length"
AUTH = {"Authorization": f"Bearer {TOKEN}"}


def pdf(*, text=True):
    writer = PdfWriter()
    page = writer.add_blank_page(200, 200)
    if text:
        font = DictionaryObject(
            {
                NameObject("/Type"): NameObject("/Font"),
                NameObject("/Subtype"): NameObject("/Type1"),
                NameObject("/BaseFont"): NameObject("/Helvetica"),
            }
        )
        page[NameObject("/Resources")] = DictionaryObject(
            {
                NameObject("/Font"): DictionaryObject({NameObject("/F1"): font}),
            }
        )
        content = DecodedStreamObject()
        content.set_data(b"BT /F1 12 Tf 10 20 Td (Test Operator) Tj ET")
        page[NameObject("/Contents")] = writer._add_object(content)
    output = BytesIO()
    writer.write(output)
    return output.getvalue()


class FixtureProvider:
    def __init__(self, *, invalid=False):
        self.invalid = invalid

    async def generate_json(self, *, model, system, user, schema, operation):
        assert model == "test-extract"
        assert "untrusted data" in system
        assert "Test Operator" in user
        assert "candidate" in schema["properties"]
        assert operation == "resume_import"
        if self.invalid:
            return '{"candidate": {}, "surprise": true}'
        return (
            '{"candidate":{"full_name":"Test Operator","email":"","phone":"",'
            '"location":"",'
            '"links":[],"summary":"","target_roles":[]},"education":[],"skills":[],'
            '"experiences":[],"projects":[],"achievements":[]}'
        )


def test_pdf_is_parsed_into_strict_draft(monkeypatch):
    monkeypatch.setenv("AI_WORKER_INTERNAL_TOKEN", TOKEN)
    parser = ResumeParser(Router(FixtureProvider(), "test-extract", ""))
    body = {"media_type": PDF, "content_base64": b64encode(pdf()).decode()}
    with TestClient(create_app(Settings(), parser)) as client:
        response = client.post("/internal/v1/parse-resume", json=body, headers=AUTH)
        assert response.status_code == 200
        assert response.json()["candidate"]["full_name"] == "Test Operator"
        assert client.post("/internal/v1/parse-resume", json=body).status_code == 401
        assert (
            client.post(
                "/internal/v1/parse-resume",
                json=body | {"verified": True},
                headers=AUTH,
            ).status_code
            == 422
        )
        blank = body | {"content_base64": b64encode(pdf(text=False)).decode()}
        assert (
            client.post(
                "/internal/v1/parse-resume", json=blank, headers=AUTH
            ).status_code
            == 422
        )


def test_model_output_is_validated(monkeypatch):
    monkeypatch.setenv("AI_WORKER_INTERNAL_TOKEN", TOKEN)
    parser = ResumeParser(Router(FixtureProvider(invalid=True), "test-extract", ""))
    with TestClient(create_app(Settings(), parser)) as client:
        response = client.post(
            "/internal/v1/parse-resume",
            json={"media_type": PDF, "content_base64": b64encode(pdf()).decode()},
            headers=AUTH,
        )
        assert response.status_code == 502


@pytest.mark.parametrize("use_json_schema", [False, True])
def test_chat_completions_response_format(use_json_schema):
    schema = {"type": "object", "properties": {"name": {"type": "string"}}}

    def respond(request):
        response_format = json.loads(request.content)["response_format"]
        assert "Authorization" not in request.headers
        if use_json_schema:
            assert response_format["type"] == "json_schema"
            assert response_format["json_schema"]["schema"] == schema
        else:
            assert response_format == {"type": "json_object"}
        return httpx.Response(
            200,
            json={
                "choices": [
                    {"finish_reason": "stop", "message": {"content": '{"name":"Test"}'}}
                ]
            },
        )

    async def complete():
        async with httpx.AsyncClient(transport=httpx.MockTransport(respond)) as client:
            provider = ChatCompletionsProvider(
                client,
                "http://local-model.test/chat/completions",
                None,
                use_json_schema,
            )
            return await provider.generate_json(
                model="local-test",
                system="Return JSON",
                user="Test",
                schema=schema,
                operation="resume_import",
            )

    assert asyncio.run(complete()) == '{"name":"Test"}'
