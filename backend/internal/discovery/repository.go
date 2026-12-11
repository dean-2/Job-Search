package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/platform/db"
)

const sourceFields = "id::text,name,connector_type,company_slug,base_url,rate_limit_rpm,enabled,last_polled_at"

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool}
}

func scanSource(row pgx.Row) (Source, error) {
	var source Source
	err := row.Scan(&source.ID, &source.Name, &source.Type, &source.Slug, &source.URL, &source.MaxRPM, &source.Enabled, &source.LastPolledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, ErrNoSource
	}
	return source, err
}

func (repo *Repository) source(ctx context.Context, id string) (Source, error) {
	return scanSource(repo.pool.QueryRow(ctx, "SELECT "+sourceFields+" FROM job_sources WHERE id=$1", id))
}

func (repo *Repository) sources(ctx context.Context, enabledOnly bool) ([]Source, error) {
	rows, err := repo.pool.Query(ctx, "SELECT "+sourceFields+" FROM job_sources WHERE (enabled OR NOT $1::boolean) AND connector_type<>'manual' ORDER BY name,id", enabledOnly)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Source, error) { return scanSource(row) })
}

func (repo *Repository) saveSource(ctx context.Context, source SourceInput) (Source, error) {
	return scanSource(repo.pool.QueryRow(ctx, `INSERT INTO job_sources (name,connector_type,company_slug,base_url,rate_limit_rpm,enabled)
  VALUES ($1,$2,$3,$4,$5,$6)
  ON CONFLICT (connector_type,company_slug) DO UPDATE
  SET name=excluded.name,base_url=excluded.base_url,rate_limit_rpm=excluded.rate_limit_rpm,enabled=excluded.enabled
  RETURNING `+sourceFields, source.Name, source.Type, source.Slug, source.URL, source.MaxRPM, source.Enabled))
}

func (repo *Repository) seed(ctx context.Context, sources []SourceInput, enabled bool) error {
	return db.InTx(ctx, repo.pool, func(tx pgx.Tx) error {
		for _, source := range sources {
			if err := source.validate(); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO job_sources (name,connector_type,company_slug,base_url,rate_limit_rpm,enabled)
    VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (connector_type,company_slug) DO NOTHING`,
				source.Name, source.Type, source.Slug, source.URL, source.MaxRPM, enabled); err != nil {
				return err
			}
		}
		return nil
	})
}

func (repo *Repository) beginPoll(ctx context.Context, source string) (string, time.Time, error) {
	var id string
	var started time.Time
	err := repo.pool.QueryRow(ctx, "INSERT INTO source_poll_runs (source_id,status) VALUES ($1,'running') RETURNING id::text,started_at", source).Scan(&id, &started)
	return id, started, err
}

func (repo *Repository) failPoll(ctx context.Context, runID, reason string) error {
	_, err := repo.pool.Exec(ctx, "UPDATE source_poll_runs SET status='failed',error_message=$2,finished_at=clock_timestamp() WHERE id=$1 AND status='running'", runID, reason)
	return err
}

func (repo *Repository) finishPoll(ctx context.Context, source Source, runID string, started time.Time, postings []normalized, complete bool, fetched int) (PollResult, error) {
	result := PollResult{Fetched: fetched}
	err := db.InTx(ctx, repo.pool, func(tx pgx.Tx) error {
		current, err := scanSource(tx.QueryRow(ctx, "SELECT "+sourceFields+" FROM job_sources WHERE id=$1 FOR UPDATE", source.ID))
		if err != nil {
			return err
		}
		if !current.Enabled || current.URL != source.URL || (current.LastPolledAt != nil && !current.LastPolledAt.Before(started)) {
			_, err := tx.Exec(ctx, "UPDATE source_poll_runs SET status='superseded',finished_at=clock_timestamp() WHERE id=$1", runID)
			return err
		}
		for _, posting := range postings {
			_, created, err := upsert(ctx, tx, source.ID, posting, started)
			if err != nil {
				return err
			}
			if created {
				result.Created++
			} else {
				result.Updated++
			}
		}
		if complete {
			if err := expireMissing(ctx, tx, source.ID, started); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "UPDATE job_sources SET last_polled_at=$2 WHERE id=$1", source.ID, started); err != nil {
			return err
		}
		var note *string
		if !complete {
			reason := "Malformed postings were skipped. Expiration was deferred."
			note = &reason
		}
		_, err = tx.Exec(ctx, `UPDATE source_poll_runs SET status='succeeded',jobs_fetched=$2,jobs_created=$3,
   jobs_updated=$4,error_message=$5,finished_at=clock_timestamp() WHERE id=$1`,
			runID, result.Fetched, result.Created, result.Updated, note)
		return err
	})
	return result, err
}

func expireMissing(ctx context.Context, tx pgx.Tx, source string, started time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE job_source_references SET expired_at=$2
  WHERE source_id=$1 AND expired_at IS NULL AND last_seen_at<$2`, source, started); err != nil {
		return err
	}
	// Lock jobs before checking other sources so parallel polls cannot leave stale status.
	rows, err := tx.Query(ctx, `SELECT id::text FROM jobs WHERE id IN
  (SELECT job_id FROM job_source_references WHERE source_id=$1 AND expired_at=$2) ORDER BY id FOR UPDATE`, source, started)
	if err != nil {
		return err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range jobs {
		if _, err := tx.Exec(ctx, `UPDATE jobs j SET source_url=coalesce(ref.source_url,j.source_url),
    status=CASE WHEN ref.source_url IS NULL THEN 'expired' ELSE j.status END,
    status_before_expiry=CASE WHEN ref.source_url IS NULL THEN j.status ELSE j.status_before_expiry END,
    updated_at=clock_timestamp()
   FROM (SELECT (SELECT source_url FROM job_source_references WHERE job_id=$1 AND expired_at IS NULL
                 ORDER BY last_seen_at DESC,id LIMIT 1) AS source_url) ref
   WHERE j.id=$1 AND j.status<>'expired'`, id); err != nil {
			return err
		}
	}
	return nil
}

func upsert(ctx context.Context, tx pgx.Tx, source string, job normalized, seen time.Time) (string, bool, error) {
	var id string
	err := tx.QueryRow(ctx, "SELECT job_id::text FROM job_source_references WHERE source_id=$1 AND external_id=$2", source, job.ExternalID).Scan(&id)
	created := false
	if errors.Is(err, pgx.ErrNoRows) {
		status := "rejected"
		if job.Eligible {
			status = "analyzing"
		}
		err = tx.QueryRow(ctx, `INSERT INTO jobs
   (source_id,external_id,canonical_hash,title,company_name,location,is_remote,employment_type,category,
    raw_description,normalized_description,source_url,status,posted_at,last_seen_at)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
   ON CONFLICT (canonical_hash) DO NOTHING RETURNING id::text`,
			source, job.ExternalID, job.CanonicalHash, job.Title, job.Company, job.Location, job.Remote,
			job.EmploymentType, job.Category, job.Description, job.SearchableDescription, job.URL, status, job.PostedAt, seen).Scan(&id)
		created = err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, "SELECT id::text FROM jobs WHERE canonical_hash=$1", job.CanonicalHash).Scan(&id)
		}
	}
	if err != nil {
		return "", false, err
	}
	if !created {
		if _, err := tx.Exec(ctx, `UPDATE jobs j SET
   title=CASE WHEN j.source_id=$2 THEN $3 ELSE j.title END,
   company_name=CASE WHEN j.source_id=$2 THEN $4 ELSE j.company_name END,
   location=CASE WHEN j.source_id=$2 THEN $5 ELSE j.location END,
   is_remote=CASE WHEN j.source_id=$2 THEN $6 ELSE j.is_remote END,
   employment_type=CASE WHEN j.source_id=$2 THEN $7 ELSE j.employment_type END,
   category=CASE WHEN j.source_id=$2 THEN $8 ELSE j.category END,
   raw_description=CASE WHEN j.source_id=$2 THEN $9 ELSE j.raw_description END,
   normalized_description=CASE WHEN j.source_id=$2 THEN $10 ELSE j.normalized_description END,
   source_url=CASE WHEN j.status='expired' OR j.source_id=$2 THEN $11 ELSE j.source_url END,
   status=CASE WHEN j.status='expired' THEN coalesce(j.status_before_expiry,'discovered') ELSE j.status END,
   status_before_expiry=NULL,posted_at=coalesce(j.posted_at,$12),
   last_seen_at=greatest(j.last_seen_at,$13::timestamptz),updated_at=clock_timestamp()
   WHERE j.id=$1`, id, source, job.Title, job.Company, job.Location, job.Remote, job.EmploymentType,
			job.Category, job.Description, job.SearchableDescription, job.URL, job.PostedAt, seen); err != nil {
			return "", false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO job_source_references (job_id,source_id,external_id,source_url,last_seen_at)
  VALUES ($1,$2,$3,$4,$5) ON CONFLICT (source_id,external_id) DO UPDATE
  SET source_url=excluded.source_url,last_seen_at=greatest(job_source_references.last_seen_at,excluded.last_seen_at),expired_at=NULL`,
		id, source, job.ExternalID, job.URL, seen); err != nil {
		return "", false, err
	}
	if created && job.Eligible {
		if err := enqueueAnalysis(ctx, tx, id, job, false); err != nil {
			return "", false, err
		}
	}
	return id, created, nil
}

func enqueueAnalysis(ctx context.Context, tx pgx.Tx, id string, job normalized, retry bool) error {
	payload, err := json.Marshal(events.JDRequest{
		JobID: id, Title: job.Title, CompanyName: job.Company, Location: job.Location, IsRemote: job.Remote,
		EmploymentType: job.EmploymentType, Description: job.SearchableDescription, SourceURL: job.URL,
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH run AS (
  INSERT INTO workflow_runs (workflow_type,aggregate_id,status) VALUES ('job_analysis',$1,'running')
  RETURNING id,correlation_id
 ), task AS (
  INSERT INTO workflow_tasks (workflow_run_id,idempotency_key,task_type,status)
  SELECT id,$2 || ':' || $1::uuid::text ||
    CASE WHEN $5::boolean THEN ':' || correlation_id::text ELSE '' END,$2,'pending' FROM run
 )
 INSERT INTO outbox_events (event_type,stream_name,aggregate_id,correlation_id,payload)
 SELECT $2,$3,$1,correlation_id,$4::jsonb FROM run`, id, events.JDAnalysisRequested, events.Requests, payload, retry)
	return err
}

func (repo *Repository) retryAnalysis(ctx context.Context, id string) error {
	return db.InTx(ctx, repo.pool, func(tx pgx.Tx) error {
		var job normalized
		var status string
		err := tx.QueryRow(ctx, `SELECT id::text,status,title,company_name,location,is_remote,employment_type,
  normalized_description,source_url FROM jobs WHERE id=$1 FOR UPDATE`, id).Scan(
			&id, &status, &job.Title, &job.Company, &job.Location, &job.Remote, &job.EmploymentType,
			&job.SearchableDescription, &job.URL)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPostingNotFound
		}
		if err != nil {
			return err
		}
		if status != "error" {
			return ErrAnalysisRetry
		}
		// Read availability after acquiring the job lock shared with discovery.
		var retryable bool
		if err := tx.QueryRow(ctx, `SELECT
  EXISTS(SELECT FROM job_source_references WHERE job_id=$1 AND expired_at IS NULL)
  AND EXISTS(SELECT FROM workflow_runs w JOIN workflow_tasks t ON t.workflow_run_id=w.id
    WHERE w.aggregate_id=$1 AND w.workflow_type='job_analysis' AND w.status='failed'
      AND t.task_type=$2 AND t.status='failed')
  AND NOT EXISTS(SELECT FROM workflow_runs
    WHERE aggregate_id=$1 AND workflow_type='job_analysis' AND status<>'failed')`,
			id, events.JDAnalysisRequested).Scan(&retryable); err != nil {
			return err
		}
		if !retryable {
			return ErrAnalysisRetry
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET status='analyzing',updated_at=clock_timestamp() WHERE id=$1", id); err != nil {
			return err
		}
		return enqueueAnalysis(ctx, tx, id, job, true)
	})
}

func (repo *Repository) saveManual(ctx context.Context, posting normalized) (ManualResult, error) {
	var result ManualResult
	err := db.InTx(ctx, repo.pool, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO job_sources (name,connector_type,company_slug,enabled)
   VALUES ('Manual job URLs','manual','manual',true) ON CONFLICT (connector_type,company_slug)
   DO UPDATE SET name=excluded.name RETURNING id::text`).Scan(&id)
		if err != nil {
			return err
		}
		job, created, err := upsert(ctx, tx, id, posting, time.Now().UTC())
		if err != nil {
			return err
		}
		result.Created = created
		return tx.QueryRow(ctx, "SELECT to_jsonb(j)-'raw_description' FROM jobs j WHERE id=$1", job).Scan(&result.Job)
	})
	return result, err
}

func (repo *Repository) listJobs(ctx context.Context) (json.RawMessage, error) {
	var result json.RawMessage
	err := repo.pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(to_jsonb(j)-'raw_description' ORDER BY j.last_seen_at DESC,j.id),'[]')
 FROM (SELECT * FROM jobs ORDER BY last_seen_at DESC,id LIMIT 200) j`).Scan(&result)
	return result, err
}
