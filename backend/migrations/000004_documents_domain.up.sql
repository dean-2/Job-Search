CREATE TABLE resumes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates,
    job_id UUID NOT NULL REFERENCES jobs,
    profile_version_id UUID NOT NULL REFERENCES candidate_profile_versions,
    template_version TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('requested','generating','ready','validation_failed','manual_review','archived')),
    automatic_key TEXT UNIQUE,
    include_cover_letter BOOLEAN NOT NULL DEFAULT FALSE,
    tex_storage_key TEXT,
    pdf_storage_key TEXT,
    page_count INTEGER CHECK (page_count >= 0),
    overfull_hbox_max_pt NUMERIC CHECK (overfull_hbox_max_pt >= 0),
    validation_report JSONB CHECK (validation_report IS NULL OR jsonb_typeof(validation_report)='object'),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 3),
    generated_by_model TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (candidate_id,profile_version_id) REFERENCES candidate_profile_versions (candidate_id,id),
    CHECK (status <> 'ready' OR (tex_storage_key IS NOT NULL AND pdf_storage_key IS NOT NULL AND page_count = 1
            AND overfull_hbox_max_pt <= 10 AND validation_report IS NOT NULL))
);

CREATE INDEX idx_resumes_job ON resumes (job_id, candidate_id, created_at DESC);
CREATE INDEX idx_resumes_candidate ON resumes (candidate_id, created_at DESC);

CREATE TABLE resume_claims (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    resume_id UUID NOT NULL REFERENCES resumes ON DELETE CASCADE,
    section TEXT NOT NULL,
    claim_text TEXT NOT NULL CHECK (btrim(claim_text) <> ''),
    evidence_source_type TEXT NOT NULL,
    evidence_source_id UUID NOT NULL,
    verified BOOLEAN NOT NULL CHECK (verified)
);
CREATE INDEX idx_resume_claims_resume ON resume_claims(resume_id);

CREATE TABLE cover_letters (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates,
    job_id UUID NOT NULL REFERENCES jobs,
    profile_version_id UUID NOT NULL REFERENCES candidate_profile_versions,
    resume_id UUID NOT NULL UNIQUE REFERENCES resumes ON DELETE CASCADE,
    content TEXT NOT NULL CHECK (btrim(content) <> ''),
    storage_key TEXT,
    generated_by_model TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (candidate_id,profile_version_id) REFERENCES candidate_profile_versions (candidate_id,id)
);
