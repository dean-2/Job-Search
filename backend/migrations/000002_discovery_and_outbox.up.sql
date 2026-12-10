CREATE TABLE job_sources (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    connector_type TEXT NOT NULL CHECK (connector_type IN ('greenhouse','lever','ashby','career_page','manual')),
    company_slug TEXT NOT NULL,
    base_url TEXT NOT NULL DEFAULT '',
    config JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(config) = 'object'),
    rate_limit_rpm INTEGER NOT NULL DEFAULT 10 CHECK (rate_limit_rpm BETWEEN 1 AND 60),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_polled_at TIMESTAMPTZ,
    UNIQUE (connector_type, company_slug)
);

CREATE TABLE source_poll_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id UUID NOT NULL REFERENCES job_sources ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','superseded')),
    jobs_fetched INTEGER NOT NULL DEFAULT 0 CHECK (jobs_fetched >= 0),
    jobs_created INTEGER NOT NULL DEFAULT 0 CHECK (jobs_created >= 0),
    jobs_updated INTEGER NOT NULL DEFAULT 0 CHECK (jobs_updated >= 0),
    error_message TEXT,
    started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX idx_source_poll_runs_started ON source_poll_runs (source_id, started_at DESC);

CREATE TABLE jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id UUID NOT NULL REFERENCES job_sources,
    external_id TEXT NOT NULL,
    canonical_hash TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    company_name TEXT NOT NULL,
    location TEXT NOT NULL DEFAULT '',
    is_remote BOOLEAN NOT NULL DEFAULT FALSE,
    employment_type TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT '',
    raw_description TEXT NOT NULL,
    normalized_description TEXT NOT NULL,
    source_url TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('discovered','analyzing','analyzed','active','expired','rejected','error')),
    status_before_expiry TEXT CHECK (status_before_expiry IN ('discovered','analyzing','analyzed','active','rejected','error')),
    posted_at TIMESTAMPTZ,
    last_seen_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_source_external_job ON jobs(source_id, external_id);
CREATE INDEX idx_jobs_status ON jobs(status);
CREATE INDEX idx_jobs_posted_at ON jobs(posted_at DESC);

CREATE TABLE job_source_references (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID NOT NULL REFERENCES jobs ON DELETE CASCADE,
    source_id UUID NOT NULL REFERENCES job_sources,
    external_id TEXT NOT NULL,
    source_url TEXT NOT NULL,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL,
    expired_at TIMESTAMPTZ,
    UNIQUE (source_id, external_id)
);
CREATE INDEX idx_job_source_reference_active ON job_source_references(job_id) WHERE expired_at IS NULL;

CREATE TABLE workflow_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    correlation_id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    workflow_type TEXT NOT NULL,
    aggregate_id UUID NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running','completed','failed')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    last_error TEXT
);

CREATE TABLE workflow_tasks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_run_id UUID NOT NULL REFERENCES workflow_runs ON DELETE CASCADE,
    idempotency_key TEXT UNIQUE NOT NULL,
    task_type TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending','running','completed','failed')),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 5 CHECK (max_attempts > 0),
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE outbox_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id UUID UNIQUE NOT NULL DEFAULT gen_random_uuid(),
    event_type TEXT NOT NULL,
    stream_name TEXT NOT NULL,
    aggregate_id UUID NOT NULL,
    correlation_id UUID NOT NULL,
    schema_version INTEGER NOT NULL DEFAULT 1 CHECK (schema_version > 0),
    payload JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);
CREATE INDEX idx_outbox_unpublished ON outbox_events (created_at) WHERE published_at IS NULL;
