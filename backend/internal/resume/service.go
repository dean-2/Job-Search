package resume

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/matching"
	"jobpilot/backend/internal/platform/db"
	"jobpilot/backend/internal/platform/storage"
)

var (
	ErrNotFound        = errors.New("resume or eligible verified match was not found")
	ErrNotReady        = errors.New("resume is not ready for download")
	errArtifactInvalid = errors.New("invalid stored resume artifact")
)

type Service struct {
	pool      *pgxpool.Pool
	documents storage.DocumentStorage
	log       *slog.Logger
	onReady   func(context.Context, pgx.Tx, events.ResumeIdentity) error
}

func New(pool *pgxpool.Pool, documents storage.DocumentStorage, log *slog.Logger) *Service {
	return &Service{pool: pool, documents: documents, log: log}
}

func (service *Service) SetReadyObserver(observer func(context.Context, pgx.Tx, events.ResumeIdentity) error) {
	service.onReady = observer
}

func (service *Service) OnMatch(ctx context.Context, tx pgx.Tx, match matching.VerifiedMatch) error {
	if !match.Score.Explanation.Qualifies {
		return nil
	}
	_, err := service.enqueue(ctx, tx, jobInput{
		Candidate: match.Candidate, Version: match.Version, Job: match.Job.ID, Title: match.Job.Title,
		Company: match.Job.Company, Snapshot: match.Snapshot, Requirements: match.Requirements,
	}, true, false)
	return err
}

type jobInput struct {
	Candidate, Version, Job, Title, Company string
	Snapshot, Requirements                  json.RawMessage
}

func (service *Service) Request(ctx context.Context, candidate, version, job string, letter bool) (json.RawMessage, error) {
	var result json.RawMessage
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var input jobInput
		err := tx.QueryRow(ctx, `SELECT c.id::text,v.id::text,j.id::text,j.title,j.company_name,v.snapshot,to_jsonb(r)-ARRAY['id','job_id']
   FROM candidates c JOIN candidate_profile_versions v ON v.candidate_id=c.id
   JOIN job_matches m ON m.profile_version_id=v.id AND m.candidate_id=c.id
   JOIN jobs j ON j.id=m.job_id JOIN job_requirements r ON r.job_id=j.id
   WHERE c.id=$1 AND j.id=$2 AND m.scoring_version=$4 AND v.id=coalesce(NULLIF($3,'')::uuid,c.active_profile_version_id)
     AND j.status IN ('analyzed','active') AND m.is_eligible FOR SHARE OF j`,
			candidate, job, version, matching.ScoringVersion).
			Scan(&input.Candidate, &input.Version, &input.Job, &input.Title, &input.Company, &input.Snapshot, &input.Requirements)
		if err != nil {
			return missing(err)
		}
		id, err := service.enqueue(ctx, tx, input, false, letter)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT to_jsonb(r) FROM resumes r WHERE id=$1`, id).Scan(&result)
	})
	return result, err
}

func (service *Service) enqueue(ctx context.Context, tx pgx.Tx, input jobInput, automatic, letter bool) (string, error) {
	var automaticKey *string
	if automatic {
		key := input.Candidate + ":" + input.Version + ":" + input.Job + ":" + events.ResumeTemplate
		automaticKey = &key
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO resumes(candidate_id,profile_version_id,job_id,template_version,status,automatic_key,include_cover_letter)
  VALUES($1,$2,$3,$4,'requested',$5,$6) ON CONFLICT(automatic_key) DO NOTHING RETURNING id::text`,
		input.Candidate, input.Version, input.Job, events.ResumeTemplate, automaticKey, letter).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) && automatic {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	catalog, _, err := evidence(input.Snapshot)
	if err != nil {
		return id, flagReview(ctx, tx, id, 0, events.ValidationReport{Failure: "unusable_verified_evidence"})
	}
	req := events.ResumeRequest{
		ResumeIdentity: events.ResumeIdentity{ResumeID: id, JobID: input.Job, CandidateID: input.Candidate, ProfileVersionID: input.Version},
		JobTitle:       input.Title, CompanyName: input.Company, TemplateVersion: events.ResumeTemplate, Snapshot: input.Snapshot,
		Requirements: input.Requirements, Evidence: catalog, CoverLetter: letter,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return id, err
	}
	if len(payload) > 1000*1024 {
		return id, flagReview(ctx, tx, id, 0, events.ValidationReport{Failure: "verified_profile_exceeds_request_limit"})
	}
	_, err = tx.Exec(ctx, `WITH run AS (
   INSERT INTO workflow_runs(workflow_type,aggregate_id,status) VALUES ('resume_generation',$1,'running')
   RETURNING id,correlation_id
 ), task AS (
   INSERT INTO workflow_tasks(workflow_run_id,idempotency_key,task_type,status)
   SELECT id,$2,$3,'pending' FROM run
 )
 INSERT INTO outbox_events(event_type,stream_name,aggregate_id,correlation_id,payload)
 SELECT $3,$4,$1,correlation_id,$5::jsonb FROM run`,
		id, events.ResumeRequested+":"+id, events.ResumeRequested, events.Requests, payload)
	return id, err
}

func (service *Service) OnPublish(ctx context.Context, tx pgx.Tx, envelope events.Envelope) error {
	if envelope.EventType != events.ResumeRequested {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE resumes SET status='generating',updated_at=clock_timestamp() WHERE id=$1 AND status='requested'", envelope.AggregateID)
	return err
}

func (service *Service) Review(ctx context.Context, id, review string) (json.RawMessage, error) {
	var value json.RawMessage
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var status, current string
		if err := tx.QueryRow(ctx, "SELECT status,review_status FROM resumes WHERE id=$1 FOR UPDATE", id).Scan(&status, &current); err != nil {
			return missing(err)
		}
		if status != "ready" {
			return ErrNotReady
		}
		if current == review {
			return tx.QueryRow(ctx, "SELECT to_jsonb(r) FROM resumes r WHERE id=$1", id).Scan(&value)
		}
		return tx.QueryRow(ctx, `UPDATE resumes r SET review_status=$2,reviewed_at=clock_timestamp(),
			updated_at=clock_timestamp() WHERE id=$1 RETURNING to_jsonb(r)`, id, review).Scan(&value)
	})
	return value, err
}

func (service *Service) Handle(ctx context.Context, envelope events.Envelope) error {
	result, err := envelope.ResumeResult()
	if err != nil {
		return err
	}
	handled := false
	err = db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var identity, workflow, state, title, company string
		var needsLetter bool
		var snapshot json.RawMessage
		err := tx.QueryRow(ctx, `SELECT r.id::text,w.id::text,r.status,v.snapshot,
     o.payload->>'job_title',o.payload->>'company_name',r.include_cover_letter
   FROM resumes r JOIN candidate_profile_versions v ON v.id=r.profile_version_id
   JOIN workflow_runs w ON w.aggregate_id=r.id AND w.workflow_type='resume_generation'
   JOIN outbox_events o ON o.correlation_id=w.correlation_id AND o.event_type='resume.generation_requested'
   WHERE r.id=$1 AND r.candidate_id=$2 AND r.profile_version_id=$3 AND r.job_id=$4 AND w.correlation_id=$5 FOR UPDATE OF r,w`,
			result.ResumeID, result.CandidateID, result.ProfileVersionID, result.JobID, envelope.CorrelationID).
			Scan(&identity, &workflow, &state, &snapshot, &title, &company, &needsLetter)
		if err != nil {
			return missing(err)
		}
		if state != "requested" && state != "generating" {
			return nil
		}
		handled = true
		if envelope.EventType == events.ResumeGenerated {
			allowed, name, catalogErr := evidence(snapshot)
			if catalogErr != nil || !verifyClaims(allowed, result.Claims) ||
				!verifyLetter(result.CoverLetter, name, title, company, needsLetter, result.Claims) {
				result.Report.Failure = "claim_integrity_failed"
			} else if err := service.checkArtifacts(result); err != nil {
				if !errors.Is(err, errArtifactInvalid) && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				result.Report.Failure = "document_storage_validation_failed"
			}
		}
		if result.Report.Failure != "" {
			if err := flagReview(ctx, tx, identity, result.Attempts, result.Report); err != nil {
				return err
			}
			return closeWorkflow(ctx, tx, workflow, "failed", result.Report.Failure)
		}
		if err := ready(ctx, tx, result); err != nil {
			return err
		}
		if service.onReady != nil {
			if err := service.onReady(ctx, tx, result.ResumeIdentity); err != nil {
				return err
			}
		}
		return closeWorkflow(ctx, tx, workflow, "completed", "")
	})
	if err == nil && handled {
		service.log.Info("resume result handled", "event_type", envelope.EventType, "correlation_id", envelope.CorrelationID)
	}
	return err
}

func (service *Service) checkArtifacts(result events.ResumeResult) error {
	for key, prefix := range map[string]string{result.TexKey: "\\documentclass", result.PDFKey: "%PDF-"} {
		reader, err := service.documents.Open(key)
		if err != nil {
			return err
		}
		data := make([]byte, len(prefix))
		_, readErr := io.ReadFull(reader, data)
		closeErr := reader.Close()
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			return errArtifactInvalid
		}
		if err := errors.Join(readErr, closeErr); err != nil {
			return err
		}
		if !strings.HasPrefix(string(data), prefix) {
			return errArtifactInvalid
		}
	}
	return nil
}

func flagReview(ctx context.Context, tx pgx.Tx, id string, attempts int, report events.ValidationReport) error {
	_, err := tx.Exec(ctx, `UPDATE resumes SET status='manual_review',attempt_count=$2,page_count=$3,
  overfull_hbox_max_pt=$4,validation_report=$5::jsonb,updated_at=clock_timestamp() WHERE id=$1`,
		id, attempts, report.PageCount, report.MaxOverfull, report)
	return err
}

func ready(ctx context.Context, tx pgx.Tx, result events.ResumeResult) error {
	for _, claim := range result.Claims {
		if _, err := tx.Exec(ctx, `INSERT INTO resume_claims(resume_id,section,claim_text,evidence_source_type,evidence_source_id,verified)
   VALUES ($1,$2,$3,$4,$5,true)`, result.ResumeID, claim.Section, claim.Text, claim.SourceType, claim.SourceID); err != nil {
			return err
		}
	}
	if result.CoverLetter != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO cover_letters(candidate_id,job_id,profile_version_id,resume_id,content,generated_by_model)
   VALUES ($1,$2,$3,$4,$5,$6)`, result.CandidateID, result.JobID, result.ProfileVersionID, result.ResumeID, result.CoverLetter, result.Model); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE resumes SET status='ready',attempt_count=$2,page_count=$3,overfull_hbox_max_pt=$4,
  validation_report=$5::jsonb,tex_storage_key=$6,pdf_storage_key=$7,generated_by_model=$8,updated_at=clock_timestamp() WHERE id=$1`,
		result.ResumeID, result.Attempts, result.Report.PageCount, result.Report.MaxOverfull, result.Report, result.TexKey, result.PDFKey, result.Model)
	return err
}

func closeWorkflow(ctx context.Context, tx pgx.Tx, id, state, reason string) error {
	if _, err := tx.Exec(ctx, `UPDATE workflow_tasks SET status=$2,attempt_count=attempt_count+1,last_error=NULLIF($3,''),
  updated_at=clock_timestamp() WHERE workflow_run_id=$1`, id, state, reason); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE workflow_runs SET status=$2,last_error=NULLIF($3,''),completed_at=clock_timestamp() WHERE id=$1`, id, state, reason)
	return err
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
