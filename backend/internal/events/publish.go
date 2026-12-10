package events

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const retention = 7 * 24 * time.Hour

var publishOnce = redis.NewScript(`
   local existing = redis.call('GET', KEYS[2])
   if existing then return existing end
   local message = redis.call('XADD', KEYS[1], '*', 'event', ARGV[1])
   redis.call('SET', KEYS[2], message, 'PX', ARGV[2])
   return message
`)

func Publish(ctx context.Context, client *redis.Client, stream string, envelope Envelope) (string, error) {
	if err := envelope.Validate(); err != nil {
		return "", err
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	if len(body) > maxEventBytes {
		return "", fmt.Errorf("event exceeds %d bytes", maxEventBytes)
	}
	return publishOnce.Run(ctx, client, []string{stream, stream + ":published:" + envelope.EventID}, body, retention.Milliseconds()).Text()
}
