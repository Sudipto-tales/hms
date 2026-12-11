// Package platform opens the shared connections (Postgres pools, Redis client).
package platform

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hms/internal/config"
	"hms/internal/db"
)

type Deps struct {
	DB    *pgxpool.Pool // the console's own tables; ignores row-level security
	Data  *db.DB        // hospital data
	Redis *redis.Client
}

func Open(ctx context.Context, cfg config.Config) (*Deps, error) {
	admin, err := pgxpool.New(ctx, cfg.AdminDatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("admin database: %w", err)
	}
	data, err := db.Open(ctx, cfg.DatabaseURL, admin)
	if err != nil {
		admin.Close()
		return nil, err
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	return &Deps{DB: admin, Data: data, Redis: rdb}, nil
}

func (d *Deps) Close() {
	d.Data.Close()
	d.DB.Close()
	_ = d.Redis.Close()
}
