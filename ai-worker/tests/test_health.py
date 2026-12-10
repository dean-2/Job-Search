import pytest
from fastapi.testclient import TestClient
from pydantic import ValidationError

from app.api.main import create_app
from app.core.config import Settings

TOKEN = "test-token-with-more-than-32-characters"


@pytest.fixture
def client(monkeypatch):
    monkeypatch.setenv("AI_WORKER_INTERNAL_TOKEN", TOKEN)
    with TestClient(create_app()) as api:
        yield api


def test_public_health(client):
    response = client.get("/health")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


@pytest.mark.parametrize(
    "header",
    ["", "Bearer wrong", "Basic " + TOKEN, "Bearer é", "Bearer " + TOKEN + " "],
)
def test_internal_route_rejects_missing_or_invalid_tokens(client, header):
    response = client.get(
        "/internal/v1/unknown", headers=[(b"authorization", header.encode("latin-1"))]
    )
    assert response.status_code == 401
    assert response.headers["WWW-Authenticate"] == "Bearer"


def test_valid_internal_token_reaches_routing(client):
    response = client.get(
        "/internal/v1/unknown", headers={"Authorization": f"bEaReR {TOKEN}"}
    )
    assert response.status_code == 404


def test_requires_strong_token(monkeypatch):
    monkeypatch.delenv("AI_WORKER_INTERNAL_TOKEN", raising=False)
    with pytest.raises(ValidationError):
        Settings()
    monkeypatch.setenv("AI_WORKER_INTERNAL_TOKEN", "short")
    with pytest.raises(ValidationError, match="32 printable ASCII"):
        Settings()
