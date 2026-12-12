package modules

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/modules/modulesdb"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

// PlanOffer is a published plan a hospital may move to. Subscriptions (step 08c) price the move.
type PlanOffer struct {
	PlanID     uuid.UUID `json:"planId"`
	VersionID  uuid.UUID `json:"versionId"`
	Name       string    `json:"name"`
	Version    int32     `json:"version"`
	Popular    bool      `json:"popular"`
	PriceMonth *int64    `json:"priceMonth"` // nil: a custom price
	PriceYear  *int64    `json:"priceYear"`
	Limits     Limits    `json:"limits"`
	Modules    []string  `json:"modules"`
}

// Price is for one cycle, before GST; nil is a custom price.
func (o PlanOffer) Price(cycle string) *int64 {
	if cycle == "monthly" {
		return o.PriceMonth
	}
	return o.PriceYear
}

func offerOf(p modulesdb.Plan, v modulesdb.PlanVersion) PlanOffer {
	return PlanOffer{p.ID, v.ID, p.Name, v.Version, p.Popular, v.PriceMonthPaise, v.PriceYearPaise, limitsOf(v), v.Modules}
}

// Offers lists the plans of a category, newest version of each, cheapest first.
func (s *Service) Offers(ctx context.Context, category string) (out []PlanOffer, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		rows, err := q.Offers(ctx, category)
		for _, r := range rows {
			out = append(out, offerOf(r.Plan, r.PlanVersion))
		}
		return err
	})
	slices.SortStableFunc(out, func(a, b PlanOffer) int {
		switch {
		case a.PriceYear == nil && b.PriceYear == nil:
			return 0
		case a.PriceYear == nil:
			return 1
		case b.PriceYear == nil:
			return -1
		}
		return int(*a.PriceYear - *b.PriceYear)
	})
	return out, err
}

// Target is the newest published version of a plan the hospital may move to.
func (s *Service) Target(ctx context.Context, t tenant.Tenant, plan uuid.UUID) (o PlanOffer, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		p, err := q.LockPlan(ctx, plan)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err != nil || p.Retired || p.Category != t.Category {
			return invalid("planId", "Choose one of the listed plans.")
		}
		v, err := q.Published(ctx, plan)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("planId", "This plan isn't published yet.")
		}
		o = offerOf(p, v)
		return err
	})
	return o, err
}

// VersionOf is a version as it was published, retired or not: what a pending change was priced by.
func (s *Service) VersionOf(ctx context.Context, id uuid.UUID) (o PlanOffer, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		r, err := q.Version(ctx, id)
		o = offerOf(r.Plan, r.PlanVersion)
		return err
	})
	return o, err
}

// Fits says whether the hospital's extra modules still work on the plan.
func (s *Service) Fits(ctx context.Context, t tenant.Tenant, o PlanOffer) error {
	return s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		overrides, err := overridesOf(ctx, q, t.ID)
		if err != nil {
			return err
		}
		for key, on := range overrides {
			if on == slices.Contains(o.Modules, key) {
				delete(overrides, key)
			}
		}
		return works(chosen(o.Modules, overrides), t.Category, "planId")
	})
}

// ErrSamePlan: the hospital is already on that plan and cycle.
var ErrSamePlan = errDone

// ApplyTx puts the hospital on a plan version and cycle inside the caller's transaction, so a payment and the
// plan it pays for land together. by is nil when nobody in the console did it. Call Changed after the commit.
func (s *Service) ApplyTx(ctx context.Context, tx pgx.Tx, by *platformauth.Principal, client httpx.Client, tenantID uuid.UUID, version uuid.UUID, cycle string) error {
	q := modulesdb.New(tx)
	moved, err := q.MoveTenant(ctx, modulesdb.MoveTenantParams{TenantID: tenantID, PlanVersionID: version})
	if err != nil {
		return err
	}
	cycled, err := q.SetCycle(ctx, modulesdb.SetCycleParams{TenantID: tenantID, Cycle: &cycle})
	if err != nil {
		return err
	}
	if moved == 0 && cycled == 0 {
		return ErrSamePlan
	}
	r, err := q.Version(ctx, version)
	if err != nil {
		return err
	}
	overrides, err := overridesOf(ctx, q, tenantID)
	if err != nil {
		return err
	}
	for key, on := range overrides {
		if on == slices.Contains(r.PlanVersion.Modules, key) { // the plan now does the same
			if err := q.DropOverride(ctx, modulesdb.DropOverrideParams{TenantID: tenantID, ModuleKey: key}); err != nil {
				return err
			}
		}
	}
	a := actor{client: client}
	if by != nil {
		a.Principal = *by
	}
	return record(ctx, tx, a, "tenant.plan_changed", "tenant", tenantID.String(),
		map[string]string{"plan": r.Plan.Name, "version": strconv.Itoa(int(r.PlanVersion.Version)), "cycle": cycle})
}

// Changed makes every hospital's modules be worked out anew.
func (s *Service) Changed(ctx context.Context) error {
	if err := s.redis.Incr(context.WithoutCancel(ctx), changesKey).Err(); err != nil {
		return fmt.Errorf("module cache: %w", err)
	}
	return nil
}

// AfterFirstPlan tells the subscription a hospital now has a plan.
func (s *Service) AfterFirstPlan(ctx context.Context, id uuid.UUID) error {
	return s.planChosen(ctx, id)
}
