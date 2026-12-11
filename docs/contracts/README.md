# Go and Python contracts

The [resume extraction contract](parse_resume.json) defines JSON for `POST /internal/v1/parse-resume`. Go sends a document over bounded HTTP with the shared worker bearer token and accepts a typed, unverified draft. The worker returns HTTP 422 for invalid input or unreadable documents, 502 for model errors or invalid model output, and 503 when no extraction model is configured.

The browser sends a JWT to Go under `/api/v1/candidates`.

- Create and list candidates on the collection. Get, replace, or delete a candidate at `/{candidate}`. A candidate with verified history cannot be deleted.
- List and create draft children at `/{candidate}/{collection}`. Use `/{candidate}/{collection}/{id}` to get, replace, or delete an item. The collections are `education`, `skills`, `experiences`, `projects`, and `achievements`.
- Manage project evidence at `/{candidate}/projects/{project}/evidence` and its item routes.
- Retrieve the aggregate, editable draft at `GET /{candidate}/draft`. Upload one multipart `file` field at `POST /{candidate}/resume` to replace the draft. A successful upload returns the draft and its stored document key.
- Use `POST /{candidate}/verify` to create a verified snapshot. List version metadata at `GET /{candidate}/versions`, or fetch one snapshot at `GET /{candidate}/versions/{version}`.

## Redis Streams

Each cross-language message has a JSON `event` field with the [event envelope](event_envelope.json). Go publishes [JD analysis requests](jd_analysis_requested.json) to `stream:ai:requests` through the outbox. The schema version is 1 and the occurrence timestamp uses UTC.

The dead-letter stream is `stream:ai:dlq`. Its entries record the original `source_stream`, `consumer_group`, `message_id`, `reason`, `event`, and `delivery_count`. The Go and Python consumers preserve idempotency by event ID for seven days in Redis. SQL workflows also use durable idempotency keys.

Python publishes `jd.analyzed` and `jd.analysis_failed` to `stream:ai:results`. Each result preserves the request's aggregate and correlation identifiers. Go verifies those identifiers against its workflow before committing a result. [JD analysis event schemas](jd_analysis_events.json)

Go publishes `resume.generation_requested` with the immutable snapshot, structured job requirements, and a verified evidence catalog. Python returns `resume.generated` with validated artifact keys and exact evidence references, or `resume.validation_failed` with the final validation report. The resume ID is the aggregate ID. [Resume generation event schemas](resume_generation_events.json)

## Model usage

The worker records the token counts reported by chat completions in Redis. The `jobpilot:usage:requests` stream stores `model`, `operation` (`resume_import`, `job_analysis`, or `resume_generation`), `input_tokens`, and `output_tokens`. Token fields are non-negative decimal integers. The Redis stream ID supplies the timestamp and cursor. The same transaction increments `requests`, `input_tokens`, and `output_tokens` in the `jobpilot:usage:totals` hash.

`GET /api/v1/ops/usage` requires a dashboard JWT. It returns `totals` with `requests`, `input_tokens`, `output_tokens`, and `total_tokens`, plus `requests` ordered newest first. Each entry has `id`, `occurred_at` (UTC), `model`, `operation`, `input_tokens`, `output_tokens`, and `total_tokens`. Pass `before` with the response's `next_cursor` to retrieve older entries. A null `next_cursor` ends the list. Totals include all recorded requests regardless of the page. A model response without token counts contributes no record. Usage starts with the first call after tracking is enabled.
