package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

type identityKey struct{}

func Username(ctx context.Context) string {
	username, _ := ctx.Value(identityKey{}).(string)
	return username
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}

func (service *Service) LoginHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, "expected application/json")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid login request")
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) || input.Username == "" || input.Password == "" {
		WriteError(w, http.StatusBadRequest, "invalid login request")
		return
	}
	session, err := service.Login(input.Username, input.Password)
	if errors.Is(err, ErrCredentials) {
		WriteError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "could not issue session")
		return
	}
	WriteJSON(w, http.StatusOK, session)
}

func (service *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
		if found && strings.EqualFold(scheme, "Bearer") && len(r.Header.Values("Authorization")) == 1 {
			if username, err := service.Verify(token); err == nil {
				ctx := context.WithValue(r.Context(), identityKey{}, username)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		WriteError(w, http.StatusUnauthorized, "authentication required")
	})
}
