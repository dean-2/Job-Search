CREATE TABLE job_requirements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID NOT NULL UNIQUE REFERENCES jobs ON DELETE CASCADE,
    mandatory_skills TEXT[] NOT NULL DEFAULT '{}',
    preferred_skills TEXT[] NOT NULL DEFAULT '{}',
    min_experience_years NUMERIC CHECK (min_experience_years BETWEEN 0 AND 60),
    max_experience_years NUMERIC CHECK (max_experience_years BETWEEN 0 AND 60),
    eligible_for_fresher BOOLEAN NOT NULL,
    eligible_for_internship BOOLEAN NOT NULL,
    student_only BOOLEAN NOT NULL,
    employment_kind TEXT NOT NULL CHECK (employment_kind IN ('internship','full_time','other','unknown')),
    location_eligibility TEXT NOT NULL CHECK (location_eligibility IN ('india','global_remote','ineligible','unknown')),
    role_category TEXT NOT NULL CHECK (role_category IN ('backend','software','systems','blockchain','other')),
    responsibilities TEXT[] NOT NULL DEFAULT '{}',
    eligibility_blockers TEXT[] NOT NULL DEFAULT '{}',
    embedding JSONB CHECK (embedding IS NULL OR (jsonb_typeof(embedding)='array' AND jsonb_array_length(embedding)=128)),
    extracted_by_model TEXT NOT NULL,
    extracted_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (max_experience_years >= min_experience_years)
);

CREATE TABLE job_matches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates,
    profile_version_id UUID NOT NULL REFERENCES candidate_profile_versions,
    job_id UUID NOT NULL REFERENCES jobs ON DELETE CASCADE,
    scoring_version TEXT NOT NULL,
    is_eligible BOOLEAN NOT NULL,
    eligibility_reasons JSONB NOT NULL CHECK (jsonb_typeof(eligibility_reasons)='array'),
    technical_score NUMERIC NOT NULL CHECK (technical_score BETWEEN 0 AND 100),
    role_score NUMERIC NOT NULL CHECK (role_score BETWEEN 0 AND 100),
    project_score NUMERIC NOT NULL CHECK (project_score BETWEEN 0 AND 100),
    preferred_score NUMERIC NOT NULL CHECK (preferred_score BETWEEN 0 AND 100),
    career_score NUMERIC NOT NULL CHECK (career_score BETWEEN 0 AND 100),
    total_score NUMERIC NOT NULL CHECK (total_score >= 0 AND total_score <= 100),
    priority_band TEXT NOT NULL CHECK (priority_band IN ('excellent','strong','moderate','low')),
    missing_skills TEXT[] NOT NULL DEFAULT '{}',
    matching_project_ids UUID[] NOT NULL DEFAULT '{}',
    explanation JSONB NOT NULL CHECK (jsonb_typeof(explanation)='object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (candidate_id,profile_version_id) REFERENCES candidate_profile_versions (candidate_id,id)
);
CREATE UNIQUE INDEX uq_job_matches_versioned ON job_matches(candidate_id,profile_version_id,job_id,scoring_version);
CREATE INDEX idx_job_matches_score ON job_matches(total_score DESC);
