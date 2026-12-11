package application

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/platform/db"
)

var (
	ErrNotFound     = errors.New("application or resume was not found")
	ErrUnavailable  = errors.New("a ready resume without a rejected review is required")
	ErrTransition   = errors.New("this application status transition is not allowed")
	ErrInvalidNotes = errors.New("notes must be at most 8000 characters")
)

var transitions = map[string][]string{
	"draft":        {"approved"},
	"approved":     {"submitted"},
	"submitted":    {"interviewing"},
	"interviewing": {"offer", "rejected", "withdrawn"},
}

type Service struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Service { return &Service{pool} }

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Application struct {
	ID            string   `json:"id"`
	CandidateID   string   `json:"candidate_id"`
	JobID         string   `json:"job_id"`
	ResumeID      string   `json:"resume_id"`
	CoverLetterID *string  `json:"cover_letter_id"`
	Status        string   `json:"application_status"`
	ApprovedAt    *string  `json:"approved_at"`
	SubmittedAt   *string  `json:"submitted_at"`
	DeadlineAt    *string  `json:"deadline_at"`
	Notes         string   `json:"notes"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
	JobTitle      string   `json:"job_title"`
	CompanyName   string   `json:"company_name"`
	URL           string   `json:"source_url"`
	Allowed       []string `json:"allowed_statuses"`
}

type Detail struct {
	Application
	Events json.RawMessage `json:"events"`
}

const joined = `SELECT to_jsonb(a) || jsonb_build_object('job_title',j.title,'company_name',j.company_name,'source_url',j.source_url)
 FROM applications a JOIN jobs j ON j.id=a.job_id`

func read(ctx context.Context, q queryer, id string) (Application, error) {
	var item Application
	var jsonValue []byte
	if err := q.QueryRow(ctx, joined+" WHERE a.id=$1", id).Scan(&jsonValue); err != nil {
		return item, notFound(err)
	}
	if err := json.Unmarshal(jsonValue, &item); err != nil {
		return item, err
	}
	item.Allowed = allowed(item.Status)
	return item, nil
}

func allowed(status string) []string {
	if result := transitions[status]; result != nil {
		return slices.Clone(result)
	}
	return []string{}
}

func (service *Service) Create(ctx context.Context, resume string) (Application, bool, error) {
	var result Application
	var created bool
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var candidate, job, state, review string
		var letter *string
		err := tx.QueryRow(ctx, `SELECT r.candidate_id::text,r.job_id::text,r.status,r.review_status,l.id::text
   FROM resumes r LEFT JOIN cover_letters l ON l.resume_id=r.id WHERE r.id=$1 FOR UPDATE OF r`, resume).
			Scan(&candidate, &job, &state, &review, &letter)
		if err != nil {
			return notFound(err)
		}
		var id string
		err = tx.QueryRow(ctx, "SELECT id::text FROM applications WHERE resume_id=$1", resume).Scan(&id)
		if err == nil {
			result, err = read(ctx, tx, id)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if state != "ready" || review == "rejected" {
			return ErrUnavailable
		}
		if err = tx.QueryRow(ctx, `INSERT INTO applications(candidate_id,job_id,resume_id,cover_letter_id,application_status)
   VALUES($1,$2,$3,$4,'draft') RETURNING id::text`, candidate, job, resume, letter).Scan(&id); err != nil {
			return err
		}
		if err = addEvent(ctx, tx, id, "created", "", "draft"); err != nil {
			return err
		}
		created = true
		result, err = read(ctx, tx, id)
		return err
	})
	return result, created, err
}

func (service *Service) Transition(ctx context.Context, id, target string) (Application, error) {
	var result Application
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var current string
		if err := tx.QueryRow(ctx, "SELECT application_status FROM applications WHERE id=$1 FOR UPDATE", id).Scan(&current); err != nil {
			return notFound(err)
		}
		if target == current {
			var err error
			result, err = read(ctx, tx, id)
			return err
		}
		if !slices.Contains(transitions[current], target) {
			return ErrTransition
		}
		if _, err := tx.Exec(ctx, `UPDATE applications SET application_status=$2,
   approved_at=CASE WHEN $2='approved' THEN clock_timestamp() ELSE approved_at END,
   submitted_at=CASE WHEN $2='submitted' THEN clock_timestamp() ELSE submitted_at END,
   updated_at=clock_timestamp() WHERE id=$1`, id, target); err != nil {
			return err
		}
		if err := addEvent(ctx, tx, id, "status_changed", current, target); err != nil {
			return err
		}
		var err error
		result, err = read(ctx, tx, id)
		return err
	})
	return result, err
}

func (service *Service) Notes(ctx context.Context, id, notes string) (Application, error) {
	if len([]rune(notes)) > 8000 || strings.ContainsRune(notes, 0) {
		return Application{}, ErrInvalidNotes
	}
	var result Application
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var old string
		if err := tx.QueryRow(ctx, "SELECT notes FROM applications WHERE id=$1 FOR UPDATE", id).Scan(&old); err != nil {
			return notFound(err)
		}
		if notes != old {
			if _, err := tx.Exec(ctx, "UPDATE applications SET notes=$2,updated_at=clock_timestamp() WHERE id=$1", id, notes); err != nil {
				return err
			}
			if err := addEvent(ctx, tx, id, "notes_updated", "", ""); err != nil {
				return err
			}
		}
		var err error
		result, err = read(ctx, tx, id)
		return err
	})
	return result, err
}

func (service *Service) Deadline(ctx context.Context, id string, deadline *time.Time) (Application, error) {
	var result Application
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE applications SET deadline_at=$2,updated_at=clock_timestamp() WHERE id=$1", id, deadline)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		result, err = read(ctx, tx, id)
		return err
	})
	return result, err
}

func (service *Service) List(ctx context.Context, candidate string) ([]Application, error) {
	rows, err := service.pool.Query(ctx, joined+` WHERE ($1='' OR a.candidate_id=NULLIF($1,'')::uuid)
    ORDER BY a.updated_at DESC,a.id LIMIT 200`, candidate)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Application, error) {
		var item Application
		var data []byte
		if err := row.Scan(&data); err != nil {
			return item, err
		}
		err := json.Unmarshal(data, &item)
		item.Allowed = allowed(item.Status)
		return item, err
	})
}

func (service *Service) Detail(ctx context.Context, id string) (Detail, error) {
	var detail Detail
	item, err := read(ctx, service.pool, id)
	if err != nil {
		return detail, err
	}
	detail.Application = item
	err = service.pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(to_jsonb(e) ORDER BY e.occurred_at,e.id),'[]')
  FROM application_events e WHERE e.application_id=$1`, id).Scan(&detail.Events)
	return detail, err
}

func addEvent(ctx context.Context, tx pgx.Tx, id, kind, from, to string) error {
	_, err := tx.Exec(ctx, `INSERT INTO application_events(application_id,event_type,from_status,to_status)
  VALUES($1,$2,NULLIF($3,''),NULLIF($4,''))`, id, kind, from, to)
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
