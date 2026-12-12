package modules

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/modules/modulesdb"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

// Choice is what a new hospital starts with.
type Choice struct {
	Plan    uuid.UUID
	Cycle   string // monthly or yearly
	Trial   int32  // days; 0 is none
	Modules map[string]bool
}

// differences leaves out what the plan does anyway, and refuses what can't work.
func (c Choice) differences(plan []string, category string) (map[string]bool, error) {
	out := map[string]bool{}
	for key, on := range c.Modules {
		m, known := byKey[key]
		if !known || m.Core || (on && m.Offers[category] == No) {
			return nil, invalid("modules", "“"+key+"” can't be changed for this hospital.")
		}
		if on != slices.Contains(plan, key) {
			out[key] = on
		}
	}
	return out, works(chosen(plan, out), category, "modules")
}

// Check says whether a new hospital may start with c, and which kind of customer its plan is for.
func (s *Service) Check(ctx context.Context, c Choice) (category string, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		p, err := q.LockPlan(ctx, c.Plan)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		v, verr := q.Published(ctx, c.Plan)
		if verr != nil && !errors.Is(verr, pgx.ErrNoRows) {
			return verr
		}
		if err != nil || verr != nil || p.Retired {
			return invalid("planId", "Choose one of the listed plans.")
		}
		category = p.Category
		_, err = c.differences(v.Modules, category)
		return err
	})
	return category, err
}

// Start puts a new hospital on its plan. Doing it again changes nothing.
func (s *Service) Start(ctx context.Context, t tenant.Tenant, c Choice) error {
	by := actor{platformauth.From(ctx), httpx.Client{}}
	err := s.change(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		p, err := q.LockPlan(ctx, c.Plan)
		if err != nil {
			return err
		}
		v, err := q.Published(ctx, c.Plan)
		if err != nil {
			return err
		}
		extra, err := c.differences(v.Modules, t.Category)
		if err != nil {
			return err
		}
		if _, err := q.MoveTenant(ctx, modulesdb.MoveTenantParams{TenantID: t.ID, PlanVersionID: v.ID}); err != nil {
			return err
		}
		if err := q.SetTerms(ctx, modulesdb.SetTermsParams{TenantID: t.ID, Cycle: c.Cycle, TrialDays: c.Trial}); err != nil {
			return err
		}
		for _, key := range slices.Sorted(maps.Keys(extra)) {
			if err := q.SetOverride(ctx, modulesdb.SetOverrideParams{TenantID: t.ID, ModuleKey: key, Enabled: extra[key], Billed: extra[key],
				Reason: "Chosen when the hospital was added", ByName: by.User.Name}); err != nil {
				return err
			}
		}
		return record(ctx, tx, by, "tenant.plan_changed", "tenant", t.ID.String(), map[string]string{"slug": t.Slug, "plan": p.Name,
			"version": strconv.Itoa(int(v.Version)), "cycle": c.Cycle, "trialDays": strconv.Itoa(int(c.Trial))})
	})
	if err != nil {
		return err
	}
	return s.planChosen(ctx, t.ID)
}
