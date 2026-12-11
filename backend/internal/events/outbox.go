package events

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"jobpilot/backend/internal/platform/db"
)

type Relay struct {
	pool      *pgxpool.Pool
	cache     *redis.Client
	log       *slog.Logger
	interval  time.Duration
	onPublish func(context.Context, pgx.Tx, Envelope) error
}

func (relay *Relay) SetDeliveryObserver(observer func(context.Context, pgx.Tx, Envelope) error) {
	relay.onPublish = observer
}

func NewRelay(pool *pgxpool.Pool, cache *redis.Client, log *slog.Logger, interval time.Duration) *Relay {
	return &Relay{pool: pool, cache: cache, log: log, interval: interval}
}

func (relay *Relay) Run(ctx context.Context) {
	for ctx.Err() == nil {
		delivered, err := relay.DeliverOne(ctx)
		if err != nil && ctx.Err() == nil {
			relay.log.Error("outbox delivery failed", "error", err)
		}
		if err != nil || !delivered {
			if pause(ctx, relay.interval) != nil {
				return
			}
		}
	}
}

func (relay *Relay) DeliverOne(ctx context.Context) (bool, error) {
	var delivered bool
	var event Envelope
	err := db.InTx(ctx, relay.pool, func(tx pgx.Tx) error {
		var id, stream string
		err := tx.QueryRow(ctx, `SELECT id::text,event_id::text,event_type,stream_name,aggregate_id::text,
      correlation_id::text,schema_version,payload,created_at FROM outbox_events
      WHERE published_at IS NULL ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(
			&id, &event.EventID, &event.EventType, &stream, &event.AggregateID,
			&event.CorrelationID, &event.SchemaVersion, &event.Payload, &event.OccurredAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		event.OccurredAt = event.OccurredAt.UTC()
		delivery, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if _, err := Publish(delivery, relay.cache, stream, event); err != nil {
			return err
		}
		if relay.onPublish != nil {
			if err := relay.onPublish(ctx, tx, event); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE outbox_events SET published_at=clock_timestamp() WHERE id=$1", id)
		delivered = err == nil
		return err
	})
	if delivered && err == nil {
		relay.log.Info("outbox event published", "event_type", event.EventType, "correlation_id", event.CorrelationID)
	}
	return delivered && err == nil, err
}
