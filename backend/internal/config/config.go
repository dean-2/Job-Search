package config

import (
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

type Config struct {
	HTTPAddr              string
	DatabaseURL           string
	RedisURL              string
	DocumentRoot          string
	StorageBackend        string
	S3Endpoint            string
	S3Bucket              string
	S3Region              string
	S3AccessKey           string
	S3SecretKey           string
	S3SessionToken        string
	S3AllowHTTP           bool
	AuthUsername          string
	AuthPasswordHash      string
	JWTSecret             []byte
	JWTTTL                time.Duration
	AIWorkerURL           string
	AIWorkerToken         string
	AIWorkerTimeout       time.Duration
	GreenhouseURL         string
	LeverURL              string
	AshbyURL              string
	DiscoveryPollInterval time.Duration
	OutboxPollInterval    time.Duration
	EnableSeedSources     bool
	ResumeMatchThreshold  float64
	NotificationInterval  time.Duration
	EmailProvider         string
	EmailFrom             string
	SMTPAddress           string
	SMTPUsername          string
	SMTPPassword          string
	SMTPStartTLS          bool
	ResendKey             string
	ResendURL             string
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
		StorageBackend:   setting(get, "STORAGE_BACKEND", "local"),
		S3Endpoint:       get("S3_ENDPOINT"),
		S3Bucket:         get("S3_BUCKET"),
		S3Region:         setting(get, "S3_REGION", "us-east-1"),
		S3AccessKey:      get("S3_ACCESS_KEY"),
		S3SecretKey:      get("S3_SECRET_KEY"),
		S3SessionToken:   get("S3_SESSION_TOKEN"),
		AuthUsername:     get("AUTH_USERNAME"),
		AuthPasswordHash: get("AUTH_PASSWORD_HASH"),
		JWTSecret:        []byte(get("AUTH_JWT_SECRET")),
		JWTTTL:           30 * time.Minute,
		AIWorkerURL:      get("AI_WORKER_URL"),
		AIWorkerToken:    get("AI_WORKER_INTERNAL_TOKEN"),
		AIWorkerTimeout:  30 * time.Second,
		GreenhouseURL:    setting(get, "GREENHOUSE_API_URL", "https://boards-api.greenhouse.io/v1/boards"),
		LeverURL:         setting(get, "LEVER_API_URL", "https://api.lever.co/v0/postings"),
		AshbyURL:         setting(get, "ASHBY_API_URL", "https://api.ashbyhq.com/posting-api/job-board"),
		EmailProvider:    setting(get, "NOTIFICATION_EMAIL_PROVIDER", "console"),
		EmailFrom:        get("NOTIFICATION_EMAIL_FROM"),
		SMTPAddress:      get("SMTP_ADDRESS"),
		SMTPUsername:     get("SMTP_USERNAME"),
		SMTPPassword:     get("SMTP_PASSWORD"),
		ResendKey:        get("RESEND_API_KEY"),
		ResendURL:        setting(get, "RESEND_API_URL", "https://api.resend.com/emails"),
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
	if cfg.StorageBackend != "local" && cfg.StorageBackend != "s3" {
		return Config{}, errors.New("STORAGE_BACKEND must be local or s3")
	}
	if cfg.StorageBackend == "local" && strings.TrimSpace(cfg.DocumentRoot) == "" {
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
	cfg.DiscoveryPollInterval, err = duration(get, "DISCOVERY_POLL_INTERVAL", 15*time.Minute, time.Second)
	if err != nil {
		return Config{}, err
	}
	cfg.OutboxPollInterval, err = duration(get, "OUTBOX_POLL_INTERVAL", 400*time.Millisecond, 10*time.Millisecond)
	if err != nil {
		return Config{}, err
	}
	cfg.EnableSeedSources, err = strconv.ParseBool(setting(get, "DISCOVERY_ENABLE_SEEDS", "false"))
	if err != nil {
		return Config{}, errors.New("DISCOVERY_ENABLE_SEEDS must be a boolean")
	}
	cfg.ResumeMatchThreshold, err = strconv.ParseFloat(setting(get, "RESUME_MATCH_THRESHOLD", "70"), 64)
	if err != nil || math.IsNaN(cfg.ResumeMatchThreshold) || cfg.ResumeMatchThreshold < 0 || cfg.ResumeMatchThreshold > 100 {
		return Config{}, errors.New("RESUME_MATCH_THRESHOLD must be between 0 and 100")
	}
	cfg.NotificationInterval, err = duration(get, "NOTIFICATION_INTERVAL", 5*time.Second, 100*time.Millisecond)
	if err != nil {
		return Config{}, err
	}
	cfg.SMTPStartTLS, err = strconv.ParseBool(setting(get, "SMTP_STARTTLS", "true"))
	if err != nil {
		return Config{}, errors.New("SMTP_STARTTLS must be a boolean")
	}
	cfg.S3AllowHTTP, err = strconv.ParseBool(setting(get, "S3_ALLOW_HTTP", "false"))
	if err != nil {
		return Config{}, errors.New("S3_ALLOW_HTTP must be a boolean")
	}
	return cfg, nil
}

func setting(get func(string) string, name, fallback string) string {
	if value := get(name); value != "" {
		return value
	}
	return fallback
}

func duration(get func(string) string, name string, fallback, minimum time.Duration) (time.Duration, error) {
	value := setting(get, name, fallback.String())
	interval, err := time.ParseDuration(value)
	if err != nil || interval < minimum {
		return 0, fmt.Errorf("%s must be a duration of at least %s", name, minimum)
	}
	return interval, nil
}
