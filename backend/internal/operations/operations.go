package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/platform/auth"
)

type Service struct {
	pool     *pgxpool.Pool
	cache    *redis.Client
	log      *slog.Logger
	requests atomic.Uint64
}

func New(pool *pgxpool.Pool, cache *redis.Client, log *slog.Logger) *Service {
	return &Service{pool: pool, cache: cache, log: log}
}

func (service *Service) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.requests.Add(1)
		next.ServeHTTP(w, r)
	})
}

func (service *Service) Register(mux *http.ServeMux, credentials *auth.Service) {
	mux.Handle("GET /api/v1/ops/sources", credentials.Require(http.HandlerFunc(service.sources)))
	mux.Handle("GET /api/v1/ops/outbox", credentials.Require(http.HandlerFunc(service.outbox)))
	mux.Handle("GET /api/v1/ops/dlq", credentials.Require(http.HandlerFunc(service.deadLetters)))
	mux.Handle("GET /api/v1/ops/usage", credentials.Require(http.HandlerFunc(service.usage)))
	mux.Handle("POST /api/v1/ops/dlq/{id}/replay", credentials.Require(http.HandlerFunc(service.replay)))
	mux.HandleFunc("GET /metrics", service.metrics)
}

func (service *Service) sources(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	err := service.pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(view ORDER BY name,id),'[]') FROM (
  SELECT s.id,s.name,s.connector_type,s.enabled,s.last_polled_at,
   (SELECT max(finished_at) FROM source_poll_runs WHERE source_id=s.id AND status='succeeded') AS last_success,
   (SELECT count(*) FROM source_poll_runs WHERE source_id=s.id AND started_at>now()-interval '24 hours') AS runs_24h,
   (SELECT count(*) FROM source_poll_runs WHERE source_id=s.id AND started_at>now()-interval '24 hours' AND status='failed') AS errors_24h,
   (SELECT coalesce(jsonb_agg(to_jsonb(recent) ORDER BY recent.started_at DESC,recent.id),'[]')
    FROM (SELECT id,status,jobs_fetched,jobs_created,jobs_updated,error_message,started_at,finished_at
          FROM source_poll_runs WHERE source_id=s.id ORDER BY started_at DESC,id LIMIT 10) recent) AS history
  FROM job_sources s WHERE s.connector_type<>'manual') view`).Scan(&data)
	service.respond(w, data, err)
}

type outboxStatus struct {
	Unpublished   int64   `json:"unpublished"`
	OldestSeconds float64 `json:"oldest_seconds"`
	DeadLetters   int64   `json:"dead_letters"`
}

func (service *Service) queue(ctx context.Context) (outboxStatus, error) {
	var report outboxStatus
	err := service.pool.QueryRow(ctx, `SELECT count(*),coalesce(extract(epoch FROM (now()-min(created_at))),0)
   FROM outbox_events WHERE published_at IS NULL`).Scan(&report.Unpublished, &report.OldestSeconds)
	if err != nil {
		return report, err
	}
	report.DeadLetters, err = service.cache.XLen(ctx, events.DeadLetters).Result()
	return report, err
}

func (service *Service) outbox(w http.ResponseWriter, r *http.Request) {
	report, err := service.queue(r.Context())
	service.respond(w, report, err)
}

type deadLetter struct {
	ID            string `json:"id"`
	Stream        string `json:"source_stream"`
	Group         string `json:"consumer_group"`
	Reason        string `json:"reason"`
	DeliveryCount string `json:"delivery_count"`
	EventType     string `json:"event_type"`
	CorrelationID string `json:"correlation_id"`
	Replayable    bool   `json:"replayable"`
}

func field(state redis.XMessage, name string) string {
	value, _ := state.Values[name].(string)
	return value
}

func allowedReplay(stream string, envelope events.Envelope) bool {
	switch stream {
	case events.Requests:
		return envelope.EventType == events.JDAnalysisRequested || envelope.EventType == events.ResumeRequested
	case events.Results:
		switch envelope.EventType {
		case events.JDAnalyzed, events.JDAnalysisFailed, events.ResumeGenerated, events.ResumeFailed:
			return true
		}
	}
	return false
}

func (service *Service) deadLetters(w http.ResponseWriter, r *http.Request) {
	records, err := service.cache.XRevRangeN(r.Context(), events.DeadLetters, "+", "-", 100).Result()
	if err != nil {
		service.respond(w, nil, err)
		return
	}
	response := make([]deadLetter, 0, len(records))
	for _, record := range records {
		item := deadLetter{ID: record.ID, Stream: field(record, "source_stream"), Group: field(record, "consumer_group"),
			Reason: field(record, "reason"), DeliveryCount: field(record, "delivery_count")}
		if envelope, err := events.Decode(field(record, "event")); err == nil {
			item.EventType = envelope.EventType
			item.CorrelationID = envelope.CorrelationID
			item.Replayable = allowedReplay(item.Stream, envelope)
		}
		response = append(response, item)
	}
	service.respond(w, response, nil)
}

var redisID = regexp.MustCompile(`^[0-9]{1,20}-[0-9]{1,20}$`)

var replayOnce = redis.NewScript(`
local rows=redis.call('XRANGE',KEYS[1],ARGV[1],ARGV[1],'COUNT',1)
if #rows==0 then return '' end
local new_id=redis.call('XADD',KEYS[2],'*','event',ARGV[2])
redis.call('XDEL',KEYS[1],ARGV[1])
return new_id
`)

func (service *Service) replay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if !redisID.MatchString(id) {
		auth.WriteError(w, 400, "invalid dead-letter message ID")
		return
	}
	records, err := service.cache.XRangeN(ctx, events.DeadLetters, id, id, 1).Result()
	if err != nil {
		service.respond(w, nil, err)
		return
	}
	if len(records) != 1 {
		auth.WriteError(w, 404, "dead-letter message was not found")
		return
	}
	group := field(records[0], "source_stream")
	body := field(records[0], "event")
	envelope, err := events.Decode(body)
	if err != nil || !allowedReplay(group, envelope) {
		auth.WriteError(w, 422, "dead-letter message cannot be replayed")
		return
	}
	newID, err := replayOnce.Run(ctx, service.cache, []string{events.DeadLetters, group}, id, body).Text()
	if err != nil {
		service.respond(w, nil, err)
		return
	}
	if newID == "" {
		auth.WriteError(w, 404, "dead-letter message was not found")
		return
	}
	service.log.Info("dead letter replayed", "correlation_id", envelope.CorrelationID, "stream", group)
	auth.WriteJSON(w, 202, map[string]string{"message_id": newID})
}

func (service *Service) metrics(w http.ResponseWriter, r *http.Request) {
	ctx, stop := context.WithTimeout(r.Context(), 2*time.Second)
	defer stop()
	queue, err := service.queue(ctx)
	if err != nil {
		service.respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w, `# TYPE jobpilot_http_requests_total counter
jobpilot_http_requests_total %d
# TYPE jobpilot_outbox_unpublished gauge
jobpilot_outbox_unpublished %d
# TYPE jobpilot_outbox_oldest_seconds gauge
jobpilot_outbox_oldest_seconds %.6f
# TYPE jobpilot_dead_letters gauge
jobpilot_dead_letters %d
`, service.requests.Load(), queue.Unpublished, queue.OldestSeconds, queue.DeadLetters)
}

func (service *Service) respond(w http.ResponseWriter, data any, err error) {
	if err == nil {
		auth.WriteJSON(w, 200, data)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	service.log.Error("operations request failed", "error", err)
	auth.WriteError(w, 503, "operations data is unavailable")
}
