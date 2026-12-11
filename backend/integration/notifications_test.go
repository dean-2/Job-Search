package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"jobpilot/backend/internal/events"
)

type notificationListItem struct {
	ID     string  `json:"id"`
	Type   string  `json:"notification_type"`
	ReadAt *string `json:"read_at"`
}

func verifyNotifications(t *testing.T, ctx context.Context, app stack, candidate, email string) {
	t.Helper()
	path := "/api/v1/notifications?candidate_id=" + candidate
	var items []notificationListItem
	var id string
	for {
		call(t, ctx, app, "GET", path, nil, 200, &items)
		types := make(map[string]bool)
		for _, item := range items {
			types[item.Type] = true
			if item.Type == "deadline_reminder" {
				id = item.ID
			}
		}
		if types["strong_match"] && types["resume_ready"] && types["deadline_reminder"] {
			break
		}
		wait(t, ctx, "dashboard match, resume, and deadline notifications")
	}
	readPath := "/api/v1/notifications/" + id + "/read"
	call(t, ctx, app, "PUT", readPath, nil, 200, nil)
	call(t, ctx, app, "PUT", readPath, nil, 200, nil)
	call(t, ctx, app, "GET", path, nil, 200, &items)
	for _, item := range items {
		if item.ID == id && item.ReadAt == nil {
			t.Fatal("mark read did not persist")
		}
	}
	mailpit := os.Getenv("JOBPILOT_TEST_MAILPIT_URL")
	if mailpit == "" {
		return
	}
	mailbox := stack{endpoint: mailpit, client: app.client}
	for {
		var result struct {
			Messages []struct {
				Subject string
				To      []struct{ Address string }
			}
		}
		call(t, ctx, mailbox, "GET", "/api/v1/messages?limit=200", nil, 200, &result)
		matched := make(map[string]bool)
		for _, letter := range result.Messages {
			for _, recipient := range letter.To {
				if recipient.Address != email {
					continue
				}
				for _, prefix := range []string{"Strong match:", "Resume ready:", "Deadline approaching:"} {
					matched[prefix] = matched[prefix] || strings.HasPrefix(letter.Subject, prefix)
				}
			}
		}
		if matched["Strong match:"] && matched["Resume ready:"] && matched["Deadline approaching:"] {
			break
		}
		wait(t, ctx, "all three SMTP notifications")
	}
}

func wait(t *testing.T, ctx context.Context, condition string) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s", condition)
	case <-time.After(200 * time.Millisecond):
	}
}

func verifyOperations(t *testing.T, ctx context.Context, app stack, source, job string) {
	t.Helper()
	var health []struct {
		ID      string
		Success *string `json:"last_success"`
		History []struct{ Status string }
	}
	call(t, ctx, app, "GET", "/api/v1/ops/sources", nil, 200, &health)
	healthy := false
	for _, item := range health {
		healthy = healthy || (item.ID == source && item.Success != nil && len(item.History) > 0 && item.History[0].Status == "succeeded")
	}
	if !healthy {
		t.Fatal("operations did not report the completed poll")
	}
	call(t, ctx, app, "GET", "/api/v1/ops/outbox", nil, 200, nil)
	backend := os.Getenv("JOBPILOT_SMOKE_BACKEND")
	if backend == "" {
		backend = "http://127.0.0.1:8080"
	}
	metrics := stack{endpoint: backend, client: app.client}
	status, body, err := metrics.request(ctx, "GET", "/metrics", nil)
	if err != nil || status != 200 || !strings.Contains(string(body), "jobpilot_outbox_unpublished") || !strings.Contains(string(body), "jobpilot_http_requests_total") {
		t.Fatalf("Prometheus metrics unavailable: %d %s %v", status, body, err)
	}

	redisURL := os.Getenv("JOBPILOT_TEST_FULL_REDIS_URL")
	if redisURL == "" {
		return
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	cache := redis.NewClient(options)
	defer cache.Close()
	rows, err := cache.XRevRangeN(ctx, events.Requests, "+", "-", 300).Result()
	if err != nil {
		t.Fatal(err)
	}
	var original string
	for _, record := range rows {
		raw, _ := record.Values["event"].(string)
		envelope, err := events.Decode(raw)
		if err == nil && envelope.AggregateID == job && envelope.EventType == events.JDAnalysisRequested {
			original = raw
			break
		}
	}
	if original == "" {
		t.Fatal("could not find the matched job's original request")
	}
	id, err := cache.XAdd(ctx, &redis.XAddArgs{Stream: events.DeadLetters, Values: map[string]any{
		"source_stream": events.Requests, "consumer_group": "jobpilot-ai", "message_id": "0-0",
		"event": original, "reason": "integration replay", "delivery_count": 5,
	}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	defer cache.XDel(context.Background(), events.DeadLetters, id)
	var list []struct {
		ID         string
		Replayable bool
	}
	call(t, ctx, app, "GET", "/api/v1/ops/dlq", nil, 200, &list)
	replayable := false
	for _, item := range list {
		replayable = replayable || (item.ID == id && item.Replayable)
	}
	if !replayable {
		t.Fatal("valid dead letter was not available for replay")
	}
	var result struct {
		ID string `json:"message_id"`
	}
	path := fmt.Sprintf("/api/v1/ops/dlq/%s/replay", id)
	call(t, ctx, app, "POST", path, nil, 202, &result)
	call(t, ctx, app, "POST", path, nil, 404, nil)
	replayed, err := cache.XRange(ctx, events.Requests, result.ID, result.ID).Result()
	if err != nil || len(replayed) != 1 || replayed[0].Values["event"] != original {
		encoded, _ := json.Marshal(replayed)
		t.Fatalf("event replay did not preserve its envelope: %s %v", encoded, err)
	}
}
