ALTER TABLE applications ADD COLUMN deadline_at TIMESTAMPTZ;
CREATE INDEX idx_applications_deadline ON applications (deadline_at)
    WHERE deadline_at IS NOT NULL AND application_status IN ('draft','approved','submitted','interviewing');

CREATE TABLE notification_preferences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL UNIQUE REFERENCES candidates ON DELETE CASCADE,
    email_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    min_match_score NUMERIC NOT NULL DEFAULT 70 CHECK (min_match_score BETWEEN 0 AND 100),
    notify_on_resume_ready BOOLEAN NOT NULL DEFAULT TRUE,
    deadline_reminder_hours INTEGER NOT NULL DEFAULT 24 CHECK (deadline_reminder_hours BETWEEN 1 AND 720),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    channel TEXT NOT NULL CHECK (channel IN ('dashboard','email')),
    notification_type TEXT NOT NULL CHECK (notification_type IN ('strong_match','resume_ready','deadline_reminder')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata)='object'),
    status TEXT NOT NULL CHECK (status IN ('available','pending','sent','failed','skipped')),
    read_at TIMESTAMPTZ,
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    dedup_key TEXT NOT NULL,
    recipient TEXT,
    available_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 5),
    last_error TEXT,
    UNIQUE (channel,dedup_key),
    CHECK ((channel='dashboard') = (recipient IS NULL))
);
CREATE INDEX idx_notifications_dashboard ON notifications(candidate_id,created_at DESC,id) WHERE channel='dashboard';
CREATE INDEX idx_notifications_pending ON notifications(available_at,id) WHERE channel='email' AND status='pending';
