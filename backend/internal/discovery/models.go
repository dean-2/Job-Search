package discovery

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

const (
	Greenhouse = "greenhouse"
	Lever      = "lever"
	Ashby      = "ashby"
	Career     = "career_page"
	Manual     = "manual"
)

var (
	ErrInvalidSource   = errors.New("invalid job source")
	ErrInvalidURL      = errors.New("job URL must come from an enabled, permitted source")
	ErrPostingNotFound = errors.New("job posting was not found")
	ErrAnalysisRetry   = errors.New("job must be available and have a terminal analysis failure")
	ErrNoSource        = errors.New("job source was not found")
	ErrDisabled        = errors.New("job source is disabled")
	slugFormat         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)
)

type Source struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"connector_type"`
	Slug         string     `json:"company_slug"`
	URL          string     `json:"base_url"`
	MaxRPM       int        `json:"rate_limit_rpm"`
	Enabled      bool       `json:"enabled"`
	LastPolledAt *time.Time `json:"last_polled_at"`
}

type SourceInput struct {
	Name    string `json:"name"`
	Type    string `json:"connector_type"`
	Slug    string `json:"company_slug"`
	URL     string `json:"base_url"`
	MaxRPM  int    `json:"rate_limit_rpm"`
	Enabled bool   `json:"enabled"`
}

func (source *SourceInput) validate() error {
	source.Name = strings.TrimSpace(source.Name)
	source.Slug = strings.ToLower(strings.TrimSpace(source.Slug))
	if source.Name == "" || len(source.Name) > 250 || !slugFormat.MatchString(source.Slug) ||
		source.MaxRPM < 1 || source.MaxRPM > 60 {
		return ErrInvalidSource
	}
	switch source.Type {
	case Greenhouse, Lever, Ashby:
		if source.URL != "" {
			return ErrInvalidSource
		}
	case Career:
		if _, err := publicURL(source.URL); err != nil {
			return ErrInvalidSource
		}
	default:
		return ErrInvalidSource
	}
	return nil
}

type Posting struct {
	ExternalID     string
	Title          string
	Company        string
	Location       string
	Remote         bool
	EmploymentType string
	Description    string
	URL            string
	PostedAt       *time.Time
}

type normalized struct {
	Posting
	SearchableDescription string
	CanonicalHash         string
	Category              string
	Eligible              bool
}

type PollResult struct {
	Fetched int `json:"jobs_fetched"`
	Created int `json:"jobs_created"`
	Updated int `json:"jobs_updated"`
}

type ManualResult struct {
	Job     json.RawMessage `json:"job"`
	Created bool            `json:"created"`
}
