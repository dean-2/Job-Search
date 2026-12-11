package operations

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"jobpilot/backend/internal/platform/auth"
)

const (
	usageStream   = "jobpilot:usage:requests"
	usageCounters = "jobpilot:usage:totals"
	usagePage     = 50
)

type tokenCounts struct {
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
	Total  int64 `json:"total_tokens"`
}

type usageTotals struct {
	tokenCounts
	Requests int64 `json:"requests"`
}

type usageRequest struct {
	tokenCounts
	ID         string    `json:"id"`
	OccurredAt time.Time `json:"occurred_at"`
	Model      string    `json:"model"`
	Operation  string    `json:"operation"`
}

type usageResponse struct {
	Totals     usageTotals    `json:"totals"`
	Requests   []usageRequest `json:"requests"`
	NextCursor *string        `json:"next_cursor"`
}

func (service *Service) usage(w http.ResponseWriter, r *http.Request) {
	upper := "+"
	if before := r.URL.Query().Get("before"); before != "" {
		if !redisID.MatchString(before) {
			auth.WriteError(w, http.StatusBadRequest, "invalid usage cursor")
			return
		}
		upper = "(" + before
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	// A transaction reads counters and the page from the same point in time.
	pipe := service.cache.TxPipeline()
	totals := pipe.HGetAll(ctx, usageCounters)
	requests := pipe.XRevRangeN(ctx, usageStream, upper, "-", usagePage+1)
	if _, err := pipe.Exec(ctx); err != nil {
		service.respond(w, nil, err)
		return
	}
	counts := totals.Val()
	data := usageResponse{
		Totals: usageTotals{
			Requests:    redisCount(counts["requests"]),
			tokenCounts: readTokenCounts(counts["input_tokens"], counts["output_tokens"]),
		},
		Requests: make([]usageRequest, 0, usagePage),
	}
	rows := requests.Val()
	if len(rows) > usagePage {
		rows = rows[:usagePage]
		data.NextCursor = &rows[usagePage-1].ID
	}
	for _, row := range rows {
		millis, _, _ := strings.Cut(row.ID, "-")
		data.Requests = append(data.Requests, usageRequest{
			ID: row.ID, OccurredAt: time.UnixMilli(redisCount(millis)).UTC(),
			Model: field(row, "model"), Operation: field(row, "operation"),
			tokenCounts: readTokenCounts(field(row, "input_tokens"), field(row, "output_tokens")),
		})
	}
	service.respond(w, data, nil)
}

func readTokenCounts(input, output string) tokenCounts {
	in, out := redisCount(input), redisCount(output)
	return tokenCounts{Input: in, Output: out, Total: in + out}
}

func redisCount(value string) int64 {
	count, _ := strconv.ParseInt(value, 10, 64)
	return count
}
