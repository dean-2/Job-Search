package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"jobpilot/backend/internal/events"
	"jobpilot/backend/internal/matching"
)

func verifyJobAnalysisRetry(t *testing.T, ctx context.Context, app stack, pool *pgxpool.Pool, source, analyzed, version, feed string) {
	t.Helper()
	var job, oldCorrelation, oldEvent, oldKey string
	if err := pool.QueryRow(ctx, `SELECT j.id,w.correlation_id,o.event_id,t.idempotency_key
	  FROM jobs j JOIN workflow_runs w ON w.aggregate_id=j.id
	  JOIN workflow_tasks t ON t.workflow_run_id=w.id JOIN outbox_events o ON o.correlation_id=w.correlation_id
	  WHERE j.source_id=$1 AND j.status='error' AND w.status='failed' AND t.status='failed'
	    AND t.last_error='extraction_failed' AND o.event_type=$2`, source, events.JDAnalysisRequested).
		Scan(&job, &oldCorrelation, &oldEvent, &oldKey); err != nil {
		t.Fatal(err)
	}
	const jobs = "/api/v1/jobs/"
	const retry = "/analysis/retry"
	path := jobs + job + retry
	unauthenticated := app
	unauthenticated.token = ""
	call(t, ctx, unauthenticated, http.MethodPost, path, nil, http.StatusUnauthorized, nil)
	call(t, ctx, app, http.MethodPost, jobs+"invalid"+retry, nil, http.StatusBadRequest, nil)
	call(t, ctx, app, http.MethodPost, jobs+"00000000-0000-0000-0000-000000000000"+retry, nil, http.StatusNotFound, nil)
	call(t, ctx, app, http.MethodPost, jobs+analyzed+retry, nil, http.StatusConflict, nil)
	for _, status := range []string{"analyzing", "expired", "rejected"} {
		if _, err := pool.Exec(ctx, "UPDATE jobs SET status=$2 WHERE id=$1", job, status); err != nil {
			t.Fatal(err)
		}
		call(t, ctx, app, http.MethodPost, path, nil, http.StatusConflict, nil)
	}
	// The fixture fails for the original title. Update the stored posting so
	// the retry succeeds only if the request is built from its current fields.
	const title = "Backend Intern Retry Succeeded"
	if _, err := pool.Exec(ctx, "UPDATE jobs SET status='error',title=$2 WHERE id=$1", job, title); err != nil {
		t.Fatal(err)
	}
	const callers = 6
	type response struct {
		status int
		body   []byte
		err    error
	}
	start, replies := make(chan struct{}), make(chan response, callers)
	for range callers {
		go func() {
			<-start
			status, body, err := app.request(ctx, http.MethodPost, path, nil)
			replies <- response{status, body, err}
		}()
	}
	close(start)
	accepted := 0
	for range callers {
		reply := <-replies
		if reply.err != nil || (reply.status != http.StatusAccepted && reply.status != http.StatusConflict) {
			t.Fatalf("retry returned %d: %s: %v", reply.status, reply.body, reply.err)
		}
		if reply.status == http.StatusAccepted {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d of %d concurrent retries", accepted, callers)
	}

	var currentCorrelation, currentEvent, currentKey, queuedTitle string
	if err := pool.QueryRow(ctx, `SELECT w.correlation_id,o.event_id,t.idempotency_key,o.payload->>'title'
	  FROM workflow_runs w JOIN workflow_tasks t ON t.workflow_run_id=w.id
	  JOIN outbox_events o ON o.correlation_id=w.correlation_id
	  WHERE w.aggregate_id=$1 AND w.correlation_id<>$2 AND o.event_type=$3`,
		job, oldCorrelation, events.JDAnalysisRequested).
		Scan(&currentCorrelation, &currentEvent, &currentKey, &queuedTitle); err != nil {
		t.Fatal(err)
	}
	if currentCorrelation == oldCorrelation || currentEvent == oldEvent || currentKey == oldKey || queuedTitle != title {
		t.Fatal("retry did not queue a fresh attempt with the current posting")
	}
	for {
		var ranked []rankedItem
		call(t, ctx, app, http.MethodGet, feed, nil, http.StatusOK, &ranked)
		found := false
		for _, item := range ranked {
			if item.Job.ID == job && item.Job.Title == title && item.Match.Profile == version && item.Match.Eligible {
				found = true
				break
			}
		}
		if found {
			break
		}
		wait(t, ctx, "retried job in the ranked feed")
	}
	call(t, ctx, app, http.MethodPost, path, nil, http.StatusConflict, nil)

	// Deliver old results directly to the normal handler to bypass Redis
	// deduplication and exercise the terminal workflow guard itself.
	handler := matching.NewService(pool, 70, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler.SetMatchObserver(func(context.Context, pgx.Tx, matching.VerifiedMatch) error {
		return errors.New("a stale or duplicate result attempted to repeat match side effects")
	})
	failure := events.Envelope{
		EventID: oldEvent, AggregateID: job, CorrelationID: oldCorrelation,
		EventType: events.JDAnalysisFailed, OccurredAt: time.Now().UTC(), SchemaVersion: 1,
	}
	failure.Payload, _ = json.Marshal(map[string]string{"job_id": job, "reason": "extraction_failed"})
	success := failure
	success.EventType = events.JDAnalyzed
	success.EventID = currentEvent
	if err := pool.QueryRow(ctx, `SELECT jsonb_build_object('job_id',job_id,'model',extracted_by_model,
	  'requirements',to_jsonb(r)-ARRAY['id','job_id','extracted_by_model','extracted_at'])
	  FROM job_requirements r WHERE job_id=$1`, job).Scan(&success.Payload); err != nil {
		t.Fatal(err)
	}
	for _, result := range []events.Envelope{failure, failure, success} {
		if err := handler.Handle(ctx, result); err != nil {
			t.Fatalf("old %s result: %v", result.EventType, err)
		}
	}
	success.CorrelationID = currentCorrelation
	if err := handler.Handle(ctx, success); err != nil {
		t.Fatalf("duplicate result from completed retry: %v", err)
	}

	var runs, preserved, completed int
	var status string
	if err := pool.QueryRow(ctx, `SELECT j.status,count(*),
	  count(*) FILTER (WHERE w.correlation_id=$2 AND w.status='failed' AND t.status='failed'
	    AND t.last_error='extraction_failed' AND t.attempt_count=1),
	  count(*) FILTER (WHERE w.correlation_id=$3 AND w.status='completed' AND t.status='completed' AND t.attempt_count=1)
	  FROM jobs j JOIN workflow_runs w ON w.aggregate_id=j.id
	  JOIN workflow_tasks t ON t.workflow_run_id=w.id WHERE j.id=$1 GROUP BY j.status`,
		job, oldCorrelation, currentCorrelation).Scan(&status, &runs, &preserved, &completed); err != nil {
		t.Fatal(err)
	}
	if status != "analyzed" || runs != 2 || preserved != 1 || completed != 1 {
		t.Fatalf("unexpected retry history: job=%s attempts=%d failed=%d completed=%d", status, runs, preserved, completed)
	}
}
