package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const issuer = "jobpilot"

var ErrCredentials = errors.New("invalid credentials")

type Service struct {
	username     string
	passwordHash []byte
	secret       []byte
	ttl          time.Duration
}

type Session struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

func New(username, passwordHash string, secret []byte, ttl time.Duration) *Service {
	return &Service{
		username: username, passwordHash: []byte(passwordHash), secret: append([]byte(nil), secret...), ttl: ttl,
	}
}

func (service *Service) Login(username, password string) (Session, error) {
	if len(password) == 0 || len(password) > 72 {
		return Session{}, ErrCredentials
	}
	expected := sha256.Sum256([]byte(service.username))
	provided := sha256.Sum256([]byte(username))
	validPassword := bcrypt.CompareHashAndPassword(service.passwordHash, []byte(password)) == nil
	if subtle.ConstantTimeCompare(provided[:], expected[:]) != 1 || !validPassword {
		return Session{}, ErrCredentials
	}
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject: service.username, Issuer: issuer,
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(service.ttl)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(service.secret)
	return Session{AccessToken: token, TokenType: "Bearer", ExpiresIn: int64(service.ttl / time.Second)}, err
}

func (service *Service) Verify(token string) (string, error) {
	claims := new(jwt.RegisteredClaims)
	_, err := jwt.ParseWithClaims(token, claims, func(_ *jwt.Token) (any, error) {
		return service.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithSubject(service.username), jwt.WithExpirationRequired())
	if err != nil {
		return "", err
	}
	return claims.Subject, nil
}
