package events

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

const (
	ResumeRequested = "resume.generation_requested"
	ResumeGenerated = "resume.generated"
	ResumeFailed    = "resume.validation_failed"
	ResumeTemplate  = "v1"
)

type ResumeIdentity struct {
	ResumeID         string `json:"resume_id"`
	JobID            string `json:"job_id"`
	CandidateID      string `json:"candidate_id"`
	ProfileVersionID string `json:"profile_version_id"`
}

type Claim struct {
	Section    string `json:"section"`
	SourceType string `json:"evidence_source_type"`
	SourceID   string `json:"evidence_source_id"`
	Text       string `json:"claim_text"`
}

type ResumeRequest struct {
	ResumeIdentity
	JobTitle        string          `json:"job_title"`
	CompanyName     string          `json:"company_name"`
	TemplateVersion string          `json:"template_version"`
	Snapshot        json.RawMessage `json:"profile_snapshot"`
	Requirements    json.RawMessage `json:"job_requirements"`
	Evidence        []Claim         `json:"evidence"`
	CoverLetter     bool            `json:"include_cover_letter"`
}

type ValidationReport struct {
	PageCount   int     `json:"page_count"`
	MaxOverfull float64 `json:"overfull_hbox_max_pt"`
	Readable    bool    `json:"text_readable"`
	LinksValid  bool    `json:"links_valid"`
	Failure     string  `json:"failure_reason"`
}

type ResumeResult struct {
	ResumeIdentity
	Attempts    int              `json:"attempt_count"`
	Report      ValidationReport `json:"validation_report"`
	TexKey      string           `json:"tex_storage_key"`
	PDFKey      string           `json:"pdf_storage_key"`
	Model       string           `json:"generated_by_model"`
	Claims      []Claim          `json:"claims"`
	CoverLetter string           `json:"cover_letter"`
}

func (envelope Envelope) ResumeRequest() (ResumeRequest, error) {
	var result ResumeRequest
	if envelope.EventType != ResumeRequested {
		return result, errors.New("unexpected resume request type")
	}
	if err := decodeObject(envelope.Payload, &result, "resume_id", "job_id", "candidate_id", "profile_version_id", "job_title",
		"company_name", "template_version", "profile_snapshot", "job_requirements", "evidence", "include_cover_letter"); err != nil {
		return result, err
	}
	if !result.ResumeIdentity.valid(envelope.AggregateID) || result.TemplateVersion != ResumeTemplate ||
		!validText(result.JobTitle, 300, true) || !validText(result.CompanyName, 250, true) ||
		!object(result.Snapshot) || !object(result.Requirements) || !validClaims(result.Evidence, 300) {
		return result, errors.New("invalid resume generation payload")
	}
	return result, nil
}

func (envelope Envelope) ResumeResult() (ResumeResult, error) {
	var result ResumeResult
	keys := []string{"resume_id", "job_id", "candidate_id", "profile_version_id", "attempt_count", "validation_report"}
	switch envelope.EventType {
	case ResumeGenerated:
		keys = append(keys, "tex_storage_key", "pdf_storage_key", "generated_by_model", "claims", "cover_letter")
	case ResumeFailed:
	default:
		return result, errors.New("unexpected resume result")
	}
	if err := decodeObject(envelope.Payload, &result, keys...); err != nil {
		return result, err
	}
	var reportHolder struct {
		Report json.RawMessage `json:"validation_report"`
	}
	if err := json.Unmarshal(envelope.Payload, &reportHolder); err != nil {
		return result, err
	}
	if err := decodeObject(reportHolder.Report, &result.Report, "page_count", "overfull_hbox_max_pt",
		"text_readable", "links_valid", "failure_reason"); err != nil {
		return result, err
	}
	if !result.ResumeIdentity.valid(envelope.AggregateID) || result.Attempts < 1 || result.Attempts > 3 ||
		result.Report.PageCount < 0 || math.IsNaN(result.Report.MaxOverfull) || math.IsInf(result.Report.MaxOverfull, 0) ||
		result.Report.MaxOverfull < 0 || !validText(result.Report.Failure, 120, false) {
		return result, errors.New("invalid resume result payload")
	}
	if envelope.EventType == ResumeFailed {
		if result.Report.Failure == "" {
			return result, errors.New("resume failure omitted its reason")
		}
		return result, nil
	}
	if result.Report.PageCount != 1 || result.Report.MaxOverfull > 10 || !result.Report.Readable || !result.Report.LinksValid ||
		result.Report.Failure != "" || !validText(result.Model, 200, true) || !validText(result.CoverLetter, 15000, false) ||
		!validClaims(result.Claims, 35) || !validArtifactKeys(result.ResumeID, result.TexKey, result.PDFKey) {
		return result, errors.New("resume result did not satisfy its validation contract")
	}
	return result, nil
}

func (identity ResumeIdentity) valid(aggregate string) bool {
	return identity.ResumeID == aggregate && uuidFormat.MatchString(identity.ResumeID) && uuidFormat.MatchString(identity.CandidateID) &&
		uuidFormat.MatchString(identity.JobID) && uuidFormat.MatchString(identity.ProfileVersionID)
}

func validClaims(claims []Claim, maxCount int) bool {
	if len(claims) == 0 || len(claims) > maxCount {
		return false
	}
	seen := make(map[Claim]bool, len(claims))
	for _, claim := range claims {
		if seen[claim] || !uuidFormat.MatchString(claim.SourceID) || !validText(claim.Text, 5000, true) ||
			!slices.Contains([]string{"contact", "summary", "skills", "experience", "education", "projects", "achievements"}, claim.Section) ||
			!slices.Contains([]string{"candidate", "skill", "experience", "education", "project", "project_evidence", "achievement"}, claim.SourceType) {
			return false
		}
		seen[claim] = true
	}
	return true
}

func validArtifactKeys(resume, tex, pdf string) bool {
	prefix := "resumes/" + resume + "/"
	if !strings.HasPrefix(tex, prefix) || !strings.HasPrefix(pdf, prefix) {
		return false
	}
	folder, name, ok := strings.Cut(strings.TrimPrefix(tex, prefix), "/")
	return ok && uuidFormat.MatchString(folder) && name == "resume.tex" && pdf == prefix+folder+"/resume.pdf"
}

func object(raw json.RawMessage) bool {
	var value map[string]json.RawMessage
	return json.Unmarshal(raw, &value) == nil && value != nil
}
