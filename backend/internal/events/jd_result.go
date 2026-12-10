package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
)

const (
	JDAnalyzed          = "jd.analyzed"
	JDAnalysisFailed    = "jd.analysis_failed"
	EmbeddingDimensions = 128
)

type Requirements struct {
	MandatorySkills  []string  `json:"mandatory_skills"`
	PreferredSkills  []string  `json:"preferred_skills"`
	MinYears         *float64  `json:"min_experience_years"`
	MaxYears         *float64  `json:"max_experience_years"`
	Fresher          bool      `json:"eligible_for_fresher"`
	Internship       bool      `json:"eligible_for_internship"`
	StudentOnly      bool      `json:"student_only"`
	EmploymentKind   string    `json:"employment_kind"`
	Location         string    `json:"location_eligibility"`
	RoleCategory     string    `json:"role_category"`
	Responsibilities []string  `json:"responsibilities"`
	Blockers         []string  `json:"eligibility_blockers"`
	Embedding        []float64 `json:"embedding"`
}

type JDResult struct {
	JobID        string
	Model        string
	Requirements Requirements
	Failure      string
}

func (envelope Envelope) JDResult() (JDResult, error) {
	var result JDResult
	switch envelope.EventType {
	case JDAnalyzed:
		var payload struct {
			JobID        string          `json:"job_id"`
			Model        string          `json:"model"`
			Requirements json.RawMessage `json:"requirements"`
		}
		if err := decodeObject(envelope.Payload, &payload, "job_id", "model", "requirements"); err != nil {
			return result, err
		}
		if !validText(payload.Model, 200, true) {
			return result, errors.New("invalid extraction model")
		}
		requirements, err := decodeRequirements(payload.Requirements)
		if err != nil {
			return result, err
		}
		result = JDResult{JobID: payload.JobID, Model: payload.Model, Requirements: requirements}
	case JDAnalysisFailed:
		var payload struct {
			JobID  string `json:"job_id"`
			Reason string `json:"reason"`
		}
		if err := decodeObject(envelope.Payload, &payload, "job_id", "reason"); err != nil {
			return result, err
		}
		if payload.Reason != "extraction_failed" {
			return result, errors.New("invalid extraction failure reason")
		}
		result = JDResult{JobID: payload.JobID, Failure: payload.Reason}
	default:
		return result, errors.New("unexpected JD result type")
	}
	if result.JobID != envelope.AggregateID {
		return result, errors.New("JD result job ID does not match its aggregate")
	}
	return result, nil
}

func decodeRequirements(raw []byte) (Requirements, error) {
	var result Requirements
	fields := []string{"mandatory_skills", "preferred_skills", "min_experience_years", "max_experience_years",
		"eligible_for_fresher", "eligible_for_internship", "student_only", "employment_kind", "location_eligibility",
		"role_category", "responsibilities", "eligibility_blockers", "embedding"}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil || len(shape) != len(fields) {
		return result, errors.New("invalid extracted requirements fields")
	}
	for _, field := range fields {
		if field == "min_experience_years" || field == "max_experience_years" {
			if len(shape[field]) == 0 {
				return result, errors.New("missing experience field")
			}
			continue
		}
		if len(shape[field]) == 0 || bytes.Equal(shape[field], []byte("null")) {
			return result, errors.New("missing extracted requirement")
		}
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return result, errors.New("invalid extracted requirement type")
	}
	if !validYears(result.MinYears) || !validYears(result.MaxYears) ||
		(result.MinYears != nil && result.MaxYears != nil && *result.MaxYears < *result.MinYears) ||
		!slices.Contains([]string{"internship", "full_time", "other", "unknown"}, result.EmploymentKind) ||
		!slices.Contains([]string{"india", "global_remote", "ineligible", "unknown"}, result.Location) ||
		!slices.Contains([]string{"backend", "software", "systems", "blockchain", "other"}, result.RoleCategory) ||
		!validStrings(result.MandatorySkills, 80, 120) || !validStrings(result.PreferredSkills, 80, 120) ||
		!validStrings(result.Responsibilities, 50, 1000) || !validStrings(result.Blockers, 30, 500) ||
		len(result.Embedding) != EmbeddingDimensions {
		return result, errors.New("invalid extracted requirement value")
	}
	var rawEmbedding []json.RawMessage
	if err := json.Unmarshal(shape["embedding"], &rawEmbedding); err != nil {
		return result, errors.New("invalid embedding values")
	}
	for i, value := range result.Embedding {
		if bytes.Equal(rawEmbedding[i], []byte("null")) || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100000 {
			return result, errors.New("invalid embedding value")
		}
	}
	return result, nil
}

func validYears(value *float64) bool {
	return value == nil || (!math.IsNaN(*value) && *value >= 0 && *value <= 60)
}

func validStrings(values []string, count, length int) bool {
	if values == nil || len(values) > count {
		return false
	}
	for _, value := range values {
		if !validText(value, length, true) {
			return false
		}
	}
	return true
}
