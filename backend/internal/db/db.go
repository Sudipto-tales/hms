// Package db is the only way to reach hospital data.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	app   *pgxpool.Pool // unexported: module code can't go around InTenant
	admin *pgxpool.Pool
}

func Open(ctx context.Context, appURL string, admin *pgxpool.Pool) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(appURL)
	if err != nil {
		return nil, fmt.Errorf("app database: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "5000"
	cfg.AfterConnect = refuseBypass
	cfg.MaxConns = max(cfg.MaxConns, 20) // twice what one module may use (modules.atOnce)
	app, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("app database: %w", err)
	}
	return &DB{app, admin}, nil
}

// refuseBypass: a wrong DATABASE_URL must stop the app, not silently turn isolation off.
func refuseBypass(ctx context.Context, c *pgx.Conn) error {
	var bypass bool
	err := c.QueryRow(ctx, "SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&bypass)
	if err != nil {
		return err
	}
	if bypass {
		return errors.New("DATABASE_URL signs in as a role that ignores row-level security: use hms_app")
	}
	return nil
}

func (d *DB) Ping(ctx context.Context) error { return d.app.Ping(ctx) }
func (d *DB) Close()                         { d.app.Close() }

// InTenant runs f in a transaction that sees only this hospital's rows.
func (d *DB) InTenant(ctx context.Context, tenant uuid.UUID, f func(tx pgx.Tx) error) error {
	if tenant == uuid.Nil {
		return errors.New("db: no hospital given")
	}
	return pgx.BeginFunc(ctx, d.app, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant.String()); err != nil {
			return fmt.Errorf("set hospital: %w", err)
		}
		return f(tx)
	})
}

// AsPlatform runs f with every hospital's rows in sight: the console and platform jobs only.
func (d *DB) AsPlatform(ctx context.Context, f func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, d.admin, f)
}
