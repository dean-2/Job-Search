package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Requests            = "stream:ai:requests"
	Results             = "stream:ai:results"
	DeadLetters         = "stream:ai:dlq"
	JDAnalysisRequested = "jd.analysis_requested"
	maxEventBytes       = 1 << 20
)

var (
	uuidFormat = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	typeFormat = regexp.MustCompile(`^[a-z]+\.[a-z][a-z_]+$`)
)

type Envelope struct {
	EventID       string          `json:"event_id"`
	EventType     string          `json:"event_type"`
	AggregateID   string          `json:"aggregate_id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	SchemaVersion int             `json:"schema_version"`
	CorrelationID string          `json:"correlation_id"`
	Payload       json.RawMessage `json:"payload"`
}

type JDRequest struct {
	JobID          string `json:"job_id"`
	Title          string `json:"title"`
	CompanyName    string `json:"company_name"`
	Location       string `json:"location"`
	IsRemote       bool   `json:"is_remote"`
	EmploymentType string `json:"employment_type"`
	Description    string `json:"description"`
	SourceURL      string `json:"source_url"`
}

func Decode(data string) (Envelope, error) {
	var envelope Envelope
	if len(data) > maxEventBytes || !utf8.ValidString(data) {
		return envelope, errors.New("invalid event encoding")
	}
	if err := decodeObject([]byte(data), &envelope,
		"event_id", "event_type", "aggregate_id", "occurred_at", "schema_version", "correlation_id", "payload"); err != nil {
		return Envelope{}, err
	}
	return envelope, envelope.Validate()
}

func (envelope Envelope) Validate() error {
	if !uuidFormat.MatchString(envelope.EventID) || !uuidFormat.MatchString(envelope.AggregateID) ||
		!uuidFormat.MatchString(envelope.CorrelationID) || !typeFormat.MatchString(envelope.EventType) ||
		envelope.SchemaVersion != 1 || envelope.OccurredAt.IsZero() || envelope.OccurredAt.Location() != time.UTC {
		return errors.New("invalid event envelope")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil || payload == nil {
		return errors.New("event payload must be an object")
	}
	if envelope.EventType == JDAnalysisRequested {
		_, err := envelope.JDRequest()
		return err
	}
	if envelope.EventType == JDAnalyzed || envelope.EventType == JDAnalysisFailed {
		_, err := envelope.JDResult()
		return err
	}
	if envelope.EventType == ResumeRequested {
		_, err := envelope.ResumeRequest()
		return err
	}
	if envelope.EventType == ResumeGenerated || envelope.EventType == ResumeFailed {
		_, err := envelope.ResumeResult()
		return err
	}
	return nil
}

func (envelope Envelope) JDRequest() (JDRequest, error) {
	var request JDRequest
	if envelope.EventType != JDAnalysisRequested {
		return request, errors.New("unexpected event type")
	}
	if err := decodeObject(envelope.Payload, &request, "job_id", "title", "company_name", "location",
		"is_remote", "employment_type", "description", "source_url"); err != nil {
		return request, err
	}
	link, err := url.Parse(request.SourceURL)
	if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil ||
		request.JobID != envelope.AggregateID || !validText(request.Title, 300, true) ||
		!validText(request.CompanyName, 250, true) || !validText(request.Location, 350, false) ||
		!validText(request.EmploymentType, 100, false) || !validText(request.Description, 50000, true) ||
		!validText(request.SourceURL, 2048, true) {
		return request, errors.New("invalid JD analysis request payload")
	}
	return request, nil
}

func validText(value string, limit int, required bool) bool {
	return utf8.RuneCountInString(value) <= limit && !strings.ContainsRune(value, 0) && (!required || strings.TrimSpace(value) != "")
}

func decodeObject(data []byte, dest any, required ...string) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil || len(keys) != len(required) {
		return errors.New("unexpected event fields")
	}
	for _, name := range required {
		field := keys[name]
		if len(field) == 0 || bytes.Equal(field, []byte("null")) {
			return errors.New("missing event field")
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return errors.New("invalid event field type")
	}
	if !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return errors.New("invalid event JSON")
	}
	return nil
}
