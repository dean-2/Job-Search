package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

type Config struct {
	HTTPAddr         string
	DatabaseURL      string
	RedisURL         string
	DocumentRoot     string
	AuthUsername     string
	AuthPasswordHash string
	JWTSecret        []byte
	JWTTTL           time.Duration
	AIWorkerURL      string
	AIWorkerToken    string
	AIWorkerTimeout  time.Duration
}

func Load() (Config, error) {
	return load(os.Getenv)
}

func load(get func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:         get("HTTP_ADDR"),
		DatabaseURL:      get("DATABASE_URL"),
		RedisURL:         get("REDIS_URL"),
		DocumentRoot:     get("DOCUMENT_ROOT"),
		AuthUsername:     get("AUTH_USERNAME"),
		AuthPasswordHash: get("AUTH_PASSWORD_HASH"),
		JWTSecret:        []byte(get("AUTH_JWT_SECRET")),
		JWTTTL:           30 * time.Minute,
		AIWorkerURL:      get("AI_WORKER_URL"),
		AIWorkerToken:    get("AI_WORKER_INTERNAL_TOKEN"),
		AIWorkerTimeout:  30 * time.Second,
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = "127.0.0.1:8080"
	}
	if _, port, err := net.SplitHostPort(cfg.HTTPAddr); err != nil || port == "" {
		return Config{}, errors.New("HTTP_ADDR must contain a valid host and port")
	}
	// With an empty DSN, pgx reads the standard PG* environment variables.
	if cfg.DatabaseURL == "" && (get("PGHOST") == "" || get("PGUSER") == "" || get("PGDATABASE") == "") {
		return Config{}, errors.New("set DATABASE_URL or PGHOST, PGUSER, and PGDATABASE")
	}
	if _, err := pgx.ParseConfig(cfg.DatabaseURL); err != nil {
		return Config{}, errors.New("invalid PostgreSQL configuration")
	}
	if _, err := redis.ParseURL(cfg.RedisURL); err != nil {
		return Config{}, errors.New("REDIS_URL must be a Redis URL")
	}
	if strings.TrimSpace(cfg.DocumentRoot) == "" {
		return Config{}, errors.New("DOCUMENT_ROOT is required")
	}
	if strings.TrimSpace(cfg.AuthUsername) == "" {
		return Config{}, errors.New("AUTH_USERNAME is required")
	}
	cost, err := bcrypt.Cost([]byte(cfg.AuthPasswordHash))
	if err != nil || cost < bcrypt.DefaultCost {
		return Config{}, errors.New("AUTH_PASSWORD_HASH must be a bcrypt hash with cost 10 or higher")
	}
	if len(cfg.JWTSecret) < 32 {
		return Config{}, errors.New("AUTH_JWT_SECRET must be at least 32 bytes")
	}
	if value := get("AI_WORKER_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout < time.Second || timeout > 120*time.Second {
			return Config{}, errors.New("AI_WORKER_TIMEOUT must be a duration from 1s to 120s")
		}
		cfg.AIWorkerTimeout = timeout
	}
	if value := get("JWT_TTL"); value != "" {
		ttl, err := time.ParseDuration(value)
		if err != nil || ttl < time.Second || ttl > 24*time.Hour {
			return Config{}, fmt.Errorf("JWT_TTL must be a duration from 1s to 24h")
		}
		cfg.JWTTTL = ttl
	}
	return cfg, nil
}
