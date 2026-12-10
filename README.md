# JobPilot

JobPilot discovers permitted job listings and tailors resumes from verified candidate evidence. The current implementation is the development foundation. [Milestone status](PROGRESS.md)

## Local development

Install Docker Engine with Compose v2 or later, Go 1.25 or later, Python 3.11 or later, and Node 22.12 or later.

From the repository root, generate a local environment and save the printed development password.

```bash
go -C backend run ./cmd/dev-env -output ../.env
docker compose up -d --wait
docker compose --profile full up -d --build --wait
```

Open the frontend at [127.0.0.1:5173](http://127.0.0.1:5173) and sign in with the generated credentials. The default backend and worker addresses are [127.0.0.1:8080](http://127.0.0.1:8080/health) and [127.0.0.1:8000](http://127.0.0.1:8000/health). Compose binds published ports to IPv4 loopback. To override a host port, set `POSTGRES_PORT`, `REDIS_PORT`, `BACKEND_PORT`, `AI_WORKER_PORT`, or `FRONTEND_PORT` in `.env`.

If only infrastructure is needed, put a generated `POSTGRES_PASSWORD` in `.env` and run the first Compose command. When running the backend directly, supply `DATABASE_URL` or standard pgx variables such as `PGHOST`, `PGUSER`, and `PGDATABASE`. Also supply `REDIS_URL`, `DOCUMENT_ROOT`, `AUTH_USERNAME`, `AUTH_PASSWORD_HASH`, and `AUTH_JWT_SECRET`. Set `HTTP_ADDR` and `JWT_TTL` to override the default `127.0.0.1:8080` and 30-minute lifetime. The worker reads `AI_WORKER_INTERNAL_TOKEN`. When using Vite directly, set `JOBPILOT_API_TARGET` to override its backend proxy target.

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

Use `docker compose --profile full down` to stop the stack and retain development data.

## Project docs

- [Architecture](docs/architecture.md)
- [Implementation plan](docs/implementation-plan.md)
