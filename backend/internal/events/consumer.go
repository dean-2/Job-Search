package events

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

type ConsumerConfig struct {
	Stream, Group, Name                                   string
	MaxAttempts                                           int64
	ClaimIdle, HandlerTimeout, InitialBackoff, MaxBackoff time.Duration
}

func DefaultConsumerConfig(stream, group, name string) ConsumerConfig {
	return ConsumerConfig{
		Stream: stream, Group: group, Name: name, MaxAttempts: 5, ClaimIdle: 75 * time.Second,
		HandlerTimeout: 45 * time.Second, InitialBackoff: 250 * time.Millisecond, MaxBackoff: 10 * time.Second,
	}
}

type Consumer struct {
	client *redis.Client
	config ConsumerConfig
}

type Handler func(context.Context, Envelope) error

func NewConsumer(client *redis.Client, config ConsumerConfig) (*Consumer, error) {
	if config.Stream == "" || config.Group == "" || config.Name == "" || config.MaxAttempts < 1 ||
		config.HandlerTimeout <= 0 || config.InitialBackoff <= 0 || config.MaxBackoff < config.InitialBackoff ||
		config.ClaimIdle <= config.HandlerTimeout+config.MaxBackoff {
		return nil, errors.New("invalid Redis consumer configuration")
	}
	return &Consumer{client: client, config: config}, nil
}

func (worker *Consumer) EnsureGroup(ctx context.Context) error {
	cfg := worker.config
	err := worker.client.XGroupCreateMkStream(ctx, cfg.Stream, cfg.Group, "0").Err()
	if redis.HasErrorPrefix(err, "BUSYGROUP") {
		return nil
	}
	return err
}

func RunResults(ctx context.Context, cache *redis.Client, log *slog.Logger, handler Handler) {
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "go"
	}
	consumer, err := NewConsumer(cache, DefaultConsumerConfig(Results, "jobpilot-go", name))
	if err != nil {
		log.Error("configure result consumer", "error", err)
		return
	}
	for ctx.Err() == nil {
		if err := consumer.Run(ctx, handler); err != nil && ctx.Err() == nil {
			log.Warn("AI results stream interrupted", "error", err)
		}
		if pause(ctx, time.Second) != nil {
			return
		}
	}
}

func (worker *Consumer) Run(ctx context.Context, handle Handler) error {
	if err := worker.EnsureGroup(ctx); err != nil {
		return err
	}
	cfg := worker.config
	cursor := "0-0"
	var nextClaim time.Time
	for ctx.Err() == nil {
		if time.Now().After(nextClaim) {
			messages, next, err := worker.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
				Stream: cfg.Stream, Group: cfg.Group, Consumer: cfg.Name, MinIdle: cfg.ClaimIdle, Start: cursor, Count: 1,
			}).Result()
			if err != nil {
				return interrupted(ctx, err)
			}
			cursor = next
			if next == "0-0" {
				nextClaim = time.Now().Add(min(time.Second, cfg.ClaimIdle/2))
			}
			for _, item := range messages {
				if err := worker.process(ctx, item, handle); err != nil {
					return interrupted(ctx, err)
				}
			}
		}
		result, err := worker.client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group: cfg.Group, Consumer: cfg.Name, Streams: []string{cfg.Stream, ">"}, Count: 1, Block: 200 * time.Millisecond,
		}).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			return interrupted(ctx, err)
		}
		for _, stream := range result {
			for _, item := range stream.Messages {
				if err := worker.process(ctx, item, handle); err != nil {
					return interrupted(ctx, err)
				}
			}
		}
	}
	return nil
}

func interrupted(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

var releaseLease = redis.NewScript(`
   if redis.call('GET', KEYS[1]) == ARGV[1] then
       return redis.call('DEL', KEYS[1])
   end
   return 0
`)

var finish = redis.NewScript(`
   if redis.call('GET', KEYS[2]) ~= ARGV[3] then return 0 end
   redis.call('SET', KEYS[2], 'done', 'PX', ARGV[4])
   return redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
`)

var deadLetter = redis.NewScript(`
   local pending = redis.call('XPENDING', KEYS[1], ARGV[1], ARGV[2], ARGV[2], 1)
   if #pending == 0 then return 0 end
   redis.call('XADD', KEYS[2], '*', 'source_stream', KEYS[1], 'consumer_group', ARGV[1],
       'message_id', ARGV[2], 'reason', ARGV[3], 'event', ARGV[4], 'delivery_count', ARGV[5])
   return redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
`)

func (worker *Consumer) process(ctx context.Context, item redis.XMessage, handle Handler) error {
	cfg := worker.config
	pending, err := worker.client.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: cfg.Stream, Group: cfg.Group, Start: item.ID, End: item.ID, Count: 1,
	}).Result()
	if err != nil || len(pending) == 0 {
		return err
	}
	attempts := pending[0].RetryCount
	payload, _ := item.Values["event"].(string)
	envelope, err := Decode(payload)
	if err != nil {
		return worker.dead(ctx, item.ID, payload, "invalid event", attempts)
	}
	stateKey := cfg.Stream + ":processed:" + cfg.Group + ":" + envelope.EventID
	var bytes [16]byte
	_, _ = rand.Read(bytes[:])
	lease := hex.EncodeToString(bytes[:])
	acquired, err := worker.client.SetNX(ctx, stateKey, lease, cfg.ClaimIdle).Result()
	if err != nil {
		return err
	}
	if !acquired {
		state, err := worker.client.Get(ctx, stateKey).Result()
		if state == "done" {
			return worker.client.XAck(ctx, cfg.Stream, cfg.Group, item.ID).Err()
		}
		if errors.Is(err, redis.Nil) {
			return nil
		}
		return err
	}
	if attempts > cfg.MaxAttempts {
		if err := worker.dead(ctx, item.ID, payload, "delivery attempts exhausted", attempts); err != nil {
			return err
		}
		return releaseLease.Run(ctx, worker.client, []string{stateKey}, lease).Err()
	}
	if attempts > 1 {
		delay := cfg.InitialBackoff
		for i := int64(2); i < attempts && delay < cfg.MaxBackoff; i++ {
			delay = min(delay*2, cfg.MaxBackoff)
		}
		if err := pause(ctx, delay); err != nil {
			return err
		}
	}
	execution, cancel := context.WithTimeout(ctx, cfg.HandlerTimeout)
	handleErr := handle(execution, envelope)
	if handleErr == nil {
		handleErr = execution.Err()
	}
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if handleErr == nil {
		acknowledged, err := finish.Run(ctx, worker.client, []string{cfg.Stream, stateKey},
			cfg.Group, item.ID, lease, retention.Milliseconds()).Int()
		if err == nil && acknowledged != 1 {
			return fmt.Errorf("lost event lease before acknowledgement: %s", envelope.EventID)
		}
		return err
	}
	if attempts >= cfg.MaxAttempts {
		if err := worker.dead(ctx, item.ID, payload, "handler attempts exhausted", attempts); err != nil {
			return err
		}
	}
	return releaseLease.Run(ctx, worker.client, []string{stateKey}, lease).Err()
}

func (worker *Consumer) dead(ctx context.Context, id, body, reason string, attempts int64) error {
	if len(body) > maxEventBytes {
		body = ""
	}
	return deadLetter.Run(ctx, worker.client, []string{worker.config.Stream, DeadLetters},
		worker.config.Group, id, reason, body, attempts).Err()
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
