package modules

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/modules/modulesdb"
)

// Billing is what a hospital's subscription charges for. Subscriptions (step 08) read it here.
type Billing struct {
	Plan        string
	PlanID      uuid.UUID
	VersionID   uuid.UUID
	Version     int32
	PriceMonth  *int64
	PriceYear   *int64
	Cycle       string // monthly or yearly
	PricePaise  *int64 // for one cycle, before GST; nil: a custom price
	TrialEndsAt *time.Time
	Limits      Limits
}

// BillingOf: ok is false while the hospital has no plan.
func (s *Service) BillingOf(ctx context.Context, tenant uuid.UUID) (b Billing, ok bool, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		row, err := q.TenantPlan(ctx, tenant)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		ok = true
		// A plan chosen in the console, not the wizard, has no cycle yet.
		b = Billing{Plan: row.Plan.Name, PlanID: row.Plan.ID, VersionID: row.PlanVersion.ID, Version: row.PlanVersion.Version,
			PriceMonth: row.PlanVersion.PriceMonthPaise, PriceYear: row.PlanVersion.PriceYearPaise, Cycle: "yearly", TrialEndsAt: row.TrialEndsAt,
			Limits: limitsOf(row.PlanVersion), PricePaise: row.PlanVersion.PriceYearPaise}
		if row.Cycle != nil && *row.Cycle == "monthly" {
			b.Cycle, b.PricePaise = "monthly", row.PlanVersion.PriceMonthPaise
		}
		return nil
	})
	return b, ok, err
}

// WithPlan lists every hospital that has a plan.
func (s *Service) WithPlan(ctx context.Context) (ids []uuid.UUID, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		ids, err = q.TenantsWithPlan(ctx)
		return err
	})
	return ids, err
}

// planChosen tells the subscription a hospital now has a plan. Set when the services are wired.
func (s *Service) planChosen(ctx context.Context, tenant uuid.UUID) error {
	if s.AfterPlan == nil {
		return nil
	}
	return s.AfterPlan(ctx, tenant)
}
