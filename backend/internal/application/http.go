package application

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"time"

	"jobpilot/backend/internal/platform/auth"
)

var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type handler struct {
	service *Service
	log     *slog.Logger
}

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service, log *slog.Logger) {
	h := handler{service, log}
	register := func(pattern string, action http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if value := r.PathValue("id"); value != "" && !uuid.MatchString(value) {
				auth.WriteError(w, http.StatusBadRequest, "invalid application ID")
				return
			}
			action(w, r)
		})))
	}
	register("POST /api/v1/applications", h.create)
	register("GET /api/v1/applications", h.list)
	register("GET /api/v1/applications/{id}", h.detail)
	register("POST /api/v1/applications/{id}/approve", h.approve)
	register("POST /api/v1/applications/{id}/status", h.transition)
	register("PUT /api/v1/applications/{id}/notes", h.notes)
	register("PUT /api/v1/applications/{id}/deadline", h.deadline)
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Resume string `json:"resume_id"`
	}
	if !decode(w, r, &input) {
		return
	}
	if !uuid.MatchString(input.Resume) {
		auth.WriteError(w, http.StatusBadRequest, "invalid resume ID")
		return
	}
	item, created, err := h.service.Create(r.Context(), input.Resume)
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	h.respond(w, item, err, code)
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	candidate := r.URL.Query().Get("candidate_id")
	if candidate != "" && !uuid.MatchString(candidate) {
		auth.WriteError(w, http.StatusBadRequest, "invalid candidate ID")
		return
	}
	items, err := h.service.List(r.Context(), candidate)
	h.respond(w, items, err, http.StatusOK)
}

func (h handler) detail(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Detail(r.Context(), r.PathValue("id"))
	h.respond(w, item, err, http.StatusOK)
}

func (h handler) approve(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Transition(r.Context(), r.PathValue("id"), "approved")
	h.respond(w, item, err, http.StatusOK)
}

func (h handler) transition(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &input) {
		return
	}
	switch input.Status {
	case "submitted", "interviewing", "offer", "rejected", "withdrawn":
		item, err := h.service.Transition(r.Context(), r.PathValue("id"), input.Status)
		h.respond(w, item, err, http.StatusOK)
	default:
		auth.WriteError(w, http.StatusBadRequest, "invalid application status")
	}
}

func (h handler) notes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Notes *string `json:"notes"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Notes == nil {
		auth.WriteError(w, http.StatusBadRequest, "notes is required")
		return
	}
	item, err := h.service.Notes(r.Context(), r.PathValue("id"), *input.Notes)
	h.respond(w, item, err, http.StatusOK)
}

func (h handler) deadline(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Deadline json.RawMessage `json:"deadline_at"`
	}
	if !decode(w, r, &input) {
		return
	}
	var deadline *time.Time
	if err := json.Unmarshal(input.Deadline, &deadline); err != nil {
		auth.WriteError(w, 400, "deadline_at must be an RFC 3339 timestamp or null")
		return
	}
	item, err := h.service.Deadline(r.Context(), r.PathValue("id"), deadline)
	h.respond(w, item, err, 200)
}

func (h handler) respond(w http.ResponseWriter, data any, err error, code int) {
	switch {
	case err == nil:
		auth.WriteJSON(w, code, data)
	case errors.Is(err, ErrNotFound):
		auth.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrTransition):
		auth.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalidNotes):
		auth.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		h.log.Error("application operation failed", "error", err)
		auth.WriteError(w, http.StatusInternalServerError, "application operation failed")
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		auth.WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	input := json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<10))
	input.DisallowUnknownFields()
	if err := input.Decode(target); err != nil || !errors.Is(input.Decode(new(any)), io.EOF) {
		auth.WriteError(w, http.StatusBadRequest, "invalid application request")
		return false
	}
	return true
}
