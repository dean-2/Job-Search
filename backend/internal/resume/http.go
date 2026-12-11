package resume

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"

	"jobpilot/backend/internal/platform/auth"
)

var uuid = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service) {
	register := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, credentials.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if value := r.PathValue("id"); value != "" && !uuid.MatchString(value) {
				auth.WriteError(w, http.StatusBadRequest, "invalid resume ID")
				return
			}
			handler(w, r)
		})))
	}
	register("POST /api/v1/resumes", service.requestHTTP)
	register("GET /api/v1/resumes", service.list)
	register("GET /api/v1/resumes/{id}", service.detail)
	register("PUT /api/v1/resumes/{id}/review", service.review)
	register("GET /api/v1/resumes/{id}/pdf", service.download("pdf_storage_key", "application/pdf", "resume.pdf"))
	register("GET /api/v1/resumes/{id}/tex", service.download("tex_storage_key", "application/x-tex", "resume.tex"))
}

func (service *Service) requestHTTP(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		auth.WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return
	}
	var input struct {
		Candidate string `json:"candidate_id"`
		Profile   string `json:"profile_version_id"`
		Job       string `json:"job_id"`
		Cover     bool   `json:"cover_letter"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid resume generation request")
		return
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) || !uuid.MatchString(input.Candidate) ||
		!uuid.MatchString(input.Job) || (input.Profile != "" && !uuid.MatchString(input.Profile)) {
		auth.WriteError(w, http.StatusBadRequest, "invalid resume generation request")
		return
	}
	result, err := service.Request(r.Context(), input.Candidate, input.Profile, input.Job, input.Cover)
	service.respond(w, result, err, http.StatusAccepted)
}

func (service *Service) list(w http.ResponseWriter, r *http.Request) {
	candidate, job := r.URL.Query().Get("candidate_id"), r.URL.Query().Get("job_id")
	if (candidate != "" && !uuid.MatchString(candidate)) || (job != "" && !uuid.MatchString(job)) {
		auth.WriteError(w, http.StatusBadRequest, "invalid resume filter")
		return
	}
	var value json.RawMessage
	err := service.pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY r.created_at DESC,r.id),'[]')
  FROM (SELECT r.*,j.title AS job_title,j.company_name FROM resumes r JOIN jobs j ON r.job_id=j.id
   WHERE ($1='' OR r.candidate_id=NULLIF($1,'')::uuid)
   AND ($2='' OR r.job_id=NULLIF($2,'')::uuid) ORDER BY r.created_at DESC,r.id LIMIT 200) r`, candidate, job).Scan(&value)
	service.respond(w, value, err, http.StatusOK)
}

func (service *Service) detail(w http.ResponseWriter, r *http.Request) {
	var value json.RawMessage
	err := service.pool.QueryRow(r.Context(), `SELECT to_jsonb(r) || jsonb_build_object('job_title',j.title,'company_name',j.company_name,
   'claims', (SELECT coalesce(jsonb_agg(to_jsonb(c) ORDER BY c.section,c.id),'[]') FROM resume_claims c WHERE c.resume_id=r.id),
   'cover_letter', (SELECT to_jsonb(l) FROM cover_letters l WHERE l.resume_id=r.id))
   FROM resumes r JOIN jobs j ON r.job_id=j.id WHERE r.id=$1`, r.PathValue("id")).Scan(&value)
	service.respond(w, value, missing(err), http.StatusOK)
}

func (service *Service) review(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		auth.WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return
	}
	var request struct {
		Status string `json:"status"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) ||
		(request.Status != "approved" && request.Status != "rejected") {
		auth.WriteError(w, http.StatusBadRequest, "review status must be approved or rejected")
		return
	}
	value, err := service.Review(r.Context(), r.PathValue("id"), request.Status)
	service.respond(w, value, err, http.StatusOK)
}

func (service *Service) download(column, mediaType, filename string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var key *string
		var status string
		err := service.pool.QueryRow(r.Context(), "SELECT status,"+column+" FROM resumes WHERE id=$1", r.PathValue("id")).Scan(&status, &key)
		if err != nil {
			service.respond(w, nil, missing(err), http.StatusOK)
			return
		}
		if status != "ready" || key == nil {
			service.respond(w, nil, ErrNotReady, http.StatusOK)
			return
		}
		file, err := service.documents.Open(*key)
		if err != nil {
			service.respond(w, nil, err, http.StatusOK)
			return
		}
		defer file.Close()
		disposition := "attachment"
		if mediaType == "application/pdf" && r.URL.Query().Get("inline") == "1" {
			disposition = "inline"
		}
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err := io.Copy(w, file); err != nil {
			service.log.Warn("resume download interrupted", "error", err)
		}
	}
}

func (service *Service) respond(w http.ResponseWriter, value any, err error, success int) {
	switch {
	case err == nil:
		auth.WriteJSON(w, success, value)
	case errors.Is(err, ErrNotFound):
		auth.WriteError(w, http.StatusNotFound, ErrNotFound.Error())
	case errors.Is(err, ErrNotReady):
		auth.WriteError(w, http.StatusConflict, ErrNotReady.Error())
	default:
		service.log.Error("resume request failed", "error", err)
		auth.WriteError(w, http.StatusInternalServerError, "resume request failed")
	}
}
