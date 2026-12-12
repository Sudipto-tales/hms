package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Read-only catalog checks for the System Check page: system views that sqlc can't see.

// tenantTables: every table with tenant_id (partition children left out), plus tenants itself.
const tenantTables = `SELECT c.relname::text FROM pg_class c
	WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND NOT c.relispartition
	AND (c.relname = 'tenants' OR EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped))
	ORDER BY 1`

type Catalog struct {
	SchemaVersion int64
	Dirty         bool
	Connections   int
	MaxConns      int
	SizeBytes     int64
	SlowNow       int // queries running longer than the limit right now
	Clock         time.Time
}

func (d *DB) Catalog(ctx context.Context, slow time.Duration) (Catalog, error) {
	var c Catalog
	err := d.admin.QueryRow(ctx, `SELECT (SELECT version FROM schema_migrations LIMIT 1), (SELECT dirty FROM schema_migrations LIMIT 1),
		(SELECT count(*) FROM pg_stat_activity)::int, current_setting('max_connections')::int,
		pg_database_size(current_database()),
		(SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND backend_type = 'client backend' AND now() - query_start > $1)::int,
		clock_timestamp()`, slow).Scan(&c.SchemaVersion, &c.Dirty, &c.Connections, &c.MaxConns, &c.SizeBytes, &c.SlowNow, &c.Clock)
	if err != nil {
		return c, fmt.Errorf("catalog: %w", err)
	}
	return c, nil
}

// Unprotected lists tenant tables without forced row-level security or with a policy other than
// the single tenant one.
func (d *DB) Unprotected(ctx context.Context) ([]string, error) {
	rows, err := d.admin.Query(ctx, `WITH t AS (`+tenantTables+`)
		SELECT t.relname FROM t JOIN pg_class c ON c.relname = t.relname AND c.relnamespace = 'public'::regnamespace
		WHERE NOT (c.relrowsecurity AND c.relforcerowsecurity)
		   OR (SELECT count(*) FROM pg_policies p WHERE p.schemaname = 'public' AND p.tablename = t.relname) <> 1
		   OR NOT EXISTS (SELECT FROM pg_policies p WHERE p.schemaname = 'public' AND p.tablename = t.relname
		        AND p.qual LIKE '%current_tenant_id()%' AND p.with_check LIKE '%current_tenant_id()%')`)
	if err != nil {
		return nil, fmt.Errorf("rls coverage: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Leaking lists tenant tables that show rows to the app role when no hospital is set.
// It runs as hms_app, the role every request uses, so it tests the real thing.
func (d *DB) Leaking(ctx context.Context) ([]string, int, error) {
	var leaking []string
	tables := 0
	err := pgx.BeginFunc(ctx, d.app, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', '', true)"); err != nil {
			return err
		}
		// A table the app role can't read can't show it anything.
		rows, err := tx.Query(ctx, `SELECT relname FROM (`+tenantTables+`) t(relname) WHERE has_table_privilege(relname, 'SELECT') ORDER BY 1`)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		tables = len(names)
		for _, n := range names {
			var any bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM "+pgx.Identifier{n}.Sanitize()+")").Scan(&any); err != nil {
				return fmt.Errorf("%s: %w", n, err)
			}
			if any {
				leaking = append(leaking, n)
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("rls self-test: %w", err)
	}
	return leaking, tables, nil
}
