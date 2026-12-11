package notification

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"

	"jobpilot/backend/internal/platform/auth"
)

var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service) {
	register := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if id := r.PathValue("id"); id != "" && !uuid.MatchString(id) {
				auth.WriteError(w, 400, "invalid notification identifier")
				return
			}
			handler(w, r)
		})))
	}
	register("GET /api/v1/notifications", service.list)
	register("PUT /api/v1/notifications/{id}/read", service.markRead)
	register("GET /api/v1/notification-preferences/{id}", service.readPreferences)
	register("PUT /api/v1/notification-preferences/{id}", service.writePreferences)
}

func (service *Service) list(w http.ResponseWriter, r *http.Request) {
	candidate := r.URL.Query().Get("candidate_id")
	if !uuid.MatchString(candidate) {
		auth.WriteError(w, 400, "valid candidate_id is required")
		return
	}
	var value json.RawMessage
	err := service.pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(to_jsonb(n) ORDER BY n.created_at DESC,n.id),'[]')
  FROM (SELECT id,notification_type,title,body,metadata,read_at,created_at FROM notifications
  WHERE candidate_id=$1 AND channel='dashboard' ORDER BY created_at DESC,id LIMIT 200) n`, candidate).Scan(&value)
	service.respond(w, value, err)
}

func (service *Service) markRead(w http.ResponseWriter, r *http.Request) {
	var id string
	err := service.pool.QueryRow(r.Context(), `UPDATE notifications SET read_at=coalesce(read_at,clock_timestamp())
  WHERE id=$1 AND channel='dashboard' RETURNING id::text`, r.PathValue("id")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	service.respond(w, map[string]string{"id": id}, err)
}

func (service *Service) readPreferences(w http.ResponseWriter, r *http.Request) {
	value, err := preferences(r.Context(), service.pool, r.PathValue("id"))
	service.respond(w, value, err)
}

func (service *Service) writePreferences(w http.ResponseWriter, r *http.Request) {
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if typ != "application/json" {
		auth.WriteError(w, 415, "expected application/json")
		return
	}
	var input struct {
		Email  *bool    `json:"email_enabled"`
		Score  *float64 `json:"min_match_score"`
		Resume *bool    `json:"notify_on_resume_ready"`
		Hours  *int     `json:"deadline_reminder_hours"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) ||
		input.Email == nil || input.Score == nil || input.Resume == nil || input.Hours == nil {
		auth.WriteError(w, 400, "invalid notification preferences")
		return
	}
	value, err := service.setPreferences(r.Context(), r.PathValue("id"), Preferences{*input.Email, *input.Score, *input.Resume, *input.Hours})
	service.respond(w, value, err)
}

func (service *Service) respond(w http.ResponseWriter, value any, err error) {
	switch {
	case err == nil:
		auth.WriteJSON(w, 200, value)
	case errors.Is(err, ErrNotFound):
		auth.WriteError(w, 404, err.Error())
	case errors.Is(err, ErrPreferences):
		auth.WriteError(w, 422, err.Error())
	default:
		service.log.Error("notification operation failed", "error", err)
		auth.WriteError(w, 500, "notification operation failed")
	}
}
