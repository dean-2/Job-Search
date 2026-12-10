package candidate

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"

	"jobpilot/backend/internal/platform/aiclient"
)

type educationDraft struct {
	aiclient.Education
	SortOrder int `json:"sort_order"`
}

type skillDraft struct {
	aiclient.Skill
	CanonicalName string `json:"canonical_name"`
}

type experienceDraft struct {
	aiclient.Experience
	SortOrder int `json:"sort_order"`
}

type projectDraft struct {
	Title        string         `json:"title"`
	Tagline      string         `json:"tagline"`
	RepoURL      string         `json:"repo_url"`
	LiveURL      string         `json:"live_url"`
	StartDate    *aiclient.Date `json:"start_date"`
	EndDate      *aiclient.Date `json:"end_date"`
	Technologies []string       `json:"technologies"`
	Summary      string         `json:"summary"`
	SortOrder    int            `json:"sort_order"`
}

type evidenceDraft struct {
	aiclient.Evidence
	SourceRef string `json:"source_ref"`
	Verified  bool   `json:"verified"`
}

type achievementDraft struct {
	aiclient.Achievement
	SortOrder int `json:"sort_order"`
}

type draftValue interface {
	normalize() error
}

func normalizeJSON[T any, P interface {
	*T
	draftValue
}](raw json.RawMessage) ([]byte, error) {
	var data T
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if len(raw) == 0 || raw[0] != '{' {
		return nil, ErrInvalidDraft
	}
	if err := dec.Decode(&data); err != nil {
		return nil, ErrInvalidDraft
	}
	return encodeDraft(P(&data))
}

func encodeDraft(data draftValue) ([]byte, error) {
	if err := data.normalize(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalidDraft, err)
	}
	return json.Marshal(data)
}

type candidateDraft struct{ aiclient.Candidate }

func (draft *candidateDraft) normalize() error {
	draft.FullName = strings.TrimSpace(draft.FullName)
	draft.Email = strings.TrimSpace(draft.Email)
	draft.Links = list(draft.Links)
	draft.TargetRoles = list(draft.TargetRoles)
	for _, link := range draft.Links {
		if !validLink(link) {
			return errors.New("profile links must be HTTP(S) URLs")
		}
	}
	return checkFields(draft.FullName, draft.Email, draft.Phone, draft.Location, draft.Summary)
}

func (draft *educationDraft) normalize() error {
	draft.Institution = strings.TrimSpace(draft.Institution)
	if draft.Institution == "" {
		return errors.New("institution is required")
	}
	draft.Highlights = list(draft.Highlights)
	return checkFields(draft.Institution, draft.Degree, draft.FieldOfStudy, draft.GPA)
}

func (draft *skillDraft) normalize() error {
	draft.Name = strings.TrimSpace(draft.Name)
	if draft.Name == "" {
		return errors.New("skill name is required")
	}
	draft.CanonicalName = strings.ToLower(strings.Join(strings.Fields(draft.Name), " "))
	return checkFields(draft.Name, draft.Category, draft.Proficiency)
}

func (draft *experienceDraft) normalize() error {
	draft.Role = strings.TrimSpace(draft.Role)
	draft.Organization = strings.TrimSpace(draft.Organization)
	if draft.Role == "" || draft.Organization == "" {
		return errors.New("role and organization are required")
	}
	draft.Highlights = list(draft.Highlights)
	draft.Technologies = list(draft.Technologies)
	return checkFields(draft.Organization, draft.Role, draft.Location, draft.EmploymentType)
}

func (draft *projectDraft) normalize() error {
	draft.Title = strings.TrimSpace(draft.Title)
	if draft.Title == "" {
		return errors.New("project title is required")
	}
	if !validLink(draft.RepoURL) || !validLink(draft.LiveURL) {
		return errors.New("project links must be HTTP(S) URLs")
	}
	draft.Technologies = list(draft.Technologies)
	return checkFields(draft.Title, draft.Tagline, draft.Summary)
}

func (draft *evidenceDraft) normalize() error {
	draft.ClaimText = strings.TrimSpace(draft.ClaimText)
	if draft.ClaimText == "" {
		return errors.New("evidence claim is required")
	}
	return checkFields(draft.ClaimText, draft.MetricValue, draft.EvidenceType, draft.SourceRef)
}

func (draft *achievementDraft) normalize() error {
	draft.Title = strings.TrimSpace(draft.Title)
	if draft.Title == "" {
		return errors.New("achievement title is required")
	}
	if !validLink(draft.ProofURL) {
		return errors.New("proof link must be an HTTP(S) URL")
	}
	return checkFields(draft.Title, draft.Issuer, draft.Description)
}

func validLink(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") &&
		parsed.Hostname() != "" && parsed.User == nil && !strings.ContainsAny(value, "\\ \r\n\t")
}

func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func checkFields(values ...string) error {
	for _, value := range values {
		if len(value) > 20_000 || strings.ContainsRune(value, 0) {
			return errors.New("invalid text field")
		}
	}
	return nil
}

func validEmail(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && address.Name == ""
}
