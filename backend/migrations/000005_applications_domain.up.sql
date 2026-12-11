ALTER TABLE resumes
    ADD COLUMN review_status TEXT NOT NULL DEFAULT 'pending' CHECK (review_status IN ('pending','approved','rejected')),
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD UNIQUE (id,candidate_id,job_id);
ALTER TABLE cover_letters ADD UNIQUE (id,resume_id);

CREATE TABLE applications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates,
    job_id UUID NOT NULL REFERENCES jobs,
    resume_id UUID NOT NULL UNIQUE REFERENCES resumes,
    cover_letter_id UUID REFERENCES cover_letters,
    application_status TEXT NOT NULL CHECK (application_status IN
        ('draft','approved','submitted','interviewing','offer','rejected','withdrawn')),
    approved_at TIMESTAMPTZ,
    submitted_at TIMESTAMPTZ,
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (resume_id,candidate_id,job_id) REFERENCES resumes(id,candidate_id,job_id),
    FOREIGN KEY (cover_letter_id,resume_id) REFERENCES cover_letters(id,resume_id),
    CHECK ((application_status='draft') = (approved_at IS NULL)),
    CHECK ((application_status IN ('draft','approved')) = (submitted_at IS NULL))
);
CREATE INDEX idx_applications_status ON applications(application_status);
CREATE INDEX idx_applications_candidate ON applications(candidate_id,updated_at DESC);

CREATE TABLE application_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id UUID NOT NULL REFERENCES applications ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (event_type IN ('created','status_changed','notes_updated')),
    from_status TEXT CHECK (from_status IN ('draft','approved','submitted','interviewing','offer','rejected','withdrawn')),
    to_status TEXT CHECK (to_status IN ('draft','approved','submitted','interviewing','offer','rejected','withdrawn')),
    metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_application_events_history ON application_events(application_id,occurred_at,id);

CREATE FUNCTION prevent_application_event_change() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'application events are immutable' USING ERRCODE = '55000';
END;
$$;

CREATE TRIGGER application_event_immutable BEFORE UPDATE OR DELETE ON application_events
FOR EACH ROW EXECUTE FUNCTION prevent_application_event_change();
