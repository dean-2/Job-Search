package matching

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/platform/db"
)

var (
	ErrNotFound  = errors.New("job match or verified profile was not found")
	ErrUnrelated = errors.New("JD result does not match its workflow")
)

type Service struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	threshold float64
	onMatch   func(context.Context, pgx.Tx, VerifiedMatch) error
}

type VerifiedMatch struct {
	Candidate, Version     string
	Snapshot, Requirements json.RawMessage
	Job                    Job
	Score                  Scores
}

func (service *Service) SetMatchObserver(observer func(context.Context, pgx.Tx, VerifiedMatch) error) {
	service.onMatch = observer
}

func NewService(pool *pgxpool.Pool, threshold float64, log *slog.Logger) *Service {
	return &Service{pool: pool, threshold: threshold, log: log}
}

func (service *Service) Handle(ctx context.Context, envelope events.Envelope) error {
	if err := envelope.Validate(); err != nil {
		return err
	}
	result, err := envelope.JDResult()
	if err != nil {
		return err
	}
	err = db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var workflow, task, state string
		err := tx.QueryRow(ctx, `SELECT w.id::text,t.id::text,t.status FROM workflow_runs w
   JOIN workflow_tasks t ON t.workflow_run_id=w.id
   WHERE w.correlation_id=$1 AND w.aggregate_id=$2 AND w.workflow_type='job_analysis'
     AND t.task_type=$3
     AND t.idempotency_key IN ($3 || ':' || w.aggregate_id::text,
       $3 || ':' || w.aggregate_id::text || ':' || w.correlation_id::text)
   FOR UPDATE OF w,t`,
			envelope.CorrelationID, envelope.AggregateID, events.JDAnalysisRequested).Scan(&workflow, &task, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnrelated
		}
		if err != nil {
			return err
		}
		if state == "completed" || state == "failed" {
			return nil
		}
		job, err := readJob(ctx, tx, result.JobID)
		if err != nil {
			return err
		}
		if job.Status != "analyzing" && job.Status != "expired" {
			return errors.New("job is not awaiting JD analysis")
		}
		if result.Failure != "" {
			if err := setJobState(ctx, tx, job.ID, "error"); err != nil {
				return err
			}
			return finishWorkflow(ctx, tx, workflow, task, "failed", result.Failure)
		}
		var extractedAt time.Time
		if err := saveRequirements(ctx, tx, result, &extractedAt); err != nil {
			return err
		}
		if err := setJobState(ctx, tx, job.ID, "analyzed"); err != nil {
			return err
		}
		if job.Status != "expired" {
			job.Status = "analyzed"
		}
		profiles, err := activeProfiles(ctx, tx)
		if err != nil {
			return err
		}
		for _, record := range profiles {
			if _, err := service.saveMatch(ctx, tx, record, job, result.Requirements, extractedAt); err != nil {
				return err
			}
		}
		return finishWorkflow(ctx, tx, workflow, task, "completed", "")
	})
	if err == nil {
		service.log.Info("JD result handled", "event_type", envelope.EventType, "correlation_id", envelope.CorrelationID)
	}
	return err
}

func setJobState(ctx context.Context, tx pgx.Tx, job, status string) error {
	_, err := tx.Exec(ctx, `UPDATE jobs SET status=CASE WHEN status='expired' THEN status ELSE $2 END,
  status_before_expiry=CASE WHEN status='expired' THEN $2 ELSE NULL END,updated_at=clock_timestamp() WHERE id=$1`, job, status)
	return err
}

func finishWorkflow(ctx context.Context, tx pgx.Tx, workflow, task, state, reason string) error {
	if _, err := tx.Exec(ctx, `UPDATE workflow_tasks SET status=$2,attempt_count=attempt_count+1,
  last_error=NULLIF($3,''),updated_at=clock_timestamp() WHERE id=$1`, task, state, reason); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE workflow_runs SET status=$2,last_error=NULLIF($3,''),completed_at=clock_timestamp() WHERE id=$1`, workflow, state, reason)
	return err
}

func (service *Service) Rescore(ctx context.Context, candidate, version, jobID string) (json.RawMessage, error) {
	var result json.RawMessage
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		job, err := readJob(ctx, tx, jobID)
		if err != nil {
			return err
		}
		record, err := profileByVersion(ctx, tx, candidate, version)
		if err != nil {
			return err
		}
		req, at, err := requirementsByJob(ctx, tx, jobID)
		if err != nil {
			return err
		}
		result, err = service.saveMatch(ctx, tx, record, job, req, at)
		return err
	})
	return result, err
}

func (service *Service) saveMatch(ctx context.Context, tx pgx.Tx, record storedProfile, job Job, req events.Requirements, at time.Time) (json.RawMessage, error) {
	score, err := service.scoreMatch(record, job, req, at)
	if err != nil {
		return nil, err
	}
	saved, err := putMatch(ctx, tx, record, job.ID, score, true)
	if err != nil || service.onMatch == nil {
		return saved, err
	}
	requirements, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return saved, service.onMatch(ctx, tx, VerifiedMatch{
		Candidate: record.Candidate, Version: record.Version, Snapshot: record.Snapshot, Requirements: requirements, Job: job, Score: score,
	})
}

func (service *Service) scoreMatch(record storedProfile, job Job, req events.Requirements, at time.Time) (Scores, error) {
	var profile Profile
	if err := json.Unmarshal(record.Snapshot, &profile); err != nil {
		return Scores{}, fmt.Errorf("invalid verified profile snapshot: %w", err)
	}
	return Score(profile, job, req, at, service.threshold), nil
}
