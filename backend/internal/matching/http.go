package matching

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"jobpilot/backend/internal/platform/auth"
)

var identifier = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service) {
	register := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(handler))
	}
	register("GET /api/v1/jobs/ranked", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		candidate, version := query.Get("candidate_id"), query.Get("profile_version_id")
		if !validID(candidate, version) {
			auth.WriteError(w, http.StatusBadRequest, "a valid candidate and optional profile version are required")
			return
		}
		filters, err := parseFilters(r)
		if err != nil {
			auth.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		result, err := service.Ranked(r.Context(), candidate, version, filters)
		service.respond(w, result, err)
	})
	register("GET /api/v1/jobs/{job}/matches/{candidate}", func(w http.ResponseWriter, r *http.Request) {
		candidate, version, job := r.PathValue("candidate"), r.URL.Query().Get("profile_version_id"), r.PathValue("job")
		if !validID(candidate, version) || !identifier.MatchString(job) {
			auth.WriteError(w, http.StatusBadRequest, "invalid match identifiers")
			return
		}
		data, err := service.Detail(r.Context(), candidate, version, job)
		service.respond(w, data, err)
	})
	register("POST /api/v1/jobs/{job}/matches/{candidate}/rescore", func(w http.ResponseWriter, r *http.Request) {
		candidate, version, job := r.PathValue("candidate"), r.URL.Query().Get("profile_version_id"), r.PathValue("job")
		if !validID(candidate, version) || !identifier.MatchString(job) {
			auth.WriteError(w, http.StatusBadRequest, "invalid match identifiers")
			return
		}
		data, err := service.Rescore(r.Context(), candidate, version, job)
		service.respond(w, data, err)
	})
}

func validID(candidate, version string) bool {
	return identifier.MatchString(candidate) && (version == "" || identifier.MatchString(version))
}

func parseFilters(r *http.Request) (Filters, error) {
	query := r.URL.Query()
	result := Filters{
		Priority: query.Get("priority"), Category: query.Get("category"), Source: query.Get("source_id"),
		Limit: 50,
	}
	if (result.Priority != "" && !slices.Contains([]string{"excellent", "strong", "moderate", "low"}, result.Priority)) ||
		(result.Category != "" && !slices.Contains([]string{"backend", "software", "systems", "blockchain"}, result.Category)) ||
		(result.Source != "" && !identifier.MatchString(result.Source)) {
		return result, errors.New("invalid ranking filters")
	}
	if raw := query.Get("eligible"); raw != "" {
		if raw != "true" && raw != "false" {
			return result, errors.New("eligible must be true or false")
		}
		flag := raw == "true"
		result.Eligible = &flag
	}
	var err error
	if raw := query.Get("limit"); raw != "" {
		result.Limit, err = strconv.Atoi(raw)
		if err != nil || result.Limit < 1 || result.Limit > 200 {
			return result, errors.New("limit must be between 1 and 200")
		}
	}
	if raw := query.Get("offset"); raw != "" {
		result.Offset, err = strconv.Atoi(raw)
		if err != nil || result.Offset < 0 || result.Offset > 100000 {
			return result, errors.New("offset must be between 0 and 100000")
		}
	}
	return result, nil
}

func (service *Service) respond(w http.ResponseWriter, data any, err error) {
	switch {
	case err == nil:
		auth.WriteJSON(w, http.StatusOK, data)
	case errors.Is(err, ErrNotFound):
		auth.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	default:
		service.log.Error("job matching request failed", "error", err)
		auth.WriteError(w, http.StatusInternalServerError, "job matching request failed")
	}
}
