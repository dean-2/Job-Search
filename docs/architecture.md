# Architecture

The browser connects to the Go modular monolith through a same-origin proxy. Go owns workflow state, all PostgreSQL writes, and the dashboard API. PostgreSQL stores durable application state and Redis carries events across the Go and Python boundary.

Go exposes liveness and readiness, single-user login, a protected account endpoint, and candidate profiles. Its migration runner applies the candidate schema before serving. The Python worker exposes liveness and verifies the shared bearer token on internal requests.

Go sends resume content to the Python parser over HTTP. Python extracts PDF or DOCX text and validates the model output against the [resume contract](contracts/parse_resume.json). Go writes the source document and replaces the draft in a transaction. Candidate writes and verification serialize on the candidate row. Verified snapshots omit unverified project evidence and remain available after later edits or imports.

Go polls official Greenhouse, Lever, and Ashby APIs and configured career feeds. A canonical job may have several source references. Successful complete polls expire missing references and keep a job open while any reference remains active. Go commits a qualifying job and its JD-analysis request together. The relay sends the request to Redis with a stable event ID and marks it published after Redis accepts it.

Both languages use consumer groups with idle claim recovery, bounded retries, idempotent claim leases, and dead-letter routing. Go handlers return success after committing their state changes. Python handlers return success after persisting their result. Redis acknowledges each message after its handler succeeds or Redis records the dead letter.

Python extracts and validates JD requirements before sending its result to Go. Go persists the requirements and scores against each candidate's selected immutable snapshot. JobPilot stores the versioned 128-dimensional token embeddings as JSONB and computes cosine similarity in Go. PostgreSQL-side vector indexing is available through pgvector and can be used if the workload needs database-wide nearest-neighbor search. [pgvector distance and indexing documentation](https://github.com/pgvector/pgvector)

For a qualifying match, Go records the resume and its generation request in the matching transaction. The worker uses the generation model to select exact claims from the verified evidence catalog and renders the versioned template. TeX runs as a non-root user with shell escape disabled, file and runtime limits, and a private temporary directory. Python validates the PDF with pypdf. Go checks the returned evidence, artifact keys, and file headers before marking the resume ready. [TeX Live file restrictions](https://ftp.math.utah.edu/pub/texlive/Contents/live/texmf-dist/doc/kpathsea/kpathsea.pdf)

The dashboard provides profile editing, ranked matches, artifact review, and application tracking. Go accepts each application approval as a separate action and prevents a submission record before approval. The application retains its exact resume and verified profile linkage. PostgreSQL preserves the audit events for every approval, status change, and notes update.

Go records dashboard and email notices when it commits strong matches and ready resumes. A periodic scan finds tracked deadlines that enter their configured reminder window. The email queue retains the selected verified recipient and checks preferences before delivery. Failed delivery is retried with bounded backoff. Redis replay moves a selected dead letter back to its original stream in one operation while the workflow retains its original idempotency keys.

The operations API reads poll history, outbox age, and the dead-letter stream. Both runtimes include the same correlation ID when publishing and handling workflow events. Go exposes counters and gauges in the Prometheus text format. [Prometheus exposition format](https://prometheus.io/docs/instrumenting/exposition_formats/)

Development stores documents on a local volume. Production selects a private S3-compatible bucket through the same storage interfaces. Go and Python share object keys and access the bucket directly. The worker still has no PostgreSQL connection or credentials. [Production topology](deployment.md)
