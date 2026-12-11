package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/matching"
	"jobpilot/backend/internal/platform/db"
)

var ErrNotFound = errors.New("candidate or notification was not found")
var ErrPreferences = errors.New("invalid notification preferences")

type Service struct {
	pool  *pgxpool.Pool
	email EmailProvider
	log   *slog.Logger
}

func New(pool *pgxpool.Pool, email EmailProvider, log *slog.Logger) *Service {
	return &Service{pool, email, log}
}

type Preferences struct {
	EmailEnabled  bool    `json:"email_enabled"`
	MinScore      float64 `json:"min_match_score"`
	ResumeReady   bool    `json:"notify_on_resume_ready"`
	DeadlineHours int     `json:"deadline_reminder_hours"`
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func preferences(ctx context.Context, q queryer, candidate string) (Preferences, error) {
	var value Preferences
	err := q.QueryRow(ctx, `SELECT coalesce(p.email_enabled,false),coalesce(p.min_match_score,70),
  coalesce(p.notify_on_resume_ready,true),coalesce(p.deadline_reminder_hours,24)
  FROM candidates c LEFT JOIN notification_preferences p ON c.id=p.candidate_id WHERE c.id=$1`, candidate).
		Scan(&value.EmailEnabled, &value.MinScore, &value.ResumeReady, &value.DeadlineHours)
	if errors.Is(err, pgx.ErrNoRows) {
		return value, ErrNotFound
	}
	return value, err
}

func (service *Service) setPreferences(ctx context.Context, candidate string, value Preferences) (Preferences, error) {
	if math.IsNaN(value.MinScore) || value.MinScore < 0 || value.MinScore > 100 ||
		value.DeadlineHours < 1 || value.DeadlineHours > 720 {
		return Preferences{}, ErrPreferences
	}
	var result Preferences
	err := service.pool.QueryRow(ctx, `INSERT INTO notification_preferences
  (candidate_id,email_enabled,min_match_score,notify_on_resume_ready,deadline_reminder_hours)
  SELECT id,$2,$3,$4,$5 FROM candidates WHERE id=$1
  ON CONFLICT (candidate_id) DO UPDATE SET email_enabled=excluded.email_enabled,
    min_match_score=excluded.min_match_score,notify_on_resume_ready=excluded.notify_on_resume_ready,
    deadline_reminder_hours=excluded.deadline_reminder_hours,updated_at=clock_timestamp()
  RETURNING email_enabled,min_match_score,notify_on_resume_ready,deadline_reminder_hours`,
		candidate, value.EmailEnabled, value.MinScore, value.ResumeReady, value.DeadlineHours).
		Scan(&result.EmailEnabled, &result.MinScore, &result.ResumeReady, &result.DeadlineHours)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrNotFound
	}
	return result, err
}

func (service *Service) OnMatch(ctx context.Context, tx pgx.Tx, match matching.VerifiedMatch) error {
	if !match.Score.IsEligible {
		return nil
	}
	prefs, err := preferences(ctx, tx, match.Candidate)
	if err != nil || match.Score.Total < prefs.MinScore {
		return err
	}
	address, err := snapshotEmail(match.Snapshot)
	if err != nil {
		return err
	}
	return emit(ctx, tx, notice{
		Candidate: match.Candidate, Type: "strong_match", Key: "match:" + match.Version + ":" + match.Job.ID,
		Title: "Strong match: " + match.Job.Title,
		Body:  fmt.Sprintf("%s scored %.2f for your verified profile.", match.Job.Company, match.Score.Total),
		Email: address, SendEmail: prefs.EmailEnabled,
		Metadata: map[string]any{"job_id": match.Job.ID, "profile_version_id": match.Version, "score": match.Score.Total},
	})
}

func (service *Service) OnReady(ctx context.Context, tx pgx.Tx, identity events.ResumeIdentity) error {
	prefs, err := preferences(ctx, tx, identity.CandidateID)
	if err != nil || !prefs.ResumeReady {
		return err
	}
	var address, title string
	err = tx.QueryRow(ctx, `SELECT coalesce(v.snapshot#>>'{candidate,email}',''),j.title
  FROM candidate_profile_versions v CROSS JOIN jobs j WHERE v.id=$1 AND j.id=$2`,
		identity.ProfileVersionID, identity.JobID).Scan(&address, &title)
	if err != nil {
		return err
	}
	return emit(ctx, tx, notice{
		Candidate: identity.CandidateID, Type: "resume_ready", Key: "resume:" + identity.ResumeID,
		Title: "Resume ready: " + title, Body: "Your validated PDF is ready to review in Resume Studio.",
		Email: address, SendEmail: prefs.EmailEnabled, Metadata: map[string]any{"resume_id": identity.ResumeID, "job_id": identity.JobID},
	})
}

type notice struct {
	Candidate, Type, Key, Title, Body, Email string
	SendEmail                                bool
	Metadata                                 map[string]any
}

func emit(ctx context.Context, tx pgx.Tx, value notice) error {
	_, err := tx.Exec(ctx, `INSERT INTO notifications(candidate_id,channel,notification_type,title,body,metadata,status,dedup_key,recipient)
  SELECT $1,ch.channel,$2,$3,$4,$5::jsonb,ch.status,$6,CASE WHEN ch.channel='email' THEN $7 END
  FROM (VALUES('dashboard','available'),('email','pending')) ch(channel,status)
  WHERE ch.channel='dashboard' OR $8::boolean ON CONFLICT(channel,dedup_key) DO NOTHING`,
		value.Candidate, value.Type, value.Title, value.Body, value.Metadata, value.Key, value.Email, value.SendEmail && validEmail(value.Email))
	return err
}

func snapshotEmail(data json.RawMessage) (string, error) {
	var value struct {
		Candidate struct {
			Email string `json:"email"`
		} `json:"candidate"`
	}
	err := json.Unmarshal(data, &value)
	return value.Candidate.Email, err
}

func (service *Service) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := service.reminders(ctx); err != nil && ctx.Err() == nil {
			service.log.Error("deadline reminder scan failed", "error", err)
		}
		for range 20 {
			found, err := service.deliver(ctx)
			if err != nil && ctx.Err() == nil {
				service.log.Error("email queue operation failed", "error", err)
			}
			if err != nil || !found {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (service *Service) reminders(ctx context.Context) error {
	return db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT a.id::text,a.candidate_id::text,j.title,a.deadline_at,
    coalesce(v.snapshot#>>'{candidate,email}',''),coalesce(p.email_enabled,false)
   FROM applications a JOIN jobs j ON j.id=a.job_id JOIN resumes res ON res.id=a.resume_id
   JOIN candidate_profile_versions v ON v.id=res.profile_version_id
   LEFT JOIN notification_preferences p ON p.candidate_id=a.candidate_id
   WHERE a.application_status IN ('draft','approved','submitted','interviewing')
     AND a.deadline_at>now()
     AND a.deadline_at<=now()+make_interval(hours=>coalesce(p.deadline_reminder_hours,24))
     AND NOT EXISTS (SELECT FROM notifications n WHERE n.channel='dashboard'
      AND n.notification_type='deadline_reminder' AND n.metadata @> jsonb_build_object('application_id',a.id)
      AND (n.metadata->>'deadline_at')::timestamptz=a.deadline_at)
   ORDER BY a.deadline_at,a.id LIMIT 100`)
		if err != nil {
			return err
		}
		type reminder struct {
			ID, Candidate, Title, Email string
			Deadline                    time.Time
			Enabled                     bool
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (reminder, error) {
			var value reminder
			err := row.Scan(&value.ID, &value.Candidate, &value.Title, &value.Deadline, &value.Email, &value.Enabled)
			return value, err
		})
		if err != nil {
			return err
		}
		for _, item := range items {
			deadline := item.Deadline.UTC().Format(time.RFC3339Nano)
			if err := emit(ctx, tx, notice{
				Candidate: item.Candidate, Type: "deadline_reminder", Key: "deadline:" + item.ID + ":" + deadline,
				Title: "Deadline approaching: " + item.Title, Body: "The application deadline is " + deadline + ".",
				Email: item.Email, SendEmail: item.Enabled, Metadata: map[string]any{"application_id": item.ID, "deadline_at": deadline},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (service *Service) deliver(ctx context.Context) (bool, error) {
	var found bool
	err := db.InTx(ctx, service.pool, func(tx pgx.Tx) error {
		var message Email
		var enabled bool
		var attempts int
		err := tx.QueryRow(ctx, `SELECT n.id::text,n.recipient,n.title,n.body,n.attempt_count,coalesce(p.email_enabled,false)
   FROM notifications n LEFT JOIN notification_preferences p ON p.candidate_id=n.candidate_id
   WHERE n.channel='email' AND n.status='pending' AND n.available_at<=now()
   ORDER BY n.available_at,n.id LIMIT 1 FOR UPDATE OF n SKIP LOCKED`).
			Scan(&message.ID, &message.To, &message.Subject, &message.Body, &attempts, &enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if !enabled {
			_, err = tx.Exec(ctx, "UPDATE notifications SET status='skipped' WHERE id=$1", message.ID)
			return err
		}
		send, stop := context.WithTimeout(ctx, 8*time.Second)
		defer stop()
		if err := service.email.Send(send, message); err != nil {
			service.log.Warn("email delivery failed", "notification_id", message.ID, "attempt", attempts+1)
			_, err = tx.Exec(ctx, `UPDATE notifications SET attempt_count=attempt_count+1,
    status=CASE WHEN attempt_count+1>=5 THEN 'failed' ELSE 'pending' END,
    available_at=clock_timestamp()+make_interval(secs=>$2),last_error='provider delivery failed' WHERE id=$1`,
				message.ID, float64(int64(15)<<uint(attempts)))
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE notifications SET status='sent',attempt_count=attempt_count+1,sent_at=clock_timestamp(),last_error=NULL WHERE id=$1", message.ID)
		return err
	})
	return found, err
}
