# JobPilot progress

## Milestone 0 — Development foundation

Completed and verified locally on 11 December 2026 in commit `123a171454ebcb22cd12d3efa83f84b28036e39d`.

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

## Milestone 1 — Candidate profiles and verification

Completed and verified locally on 11 December 2026 in commit `d8282a7140df8b9e01c7b9e89e164cbae478df02`.

- Migration `000001_init_candidate_domain` introduces eight candidate tables, enforces unique per-candidate versions, and rejects writes to historical snapshots.
- The [resume contract](docs/contracts/parse_resume.json) backs `POST /internal/v1/parse-resume` with typed Go and Python implementations. The Go worker request is synchronous, token-protected, and timeout-bounded. Python has no database dependencies.
- The [candidate API](docs/contracts/README.md) provides drafts, normalized record CRUD, resume upload, Save & Verify, and immutable version history. Upload replaces the draft while preserving verified versions. Verification requires the candidate's full name and valid email. Project evidence enters snapshots only after explicit verification.
- The browser supports profile creation and selection, document import, editing, verification, and access to version history.
- Added configuration for `AI_WORKER_URL`, `AI_WORKER_TIMEOUT`, `LLM_ENDPOINT`, `LLM_API_KEY`, `LLM_EXTRACTION_MODEL`, `LLM_GENERATION_MODEL`, and `LLM_TIMEOUT_SECONDS`.

### Verification

- Go vet and race tests passed, including strict response validation, bearer authentication, and HTTP timeout tests.
- Ruff lint and format checks passed. All 10 Python tests passed, including real PDF text extraction and model output validation. Starlette emitted its existing test-client deprecation warning.
- TypeScript, Vitest (3 tests), and the production build passed.
- The full Docker stack passed the foundation and candidate smoke tests, including DOCX import, invalid-upload handling, CRUD, project ownership, evidence verification, ordered history, and concurrent verification. The stack used a local model fixture to exercise the provider's real HTTP adapter without a service credential.
- PostgreSQL directly rejected a snapshot update. The migration created eight tables and removed them all on rollback in an isolated database.

## Milestone 2 — Job discovery and transactional outbox

Completed and verified locally on 11 December 2026 in commit `ac277e0432c0041d9bf0fcd7849bdf895dfcf2d3`.

- Migration `000002_discovery_and_outbox` adds the seven discovery and workflow tables. Source references track their own expiration, and a job remembers its prior state when all references expire. An incomplete feed defers expiration.
- Go polls the official Greenhouse, Lever, and Ashby endpoints plus configured RSS and Atom feeds. The seed registry includes India-based engineering teams and global and remote boards. Seed polling is opt-in. Manual intake uses official board endpoints or structured job metadata on a permitted career host.
- Dashboard API: sources collection for listing and configuration, on-demand poll, manual URL intake, and `GET /api/v1/jobs`.
- The [event envelope](docs/contracts/event_envelope.json) and [JD analysis request](docs/contracts/jd_analysis_requested.json) define M2's Go-to-Python boundary. Go stores qualifying jobs, workflow state, and outbox rows together before the relay publishes to Redis.
- Go and Python Streams wrappers implement consumer groups, lease-based event deduplication, `XAUTOCLAIM` recovery, bounded retries, and atomic forwarding and acknowledgement on the dead-letter path. Redis deduplication retains successfully handled IDs for seven days.
- Configuration: `GREENHOUSE_API_URL`, `LEVER_API_URL`, `ASHBY_API_URL`, `DISCOVERY_ENABLE_SEEDS`, `DISCOVERY_POLL_INTERVAL`, and `OUTBOX_POLL_INTERVAL`.

### Verification

- Go vet and race-enabled tests, Ruff and all 12 Python tests, TypeScript, Vitest (3 tests), and the production build passed.
- Real Docker PostgreSQL and Redis verified cross-source deduplication, expiration and reactivation, manual ingestion, outbox publication and duplicate retry, idle recovery, acknowledgement, and dead-letter handling. Connector response fixtures exercised all formats in automated tests.
- The production connectors also normalized live responses from Stripe's Greenhouse board (728 postings), Palantir's Lever board (309), and Supabase's Ashby board (80).
- Foundation and candidate smoke tests passed on the rebuilt full Compose stack.

## Milestone 3 — JD intelligence and matching

Completed and verified locally on 11 December 2026 in commit `077a2aea95dd56c37c57077293ed95f66a84c435`.

- Migration `000003_intelligence_domain` adds `job_requirements` and versioned `job_matches` with score constraints and indexes. Requirements capture explicit employment and enrollment restrictions for the eligibility gate.
- The [JD analysis events](docs/contracts/jd_analysis_events.json) carry success and failure to Go. The worker uses the extraction tier and a deterministic 128-dimensional embedding through the model router. Embeddings are stored as JSONB, with cosine similarity computed in Go.
- Go verifies the job and correlation identifiers, commits requirements and all matches against active verified snapshots, and then acknowledges the result. Failed JD extraction records the workflow error. Re-scoring upserts by candidate, job, verified version, and scoring version.
- Scoring uses the requested five weights, explicit skill aliases, eligibility reasons, and matched project IDs. The dashboard endpoints expose ranked matches, match details, and re-scoring. `RESUME_MATCH_THRESHOLD` defaults to 70.

### Verification

- Go vet and race-enabled tests, Ruff and all 12 Python tests, TypeScript, Vitest (3 tests), and the production build passed.
- The full stack matching integration test used real PostgreSQL and both Redis Streams, with a local model fixture. It confirmed successful JD extraction, a terminal extraction failure, ranked explanations, a high score overridden by hard location eligibility, and idempotent re-scoring against a newer verified profile.
- Foundation and candidate smoke tests passed against the same stack.

## Milestone 4 — Resume Studio and LaTeX

Completed and verified locally on 11 December 2026 in commit `2a16cef34faa01fb766e7c98dace113a64f3e2a1`.

- Migration `000004_documents_domain` adds resumes, verified claims, and cover letters. Automatic requests deduplicate by candidate, job, verified version, and template.
- The [resume generation events](docs/contracts/resume_generation_events.json) carry a full immutable profile, job requirements, and exact verified claims. Automatic requests share the qualifying match transaction. Manual requests still require eligibility.
- The generation-tier model selects and orders verbatim verified evidence. The Python worker escapes LaTeX text, uses the versioned template, runs restricted TeX Live compilation, and validates one-page PDFs, text, links, and overfull boxes. It makes at most three attempts before returning validation failure.
- Go verifies the result against the saved snapshot and request before storing evidence mappings and marking the resume ready. The API lists resumes, exposes validation and claims, and downloads ready PDF and TeX artifacts. Optional cover letters use exact selected claims.
- Go and Python share the Compose document volume. Worker settings include `DOCUMENT_ROOT`, `RESUME_TEMPLATE_PATH`, `PDFLATEX_BINARY`, and `LLM_GENERATION_MODEL`.

### Verification

- Go vet and race-enabled tests, Ruff and all 15 Python tests, TypeScript, Vitest (3 tests), and the production build passed.
- Real PostgreSQL, Redis, and TeX Live integration passed. An eligible match generated a resume automatically, an ineligible match generated none, and a deliberately overflowing first PDF regenerated into a readable one-page PDF with valid links and no overflow above 10 pt.
- The same test verified stored evidence mappings, escaped TeX, both downloads, and manual generation with a cover letter. The model HTTP fixture supplied controlled selections.
- Foundation and candidate smoke tests passed. The LaTeX container ran as UID 10001 and left no compilation directories in its temporary filesystem.

## Milestone 5 — Dashboard and application tracker

Completed and verified locally on 11 December 2026 in commit `b5e012096f03f298594f5f9de365f1f505d85b42`.

- Migration `000005_applications_domain` adds application drafts, explicit status transitions, and immutable application events. Resume review status is recorded separately from generation status. Database foreign keys tie an application to its exact resume and optional cover letter.
- Go protects the application and resume review APIs with JWT authentication. One draft is allowed per resume. The explicit approval endpoint must succeed before the operator can record a submission. JobPilot provides a link to the employer's posting and records the operator's actions.
- The dashboard provides candidate editing and verification, ranked job filters and match explanations, manual URL intake, PDF preview and downloads, evidence traceability, resume review and regeneration, and application status and activity history.

### Verification

- The Playwright browser suite passed in headless Microsoft Edge against the full stack. It covered login, DOCX import, draft edit and verification, ranked job and match detail, PDF preview and download, resume approval, application approval and submission recording, notes, and sign-out. It also checked the tracker at a phone viewport.
- The Compose-backed Go integration suite rejected a status change that bypassed approval and a draft request using a rejected resume. It verified idempotent draft creation, the application chain through offer, and the audit event sequence. PostgreSQL rejected a direct edit to the audit history.
- Go vet and race-enabled tests, Ruff and all 15 Python tests, TypeScript, Vitest, and the production build passed.
- Upgraded Vite and Vitest within their major versions. The refreshed npm audit reported zero advisories.

## Milestone 6 — Notifications and operations

Completed and verified locally on 11 December 2026 in commit `c7c772316b6c8fcd1934c765c344b070110de002`.

- Migration `000006_notifications_domain` adds notifications, preferences, and tracked application deadlines. PostgreSQL deduplicates notifications across retried workflow events.
- The Go service records dashboard notifications and queues optional email for matching, ready resumes, and deadlines. The default console provider and configurable SMTP and Resend adapters share the same interface. Preferences control email, the minimum score, resume alerts, and reminder timing.
- Operations shows poll history, recent errors, outbox age, and dead letters. Authenticated replay atomically returns a valid event to its original Redis stream. The Go backend exports Prometheus metrics, and Go and Python log shared workflow correlation IDs.
- The dashboard includes notifications, preferences, application deadline editing, and operations. Email configuration and monitoring routes are documented in the README.

### Verification

- Go vet and race-enabled tests, Ruff and all 15 Python tests, TypeScript, Vitest, and the production build passed.
- The discovery scheduler advanced a real PostgreSQL poll record. The full-stack integration delivered all three notification types over SMTP to Mailpit and to the dashboard. It also verified read status, source health, Prometheus metrics, and Redis dead-letter replay.
- The browser suite verified the notifications feed, preferences, and operations views. Foundation, candidate, matching, resume, and application checks also passed on the rebuilt stack.
- Ten workflow correlation IDs matched across the live Go and Python logs.

## Milestone 7 — Release verification, security, and production deployment

Completed and verified locally on 11 December 2026 in commit `0b4dc4aaec92e2391e71841a02f93a8d4f663404`.

- Production Compose runs the dashboard, Go API, and Python worker as non-root with read-only root filesystems. It keeps the API and worker private and connects to externally managed PostgreSQL, Redis, and S3-compatible storage. The dashboard proxy limits authentication requests and sets browser security headers.
- Both services support `STORAGE_BACKEND=s3` and the shared `S3_*` settings. S3 uses TLS by default. Go uploads use conditional writes, and each worker generation writes artifacts under a new key prefix. Local storage publishes complete artifacts atomically.
- The [deployment guide](docs/deployment.md) covers managed services and production settings. The [backup and restore runbook](docs/backup-restore.md) covers PostgreSQL restore, object recovery, and verification. CI runs the production verification script with disposable dependencies.
- Updated Go, Go dependencies, and Python tooling and dependencies to resolve advisories identified during verification.

### Verification

- The production Compose suite exercised DOCX upload, candidate verification, job discovery and analysis, matching, restricted LaTeX generation and PDF validation, dashboard approval, and notifications. It used real PostgreSQL, Redis, TeX Live, LocalStack, Mailpit, and headless Edge. An HTTP fixture supplied controlled model responses.
- Tests covered Redis worker process termination and reclaim, duplicate events, invalid authentication, oversized and invalid uploads, malformed and instruction-bearing job descriptions, storage traversal and overwrite protection, and bounded regeneration after LaTeX overflow.
- The release script checked DOCX, PDF, and TeX objects in S3, confirmed runtime container and TeX restrictions, and restored a PostgreSQL dump into a separate database. Restored workflow record counts matched the source database.
- Go vet and race-enabled tests, Ruff and all 16 Python tests, TypeScript, Vitest (3 tests), and the frontend build passed. The local symlink confinement test passed in Linux because Windows test execution lacked symlink creation privileges.
- Govulncheck, pip-audit, and npm audit reported zero known vulnerabilities in the audited code and dependencies. Pip-audit skipped the local worker package because it is absent from PyPI.
