"""Exercise the production Compose configuration with disposable infrastructure."""

import argparse
import json
import os
import secrets
import shutil
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parents[2]
DIRECTORY = ROOT / "deploy" / "docker"
CHECK_QUERY = (
    "SELECT (SELECT count(*) FROM candidate_profile_versions),"
    "(SELECT count(*) FROM jobs),(SELECT count(*) FROM resumes),"
    "(SELECT count(*) FROM application_events),(SELECT count(*) FROM notifications)"
)


def check(condition, message):
    if not condition:
        raise RuntimeError(message)
    print(f"PASS {message}", flush=True)


def run(command, *, env=None, **kwargs):
    return subprocess.run(command, cwd=ROOT, env=env, check=True, **kwargs)


def release_environment(directory):
    password = secrets.token_hex(24)
    env_path = directory / ".env.release-test"
    host = os.environ | {"JOBPILOT_DEV_PASSWORD": password}
    run(
        ["go", "-C", "backend", "run", "./cmd/dev-env", "-output", str(env_path)],
        env=host,
    )
    values = dict(line.split("=", 1) for line in env_path.read_text().splitlines())
    postgres_password = values["POSTGRES_PASSWORD"]
    endpoint = "http://127.0.0.1:4567"
    # LocalStack's test credentials have access only to its disposable test bucket.
    s3 = {
        "S3_BUCKET": "jobpilot-documents",
        "S3_REGION": "us-east-1",
        "S3_ACCESS_KEY": "test",
        "S3_SECRET_KEY": "test",
        "S3_ALLOW_HTTP": "true",
    }
    compose = {
        **s3,
        "S3_ENDPOINT": "http://objectstore:4566",
        "DATABASE_URL": (
            f"postgres://jobpilot:{postgres_password}@postgres:5432/jobpilot?sslmode=disable"
        ),
        "REDIS_URL": "redis://redis:6379/0",
        "LLM_ENDPOINT": "http://candidate-test-provider:8081/v1/chat/completions",
        "LLM_EXTRACTION_MODEL": "fixture-extraction",
        "LLM_GENERATION_MODEL": "fixture-generation",
        "WEB_PORT": "5180",
    }
    with env_path.open("a", encoding="utf-8") as output:
        for key, value in compose.items():
            output.write(f"{key}={value}\n")
    host.update(
        {
            "JOBPILOT_TEST_FULL_DATABASE_URL": (
                f"postgres://jobpilot:{postgres_password}@127.0.0.1:5433/jobpilot?sslmode=disable"
            ),
            "JOBPILOT_SMOKE_FRONTEND": "http://127.0.0.1:5180",
            "JOBPILOT_SMOKE_WORKER": "http://127.0.0.1:8100",
            "JOBPILOT_SMOKE_BACKEND": "http://127.0.0.1:8180",
            "JOBPILOT_TEST_MAILPIT_URL": "http://127.0.0.1:8026",
            "JOBPILOT_TEST_FULL_REDIS_URL": "redis://127.0.0.1:6380/0",
            "JOBPILOT_TEST_REDIS_URL": "redis://127.0.0.1:6380/7",
            "JOBPILOT_TEST_S3_ENDPOINT": endpoint,
            "JOBPILOT_TEST_S3_BUCKET": s3["S3_BUCKET"],
            "JOBPILOT_TEST_S3_ACCESS_KEY": s3["S3_ACCESS_KEY"],
            "JOBPILOT_TEST_S3_SECRET_KEY": s3["S3_SECRET_KEY"],
        }
    )
    if os.name != "nt":
        env_path.chmod(0o600)
    return env_path, host


def verify_container_settings(compose):
    for name in ("backend", "ai-worker", "frontend"):
        uid = run(
            compose + ["exec", "-T", name, "id", "-u"], capture_output=True
        ).stdout
        check(uid.strip() not in (b"", b"0"), f"{name} runs as non-root")
        container = run(
            compose + ["ps", "-q", name], capture_output=True
        ).stdout.strip()
        arguments = [
            "docker",
            "inspect",
            "--format",
            "{{.HostConfig.ReadonlyRootfs}}",
            container.decode(),
        ]
        read_only = run(arguments, capture_output=True).stdout.strip()
        check(read_only == b"true", f"{name} uses a read-only root filesystem")
    source = (
        r"\documentclass{article}\begin{document}"
        r"\ifnum\pdfshellescape=0 Shell escape disabled"
        r"\else\errmessage{Shell escape is enabled}\fi\end{document}"
    )
    program = (
        f"from app.generator.compiler import Compiler; Compiler().compile({source!r})"
    )
    run(compose + ["exec", "-T", "ai-worker", "python", "-c", program])
    check(True, "TeX reports shell escape disabled at runtime")


def verify_backup(compose, directory):
    pg = compose + ["exec", "-T", "postgres"]
    backup = directory / "jobpilot.pgcustom"
    with backup.open("wb") as output:
        run(pg + ["pg_dump", "-U", "jobpilot", "-Fc", "jobpilot"], stdout=output)
    run(pg + ["createdb", "-U", "jobpilot", "jobpilot_restore"])
    with backup.open("rb") as source:
        run(
            pg
            + [
                "pg_restore",
                "--exit-on-error",
                "--no-owner",
                "-U",
                "jobpilot",
                "-d",
                "jobpilot_restore",
            ],
            stdin=source,
        )
    sql = pg + ["psql", "-U", "jobpilot", "-At", "-c", CHECK_QUERY, "-d"]
    original = run(sql + ["jobpilot"], capture_output=True).stdout.strip()
    restored = run(sql + ["jobpilot_restore"], capture_output=True).stdout.strip()
    check(
        original == restored and all(int(count) for count in restored.split(b"|")),
        "PostgreSQL backup and restore preserve workflow record counts",
    )


def verify_objects(compose):
    result = run(
        compose
        + [
            "exec",
            "-T",
            "objectstore",
            "awslocal",
            "s3api",
            "list-objects-v2",
            "--bucket",
            "jobpilot-documents",
        ],
        capture_output=True,
    )
    keys = [item["Key"] for item in json.loads(result.stdout).get("Contents", [])]
    for suffix in (".docx", ".pdf", ".tex"):
        check(any(key.endswith(suffix) for key in keys), f"S3 stores {suffix} objects")


def main():
    cli = argparse.ArgumentParser()
    cli.add_argument("--browser", action="store_true")
    options = cli.parse_args()
    with TemporaryDirectory(prefix="jobpilot-release-") as temporary:
        directory = Path(temporary)
        env_path, host = release_environment(directory)
        compose = [
            "docker",
            "compose",
            "-p",
            "jobpilot-release-test",
            "--env-file",
            str(env_path),
            "-f",
            str(DIRECTORY / "compose.production.yml"),
            "-f",
            str(DIRECTORY / "compose.production-test.yml"),
        ]
        try:
            run(compose + ["up", "-d", "--build", "--wait", "--wait-timeout", "240"])
            python = shutil.which("python") or shutil.which("python3")
            run([python, "deploy/docker/smoke.py"], env=host)
            run([python, "deploy/docker/candidate_smoke.py"], env=host)
            run(
                [
                    "go",
                    "-C",
                    "backend",
                    "test",
                    "-race",
                    "-count=1",
                    "-v",
                    "./integration",
                    "./internal/platform/storage",
                    "./internal/events",
                ],
                env=host,
            )
            if options.browser:
                npm = shutil.which("npm.cmd") or shutil.which("npm")
                run([npm, "--prefix", "frontend", "run", "test:e2e"], env=host)
            verify_objects(compose)
            verify_container_settings(compose)
            run(compose + ["stop", "frontend", "backend", "ai-worker"])
            verify_backup(compose, directory)
        except subprocess.CalledProcessError:
            run(compose + ["logs", "--tail", "25"])
            raise
        finally:
            run(compose + ["down", "-v"])


if __name__ == "__main__":
    main()
