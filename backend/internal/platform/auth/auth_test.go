package auth

import (
	"bytes"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerifyRejectsInvalidClaimsAndSignatures(t *testing.T) {
	secret := bytes.Repeat([]byte("s"), 32)
	service := New("operator", "", secret, time.Minute)
	expires := jwt.NewNumericDate(time.Now().Add(time.Hour))
	for _, test := range []struct {
		name   string
		method jwt.SigningMethod
		key    []byte
		claims jwt.RegisteredClaims
	}{
		{"wrong algorithm", jwt.SigningMethodHS384, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "operator", ExpiresAt: expires}},
		{"wrong secret", jwt.SigningMethodHS256, bytes.Repeat([]byte("x"), 32), jwt.RegisteredClaims{Issuer: issuer, Subject: "operator", ExpiresAt: expires}},
		{"wrong issuer", jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: "other", Subject: "operator", ExpiresAt: expires}},
		{"wrong subject", jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "other", ExpiresAt: expires}},
		{"missing expiry", jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "operator"}},
		{"expired", jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "operator", ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))}},
	} {
		t.Run(test.name, func(t *testing.T) {
			credential, err := jwt.NewWithClaims(test.method, test.claims).SignedString(test.key)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.Verify(credential); err == nil {
				t.Fatal("invalid credential was accepted")
			}
		})
	}
}
