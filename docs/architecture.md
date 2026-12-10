# Architecture

The browser connects to the Go modular monolith through a same-origin proxy. Go owns workflow state, all PostgreSQL writes, and the dashboard API. PostgreSQL stores durable application state and Redis carries events across the Go and Python boundary.

Go exposes liveness and readiness, single-user login, a protected account endpoint, and candidate profiles. Its migration runner applies the candidate schema before serving. The Python worker exposes liveness and verifies the shared bearer token on internal requests.

Go sends resume content to the Python parser over HTTP. Python extracts PDF or DOCX text and validates the model output against the [resume contract](contracts/parse_resume.json). Go writes the source document and replaces the draft in a transaction. Candidate writes and verification serialize on the candidate row. Verified snapshots omit unverified project evidence and remain available after later edits or imports.

Go polls official Greenhouse, Lever, and Ashby APIs and configured career feeds. A canonical job may have several source references. Successful complete polls expire missing references and keep a job open while any reference remains active. Go commits a qualifying job and its JD-analysis request together. The relay sends the request to Redis with a stable event ID and marks it published after Redis accepts it.

Both languages use consumer groups with idle claim recovery, bounded retries, idempotent claim leases, and dead-letter routing. Go handlers return success after committing their state changes. Python handlers return success after persisting their result. Redis acknowledges each message after its handler succeeds or Redis records the dead letter.

Python extracts and validates JD requirements before sending its result to Go. Go persists the requirements and scores against each candidate's selected immutable snapshot. JobPilot stores the versioned 128-dimensional token embeddings as JSONB and computes cosine similarity in Go. PostgreSQL-side vector indexing is available through pgvector and can be used if the workload needs database-wide nearest-neighbor search. [pgvector distance and indexing documentation](https://github.com/pgvector/pgvector)

## Pipeline planned for later milestones

1. For qualifying jobs, Go requests resume generation with embedded job requirements and the verified snapshot. Python validates factual evidence links and the compiled PDF before reporting its result. Go owns the resulting workflow state.
2. The user approves each application in the dashboard. Application tracking records the user's actions and job outcomes.
