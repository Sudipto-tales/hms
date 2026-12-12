package modules

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/httpx"
	"hms/internal/modules/modulesdb"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/validate"
)

type Service struct {
	db      *db.DB
	redis   *redis.Client
	tenants *tenant.Service
	turns   map[string]chan struct{}
	// AfterPlan runs once a hospital is put on a plan.
	AfterPlan func(ctx context.Context, tenant uuid.UUID) error
}

func Open(deps *platform.Deps, tenants *tenant.Service) *Service {
	s := &Service{db: deps.Data, redis: deps.Redis, tenants: tenants, turns: map[string]chan struct{}{}}
	for _, m := range Catalogue {
		s.turns[m.Key] = make(chan struct{}, atOnce)
	}
	return s
}

// actor is the team member making a change.
type actor struct {
	platformauth.Principal
	client httpx.Client
}

func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx, q *modulesdb.Queries) error) error {
	return s.db.AsPlatform(ctx, func(tx pgx.Tx) error { return f(tx, modulesdb.New(tx)) })
}

// change is a tx after which every hospital's modules are worked out anew.
func (s *Service) change(ctx context.Context, f func(tx pgx.Tx, q *modulesdb.Queries) error) error {
	ctx = context.WithoutCancel(ctx) // hanging up must not leave the old answer cached
	if err := s.tx(ctx, f); err != nil {
		return err
	}
	if err := s.redis.Incr(ctx, changesKey).Err(); err != nil {
		return fmt.Errorf("module cache: %w", err)
	}
	return nil
}

func record(ctx context.Context, tx pgx.Tx, a actor, action, targetType, targetID string, details map[string]string) error {
	return audit.Platform(ctx, tx, audit.Event{At: time.Now(), UserID: &a.User.ID, Action: "platform." + action,
		TargetType: targetType, TargetID: targetID, Client: a.client, Details: details})
}

var (
	errNoPlan   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This plan doesn't exist."}
	errNoModule = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This module doesn't exist."}
	errNoDraft  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This plan has no draft. Please reload the page."}
	errPlanless = &httpx.Error{Status: http.StatusConflict, Code: "no_plan", Message: "Choose a plan for this hospital first."}
	errDone     = &httpx.Error{Status: http.StatusConflict, Code: "already_done", Message: "Someone already changed this. Please reload the page."}
	errTaken    = invalid("name", "Another plan already has this name.")
)

func invalid(field, problem string) error { return httpx.Invalid(validate.Fields{field: problem}) }

func works(on set, category, field string) error {
	if m, need, found := broken(on, category); found {
		return invalid(field, m.Name+" needs "+need.Name+", which is off.")
	}
	return nil
}

// Plans

type draft struct {
	category string // new plans only
	name     string // new plans only
	month    *int64
	year     *int64
	limits   Limits
	modules  []string
}

func (s *Service) checkModules(keys []string, category string) error {
	for _, key := range keys {
		if m, known := byKey[key]; !known || m.Offers[category] == No {
			return invalid("modules", "This plan can't include “"+key+"”.")
		}
	}
	return works(chosen(keys, nil), category, "modules")
}

func (s *Service) addPlan(ctx context.Context, a actor, d draft) error {
	categories, err := s.tenants.Categories(ctx)
	if err != nil {
		return err
	}
	known := false
	for _, c := range categories {
		known = known || c.Code == d.category
	}
	if !known {
		return invalid("category", "Choose one of the listed options.")
	}
	if err := s.checkModules(d.modules, d.category); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		p, err := q.AddPlan(ctx, modulesdb.AddPlanParams{Category: d.category, Name: d.name})
		if errors.Is(err, pgx.ErrNoRows) {
			return errTaken
		}
		if err != nil {
			return err
		}
		return saveDraft(ctx, tx, q, a, p, d)
	})
}

func lockPlan(ctx context.Context, q *modulesdb.Queries, id uuid.UUID) (modulesdb.Plan, error) {
	p, err := q.LockPlan(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, errNoPlan
	}
	return p, err
}

func (s *Service) editDraft(ctx context.Context, a actor, id uuid.UUID, d draft) error {
	return s.tx(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		p, err := lockPlan(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.checkModules(d.modules, p.Category); err != nil {
			return err
		}
		return saveDraft(ctx, tx, q, a, p, d)
	})
}

func saveDraft(ctx context.Context, tx pgx.Tx, q *modulesdb.Queries, a actor, p modulesdb.Plan, d draft) error {
	err := q.SaveDraft(ctx, modulesdb.SaveDraftParams{PlanID: p.ID, PriceMonthPaise: d.month, PriceYearPaise: d.year,
		MaxBranches: d.limits.Branches, MaxUsers: d.limits.Users, StorageGb: d.limits.StorageGB, Modules: d.modules})
	if err != nil {
		return err
	}
	return record(ctx, tx, a, "plan.draft_saved", "plan", p.ID.String(), map[string]string{"plan": p.Name})
}

func (s *Service) dropDraft(ctx context.Context, a actor, id uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		p, err := lockPlan(ctx, q, id)
		if err != nil {
			return err
		}
		n, err := q.DropDraft(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return errNoDraft
		}
		// A plan that was never on sale goes with its draft.
		if _, err := q.Published(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			if err := q.DropPlan(ctx, id); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		return record(ctx, tx, a, "plan.draft_discarded", "plan", id.String(), map[string]string{"plan": p.Name})
	})
}

func paise(p *int64) string {
	if p == nil {
		return "custom"
	}
	return strconv.FormatInt(*p, 10)
}

// publish puts the draft on sale. rev is the save the person saw: someone may have saved another since.
func (s *Service) publish(ctx context.Context, a actor, id uuid.UUID, rev int32) error {
	return s.tx(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		p, err := lockPlan(ctx, q, id)
		if err != nil {
			return err
		}
		d, err := q.Draft(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoDraft
		}
		if err != nil {
			return err
		}
		if d.Rev != rev {
			return errDone
		}
		if err := s.checkModules(d.Modules, p.Category); err != nil {
			return err
		}
		details := map[string]string{"plan": p.Name, "version": strconv.Itoa(int(d.Version)),
			"monthPaise": paise(d.PriceMonthPaise), "yearPaise": paise(d.PriceYearPaise), "modules": strings.Join(d.Modules, " ")}
		old, err := q.Published(ctx, id)
		if err == nil {
			details["oldMonthPaise"], details["oldYearPaise"] = paise(old.PriceMonthPaise), paise(old.PriceYearPaise)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.Publish(ctx, d.ID); err != nil {
			return err
		}
		return record(ctx, tx, a, "plan.published", "plan", id.String(), details)
	})
}

func (s *Service) updatePlan(ctx context.Context, a actor, id uuid.UUID, name string, popular, retired bool) error {
	return s.change(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error { // the plan's name is cached
		old, err := lockPlan(ctx, q, id)
		if err != nil {
			return err
		}
		err = q.UpdatePlan(ctx, modulesdb.UpdatePlanParams{ID: id, Name: name, Popular: popular, Retired: retired})
		var e *pgconn.PgError
		if errors.As(err, &e) && e.Code == "23505" {
			return errTaken
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, a, "plan.updated", "plan", id.String(), map[string]string{"plan": name, "oldName": old.Name,
			"popular": strconv.FormatBool(popular), "retired": strconv.FormatBool(retired)})
	})
}

// One hospital's plan and modules

func (s *Service) move(ctx context.Context, a actor, t tenant.Tenant, plan uuid.UUID) error {
	err := s.change(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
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
		if err != nil {
			return err
		}
		n, err := q.MoveTenant(ctx, modulesdb.MoveTenantParams{TenantID: t.ID, PlanVersionID: v.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return errDone
		}
		overrides, err := overridesOf(ctx, q, t.ID)
		if err != nil {
			return err
		}
		for key, on := range overrides {
			if on == slices.Contains(v.Modules, key) { // the plan now does the same
				if err := q.DropOverride(ctx, modulesdb.DropOverrideParams{TenantID: t.ID, ModuleKey: key}); err != nil {
					return err
				}
			}
		}
		if err := works(chosen(v.Modules, overrides), t.Category, "planId"); err != nil {
			return err
		}
		return record(ctx, tx, a, "tenant.plan_changed", "tenant", t.ID.String(),
			map[string]string{"slug": t.Slug, "plan": p.Name, "version": strconv.Itoa(int(v.Version))})
	})
	if err != nil {
		return err
	}
	return s.planChosen(ctx, t.ID)
}

func (s *Service) override(ctx context.Context, a actor, t tenant.Tenant, key string, b *overrideBody) error {
	m, known := byKey[key]
	switch {
	case !known:
		return errNoModule
	case m.Core:
		return invalid("enabled", "This module is always on.")
	case *b.Enabled && m.Offers[t.Category] == No:
		return invalid("enabled", "This module isn't offered to this kind of customer.")
	}
	return s.change(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		// Also stops two changes at once from breaking what one needs of the other.
		_, err := q.LockTenantPlan(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errPlanless
		}
		if err != nil {
			return err
		}
		row, err := q.TenantPlan(ctx, t.ID)
		if err != nil {
			return err
		}
		overrides, err := overridesOf(ctx, q, t.ID)
		if err != nil {
			return err
		}
		plan := row.PlanVersion.Modules
		if chosen(plan, overrides)[key] == *b.Enabled {
			return errDone
		}
		overrides[key] = *b.Enabled
		if err := works(chosen(plan, overrides), t.Category, "enabled"); err != nil {
			return err
		}
		billed := false
		if *b.Enabled == slices.Contains(plan, key) {
			err = q.DropOverride(ctx, modulesdb.DropOverrideParams{TenantID: t.ID, ModuleKey: key})
		} else {
			billed = *b.Billed
			err = q.SetOverride(ctx, modulesdb.SetOverrideParams{TenantID: t.ID, ModuleKey: key, Enabled: *b.Enabled,
				Billed: billed, Reason: b.Reason, ByName: a.User.Name})
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, a, "tenant.module_changed", "tenant", t.ID.String(), map[string]string{"slug": t.Slug, "module": key,
			"enabled": strconv.FormatBool(*b.Enabled), "billed": strconv.FormatBool(billed), "reason": b.Reason})
	})
}

// The kill switch

// pause and resume act on everyone when t is nil.
func (s *Service) pause(ctx context.Context, a actor, key string, t *tenant.Tenant, reason string) error {
	return s.flip(ctx, a, key, t, reason, "module.paused", func(q *modulesdb.Queries) (int64, error) {
		if t == nil {
			return q.Pause(ctx, modulesdb.PauseParams{ModuleKey: key, Reason: reason, ByName: a.User.Name})
		}
		return q.PauseFor(ctx, modulesdb.PauseForParams{TenantID: t.ID, ModuleKey: key, Reason: reason, ByName: a.User.Name})
	})
}

func (s *Service) resume(ctx context.Context, a actor, key string, t *tenant.Tenant, reason string) error {
	return s.flip(ctx, a, key, t, reason, "module.resumed", func(q *modulesdb.Queries) (int64, error) {
		if t == nil {
			return q.Resume(ctx, key)
		}
		return q.ResumeFor(ctx, modulesdb.ResumeForParams{TenantID: t.ID, ModuleKey: key})
	})
}

func (s *Service) flip(ctx context.Context, a actor, key string, t *tenant.Tenant, reason, action string, do func(*modulesdb.Queries) (int64, error)) error {
	if _, known := byKey[key]; !known {
		return errNoModule
	}
	if key == Root {
		return &httpx.Error{Status: http.StatusConflict, Code: "always_on", Message: "This part of HMS can't be paused."}
	}
	return s.change(ctx, func(tx pgx.Tx, q *modulesdb.Queries) error {
		n, err := do(q)
		if err != nil {
			return err
		}
		if n == 0 {
			return errDone
		}
		scope := "everyone"
		if t != nil {
			scope = t.Slug
		}
		return record(ctx, tx, a, action, "module", key, map[string]string{"scope": scope, "reason": reason})
	})
}
