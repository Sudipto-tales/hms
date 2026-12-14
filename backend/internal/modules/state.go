package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/httpx"
	"hms/internal/modules/modulesdb"
	"hms/internal/tenant"
)

const (
	cacheFor   = time.Minute
	changesKey = "modules:changes"
	// One slow module must leave database connections for the others.
	atOnce  = 10
	waitFor = 2 * time.Second
)

// State is what a hospital may use now. Sign-in (step 04a) sends Modules to the page.
type State struct {
	Plan    string            `json:"plan"` // empty: none yet
	Limits  Limits            `json:"limits"`
	Modules map[string]Status `json:"modules"`
}

func (s *Service) State(ctx context.Context, t tenant.Tenant) (State, error) {
	// Every change moves the counter, so what was cached before it is never read again.
	n, err := s.redis.Get(ctx, changesKey).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return State{}, fmt.Errorf("module cache: %w", err)
	}
	key := "modules:state:" + n + ":" + t.ID.String()
	var st State
	b, err := s.redis.Get(ctx, key).Bytes()
	if err == nil && json.Unmarshal(b, &st) == nil {
		return st, nil
	}
	if err != nil && !errors.Is(err, redis.Nil) {
		return State{}, fmt.Errorf("module cache: %w", err)
	}
	if st, err = s.read(ctx, t); err != nil {
		return State{}, fmt.Errorf("modules: %w", err)
	}
	if b, err = json.Marshal(st); err != nil {
		return State{}, err
	}
	return st, s.redis.Set(ctx, key, b, cacheFor).Err()
}

// Switcher tells background jobs whether a hospital has module key on now.
func (s *Service) Switcher(key string) func(context.Context, tenant.Tenant) (bool, error) {
	return func(ctx context.Context, t tenant.Tenant) (bool, error) {
		st, err := s.State(ctx, t)
		return st.Modules[key] == On, err
	}
}

func (s *Service) read(ctx context.Context, t tenant.Tenant) (st State, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		row, err := q.TenantPlan(ctx, t.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		overrides, err := overridesOf(ctx, q, t.ID)
		if err != nil {
			return err
		}
		pauses, err := q.PausedFor(ctx, t.ID)
		if err != nil {
			return err
		}
		st = State{row.Plan.Name, limitsOf(row.PlanVersion), statuses(row.PlanVersion.Modules, overrides, pauses, t.Category)}
		return nil
	})
	return st, err
}

func overridesOf(ctx context.Context, q *modulesdb.Queries, id uuid.UUID) (map[string]bool, error) {
	rows, err := q.Overrides(ctx, id)
	out := map[string]bool{}
	for _, o := range rows {
		out[o.ModuleKey] = o.Enabled
	}
	return out, err
}

var (
	errDisabled = &httpx.Error{Status: http.StatusForbidden, Code: "module_disabled", Message: "Your hospital's plan doesn't include this."}
	errPaused   = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "module_paused", Message: "This is temporarily unavailable. Please try again later."}
	errBusy     = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "module_busy", Message: "This is busy right now. Please try again in a moment."}
)

// Gate guards a module's routes: r.Module("lab", mods.Gate).
func (s *Service) Gate(r *http.Request, module string) (leave func(), err error) {
	turns, known := s.turns[module]
	if !known {
		return nil, fmt.Errorf("module %q isn't in the catalogue", module)
	}
	st, err := s.State(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return nil, err
	}
	switch st.Modules[module] {
	case On:
	case Paused:
		return nil, errPaused
	default:
		return nil, errDisabled
	}
	timer := time.NewTimer(waitFor)
	defer timer.Stop()
	select {
	case turns <- struct{}{}:
		if s.Used != nil {
			s.Used(r.Context(), tenant.From(r.Context()).ID, module)
		}
		return func() { <-turns }, nil
	case <-timer.C:
	case <-r.Context().Done():
	}
	return nil, errBusy
}

// Limits of a plan; nil is unlimited.
type Limits struct {
	Branches  *int32 `json:"branches"`
	Users     *int32 `json:"users"`
	StorageGB *int32 `json:"storageGb"`
}

func limitsOf(v modulesdb.PlanVersion) Limits { return Limits{v.MaxBranches, v.MaxUsers, v.StorageGb} }

type Limit string

const (
	Branches Limit = "branches"
	Users    Limit = "users"
)

// RoomFor refuses when the plan allows no more. Call it inside the transaction that adds the row, before
// adding it: it makes others adding the same thing wait, so two at once can't both take the last place.
func (s *Service) RoomFor(ctx context.Context, tx pgx.Tx, t tenant.Tenant, what Limit, count func(context.Context, pgx.Tx) (int, error)) error {
	st, err := s.State(ctx, t)
	if err != nil {
		return err
	}
	if st.Plan == "" {
		return &httpx.Error{Status: http.StatusPaymentRequired, Code: "no_plan", Message: "This hospital has no plan yet. Please contact HMS support."}
	}
	var limit *int32
	switch what {
	case Branches:
		limit = st.Limits.Branches
	case Users:
		limit = st.Limits.Users
	default:
		return fmt.Errorf("unknown limit %q", what)
	}
	if limit == nil {
		return nil
	}
	if err := modulesdb.New(tx).OneAtATime(ctx, "limit:"+string(what)+":"+t.ID.String()); err != nil {
		return fmt.Errorf("limit: %w", err)
	}
	n, err := count(ctx, tx)
	if err != nil {
		return err
	}
	if n >= int(*limit) {
		return &httpx.Error{Status: http.StatusPaymentRequired, Code: "limit_reached",
			Message: fmt.Sprintf("Your plan, %s, allows %d %s. Upgrade your plan or buy an add-on to add more.", st.Plan, *limit, what)}
	}
	return nil
}
