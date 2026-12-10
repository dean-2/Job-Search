package aiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"
)

const (
	PDF              = "application/pdf"
	DOCX             = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	MaxDocumentBytes = 5 << 20
	maxResponseBytes = 1 << 20
)

var ErrInvalidDocument = errors.New("worker could not extract text from the document")

type Client struct {
	endpoint string
	token    string
	client   *http.Client
}

func New(baseURL, token string, timeout time.Duration) (*Client, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" ||
		(base.Scheme != "http" && base.Scheme != "https") || len(token) < 32 || timeout <= 0 {
		return nil, errors.New("invalid AI worker client configuration")
	}
	for _, char := range token {
		if char < 33 || char > 126 {
			return nil, errors.New("AI worker token must contain printable ASCII")
		}
	}
	return &Client{
		endpoint: base.JoinPath("internal", "v1", "parse-resume").String(),
		token:    token,
		client: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

func (client *Client) ParseResume(ctx context.Context, mediaType string, contents []byte) (ParseResponse, error) {
	var empty ParseResponse
	if len(contents) == 0 || len(contents) > MaxDocumentBytes || (mediaType != PDF && mediaType != DOCX) {
		return empty, ErrInvalidDocument
	}
	data, err := json.Marshal(ParseRequest{MediaType: mediaType, ContentBase64: contents})
	if err != nil {
		return empty, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, bytes.NewReader(data))
	if err != nil {
		return empty, errors.New("failed to create resume request")
	}
	req.Header.Set("Authorization", "Bearer "+client.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.client.Do(req)
	if err != nil {
		return empty, fmt.Errorf("resume worker request: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnprocessableEntity:
		return empty, ErrInvalidDocument
	default:
		return empty, fmt.Errorf("resume worker returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes || !utf8.Valid(body) {
		return empty, errors.New("invalid resume worker response")
	}
	result, err := decodeResponse(body)
	if err != nil {
		return empty, fmt.Errorf("invalid resume worker response: %w", err)
	}
	return result, nil
}
