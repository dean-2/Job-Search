package discovery

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"

	"jobpilot/backend/internal/platform/auth"
)

var resourceID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service) {
	register := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(handler))
	}
	register("GET /api/v1/discovery/sources", func(w http.ResponseWriter, r *http.Request) {
		sources, err := service.Sources(r.Context())
		service.respond(w, sources, err, http.StatusOK)
	})
	register("PUT /api/v1/discovery/sources", func(w http.ResponseWriter, r *http.Request) {
		var input SourceInput
		if !readInput(w, r, &input) {
			return
		}
		source, err := service.SaveSource(r.Context(), input)
		service.respond(w, source, err, http.StatusOK)
	})
	register("POST /api/v1/discovery/sources/{id}/poll", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !resourceID.MatchString(id) {
			auth.WriteError(w, http.StatusBadRequest, "invalid source ID")
			return
		}
		run, err := service.Poll(r.Context(), id)
		service.respond(w, run, err, http.StatusOK)
	})
	register("POST /api/v1/discovery/manual", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			URL string `json:"url"`
		}
		if !readInput(w, r, &input) {
			return
		}
		job, err := service.AddURL(r.Context(), input.URL)
		status := http.StatusOK
		if job.Created {
			status = http.StatusCreated
		}
		service.respond(w, job, err, status)
	})
	register("GET /api/v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		jobs, err := service.ListJobs(r.Context())
		service.respond(w, jobs, err, http.StatusOK)
	})
	register("POST /api/v1/jobs/{id}/analysis/retry", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !resourceID.MatchString(id) {
			auth.WriteError(w, http.StatusBadRequest, "invalid job ID")
			return
		}
		err := service.repo.retryAnalysis(r.Context(), id)
		service.respond(w, map[string]string{"job_id": id, "status": "analyzing"}, err, http.StatusAccepted)
	})
}

func readInput(w http.ResponseWriter, r *http.Request, value any) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		auth.WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid discovery input")
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		auth.WriteError(w, http.StatusBadRequest, "invalid discovery input")
		return false
	}
	return true
}

func (service *Service) respond(w http.ResponseWriter, data any, err error, success int) {
	switch {
	case err == nil:
		auth.WriteJSON(w, success, data)
	case errors.Is(err, ErrInvalidSource), errors.Is(err, ErrInvalidURL):
		auth.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrNoSource), errors.Is(err, ErrPostingNotFound):
		auth.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrDisabled), errors.Is(err, ErrAnalysisRetry):
		auth.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrRateLimited):
		auth.WriteError(w, http.StatusTooManyRequests, ErrRateLimited.Error())
	case errors.Is(err, ErrConnector):
		auth.WriteError(w, http.StatusBadGateway, ErrConnector.Error())
	default:
		service.log.Error("job discovery operation failed", "error", err)
		auth.WriteError(w, http.StatusInternalServerError, "job discovery operation failed")
	}
}
