// Package ratelimit counts attempts in Redis.
package ratelimit

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// Allow counts one attempt. When over the limit it also says how long to wait.
func Allow(ctx context.Context, rdb *redis.Client, key string, limit int64, window time.Duration) (bool, time.Duration, error) {
	key = "limit:" + key
	var n *redis.IntCmd
	var ttl *redis.DurationCmd
	_, err := rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		n = p.Incr(ctx, key)
		p.ExpireNX(ctx, key, window)
		ttl = p.PTTL(ctx, key)
		return nil
	})
	if err != nil {
		return false, 0, err
	}
	return n.Val() <= limit, ttl.Val(), nil
}
