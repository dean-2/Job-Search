package candidate

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"jobpilot/backend/internal/platform/aiclient"
	"jobpilot/backend/internal/platform/auth"
)

const routeBase = "/api/v1/candidates"

var identifier = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type handler struct {
	service *Service
	log     *slog.Logger
}

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service, log *slog.Logger) {
	h := handler{service: service, log: log}
	register := func(pattern string, endpoint http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, parameter := range []string{"candidate", "project", "id", "version"} {
				if value := r.PathValue(parameter); value != "" && !identifier.MatchString(value) {
					auth.WriteError(w, http.StatusBadRequest, "invalid identifier")
					return
				}
			}
			endpoint(w, r)
		})))
	}
	registerResource := func(path string, model draftResource) {
		register("GET "+path, h.read(model))
		register("GET "+path+"/{id}", h.read(model))
		register("POST "+path, h.change(model))
		register("PUT "+path+"/{id}", h.change(model))
		register("DELETE "+path+"/{id}", h.change(model))
	}
	registerResource(routeBase, profiles)
	for path, resource := range map[string]draftResource{
		"education": education, "skills": skills, "experiences": experiences,
		"projects": projects, "achievements": achievements,
	} {
		registerResource(routeBase+"/{candidate}/"+path, resource)
	}
	registerResource(routeBase+"/{candidate}/projects/{project}/evidence", evidence)
	register("GET "+routeBase+"/{candidate}/draft", h.draft)
	register("POST "+routeBase+"/{candidate}/verify", h.verify)
	register("GET "+routeBase+"/{candidate}/versions", h.versions)
	register("GET "+routeBase+"/{candidate}/versions/{version}", h.versions)
	register("POST "+routeBase+"/{candidate}/resume", h.upload)
}

func pathScope(r *http.Request) location {
	return location{candidate: r.PathValue("candidate"), project: r.PathValue("project")}
}

func (h handler) read(resource draftResource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := h.service.read(r.Context(), resource, pathScope(r), r.PathValue("id"))
		h.respond(w, data, err, http.StatusOK)
	}
}

func (h handler) change(resource draftResource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var data json.RawMessage
		status := http.StatusNoContent
		remove := r.Method == http.MethodDelete
		if !remove {
			mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mediaType != "application/json" {
				auth.WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
				return
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
			if err := decoder.Decode(&data); err != nil {
				h.inputError(w, err, "invalid draft JSON")
				return
			}
			if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
				h.inputError(w, err, "invalid draft JSON")
				return
			}
			status = http.StatusOK
			if r.Method == http.MethodPost {
				status = http.StatusCreated
			}
		}
		result, err := h.service.change(r.Context(), resource, pathScope(r), r.PathValue("id"), data, remove)
		h.respond(w, result, err, status)
	}
}

func (h handler) draft(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.draft(r.Context(), r.PathValue("candidate"))
	h.respond(w, result, err, http.StatusOK)
}

func (h handler) verify(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.verify(r.Context(), r.PathValue("candidate"))
	h.respond(w, result, err, http.StatusCreated)
}

func (h handler) versions(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.versions(r.Context(), r.PathValue("candidate"), r.PathValue("version"))
	h.respond(w, result, err, http.StatusOK)
}

func (h handler) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, aiclient.MaxDocumentBytes+(64<<10))
	multipart, err := r.MultipartReader()
	if err != nil {
		auth.WriteError(w, http.StatusUnsupportedMediaType, "expected multipart/form-data")
		return
	}
	part, err := multipart.NextPart()
	if err != nil {
		h.inputError(w, err, "expected one file field")
		return
	}
	if part.FormName() != "file" || part.FileName() == "" {
		auth.WriteError(w, http.StatusBadRequest, "expected one file field")
		return
	}
	content, err := io.ReadAll(io.LimitReader(part, aiclient.MaxDocumentBytes+1))
	if err != nil {
		h.inputError(w, err, "unable to read upload")
		return
	}
	if len(content) > aiclient.MaxDocumentBytes {
		auth.WriteError(w, http.StatusRequestEntityTooLarge, "resume exceeds 5 MiB")
		return
	}
	if _, err := multipart.NextPart(); !errors.Is(err, io.EOF) {
		h.inputError(w, err, "expected one file field")
		return
	}
	result, err := h.service.importResume(r.Context(), r.PathValue("candidate"), content)
	h.respond(w, result, err, http.StatusOK)
}

func (h handler) inputError(w http.ResponseWriter, err error, message string) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		auth.WriteError(w, http.StatusRequestEntityTooLarge, "request is too large")
		return
	}
	auth.WriteError(w, http.StatusBadRequest, message)
}

func (h handler) respond(w http.ResponseWriter, data any, err error, success int) {
	if err == nil {
		if success == http.StatusNoContent {
			w.WriteHeader(success)
		} else {
			auth.WriteJSON(w, success, data)
		}
		return
	}
	var postgres *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		auth.WriteError(w, http.StatusNotFound, "candidate record not found")
	case errors.Is(err, ErrInvalidDraft), errors.Is(err, aiclient.ErrInvalidDocument):
		auth.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrConflict):
		auth.WriteError(w, http.StatusConflict, ErrConflict.Error())
	case errors.Is(err, ErrWorkerUnavailable):
		h.log.Warn("resume extraction failed")
		auth.WriteError(w, http.StatusBadGateway, "resume extraction is unavailable")
	case errors.As(err, &postgres):
		switch postgres.Code {
		case "23503", "23505":
			auth.WriteError(w, http.StatusConflict, "candidate record conflicts with existing data")
		case "23514", "22007", "22008", "22P02", "22003", "22P05":
			auth.WriteError(w, http.StatusUnprocessableEntity, "invalid candidate field")
		default:
			h.log.Error("candidate database operation failed", "code", postgres.Code)
			auth.WriteError(w, http.StatusInternalServerError, "candidate operation failed")
		}
	default:
		h.log.Error("candidate operation failed")
		auth.WriteError(w, http.StatusInternalServerError, "candidate operation failed")
	}
}
