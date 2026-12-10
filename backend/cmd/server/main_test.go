package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"jobpilot/backend/internal/platform/auth"
)

func TestHTTP(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	credentials := auth.New("test-user", string(hash), []byte(strings.Repeat("s", 32)), time.Minute)
	ok := func(context.Context) error { return nil }
	unavailable := func(context.Context) error { return errors.New("dependency unavailable") }
	app := routes(credentials, ok, ok)

	var session auth.Session
	response := request(app, "POST", "/api/v1/auth/login", `{"username":"test-user","password":"test-password"}`, "")
	if response.Code != http.StatusOK {
		t.Fatalf("login returned %d: %s", response.Code, response.Body)
	}
	if err := json.NewDecoder(response.Body).Decode(&session); err != nil || session.AccessToken == "" {
		t.Fatalf("invalid session: %v", err)
	}

	for _, test := range []struct {
		name                      string
		handler                   http.Handler
		method, path, body, token string
		status                    int
	}{
		{"health", routes(credentials, unavailable, unavailable), "GET", "/health", "", "", 200},
		{"ready", app, "GET", "/ready", "", "", 200},
		{"database down", routes(credentials, unavailable, ok), "GET", "/ready", "", "", 503},
		{"redis down", routes(credentials, ok, unavailable), "GET", "/ready", "", "", 503},
		{"unauthenticated", app, "GET", "/api/v1/auth/me", "", "", 401},
		{"invalid token", app, "GET", "/api/v1/auth/me", "", "Bearer invalid", 401},
		{"valid token", app, "GET", "/api/v1/auth/me", "", "Bearer " + session.AccessToken, 200},
		{"wrong password", app, "POST", "/api/v1/auth/login", `{"username":"test-user","password":"wrong"}`, "", 401},
		{"unknown field", app, "POST", "/api/v1/auth/login", `{"username":"test-user","password":"test-password","role":"admin"}`, "", 400},
		{"trailing JSON", app, "POST", "/api/v1/auth/login", `{"username":"test-user","password":"test-password"} {}`, "", 400},
		{"oversized payload", app, "POST", "/api/v1/auth/login", strings.Repeat(" ", 4097) + "{}", "", 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := request(test.handler, test.method, test.path, test.body, test.token)
			if result.Code != test.status {
				t.Fatalf("got %d, want %d: %s", result.Code, test.status, result.Body)
			}
			if test.name == "valid token" && !strings.Contains(result.Body.String(), `"username":"test-user"`) {
				t.Fatal("protected route omitted the authenticated username")
			}
		})
	}
}

func request(handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}
