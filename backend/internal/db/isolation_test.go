package db_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/config"
	"hms/internal/db"
	"hms/internal/platform"
	"hms/internal/testenv"
)

var ctx = context.Background()

// Tables that hold no hospital data. Every other table must be isolated: think twice before adding one.
var global = []string{"platform_users", "platform_recovery_codes", "platform_invites", "platform_audit_log",
	"platform_audit_head", "categories", "reserved_slugs", "schema_migrations",
	"plans", "plan_versions", "module_pauses", "seed_templates", "channel_providers", "platform_settings", "invoice_sequences",
	"payment_accounts", "payment_rules", "checkpoints", "checkpoint_results", "alerts", "job_runs", "deployments", "icd10_codes"}

// Of those, what hospital requests may read.
var readable = []string{"categories", "icd10_codes"}

func column(table string) string {
	if table == "tenants" {
		return "id"
	}
	return "tenant_id"
}

func names(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := testenv.Owner(t).Query(ctx, sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func tenantTables(t *testing.T) (out []string) {
	t.Helper()
	// Partitions are reached through their parent, or not at all (checked in TestAppRights).
	for _, n := range names(t, `SELECT relname::text FROM pg_class WHERE relnamespace = 'public'::regnamespace
		AND relkind IN ('r', 'p') AND NOT relispartition ORDER BY 1`) {
		if !slices.Contains(global, n) {
			out = append(out, n)
		}
	}
	if len(out) < 4 {
		t.Fatalf("only found %v", out)
	}
	return out
}

func TestEveryHospitalTableIsIsolated(t *testing.T) {
	owner := testenv.Owner(t)
	for _, table := range tenantTables(t) {
		col := column(table)
		var ok bool
		if err := owner.QueryRow(ctx, `SELECT EXISTS (SELECT FROM information_schema.columns WHERE table_schema = 'public'
			AND table_name = $1 AND column_name = $2 AND is_nullable = 'NO' AND data_type = 'uuid')`, table, col).Scan(&ok); err != nil || !ok {
			t.Errorf("%s: needs %s uuid NOT NULL, or a place in the global list (%v)", table, col, err)
		}
		if err := owner.QueryRow(ctx, "SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = $1::regclass", table).Scan(&ok); err != nil || !ok {
			t.Errorf("%s: row-level security isn't enabled and forced (%v)", table, err)
		}
		want := "(" + col + " = current_tenant_id())"
		rows, err := owner.Query(ctx, `SELECT concat_ws('|', cmd, permissive, roles::text, qual, with_check) FROM pg_policies
			WHERE schemaname = 'public' AND tablename = $1`, table)
		if err != nil {
			t.Fatal(err)
		}
		// Exactly one: policies are OR-ed, so a second one could open a hole.
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if full := "ALL|PERMISSIVE|{public}|" + want + "|" + want; err != nil || len(got) != 1 || got[0] != full {
			t.Errorf("%s: policies are %q, want only %q (%v)", table, got, full, err)
		}
	}
}

// Foreign keys ignore row-level security: without the hospital in the key, a row could point at another hospital's.
func TestForeignKeysStayInsideTheHospital(t *testing.T) {
	tables := tenantTables(t)
	tables = slices.DeleteFunc(tables, func(n string) bool { return n == "tenants" })
	bad := names(t, `SELECT conrelid::regclass::text || '.' || conname FROM pg_constraint c
		WHERE contype = 'f' AND conrelid::regclass::text = ANY($1) AND confrelid::regclass::text = ANY($1)
		AND NOT EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid = c.conrelid AND a.attname = 'tenant_id' AND a.attnum = ANY(c.conkey))`, tables)
	if len(bad) > 0 {
		t.Errorf("foreign keys without tenant_id: %v", bad)
	}
}

func TestAppRights(t *testing.T) {
	tables := tenantTables(t)
	got := names(t, `SELECT relname::text FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p', 'v', 'm')
		AND (has_table_privilege('hms_app', oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
			OR has_any_column_privilege('hms_app', oid, 'SELECT, INSERT, UPDATE, REFERENCES'))`)
	for _, n := range got {
		if !slices.Contains(tables, n) && !slices.Contains(readable, n) {
			t.Errorf("hms_app has rights on %s", n)
		}
	}
	writable := names(t, `SELECT relname::text FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p')
		AND (has_table_privilege('hms_app', oid, 'TRUNCATE') OR (relname = ANY($1) AND has_table_privilege('hms_app', oid, 'INSERT, UPDATE, DELETE')))`,
		append([]string{"tenants"}, global...))
	if len(writable) > 0 {
		t.Errorf("hms_app can change %v", writable)
	}
	var super, bypass, member bool
	err := testenv.Owner(t).QueryRow(ctx, `SELECT rolsuper OR rolcreaterole, rolbypassrls,
		EXISTS (SELECT FROM pg_auth_members WHERE member = pg_roles.oid) FROM pg_roles WHERE rolname = 'hms_app'`).Scan(&super, &bypass, &member)
	if err != nil || super || bypass || member {
		t.Errorf("hms_app: super %v, bypass %v, member of another role %v, %v", super, bypass, member, err)
	}
	if n := names(t, `SELECT relname::text FROM pg_class WHERE relowner = 'hms_app'::regrole`); len(n) > 0 {
		t.Errorf("hms_app owns %v", n)
	}
	if n := names(t, `SELECT proname::text FROM pg_proc WHERE prosecdef AND pronamespace = 'public'::regnamespace
		AND has_function_privilege('hms_app', oid, 'EXECUTE')`); len(n) > 0 {
		t.Errorf("hms_app may run as the owner through %v", n)
	}
}

type hospital struct{ id, branch uuid.UUID }

func newHospital(t *testing.T, deps *platform.Deps) hospital {
	t.Helper()
	h := hospital{uuid.New(), uuid.New()}
	err := deps.Data.AsPlatform(ctx, func(tx pgx.Tx) error {
		for _, q := range []string{
			"INSERT INTO tenants (id, slug, name) VALUES ($1, 't' || left(replace($2::text, '-', ''), 20), 'Test')",
			"INSERT INTO branches (tenant_id, id, name) VALUES ($1, $2, 'Main')",
			"INSERT INTO departments (tenant_id, branch_id, name) VALUES ($1, $2, 'OPD')",
			"INSERT INTO users (tenant_id, id, name, email) VALUES ($1, $2, 'Test', 'a@b.com')",
			"INSERT INTO roles (tenant_id, id, name) VALUES ($1, $2, 'Test')",
			"INSERT INTO user_roles (tenant_id, user_id, role_id) VALUES ($1, $2, $2)",
			"INSERT INTO user_invites (tenant_id, user_id, token_hash, expires_at) VALUES ($1, $2, uuid_send($2), now())",
			"INSERT INTO trusted_devices (tenant_id, user_id, token_hash, user_agent, ip, expires_at) VALUES ($1, $2, '', '', '', now())",
			"INSERT INTO terms_acceptances (tenant_id, user_id, version, ip, at) VALUES ($1, $2, '1', '', now())",
			`INSERT INTO files (tenant_id, key, type, size, sha256, uploaded_by)
				VALUES ($1, 'tenant/' || $1::uuid::text || '/x', 'image/png', 1, '', $2)`,
			"INSERT INTO tenant_audit_head (tenant_id, seq, hash) VALUES ($1, 0, CASE WHEN $2::uuid IS NOT NULL THEN uuid_send($1::uuid) END)",
			`INSERT INTO tenant_status_events (tenant_id, from_status, to_status, reason, note, by_user, by_name, at)
				VALUES ($1, 'setup', 'setup', 'other', '', $2, 'x', now())`,
		} {
			if _, err := tx.Exec(ctx, q, h.id, h.branch); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func pgCode(err error) string {
	var e *pgconn.PgError
	if errors.As(err, &e) {
		return e.Code
	}
	return fmt.Sprint(err)
}

const (
	denied     = "42501" // also what a row-level security violation gives
	badForeign = "23503"
)

func TestHospitalSeesOnlyItsOwnRows(t *testing.T) {
	_, deps := testenv.Open(t)
	a, b := newHospital(t, deps), newHospital(t, deps)
	for table, total := range map[string]int{"tenants": 1, "branches": 1, "departments": 1, "users": 1, "roles": 1,
		"user_roles": 1, "user_invites": 1, "trusted_devices": 1, "terms_acceptances": 1, "tenant_audit_head": 1, "files": 1} {
		err := deps.Data.InTenant(ctx, a.id, func(tx pgx.Tx) error {
			var all, others int
			q := fmt.Sprintf("SELECT count(*), count(*) FILTER (WHERE %[1]s = $1) FROM %[2]s", column(table), table)
			if err := tx.QueryRow(ctx, q, b.id).Scan(&all, &others); err != nil {
				return err
			}
			if all != total || others != 0 {
				t.Errorf("%s: hospital A sees %d rows, %d of them B's", table, all, others)
			}
			return nil
		})
		if err != nil {
			t.Fatal(table, err)
		}
	}
}

func TestHospitalCantChangeAnothersRows(t *testing.T) {
	_, deps := testenv.Open(t)
	a, b := newHospital(t, deps), newHospital(t, deps)

	for sql, want := range map[string]string{
		"INSERT INTO branches (tenant_id, name) VALUES ($1, 'planted')":                                          denied,
		"UPDATE branches SET tenant_id = $1":                                                                     denied,
		"UPDATE departments SET tenant_id = $1":                                                                  denied,
		"UPDATE tenants SET name = 'x' WHERE id = $1":                                                            denied,
		"DELETE FROM tenants WHERE id = $1":                                                                      denied,
		"INSERT INTO tenants (id, slug, name) VALUES ($1, 'planted', 'x')":                                       denied,
		"SELECT * FROM tenant_status_events WHERE tenant_id = $1":                                                denied,
		"SELECT password_hash FROM platform_users WHERE id = $1":                                                 denied,
		"SELECT * FROM platform_audit_log WHERE user_id = $1":                                                    denied,
		"SELECT set_config('role', 'hms_admin', true) WHERE $1::uuid IS NOT NULL":                                denied,
		"SELECT * FROM tenant_notes WHERE tenant_id = $1":                                                        denied,
		"SELECT * FROM provisioning_runs WHERE tenant_id = $1":                                                   denied,
		"UPDATE tenant_themes SET accent_color = '#000000' WHERE tenant_id = $1":                                 denied,
		"INSERT INTO departments (tenant_id, branch_id, name) VALUES (current_tenant_id(), $2, 'x' || $1::text)": badForeign,
	} {
		args := []any{b.id}
		if strings.Contains(sql, "$2") {
			args = append(args, b.branch)
		}
		err := deps.Data.InTenant(ctx, a.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
		if got := pgCode(err); got != want {
			t.Errorf("%s: %s, want %s", sql, got, want)
		}
	}

	for _, sql := range []string{"UPDATE branches SET name = 'hacked' WHERE tenant_id = $1", "DELETE FROM departments WHERE tenant_id = $1"} {
		err := deps.Data.InTenant(ctx, a.id, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, b.id)
			if tag.RowsAffected() != 0 {
				t.Errorf("%s changed %d rows", sql, tag.RowsAffected())
			}
			return err
		})
		if err != nil {
			t.Error(sql, err)
		}
	}
}

// raw signs in as hms_app without InTenant, on a single connection.
func raw(t *testing.T, cfg config.Config) *pgxpool.Pool {
	t.Helper()
	c, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	c.MaxConns = 1
	p, err := pgxpool.NewWithConfig(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestNoHospitalMeansNoRows(t *testing.T) {
	cfg, deps := testenv.Open(t)
	h := newHospital(t, deps)
	p := raw(t, cfg)
	empty := func(when string) {
		t.Helper()
		for _, table := range tenantTables(t) {
			var n int
			err := p.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
			if err != nil && pgCode(err) != denied {
				t.Error(table, err)
			}
			if n != 0 {
				t.Errorf("%s: %s shows %d rows", when, table, n)
			}
		}
	}
	empty("at first")
	// The same connection, after serving a hospital.
	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", h.id.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	empty("after a hospital's request")
	if _, err := p.Exec(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'x')", h.id); pgCode(err) != denied {
		t.Error("insert with no hospital set:", err)
	}
}

func TestInTenant(t *testing.T) {
	_, deps := testenv.Open(t)
	h := newHospital(t, deps)
	ran := false
	if err := deps.Data.InTenant(ctx, uuid.Nil, func(pgx.Tx) error { ran = true; return nil }); err == nil || ran {
		t.Error("ran without a hospital")
	}
	stop := errors.New("stop")
	err := deps.Data.InTenant(ctx, h.id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'half')", h.id); err != nil {
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	var n int
	if err := deps.DB.QueryRow(ctx, "SELECT count(*) FROM branches WHERE tenant_id = $1", h.id).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d branches after a failure, %v", n, err)
	}
}

func TestRefusesARoleThatIgnoresIsolation(t *testing.T) {
	cfg, deps := testenv.Open(t)
	d, err := db.Open(ctx, cfg.AdminDatabaseURL, deps.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.Ping(ctx); err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Fatal(err)
	}
}

// Hospital modules get *db.DB only. A pool, or AsPlatform, would let one see every hospital.
func TestOnlyPlatformCodeSkipsIsolation(t *testing.T) {
	allowed := map[string][]string{
		`jackc/pgx/v5/pgxpool"`:   {"db", "platform", "platformauth", "audit", "testenv", "syscheck", "deploys"},
		`"hms/internal/platform"`: {"platform", "platformauth", "tenant", "modules", "httpapi", "testenv", "apitest", "syscheck"},
		".AsPlatform(":            {"tenant", "modules", "hospitalauth", "provision", "notify", "subscription", "usage", "settings"}, // settings: the console KYC review only
	}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		module := strings.Split(filepath.ToSlash(path), "/")[1]
		for what, who := range allowed {
			if strings.Contains(string(src), what) && !slices.Contains(who, module) {
				t.Errorf("%s uses %s: module code reaches hospital data only through InTenant", path, what)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
