CREATE TABLE candidates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    full_name TEXT NOT NULL DEFAULT '',
    email TEXT NOT NULL DEFAULT '',
    phone TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    links JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(links) = 'array'),
    summary TEXT NOT NULL DEFAULT '',
    target_roles TEXT[] NOT NULL DEFAULT '{}',
    active_profile_version_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE education (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    institution TEXT NOT NULL CHECK (btrim(institution) <> ''),
    degree TEXT NOT NULL DEFAULT '',
    field_of_study TEXT NOT NULL DEFAULT '',
    start_date DATE,
    end_date DATE,
    gpa TEXT NOT NULL DEFAULT '',
    highlights TEXT[] NOT NULL DEFAULT '{}',
    sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    CHECK (end_date >= start_date)
);
CREATE INDEX idx_education_candidate ON education (candidate_id, sort_order, id);

CREATE TABLE skills (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    canonical_name TEXT NOT NULL CHECK (btrim(canonical_name) <> ''),
    category TEXT NOT NULL DEFAULT '',
    proficiency TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (candidate_id, canonical_name)
);

CREATE TABLE experiences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    organization TEXT NOT NULL CHECK (btrim(organization) <> ''),
    role TEXT NOT NULL CHECK (btrim(role) <> ''),
    location TEXT NOT NULL DEFAULT '',
    employment_type TEXT NOT NULL DEFAULT '',
    start_date DATE,
    end_date DATE,
    is_current BOOLEAN NOT NULL DEFAULT FALSE,
    highlights TEXT[] NOT NULL DEFAULT '{}',
    technologies TEXT[] NOT NULL DEFAULT '{}',
    sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    CHECK (end_date >= start_date),
    CHECK (NOT is_current OR end_date IS NULL)
);
CREATE INDEX idx_experiences_candidate ON experiences (candidate_id, sort_order, id);

CREATE TABLE projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    tagline TEXT NOT NULL DEFAULT '',
    repo_url TEXT NOT NULL DEFAULT '',
    live_url TEXT NOT NULL DEFAULT '',
    start_date DATE,
    end_date DATE,
    technologies TEXT[] NOT NULL DEFAULT '{}',
    summary TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    CHECK (end_date >= start_date)
);
CREATE INDEX idx_projects_candidate ON projects (candidate_id, sort_order, id);

CREATE TABLE project_evidence (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects ON DELETE CASCADE,
    claim_text TEXT NOT NULL CHECK (btrim(claim_text) <> ''),
    metric_value TEXT NOT NULL DEFAULT '',
    evidence_type TEXT NOT NULL DEFAULT '',
    source_ref TEXT NOT NULL DEFAULT '',
    verified BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX idx_project_evidence_project ON project_evidence (project_id, id);

CREATE TABLE achievements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE CASCADE,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    issuer TEXT NOT NULL DEFAULT '',
    achieved_at TIMESTAMPTZ,
    description TEXT NOT NULL DEFAULT '',
    proof_url TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0)
);
CREATE INDEX idx_achievements_candidate ON achievements (candidate_id, sort_order, id);

CREATE TABLE candidate_profile_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    candidate_id UUID NOT NULL REFERENCES candidates ON DELETE RESTRICT,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    snapshot JSONB NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    verified_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (candidate_id, version_number),
    UNIQUE (candidate_id, id)
);

ALTER TABLE candidates ADD CONSTRAINT fk_candidates_active_profile
    FOREIGN KEY (id, active_profile_version_id) REFERENCES candidate_profile_versions (candidate_id, id);

CREATE FUNCTION prevent_candidate_version_change() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'candidate profile versions are immutable' USING ERRCODE = '55000';
END;
$$;

CREATE TRIGGER candidate_version_immutable
    BEFORE UPDATE OR DELETE ON candidate_profile_versions
    FOR EACH ROW EXECUTE FUNCTION prevent_candidate_version_change();
