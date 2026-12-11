package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"jobpilot/backend/internal/application"
	"jobpilot/backend/internal/candidate"
	"jobpilot/backend/internal/config"
	"jobpilot/backend/internal/discovery"
	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/matching"
	"jobpilot/backend/internal/notification"
	"jobpilot/backend/internal/operations"
	"jobpilot/backend/internal/platform/aiclient"
	"jobpilot/backend/internal/platform/auth"
	"jobpilot/backend/internal/platform/db"
	"jobpilot/backend/internal/platform/logger"
	"jobpilot/backend/internal/platform/storage"
	"jobpilot/backend/internal/resume"
)

func main() {
	log := logger.New(os.Stdout)
	if err := run(log); err != nil {
		log.Error("server stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	provider, err := notification.NewProvider(notification.EmailConfig{
		Provider: cfg.EmailProvider, From: cfg.EmailFrom, SMTPAddress: cfg.SMTPAddress,
		SMTPUsername: cfg.SMTPUsername, SMTPPassword: cfg.SMTPPassword, SMTPStartTLS: cfg.SMTPStartTLS,
		ResendKey: cfg.ResendKey, ResendURL: cfg.ResendURL,
	}, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := db.Connect(startup, cfg.DatabaseURL)
	if err != nil {
		return errors.New("PostgreSQL connection failed")
	}
	defer pool.Close()
	if err := db.Migrate(pool.Config().ConnConfig); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return errors.New("invalid Redis configuration")
	}
	redisOptions.ContextTimeoutEnabled = true
	cache := redis.NewClient(redisOptions)
	defer cache.Close()
	discoveryClient := discovery.NewPublicClient()
	defer discoveryClient.CloseIdleConnections()
	jobs, err := discovery.NewService(discovery.NewRepository(pool), discoveryClient, discovery.ProviderURLs{
		Greenhouse: cfg.GreenhouseURL, Lever: cfg.LeverURL, Ashby: cfg.AshbyURL,
	}, log)
	if err != nil {
		return err
	}
	if err := jobs.Seed(startup, cfg.EnableSeedSources); err != nil {
		return fmt.Errorf("initialize job source registry: %w", err)
	}
	go jobs.Schedule(ctx, cfg.DiscoveryPollInterval)
	documents, closeDocuments, err := openDocuments(startup, cfg)
	if err != nil {
		return fmt.Errorf("open document storage: %w", err)
	}
	defer closeDocuments()

	credentials := auth.New(cfg.AuthUsername, cfg.AuthPasswordHash, cfg.JWTSecret, cfg.JWTTTL)
	worker, err := aiclient.New(cfg.AIWorkerURL, cfg.AIWorkerToken, cfg.AIWorkerTimeout)
	if err != nil {
		return err
	}
	mux := routes(credentials, pool.Ping, func(ctx context.Context) error { return cache.Ping(ctx).Err() })
	candidate.NewService(candidate.NewRepository(pool), worker, documents).Register(mux, credentials, log)
	jobs.Register(mux, credentials)
	matches := matching.NewService(pool, cfg.ResumeMatchThreshold, log)
	resumes := resume.New(pool, documents, log)
	notices := notification.New(pool, provider, log)
	ops := operations.New(pool, cache, log)
	matches.SetMatchObserver(func(ctx context.Context, tx pgx.Tx, match matching.VerifiedMatch) error {
		if err := resumes.OnMatch(ctx, tx, match); err != nil {
			return err
		}
		return notices.OnMatch(ctx, tx, match)
	})
	resumes.SetReadyObserver(notices.OnReady)
	matches.Register(mux, credentials)
	resumes.Register(mux, credentials)
	application.New(pool).Register(mux, credentials, log)
	notices.Register(mux, credentials)
	ops.Register(mux, credentials)
	go notices.Run(ctx, cfg.NotificationInterval)
	go matches.RunBackfill(ctx)
	relay := events.NewRelay(pool, cache, log, cfg.OutboxPollInterval)
	relay.SetDeliveryObserver(resumes.OnPublish)
	go relay.Run(ctx)
	go events.RunResults(ctx, cache, log, func(ctx context.Context, envelope events.Envelope) error {
		switch envelope.EventType {
		case events.ResumeGenerated, events.ResumeFailed:
			return resumes.Handle(ctx, envelope)
		default:
			return matches.Handle(ctx, envelope)
		}
	})
	server := &http.Server{
		Addr: cfg.HTTPAddr, Handler: ops.Wrap(mux),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: cfg.AIWorkerTimeout + 15*time.Second, IdleTimeout: 60 * time.Second,
	}
	done := make(chan error, 1)
	go func() {
		log.Info("backend listening", "address", cfg.HTTPAddr)
		done <- server.ListenAndServe()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func openDocuments(ctx context.Context, cfg config.Config) (storage.DocumentStorage, func(), error) {
	if cfg.StorageBackend == "s3" {
		store, err := storage.NewS3(ctx, storage.S3Config{
			Endpoint: cfg.S3Endpoint, Bucket: cfg.S3Bucket, Region: cfg.S3Region, AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey, SessionToken: cfg.S3SessionToken, AllowHTTP: cfg.S3AllowHTTP,
		})
		if err != nil {
			return nil, nil, err
		}
		return store, func() {}, nil
	}
	store, err := storage.NewLocal(cfg.DocumentRoot)
	if err != nil {
		return nil, nil, err
	}
	return store, func() { _ = store.Close() }, nil
}

func routes(credentials *auth.Service, pingDB, pingRedis func(context.Context) error) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		auth.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if pingDB(ctx) != nil || pingRedis(ctx) != nil {
			auth.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		auth.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("POST /api/v1/auth/login", credentials.LoginHTTP)
	mux.Handle("GET /api/v1/auth/me", credentials.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.WriteJSON(w, http.StatusOK, map[string]string{"username": auth.Username(r.Context())})
	})))
	return mux
}
