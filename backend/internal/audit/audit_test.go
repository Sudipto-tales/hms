package audit

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/httpx"
	"hms/internal/testenv"
)

func write(t *testing.T, tx pgx.Tx, action string) {
	t.Helper()
	u := uuid.New()
	err := Platform(context.Background(), tx, Event{At: time.Now(), UserID: &u, Action: action, TargetType: "test",
		Client: httpx.Client{IP: "1.2.3.4", UserAgent: "Tést <>&"}, Details: map[string]string{"z": "১", "a": "<b>"}})
	if err != nil {
		t.Fatal(err)
	}
}

// inTx rolls back, so a test may damage the log.
func inTx(t *testing.T, f func(pgx.Tx)) {
	t.Helper()
	tx, err := testenv.Owner(t).BeginTx(context.Background(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	f(tx)
}

func TestChangedLogIsDetected(t *testing.T) {
	for name, damage := range map[string]string{
		"edited":       "UPDATE platform_audit_log SET action = 'x' WHERE seq = (SELECT max(seq) - 1 FROM platform_audit_log)",
		"details":      `UPDATE platform_audit_log SET details = '{"a":"c"}' WHERE seq = (SELECT max(seq) FROM platform_audit_log)`,
		"deleted":      "DELETE FROM platform_audit_log WHERE seq = (SELECT max(seq) - 1 FROM platform_audit_log)",
		"tail deleted": "DELETE FROM platform_audit_log WHERE seq = (SELECT max(seq) FROM platform_audit_log)",
		"all deleted":  "DELETE FROM platform_audit_log",
	} {
		t.Run(name, func(t *testing.T) {
			inTx(t, func(tx pgx.Tx) {
				ctx := context.Background()
				for i := range 3 {
					write(t, tx, "test."+strconv.Itoa(i))
				}
				if err := Verify(ctx, tx); err != nil {
					t.Fatal("untouched log:", err)
				}
				if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(ctx, damage); err != nil {
					t.Fatal(err)
				}
				if err := Verify(ctx, tx); !errors.Is(err, ErrBroken) {
					t.Fatal("damage not noticed:", err)
				}
			})
		})
	}
}

func TestInsertOnly(t *testing.T) {
	for _, sql := range []string{"UPDATE platform_audit_log SET action = 'x'", "DELETE FROM platform_audit_log", "TRUNCATE platform_audit_log"} {
		inTx(t, func(tx pgx.Tx) {
			write(t, tx, "test")
			if _, err := tx.Exec(context.Background(), sql); err == nil {
				t.Errorf("%s was allowed", sql)
			}
		})
	}
}

// Removing the trigger wouldn't help: the app's own role has no right to change rows.
func TestConsoleRoleMayOnlyAdd(t *testing.T) {
	_, deps := testenv.Open(t)
	for _, sql := range []string{"UPDATE platform_audit_log SET action = 'x'", "DELETE FROM platform_audit_log", "TRUNCATE platform_audit_log"} {
		var e *pgconn.PgError
		if _, err := deps.DB.Exec(context.Background(), sql); !errors.As(err, &e) || e.Code != "42501" {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

func TestWritersAtTheSameTime(t *testing.T) {
	_, deps := testenv.Open(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			err := pgx.BeginFunc(context.Background(), deps.DB, func(tx pgx.Tx) error {
				return Platform(context.Background(), tx, Event{At: time.Now(), Action: "test.parallel"})
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := Maintain(deps.DB)(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestLateRowsStillFit(t *testing.T) {
	inTx(t, func(tx pgx.Tx) {
		err := Platform(context.Background(), tx, Event{At: time.Now().AddDate(5, 0, 0), Action: "test.future"})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestHospitalLog(t *testing.T) {
	_, deps := testenv.Open(t)
	ctx := context.Background()
	for name, damage := range map[string]string{
		"edited":       "UPDATE tenant_audit_log SET action = 'x' WHERE tenant_id = $1 AND seq = 2",
		"deleted":      "DELETE FROM tenant_audit_log WHERE tenant_id = $1 AND seq = 1",
		"tail deleted": "DELETE FROM tenant_audit_log WHERE tenant_id = $1 AND seq = 3",
		"moved":        "UPDATE tenant_audit_log SET tenant_id = gen_random_uuid() WHERE tenant_id = $1",
	} {
		inTx(t, func(tx pgx.Tx) {
			id := uuid.New()
			if _, err := tx.Exec(ctx, "INSERT INTO tenants (id, slug, name) VALUES ($1::uuid, 't' || left(replace($1::uuid::text, '-', ''), 20), 'x')", id); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if err := Tenant(ctx, tx, id, Event{At: time.Now(), Action: "test"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := Verify(ctx, tx); err != nil {
				t.Fatal("untouched log:", err)
			}
			if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, damage, id); err != nil {
				t.Fatal(err)
			}
			if err := Verify(ctx, tx); !errors.Is(err, ErrBroken) {
				t.Error(name, "not noticed:", err)
			}
		})
	}
	var e *pgconn.PgError
	err := deps.Data.InTenant(ctx, uuid.New(), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM tenant_audit_log")
		return err
	})
	if !errors.As(err, &e) || e.Code != "42501" {
		t.Error("a hospital may delete its log:", err)
	}
	if _, err := deps.DB.Exec(ctx, "UPDATE tenant_audit_log SET action = 'x'"); !errors.As(err, &e) || e.Code != "42501" {
		t.Error("the console may change it:", err)
	}
}
