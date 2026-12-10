package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func eventFixture(eventID string) Envelope {
	const jobID = "50e47852-54a1-449d-b308-07178fe10888"
	payload, _ := json.Marshal(JDRequest{
		JobID: jobID, Title: "Backend intern", CompanyName: "Example", Description: "Build Go APIs.",
		SourceURL: "https://jobs.example.test/job/1",
	})
	return Envelope{
		EventID: eventID, EventType: JDAnalysisRequested, AggregateID: jobID, OccurredAt: time.Now().UTC(),
		SchemaVersion: 1, CorrelationID: "0440c3e0-19db-4c7d-961c-4b781565a010", Payload: payload,
	}
}

func TestEnvelopeRejectsUnexpectedTypes(t *testing.T) {
	event := eventFixture("b49b1683-18a1-4ffd-a957-ff86ee2a04f4")
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(string(body)); err != nil {
		t.Fatal(err)
	}
	event.AggregateID = event.EventID
	if err := event.Validate(); err == nil {
		t.Fatal("accepted a mismatched aggregate")
	}
}

func TestRedisConsumerRecoversAndDeadLetters(t *testing.T) {
	connection := os.Getenv("JOBPILOT_TEST_REDIS_URL")
	if connection == "" {
		t.Skip("set JOBPILOT_TEST_REDIS_URL to exercise Redis Streams")
	}
	options, err := redis.ParseURL(connection)
	if err != nil {
		t.Fatal(err)
	}
	options.ContextTimeoutEnabled = true
	client := redis.NewClient(options)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cfg := ConsumerConfig{
		Stream: fmt.Sprintf("stream:jobpilot:test:%d", time.Now().UnixNano()), Group: "worker", Name: "recovery",
		ClaimIdle: 400 * time.Millisecond, HandlerTimeout: 100 * time.Millisecond, InitialBackoff: 10 * time.Millisecond,
		MaxBackoff: 20 * time.Millisecond, MaxAttempts: 2,
	}
	worker, err := NewConsumer(client, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	event := eventFixture("d90740c4-f4c2-48bf-9785-8a0328be4554")
	if _, err := Publish(ctx, client, cfg.Stream, event); err != nil {
		t.Fatal(err)
	}
	if _, err := client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: cfg.Group, Consumer: "crashed", Streams: []string{cfg.Stream, ">"}, Count: 1,
	}).Result(); err != nil {
		t.Fatal(err)
	}
	var handled atomic.Int64
	failures := atomic.Int64{}
	terminated := make(chan error, 1)
	go func() {
		terminated <- worker.Run(ctx, func(_ context.Context, envelope Envelope) error {
			if envelope.EventID == event.EventID {
				handled.Add(1)
				return nil
			}
			failures.Add(1)
			return errors.New("test callback failed")
		})
	}()
	defer func() {
		cancel()
		if err := <-terminated; err != nil {
			t.Errorf("worker failed: %v", err)
		}
	}()
	awaitRedis(t, ctx, func() bool { return handled.Load() == 1 })
	body, _ := json.Marshal(event)
	if err := client.XAdd(ctx, &redis.XAddArgs{Stream: cfg.Stream, Values: map[string]any{"event": string(body)}}).Err(); err != nil {
		t.Fatal(err)
	}
	failure := eventFixture("71759737-2c88-4af8-b229-7756163a5c89")
	if _, err := Publish(ctx, client, cfg.Stream, failure); err != nil {
		t.Fatal(err)
	}
	awaitRedis(t, ctx, func() bool {
		letters, _ := client.XRange(ctx, DeadLetters, "-", "+").Result()
		for _, letter := range letters {
			if letter.Values["source_stream"] == cfg.Stream {
				return letter.Values["delivery_count"] == "2"
			}
		}
		return false
	})
	pending, err := client.XPending(ctx, cfg.Stream, cfg.Group).Result()
	if err != nil || pending.Count != 0 || failures.Load() != 2 || handled.Load() != 1 {
		t.Fatalf("expected one success, two retry attempts and zero pending: %v %d %d %v", pending, failures.Load(), handled.Load(), err)
	}
}

func awaitRedis(t *testing.T, ctx context.Context, condition func() bool) {
	t.Helper()
	for !condition() {
		if pause(ctx, 25*time.Millisecond) != nil {
			t.Fatal("Redis condition did not complete")
		}
	}
}
