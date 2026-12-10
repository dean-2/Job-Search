"""Verify Milestone 0 against the real Compose stack."""

import json
import os
from urllib.error import HTTPError
from urllib.request import Request, urlopen


def request(
    url,
    expected_status=200,
    *,
    body=None,
    token=None,
    method=None,
    raw=None,
    content_type=None,
):
    headers = {}
    if body is not None:
        headers["Content-Type"] = "application/json"
    if token is not None:
        headers["Authorization"] = f"Bearer {token}"
    if content_type is not None:
        headers["Content-Type"] = content_type
    data = json.dumps(body).encode() if body is not None else raw
    try:
        response = urlopen(
            Request(url, headers=headers, data=data, method=method), timeout=40
        )
    except HTTPError as error:
        response = error
    with response:
        payload = response.read()
        if response.status != expected_status:
            raise RuntimeError(
                f"{url} returned {response.status}, expected {expected_status}"
            )
        if response.headers.get_content_type() == "application/json":
            return json.loads(payload)
        return payload


def check(condition, description):
    if not condition:
        raise RuntimeError(description)
    print(f"PASS {description}")


def main():
    backend = os.getenv("JOBPILOT_SMOKE_BACKEND", "http://127.0.0.1:8080")
    worker = os.getenv("JOBPILOT_SMOKE_WORKER", "http://127.0.0.1:8000")
    frontend = os.getenv("JOBPILOT_SMOKE_FRONTEND", "http://127.0.0.1:5173")
    username = os.getenv("AUTH_USERNAME", "jobpilot")
    password = os.environ["JOBPILOT_DEV_PASSWORD"]

    check(request(f"{backend}/health") == {"status": "ok"}, "Go liveness")
    check(
        request(f"{backend}/ready") == {"status": "ready"},
        "PostgreSQL and Redis readiness",
    )
    check(request(f"{worker}/health") == {"status": "ok"}, "Python liveness")
    request(f"{worker}/internal/v1/unknown", 401)
    check(b"<title>JobPilot</title>" in request(f"{frontend}/"), "frontend shell")
    check(request(f"{frontend}/health") == {"status": "ok"}, "frontend health proxy")

    login = f"{frontend}/api/v1/auth/login"
    account = f"{frontend}/api/v1/auth/me"
    request(account, 401)
    request(account, 401, token="invalid")
    request(login, 401, body={"username": username, "password": "wrong-" + password})
    session = request(login, body={"username": username, "password": password})
    token = session.get("access_token", "")
    check(
        session.get("token_type") == "Bearer" and token.count(".") == 2,
        "login returns JWT",
    )
    check(
        request(account, token=token) == {"username": username},
        "protected frontend API",
    )
    print("PASS missing and invalid credentials rejected")


if __name__ == "__main__":
    main()
