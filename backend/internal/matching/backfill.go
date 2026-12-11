package matching

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/platform/db"
)

const (
	backfillBatchSize     = 32
	backfillCandidatePage = 32
	backfillJobPage       = 128
	backfillBatchDelay    = 25 * time.Millisecond
	backfillPageDelay     = 100 * time.Millisecond
	backfillIdleDelay     = 3 * time.Second
	firstBackfillID       = "00000000-0000-0000-0000-000000000000"
)

type backfillCursor struct {
	candidate, job string
}

const backfillPageQuery = `SELECT
  ARRAY(SELECT c.id::text FROM candidates c WHERE c.id >= $1::text::uuid ORDER BY c.id LIMIT $3),
  ARRAY(SELECT j.id::text FROM jobs j WHERE j.id >= $2::text::uuid ORDER BY j.id LIMIT $4)`

const backfillMatchesQuery = `SELECT c.id::text,v.id::text,v.snapshot,
  j.id::text,j.status,j.title,j.company_name,j.location,j.is_remote,j.employment_type,j.normalized_description,
  to_jsonb(r),r.extracted_at
  FROM candidates c JOIN candidate_profile_versions v ON v.id=c.active_profile_version_id
  CROSS JOIN (jobs j JOIN job_requirements r ON r.job_id=j.id)
  WHERE c.id=ANY($3::text[]::uuid[]) AND j.id=ANY($4::text[]::uuid[])
    AND ` + rankedJobStatus + ` AND (SELECT true FROM job_matches m
      WHERE m.candidate_id=c.id AND m.profile_version_id=v.id AND m.job_id=j.id AND m.scoring_version=$1
      LIMIT 1) IS NULL
  ORDER BY j.id,c.id LIMIT $2 FOR KEY SHARE OF j,c SKIP LOCKED`

// RunBackfill reconciles committed jobs and active snapshots. A missing match
// remains discoverable after a failed batch, a restart, or either commit order.
func (service *Service) RunBackfill(ctx context.Context) {
	start := backfillCursor{candidate: firstBackfillID, job: firstBackfillID}
	cursor := start
	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		next, err := service.backfillBatch(batchCtx, cursor)
		cancel()
		delay := backfillPageDelay
		switch {
		case err != nil:
			if ctx.Err() == nil {
				service.log.Warn("ranked match backfill failed", "error", err)
			}
			// Retry without advancing past work that rolled back.
			delay = time.Second
		case next == (backfillCursor{}):
			cursor = start
			delay = backfillIdleDelay
		case next == cursor:
			delay = backfillBatchDelay
		default:
			cursor = next
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (service *Service) backfillBatch(ctx context.Context, cursor backfillCursor) (backfillCursor, error) {
	var next backfillCursor
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		// Read one extra ID per axis to advance even when every pair is matched.
		var candidates, jobs []string
		err := tx.QueryRow(ctx, backfillPageQuery, cursor.candidate, cursor.job,
			backfillCandidatePage+1, backfillJobPage+1).Scan(&candidates, &jobs)
		if err != nil || len(candidates) == 0 || len(jobs) == 0 {
			return err
		}
		if len(candidates) > backfillCandidatePage {
			next = backfillCursor{candidate: candidates[backfillCandidatePage], job: firstBackfillID}
			candidates = candidates[:backfillCandidatePage]
		}
		if len(jobs) > backfillJobPage {
			next = backfillCursor{candidate: cursor.candidate, job: jobs[backfillJobPage]}
			jobs = jobs[:backfillJobPage]
		}
		rows, err := tx.Query(ctx, backfillMatchesQuery, ScoringVersion, backfillBatchSize, candidates, jobs)
		if err != nil {
			return err
		}
		type pendingMatch struct {
			profile      storedProfile
			job          Job
			requirements events.Requirements
			extractedAt  time.Time
		}
		pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pendingMatch, error) {
			var match pendingMatch
			var raw []byte
			p, j := &match.profile, &match.job
			err := row.Scan(&p.Candidate, &p.Version, &p.Snapshot, &j.ID, &j.Status, &j.Title,
				&j.Company, &j.Location, &j.Remote, &j.EmploymentType, &j.Description, &raw, &match.extractedAt)
			if err != nil {
				return match, err
			}
			return match, json.Unmarshal(raw, &match.requirements)
		})
		if err != nil {
			return err
		}
		if len(pending) == backfillBatchSize {
			next = cursor
		}
		for _, match := range pending {
			score, err := service.scoreMatch(match.profile, match.job, match.requirements, match.extractedAt)
			if err != nil {
				return err
			}
			// Repair only. The normal analysis and rescore flows own side effects.
			if _, err := putMatch(ctx, tx, match.profile, match.job.ID, score, false); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return nil
	})
	return next, err
}
