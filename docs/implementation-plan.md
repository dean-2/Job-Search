# Implementation plan

Each milestone adds its own schema, services, and verification. Cross-language schemas belong in `docs/contracts/` and precede their Go and Python implementations.

0. **Foundation** — Local infrastructure, service health, single-user authentication, and CI.
1. **Candidate profiles** — Resume parsing, editable draft data, and immutable verified snapshots.
2. **Job discovery** — Permitted connectors, normalization, deduplication, an outbox, and Redis Streams recovery.
3. **Job matching** — Structured JD extraction, hard eligibility, and explainable deterministic scoring.
4. **Resume studio** — Evidence-linked claims, restricted LaTeX compilation, validation, and downloads.
5. **Dashboard** — Profile, job, and resume workflows, plus explicit application approval and status history.
6. **Notifications and operations** — Reminders, preferences, source health, queue diagnostics, and metrics.
7. **Release verification** — End-to-end and failure tests, security hardening, production configuration, and backup and restore instructions.
