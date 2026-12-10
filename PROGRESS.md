# JobPilot progress

## Milestone 0 — Development foundation

Completed and verified locally on 11 December 2026.

- Go routes: `GET /health`, `GET /ready`, `POST /api/v1/auth/login`, and `GET /api/v1/auth/me` (JWT required).
- Worker routes: `GET /health`. Other paths require the internal bearer token.
- PostgreSQL 16 and Redis 7 run in the default Compose profile. The three application services run in the `full` profile.
- Configuration: `HTTP_ADDR`, `DATABASE_URL` or standard `PG*` variables, `REDIS_URL`, `DOCUMENT_ROOT`, `AUTH_USERNAME`, `AUTH_PASSWORD_HASH`, `AUTH_JWT_SECRET`, `JWT_TTL`, and `AI_WORKER_INTERNAL_TOKEN`. The [README](README.md) covers host port and smoke test overrides.
- Migration runner is wired into Go startup. Milestone 0 has zero domain tables and no cross-language message contracts.

### Verification

- `go vet ./...`, `go test ./...`, and `go test -race ./...` passed. All Go sources passed the `gofmt` check.
- Ruff lint and format checks passed. All 8 Python tests passed with a dependency deprecation warning from Starlette's test client.
- `npm ci`, `npm run typecheck`, `npm test` (3 tests), and `npm run build` passed.
- The default Compose profile started healthy PostgreSQL 16 and Redis 7 containers. The full profile built and started all three application services successfully. All published ports bound to loopback, and the three application containers ran as non-root users.
- `python deploy/docker/smoke.py` passed against the full stack. Verified Go and Python liveness, PostgreSQL and Redis readiness, the frontend proxy, JWT issuance, and the rejection of unauthenticated requests. After a live Redis stop, readiness returned HTTP 503 while liveness returned HTTP 200. Readiness returned HTTP 200 again after Redis restarted.
- Verified the PostgreSQL public schema had zero tables and Redis used append-only persistence with `noeviction`.
- The GitHub Actions workflow is present. Its hosted run is pending a remote push.
