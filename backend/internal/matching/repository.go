package matching

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"jobpilot/backend/internal/events"
)

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type storedProfile struct {
	Candidate, Version string
	Snapshot           json.RawMessage
}

func readJob(ctx context.Context, tx pgx.Tx, id string) (Job, error) {
	var job Job
	err := tx.QueryRow(ctx, `SELECT id::text,status,title,company_name,location,is_remote,employment_type,normalized_description FROM jobs WHERE id=$1 FOR UPDATE`, id).
		Scan(&job.ID, &job.Status, &job.Title, &job.Company, &job.Location, &job.Remote, &job.EmploymentType, &job.Description)
	return job, notFound(err)
}

func activeProfiles(ctx context.Context, tx pgx.Tx) ([]storedProfile, error) {
	rows, err := tx.Query(ctx, `SELECT v.candidate_id::text,v.id::text,v.snapshot FROM candidate_profile_versions v
  JOIN candidates c ON c.active_profile_version_id=v.id ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storedProfile, error) {
		var profile storedProfile
		err := row.Scan(&profile.Candidate, &profile.Version, &profile.Snapshot)
		return profile, err
	})
}

func profileByVersion(ctx context.Context, q queryer, candidate, version string) (storedProfile, error) {
	var profile storedProfile
	err := q.QueryRow(ctx, `SELECT v.candidate_id::text,v.id::text,v.snapshot FROM candidates c
   JOIN candidate_profile_versions v ON v.candidate_id=c.id
   WHERE c.id=$1 AND v.id=coalesce(NULLIF($2,'')::uuid,c.active_profile_version_id)`, candidate, version).
		Scan(&profile.Candidate, &profile.Version, &profile.Snapshot)
	return profile, notFound(err)
}

func saveRequirements(ctx context.Context, tx pgx.Tx, result events.JDResult, extractedAt *time.Time) error {
	r := result.Requirements
	return tx.QueryRow(ctx, `INSERT INTO job_requirements
  (job_id,mandatory_skills,preferred_skills,min_experience_years,max_experience_years,eligible_for_fresher,
  eligible_for_internship,student_only,employment_kind,location_eligibility,role_category,responsibilities,
  eligibility_blockers,embedding,extracted_by_model)
  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15) RETURNING extracted_at`,
		result.JobID, r.MandatorySkills, r.PreferredSkills, r.MinYears, r.MaxYears, r.Fresher, r.Internship, r.StudentOnly,
		r.EmploymentKind, r.Location, r.RoleCategory, r.Responsibilities, r.Blockers, r.Embedding, result.Model).Scan(extractedAt)
}

func requirementsByJob(ctx context.Context, q queryer, id string) (events.Requirements, time.Time, error) {
	var raw []byte
	var at time.Time
	err := q.QueryRow(ctx, `SELECT to_jsonb(r),extracted_at FROM job_requirements r WHERE job_id=$1`, id).Scan(&raw, &at)
	var req events.Requirements
	if err != nil {
		return req, at, notFound(err)
	}
	err = json.Unmarshal(raw, &req)
	return req, at, err
}

func putMatch(ctx context.Context, tx pgx.Tx, profile storedProfile, job string, score Scores, replace bool) (json.RawMessage, error) {
	var result json.RawMessage
	err := tx.QueryRow(ctx, `INSERT INTO job_matches AS m
   (candidate_id,profile_version_id,job_id,scoring_version,is_eligible,eligibility_reasons,
   technical_score,role_score,project_score,preferred_score,career_score,total_score,priority_band,
   missing_skills,matching_project_ids,explanation)
   VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13,$14,$15::text[]::uuid[],$16::jsonb)
   ON CONFLICT (candidate_id,profile_version_id,job_id,scoring_version) DO UPDATE SET
     is_eligible=excluded.is_eligible,eligibility_reasons=excluded.eligibility_reasons,
     technical_score=excluded.technical_score,role_score=excluded.role_score,project_score=excluded.project_score,
     preferred_score=excluded.preferred_score,career_score=excluded.career_score,total_score=excluded.total_score,
     priority_band=excluded.priority_band,missing_skills=excluded.missing_skills,
     matching_project_ids=excluded.matching_project_ids,explanation=excluded.explanation
   WHERE $17
   RETURNING to_jsonb(m)`,
		profile.Candidate, profile.Version, job, ScoringVersion, score.IsEligible, score.Reasons, score.Technical,
		score.Role, score.Project, score.Preferred, score.Career, score.Total, score.Priority, score.Missing,
		score.Projects, score.Explanation, replace).Scan(&result)
	return result, err
}

// Both the feed and backfill use this predicate with jobs aliased as j.
const rankedJobStatus = `j.status IN ('analyzed','active')`

type Filters struct {
	Eligible                   *bool
	Priority, Category, Source string
	Limit, Offset              int
}

func (service *Service) Ranked(ctx context.Context, candidate, version string, filters Filters) (json.RawMessage, error) {
	profile, err := profileByVersion(ctx, service.pool, candidate, version)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = service.pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(item ORDER BY eligible DESC, score DESC,created DESC,id),'[]')
  FROM (SELECT jsonb_build_object('job',to_jsonb(j)-ARRAY['raw_description','normalized_description'],
               'match',to_jsonb(m)) AS item, m.is_eligible AS eligible,m.total_score AS score,
               j.created_at AS created,j.id
        FROM job_matches m JOIN jobs j ON j.id=m.job_id
        WHERE m.candidate_id=$1 AND m.profile_version_id=$2 AND m.scoring_version=$3
          AND `+rankedJobStatus+`
          AND ($4::boolean IS NULL OR m.is_eligible=$4)
          AND ($5='' OR m.priority_band=$5) AND ($6='' OR j.category=$6)
          AND ($7='' OR EXISTS(SELECT FROM job_source_references ref WHERE ref.job_id=j.id
              AND ref.source_id=NULLIF($7,'')::uuid AND ref.expired_at IS NULL))
        ORDER BY m.is_eligible DESC,m.total_score DESC,j.created_at DESC,j.id LIMIT $8 OFFSET $9) listed`,
		candidate, profile.Version, ScoringVersion, filters.Eligible, filters.Priority, filters.Category, filters.Source,
		filters.Limit, filters.Offset).Scan(&result)
	return result, err
}

func (service *Service) Detail(ctx context.Context, candidate, version, job string) (json.RawMessage, error) {
	profile, err := profileByVersion(ctx, service.pool, candidate, version)
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = service.pool.QueryRow(ctx, `SELECT jsonb_build_object(
   'job',to_jsonb(j)-'raw_description','match',to_jsonb(m),'requirements',to_jsonb(r))
   FROM job_matches m JOIN jobs j ON j.id=m.job_id JOIN job_requirements r ON r.job_id=j.id
   WHERE m.candidate_id=$1 AND m.profile_version_id=$2 AND m.job_id=$3 AND m.scoring_version=$4`,
		candidate, profile.Version, job, ScoringVersion).Scan(&result)
	return result, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
