package aiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseResumeHTTP(t *testing.T) {
	secret := strings.Repeat("s", 32)
	const valid = `{"candidate":{"full_name":"Example","email":"","phone":"","location":"","links":[],"summary":"","target_roles":[]},"education":[],"skills":[],"experiences":[],"projects":[],"achievements":[]}`
	for _, test := range []struct {
		name    string
		status  int
		body    string
		timeout bool
	}{
		{"valid", 200, valid, false},
		{"invalid document", 422, "", false},
		{"worker failure", 503, "", false},
		{"unknown fields", 200, strings.Replace(valid, `"education":[]`, `"education":[],"verified":true`, 1), false},
		{"missing field", 200, strings.Replace(valid, `"education":[],`, "", 1), false},
		{"null array", 200, strings.Replace(valid, `"education":[]`, `"education":null`, 1), false},
		{"deadline", 200, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/internal/v1/parse-resume" || r.Method != http.MethodPost ||
					r.Header.Get("Authorization") != "Bearer "+secret {
					t.Error("incorrect worker request")
				}
				var body ParseRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || string(body.ContentBase64) != "%PDF-example" || body.MediaType != PDF {
					t.Error("incorrect worker request payload")
				}
				if test.timeout {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer remote.Close()
			timeout := time.Second
			if test.timeout {
				timeout = 100 * time.Millisecond
			}
			client, err := New(remote.URL, secret, timeout)
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.ParseResume(context.Background(), PDF, []byte("%PDF-example"))
			switch test.name {
			case "valid":
				if err != nil || result.Candidate.FullName != "Example" {
					t.Fatalf("valid output was rejected: %v", err)
				}
			case "invalid document":
				if !errors.Is(err, ErrInvalidDocument) {
					t.Fatalf("expected invalid document: %v", err)
				}
			case "deadline":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected HTTP timeout: %v", err)
				}
			default:
				if err == nil {
					t.Fatal("accepted invalid response")
				}
			}
		})
	}
}
