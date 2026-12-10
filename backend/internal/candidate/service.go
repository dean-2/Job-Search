package candidate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"jobpilot/backend/internal/platform/db"
)

var (
	ErrInvalidDraft      = errors.New("invalid candidate draft")
	ErrConflict          = errors.New("candidate draft changed while the operation was in progress")
	ErrWorkerUnavailable = errors.New("resume extraction is unavailable")
)

type Service struct {
	repo    *Repository
	parser  resumeParser
	storage DocumentStorage
}

func NewService(repo *Repository, parser resumeParser, storage DocumentStorage) *Service {
	return &Service{repo: repo, parser: parser, storage: storage}
}

type draftResource struct {
	resource
	normalize func(json.RawMessage) ([]byte, error)
}

var (
	profiles     = draftResource{profileFields, normalizeJSON[candidateDraft]}
	education    = draftResource{resource{"education", "candidate_id", "institution,degree,field_of_study,start_date,end_date,gpa,highlights,sort_order", "sort_order,id"}, normalizeJSON[educationDraft]}
	skills       = draftResource{resource{"skills", "candidate_id", "name,canonical_name,category,proficiency", "canonical_name,id"}, normalizeJSON[skillDraft]}
	experiences  = draftResource{resource{"experiences", "candidate_id", "organization,role,location,employment_type,start_date,end_date,is_current,highlights,technologies,sort_order", "sort_order,id"}, normalizeJSON[experienceDraft]}
	projects     = draftResource{resource{"projects", "candidate_id", "title,tagline,repo_url,live_url,start_date,end_date,technologies,summary,sort_order", "sort_order,id"}, normalizeJSON[projectDraft]}
	evidence     = draftResource{resource{"project_evidence", "project_id", "claim_text,metric_value,evidence_type,source_ref,verified", "id"}, normalizeJSON[evidenceDraft]}
	achievements = draftResource{resource{"achievements", "candidate_id", "title,issuer,achieved_at,description,proof_url,sort_order", "sort_order,id"}, normalizeJSON[achievementDraft]}
)

type location struct {
	candidate string
	project   string
}

func (scope location) parent() string {
	if scope.project != "" {
		return scope.project
	}
	return scope.candidate
}

func (scope location) requireParent(ctx context.Context, q queryer) error {
	var exists bool
	if scope.project != "" {
		err := q.QueryRow(ctx, "SELECT EXISTS(SELECT FROM projects WHERE id=$1 AND candidate_id=$2)", scope.project, scope.candidate).Scan(&exists)
		if err != nil {
			return err
		}
	} else if scope.candidate != "" {
		err := q.QueryRow(ctx, "SELECT EXISTS(SELECT FROM candidates WHERE id=$1)", scope.candidate).Scan(&exists)
		if err != nil {
			return err
		}
	} else {
		return nil
	}
	if !exists {
		return pgx.ErrNoRows
	}
	return nil
}

func lockCandidate(ctx context.Context, tx pgx.Tx, id string) (time.Time, error) {
	var revision time.Time
	err := tx.QueryRow(ctx, "SELECT updated_at FROM candidates WHERE id=$1 FOR UPDATE", id).Scan(&revision)
	return revision, err
}

func touchCandidate(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, "UPDATE candidates SET updated_at=clock_timestamp() WHERE id=$1", id)
	return err
}

func (service *Service) read(ctx context.Context, model draftResource, scope location, id string) (json.RawMessage, error) {
	if err := scope.requireParent(ctx, service.repo.pool); err != nil {
		return nil, err
	}
	if id == "" {
		return model.list(ctx, service.repo.pool, scope.parent())
	}
	return model.get(ctx, service.repo.pool, scope.parent(), id)
}

func (service *Service) change(ctx context.Context, model draftResource, scope location, id string, payload json.RawMessage, remove bool) (json.RawMessage, error) {
	var data []byte
	if !remove {
		var err error
		data, err = model.normalize(payload)
		if err != nil {
			return nil, err
		}
	}
	candidate := scope.candidate
	if model.table == profiles.table {
		candidate = id
	}
	var result json.RawMessage
	err := db.InTx(ctx, service.repo.pool, func(tx pgx.Tx) error {
		if candidate != "" {
			if _, err := lockCandidate(ctx, tx, candidate); err != nil {
				return err
			}
		}
		if scope.project != "" {
			if err := scope.requireParent(ctx, tx); err != nil {
				return err
			}
		}
		var err error
		switch {
		case remove:
			err = model.remove(ctx, tx, scope.parent(), id)
		case id == "":
			result, err = model.create(ctx, tx, scope.parent(), data)
		default:
			result, err = model.update(ctx, tx, scope.parent(), id, data)
		}
		if err != nil {
			return err
		}
		if scope.candidate != "" {
			return touchCandidate(ctx, tx, scope.candidate)
		}
		return nil
	})
	return result, err
}

func (service *Service) draft(ctx context.Context, candidate string) (json.RawMessage, error) {
	return readJSON(ctx, service.repo.pool, profileQuery, candidate, false)
}

func (service *Service) verify(ctx context.Context, candidate string) (json.RawMessage, error) {
	var result json.RawMessage
	err := db.InTx(ctx, service.repo.pool, func(tx pgx.Tx) error {
		if _, err := lockCandidate(ctx, tx, candidate); err != nil {
			return err
		}
		var name, email string
		if err := tx.QueryRow(ctx, "SELECT full_name,email FROM candidates WHERE id=$1", candidate).Scan(&name, &email); err != nil {
			return err
		}
		if strings.TrimSpace(name) == "" || !validEmail(email) {
			return fmt.Errorf("%w: a full name and valid email are required to verify", ErrInvalidDraft)
		}
		snapshot, err := serializedSnapshot(ctx, tx, candidate)
		if err != nil {
			return err
		}
		result, err = insertVersion(ctx, tx, candidate, snapshot)
		return err
	})
	return result, err
}

func (service *Service) versions(ctx context.Context, candidate, version string) (json.RawMessage, error) {
	return service.repo.history(ctx, candidate, version)
}
