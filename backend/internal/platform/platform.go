// Package platform opens the shared connections (Postgres pool, Redis client).
package platform

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hms/internal/config"
)

type Deps struct {
	DB    *pgxpool.Pool
	Redis *redis.Client
}

func Open(ctx context.Context, cfg config.Config) (*Deps, error) {
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	return &Deps{DB: db, Redis: rdb}, nil
}

func (d *Deps) Close() {
	d.DB.Close()
	_ = d.Redis.Close()
}
