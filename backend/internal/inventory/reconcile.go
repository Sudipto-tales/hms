package inventory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"hms/internal/db"
	"hms/internal/inventory/inventorydb"
	"hms/internal/tenant"
)

// TaskReconcile is the nightly check of every cached balance against its ledger total.
const TaskReconcile = "inventory:reconcile"

type Jobs struct {
	DB       *db.DB
	Tenants  func(context.Context) ([]tenant.Tenant, error)
	Switched func(context.Context, tenant.Tenant) (bool, error) // inventory module on
	Now      func() time.Time
}

// Reconcile counts mismatches per hospital and keeps the answer for System Check. It never
// repairs a balance: a difference is a bug to find, not a number to overwrite.
func (j *Jobs) Reconcile(ctx context.Context, _ *asynq.Task) error {
	all, err := j.Tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range all {
		on, err := j.Switched(ctx, t)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !on {
			continue
		}
		n, err := CheckLedger(ctx, j.DB, t, j.Now())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Slug, err))
			continue
		}
		if n > 0 {
			slog.WarnContext(ctx, "stock balances differ from the ledger", "tenant", t.Slug, "mismatches", n)
		}
	}
	return errors.Join(errs...)
}

// CheckLedger compares one hospital's balances with its ledger and records the count.
func CheckLedger(ctx context.Context, data *db.DB, t tenant.Tenant, now time.Time) (n int32, err error) {
	err = data.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		q := inventorydb.New(tx)
		if n, err = q.Mismatches(ctx); err != nil {
			return fmt.Errorf("mismatches: %w", err)
		}
		return q.SaveReconcile(ctx, inventorydb.SaveReconcileParams{CheckedAt: now, Mismatches: n})
	})
	return n, err
}

// LedgerHealth is the last nightly answer for System Check; checked is nil before the first run.
func LedgerHealth(ctx context.Context, data *db.DB, t tenant.Tenant) (mismatches int32, checked *time.Time, err error) {
	err = data.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		r, err := inventorydb.New(tx).Reconciled(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reconciled: %w", err)
		}
		mismatches, checked = r.Mismatches, &r.CheckedAt
		return nil
	})
	return mismatches, checked, err
}

// Mismatched answers System Check with the last nightly count.
func Mismatched(data *db.DB) func(context.Context, tenant.Tenant) (int32, error) {
	return func(ctx context.Context, t tenant.Tenant) (int32, error) {
		n, _, err := LedgerHealth(ctx, data, t)
		return n, err
	}
}
