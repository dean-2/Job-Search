# JobPilot

JobPilot discovers permitted job listings and tailors resumes from verified candidate evidence. The current implementation supports candidate drafts and verified profile history. [Milestone status](PROGRESS.md)

## Quick start with Ollama

Install Go 1.27.5 or later and start Docker with Compose v2. Run this command from the cloned repository.

```text
go -C backend run ./cmd/dev-env -start
```

On the first run, choose and confirm your dashboard password in the terminal. Sign in as `jobpilot` at [localhost:5173](http://127.0.0.1:5173) using that password. The launcher saves the password hash in the ignored `.env` and reuses the file on later runs.

The first startup downloads the Ollama image and `llama3.2:latest` model. Ollama runs in Docker on the CPU and keeps the model in a Docker volume. The launcher loads the model into memory before printing the dashboard address. To use another locally supported model, set `JOBPILOT_OLLAMA_MODEL` in `.env` before running the launcher again.

To stop JobPilot and Ollama, run:

```text
docker compose -f docker-compose.yml -f deploy/docker/compose.ollama.yml --profile full down
```

## Manual local setup

Install Docker Engine with Compose v2 or later, Go 1.27.5 or later, Python 3.11 or later, and Node 22.12 or later.

From the repository root, generate a local environment and save the printed development password. [`.env.example`](.env.example) lists the available settings and leaves credentials blank.

```bash
go -C backend run ./cmd/dev-env -output ../.env
docker compose up -d --wait
docker compose --profile full up -d --build --wait
```

To choose your own password, set `JOBPILOT_DEV_PASSWORD` in your shell before generating `.env` for the first time. For example, in PowerShell 7:

```powershell
$env:JOBPILOT_DEV_PASSWORD = Read-Host -MaskInput 'Choose your JobPilot password'
go -C backend run ./cmd/dev-env -output ../.env
Remove-Item Env:\JOBPILOT_DEV_PASSWORD
```

You can add `JOBPILOT_DEV_PASSWORD` to your ignored `.env` as a plaintext reminder. The dashboard checks `AUTH_PASSWORD_HASH`, so editing the reminder later does not reset the password.

Open the frontend at [127.0.0.1:5173](http://127.0.0.1:5173) and sign in with the generated credentials. The default backend and worker addresses are [127.0.0.1:8080](http://127.0.0.1:8080/health) and [127.0.0.1:8000](http://127.0.0.1:8000/health). Compose binds published ports to IPv4 loopback. To override a host port, set `POSTGRES_PORT`, `REDIS_PORT`, `BACKEND_PORT`, `AI_WORKER_PORT`, or `FRONTEND_PORT` in `.env`.

If only infrastructure is needed, put a generated `POSTGRES_PASSWORD` in `.env` and run the first Compose command. When running the backend directly, supply `DATABASE_URL` or standard pgx variables such as `PGHOST`, `PGUSER`, and `PGDATABASE`. Also supply `REDIS_URL`, `DOCUMENT_ROOT`, `AUTH_USERNAME`, `AUTH_PASSWORD_HASH`, `AUTH_JWT_SECRET`, `AI_WORKER_URL`, and `AI_WORKER_INTERNAL_TOKEN`. Set `HTTP_ADDR` and `JWT_TTL` to override the default `127.0.0.1:8080` and 30-minute lifetime. The worker reads the same `AI_WORKER_INTERNAL_TOKEN`. When using Vite directly, set `JOBPILOT_API_TARGET` to override its backend proxy target.

## Candidate profiles

Sign in, create a profile, and edit its draft. **Save & Verify** requires a full name and valid email and creates a new immutable version of the saved draft. Verify individual project evidence in the draft before including it in a verified version. Open a version from the history to inspect its snapshot.

To enable resume import, set `LLM_ENDPOINT` to a compatible chat completions endpoint that supports JSON object output, set `LLM_EXTRACTION_MODEL`, and supply `LLM_API_KEY` if required. The worker sends the extracted document text to the configured model. Set `LLM_TIMEOUT_SECONDS` and `AI_WORKER_TIMEOUT` to override the default worker-to-provider and Go-to-worker timeouts. Keep the Go timeout longer than the provider timeout.

For Ollama running on the Docker Desktop host, use `http://host.docker.internal:11434/v1/chat/completions`, leave `LLM_API_KEY` blank, and set `LLM_USE_JSON_SCHEMA=true` so Ollama enforces the same response schema the worker validates. Set both model variables to a model installed in Ollama to enable extraction and generation.

Import accepts text-based PDF and DOCX files up to 5 MiB. The upload replaces the editable draft and preserves the existing verified versions. [Candidate API and resume contract](docs/contracts/README.md)

## Job discovery

The Go scheduler polls enabled sources and records each run. On a fresh database, set `DISCOVERY_ENABLE_SEEDS=true` before startup to enable the built-in public boards. The default inserts them disabled so you can select which boards to follow. Use `GET /api/v1/discovery/sources` to list sources and `PUT /api/v1/discovery/sources` to enable or configure a source. Pass `name`, `connector_type`, `company_slug`, `rate_limit_rpm` (1–60), `enabled`, and a `base_url` for permitted RSS or Atom feeds. System board connectors derive their URL from the company slug.

Use `POST /api/v1/discovery/sources/{id}/poll` to poll immediately and `GET /api/v1/jobs` to inspect discovered jobs. Send `{"url":"https://…"}` to `POST /api/v1/discovery/manual` for an official hosted posting or a posting with structured job metadata on an enabled career source's host. These dashboard endpoints require a JWT.

`POST /api/v1/jobs/{id}/analysis/retry` requires a JWT and takes no body. It returns `202 Accepted` with the job ID and `analyzing` status when it queues a fresh attempt for an available job after a terminal analysis failure. An unknown job returns `404`. A job that is unavailable, in flight, or otherwise ineligible for retry returns `409`.

`DISCOVERY_POLL_INTERVAL` and `OUTBOX_POLL_INTERVAL` default to 15 minutes and 400 milliseconds, respectively. The official public connectors are documented by their providers. [Greenhouse](https://docs.greenhouse.io/job-board.html), [Lever](https://github.com/lever/postings-api), [Ashby](https://developers.ashbyhq.com/docs/public-job-posting-api)

## Ranked jobs

With an extraction model configured, the Python worker analyzes jobs from Redis and returns requirements to Go. A verified profile is needed for matching. The ranked feed uses the active profile version unless a specific version is requested. Matches show the hard eligibility decision, five weighted component scores, missing skills, and relevant project IDs. Go evaluates the configurable `RESUME_MATCH_THRESHOLD` (70 by default) after eligibility.

- `GET /api/v1/jobs/ranked?candidate_id={id}` lists matches. Optional filters are `profile_version_id`, `eligible`, `priority`, `category`, `source_id`, `limit`, and `offset`.
- `GET /api/v1/jobs/{job}/matches/{candidate}` returns the job, requirements, and match explanation.
- `POST /api/v1/jobs/{job}/matches/{candidate}/rescore` scores the selected verified version again. Both item endpoints accept `profile_version_id`.

## Resume Studio

Set `LLM_GENERATION_MODEL` to enable tailored documents from qualifying matches. Go issues each automatic request once per job, candidate, verified version, and template. The model selects and orders existing verified claims. The worker renders the versioned LaTeX template, compiles it with shell escape disabled, and checks the PDF for page count, text, links, and overfull boxes. It can regenerate twice after the first attempt. Resumes that still fail validation appear in manual review.

- `POST /api/v1/resumes` requests a resume for an eligible match, even below the automatic score threshold. Send `candidate_id` and `job_id`, with optional `profile_version_id` and `cover_letter`.
- `GET /api/v1/resumes` lists document records and accepts `candidate_id` and `job_id` filters. `GET /api/v1/resumes/{id}` returns validation results and claim-to-evidence links.
- `GET /api/v1/resumes/{id}/pdf` and `GET /api/v1/resumes/{id}/tex` download ready artifacts. Use `?inline=1` for PDF preview.
- `PUT /api/v1/resumes/{id}/review` records an approved or rejected review for a ready artifact.

## Application tracker

From Resume Studio, review a ready resume and create an application draft tied to that exact version. Approve the application in JobPilot, apply on the employer's site, and record the submission and later outcomes in the tracker. Creating a draft or approving it only updates JobPilot's records.

- `POST /api/v1/applications` takes `resume_id`. Repeating it returns the existing application for that resume.
- `GET /api/v1/applications` lists applications and accepts `candidate_id`. `GET /api/v1/applications/{id}` includes the status history.
- `POST /api/v1/applications/{id}/approve` records explicit approval. `POST /api/v1/applications/{id}/status` records the next allowed status. `PUT /api/v1/applications/{id}/notes` updates notes.
- `PUT /api/v1/applications/{id}/deadline` accepts an RFC 3339 `deadline_at` timestamp or `null`. Set a deadline in the tracker to receive reminders under the candidate's preferences.

## Notifications and operations

The notification feed covers strong matches, ready resumes, and approaching application deadlines. Configure the minimum match score, resume alerts, reminder window, and optional email from the Notifications tab. Dashboard notices are enabled by default. Email uses the verified profile address and is disabled until enabled in preferences.

Set `NOTIFICATION_EMAIL_PROVIDER` to `console`, `smtp`, or `resend`. SMTP uses `NOTIFICATION_EMAIL_FROM`, `SMTP_ADDRESS`, optional `SMTP_USERNAME` and `SMTP_PASSWORD`, and `SMTP_STARTTLS` (default `true`). Resend uses `NOTIFICATION_EMAIL_FROM` and `RESEND_API_KEY`. The default `console` provider records delivery in the local log. `NOTIFICATION_INTERVAL` sets the retry and reminder scan cadence.

The Operations tab shows source poll history and recent error rates, outbox lag, and dead-letter replay. The corresponding authenticated routes are `GET /api/v1/ops/sources`, `GET /api/v1/ops/outbox`, `GET /api/v1/ops/dlq`, and `POST /api/v1/ops/dlq/{id}/replay`. Scrape `GET /metrics` on the Go backend for Prometheus counters and gauges. Both services log event correlation IDs.

The Usage tab shows the input and output token counts reported by Ollama or another compatible model API. It lists individual JobPilot model requests and cumulative totals stored in Redis. Model calls made before tracking was added, and calls made directly through Ollama, are outside this history. The history contains counts and model identifiers without resume or job description text.

## Verification

Create a Python virtual environment, activate it, and run the following from the repository root. On Windows, use `npm.cmd` if PowerShell blocks `npm.ps1`.

```bash
python -m pip install -e 'ai-worker[dev]'
npm --prefix frontend ci
(cd backend && go vet ./... && go test ./...)
(cd ai-worker && python -m ruff check . && python -m ruff format --check . && python -m pytest)
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build
```

Alternatively, run `make verify` after installing the dependencies.

Set the development login password in `JOBPILOT_DEV_PASSWORD` and run `python deploy/docker/smoke.py` against the full stack. The smoke test accepts alternate addresses through `JOBPILOT_SMOKE_BACKEND`, `JOBPILOT_SMOKE_WORKER`, and `JOBPILOT_SMOKE_FRONTEND`.

For the candidate integration suite, start the full stack with `-f docker-compose.yml -f deploy/docker/compose.candidate-test.yml`, then run `python deploy/docker/candidate_smoke.py` against a disposable Compose project. The overlay runs a local model fixture so verification needs no external credentials.

Discovery and Streams integration tests use `JOBPILOT_TEST_DATABASE_URL` for a disposable PostgreSQL database and `JOBPILOT_TEST_REDIS_URL` for an isolated Redis database such as `redis://127.0.0.1:6379/7`. Run `go -C backend test -race -v ./internal/discovery ./internal/events` and run `python -m pytest tests/test_streams.py` from `ai-worker`.

For the browser suite, run the Compose-backed Go integration test first with `JOBPILOT_TEST_FULL_DATABASE_URL` pointing at the stack database. Install Playwright Chromium with `npm --prefix frontend exec -- playwright install chromium` and run `npm --prefix frontend run test:e2e`. Set `JOBPILOT_BROWSER_CHANNEL=msedge` to use an installed Microsoft Edge. [Playwright browser setup](https://playwright.dev/docs/browsers)

The integration overlay routes email to Mailpit. Set `JOBPILOT_TEST_MAILPIT_URL=http://127.0.0.1:8025` and `JOBPILOT_TEST_FULL_REDIS_URL=redis://127.0.0.1:6379/0` to verify actual SMTP delivery and dead-letter replay with the full-stack test. [Mailpit Docker docs](https://mailpit.axllent.org/docs/install/docker/)

Use `docker compose --profile full down` to stop the stack and retain development data.

## Project docs

- [Architecture](docs/architecture.md)
- [Implementation plan](docs/implementation-plan.md)
- [Production deployment](docs/deployment.md)
- [PostgreSQL backup and restore](docs/backup-restore.md)
