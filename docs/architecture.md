# Architecture

The browser connects to the Go modular monolith through a same-origin proxy. Go owns workflow state, all PostgreSQL writes, and the dashboard API. PostgreSQL stores durable application state and Redis carries events across the Go and Python boundary.

Milestone 0 exposes Go liveness, dependency readiness, single-user login, and a protected account endpoint. The Python worker exposes liveness and verifies the shared bearer token on internal requests. The migration runner starts without application migrations.

## Pipeline planned for later milestones

1. Go accepts a resume upload and calls the Python worker over bounded internal HTTP. Go stores extracted data as an editable draft. An explicit verification creates an immutable profile snapshot.
2. Go discovers jobs from permitted sources, normalizes and deduplicates them, and commits matching work to the transactional outbox. The relay delivers JD analysis requests to Python over Redis Streams.
3. Python publishes structured analysis results. Go persists the requirements and applies eligibility and scoring to a specific verified profile snapshot.
4. For qualifying jobs, Go requests resume generation with embedded job requirements and the verified snapshot. Python validates factual evidence links and the compiled PDF before reporting its result. Go owns the resulting workflow state.
5. The user approves each application in the dashboard. Application tracking records the user's actions and job outcomes.
