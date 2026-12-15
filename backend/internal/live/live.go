// Package live tells open screens that something changed (server-sent events through Redis, so
// every API server's streams hear it). A message carries no patient data: each screen reads its
// list again with its own permissions.
package live

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Topic names one branch's board of one kind ("beds", "er") at one hospital.
func Topic(kind string, t, branch uuid.UUID) string {
	return kind + ":" + t.String() + ":" + branch.String()
}

// Publish says the topic changed; without Redis (some tests) it does nothing.
func Publish(ctx context.Context, rdb *redis.Client, topic string) {
	if rdb == nil {
		return
	}
	if err := rdb.Publish(context.WithoutCancel(ctx), topic, "changed").Err(); err != nil {
		slog.WarnContext(ctx, "live change not published", "err", err)
	}
}

// Stream sends "changed" each time the topic changes, until the request ends or for has passed
// (streams end before the router's timeout; the browser reconnects and reads the list again).
func Stream(w http.ResponseWriter, r *http.Request, rdb *redis.Client, topic string, d time.Duration) error {
	ctx := r.Context()
	sub := rdb.Subscribe(ctx, topic)
	defer func() { _ = sub.Close() }()
	if _, err := sub.Receive(ctx); err != nil { // the subscription is live before "ready" is sent
		return fmt.Errorf("subscribe: %w", err)
	}
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(s string) bool {
		if _, err := fmt.Fprint(w, s); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 1000\nevent: ready\ndata: {}\n\n") {
		return nil
	}
	end := time.NewTimer(d)
	defer end.Stop()
	ping := time.NewTicker(10 * time.Second)
	defer ping.Stop()
	msgs := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-end.C:
			return nil
		case <-ping.C:
			if !send(": ping\n\n") {
				return nil
			}
		case _, ok := <-msgs:
			if !ok || !send("event: changed\ndata: {}\n\n") {
				return nil
			}
		}
	}
}
