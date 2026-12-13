// Package settings is the hospital's own setup (module H0, step 12): profile, branches, tax,
// hours, security policy, and the setup checklist.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/settings/settingsdb"
	"hms/internal/tenant"
)

type Service struct {
	DB      *db.DB
	Redis   *redis.Client
	Modules *modules.Service
	Tenants Tenants
	Files   *files.Store
	Box     *crypto.Box // seals bank account numbers
	Mail    mailer.Mailer
	Admins  Admins
	Team    Team
	Room    func(ctx context.Context, tx pgx.Tx, t tenant.Tenant, size int64) error // storage left (usage.Room)
	Now     func() time.Time

	mu    sync.Mutex
	steps []Step
}

func (s *Service) in(ctx context.Context, t tenant.Tenant, f func(tx pgx.Tx, q *settingsdb.Queries) error) error {
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error { return f(tx, settingsdb.New(tx)) })
}

func policyKey(t tenant.Tenant) string { return "settings:policy:" + t.ID.String() }

// Policy is read on every signed-in request, so it is kept in Redis for a minute; saving drops it.
func (s *Service) Policy(ctx context.Context, t tenant.Tenant) (hospitalauth.Policy, error) {
	var p hospitalauth.Policy
	if raw, err := s.Redis.Get(ctx, policyKey(t)).Bytes(); err == nil && json.Unmarshal(raw, &p) == nil {
		return p, nil
	} else if err != nil && !errors.Is(err, redis.Nil) {
		slog.WarnContext(ctx, "policy cache", "err", err)
	}
	err := s.in(ctx, t, func(_ pgx.Tx, q *settingsdb.Queries) error {
		r, err := q.Security(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			p = hospitalauth.DefaultPolicy
			return nil
		}
		p = hospitalauth.Policy{IdleMinutes: int(r.IdleMinutes), StaffSecondCheck: r.StaffSecondCheck, SupportAccess: r.SupportAccess, PasswordDays: int(r.PasswordDays)}
		return err
	})
	if err != nil {
		return p, fmt.Errorf("policy: %w", err)
	}
	if b, err := json.Marshal(p); err == nil {
		s.Redis.Set(ctx, policyKey(t), b, time.Minute)
	}
	return p, nil
}

// TaxRule is a service type's GST. RateBP is in basis points (500 = 5%) so money never meets floats.
type TaxRule struct {
	ID      *uuid.UUID `json:"id"` // nil: a default not yet saved
	Service string     `json:"service"`
	Code    string     `json:"code"` // HSN or SAC
	Exempt  bool       `json:"exempt"`
	RateBP  int        `json:"rateBp"`
}

// DefaultTax is shown until the admin saves the list. Rates as of GST 2.0 (22 Sep 2025); the
// page asks the admin to check them with their accountant before saving.
var DefaultTax = []TaxRule{
	{nil, "Consultation & treatment", "9993", true, 0},
	{nil, "Lab & diagnostics", "9993", true, 0},
	{nil, "Room rent > ₹5,000/day (non-ICU)", "9993", false, 500},
	{nil, "Pharmacy — medicines", "3004", false, 500},
	{nil, "Cosmetic procedures", "", false, 1800},
}

var HourServices = []string{"opd", "lab", "pharmacy"}

var defaultHours = map[string][2]string{"opd": {"09:00", "19:00"}, "lab": {"07:00", "21:00"}, "pharmacy": {"09:00", "21:00"}}

// Step is one item of the Tenant Admin's setup checklist (Doc 09 §1.2). Each module registers
// its own; Done reads real data, never a tick by hand.
type Step struct {
	Key, Title, Sub, Icon, Nav string
	Categories                 []string // hospital, clinic, shop; empty: all
	Required                   bool
	Order                      int
	Done                       func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error)
}

func (s *Service) Register(steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range steps {
		if st.Key == "" || st.Done == nil || slices.ContainsFunc(s.steps, func(o Step) bool { return o.Key == st.Key }) {
			panic("settings: bad checklist step " + st.Key)
		}
		s.steps = append(s.steps, st)
	}
	slices.SortStableFunc(s.steps, func(a, b Step) int { return a.Order - b.Order })
}

type Item struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Sub      string `json:"sub"`
	Icon     string `json:"icon"`
	Nav      string `json:"nav"`
	Required bool   `json:"required"`
	Done     bool   `json:"done"`
}

func (s *Service) Checklist(ctx context.Context, t tenant.Tenant) ([]Item, error) {
	s.mu.Lock()
	steps := slices.Clone(s.steps)
	s.mu.Unlock()
	out := []Item{}
	err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		for _, st := range steps {
			if len(st.Categories) > 0 && !slices.Contains(st.Categories, t.Category) {
				continue
			}
			done, err := st.Done(ctx, tx, t)
			if err != nil {
				return fmt.Errorf("checklist %s: %w", st.Key, err)
			}
			out = append(out, Item{st.Key, st.Title, st.Sub, st.Icon, st.Nav, st.Required, done})
		}
		return nil
	})
	return out, err
}

// ownSteps: what step 12a can tell is done.
func ownSteps() []Step {
	return []Step{
		{Key: "profile", Title: "Hospital profile", Sub: "Legal name, registration no., address", Icon: "building-2", Nav: "/settings?tab=profile", Required: true, Order: 10,
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				p, err := settingsdb.New(tx).Profile(ctx, t.ID)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return p.LegalName != "" && p.RegNo != "" && p.Address != "", err
			}},
		{Key: "tax", Title: "Tax & GST", Sub: "Check the GST of each service type", Icon: "receipt", Nav: "/settings?tab=billing", Required: true, Order: 20,
			Categories: []string{"hospital", "shop"},
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				b, err := settingsdb.New(tx).Billing(ctx, t.ID)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return b.TaxReviewedAt != nil, err
			}},
		{Key: "departments", Title: "Departments", Sub: "OPD, lab, wards and support", Icon: "layout-grid", Nav: "/departments", Required: true, Order: 25, Categories: []string{"hospital"},
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				deps, err := tenant.DepartmentsOf(ctx, tx, t, nil)
				return slices.ContainsFunc(deps, func(d tenant.Department) bool { return d.Active }), err
			}},
		{Key: "fees", Title: "Consultation fees & tariffs", Sub: "Prices of your services", Icon: "indian-rupee", Nav: "/settings?tab=prices", Required: true, Order: 40,
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				n, err := settingsdb.New(tx).PricedTariffs(ctx, t.ID)
				return n > 0, err
			}},
		{Key: "account", Title: "Billing contact & account", Sub: "PAN, billing address, bank and KYC papers", Icon: "landmark", Nav: "/account", Required: true, Order: 90,
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				q := settingsdb.New(tx)
				a, err := q.Account(ctx, t.ID)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil || a.Pan == nil || a.Line1 == "" {
					return false, err
				}
				if _, err := q.Bank(ctx, t.ID); err != nil {
					return false, ignoreNoRows(err)
				}
				docs, err := q.Kyc(ctx, t.ID)
				// Sent is enough: KYC review blocks nothing (G30).
				return len(docs) >= 3, err
			}},
		{Key: "branches", Title: "Branches", Sub: "Name and area of each branch", Icon: "git-branch", Nav: "/settings?tab=branches", Order: 30, Categories: []string{"hospital"},
			Done: func(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (bool, error) {
				bs, err := tenant.BranchesOf(ctx, tx, t)
				return err == nil && len(bs) > 0 && !slices.ContainsFunc(bs, func(b tenant.Branch) bool { return b.Active && b.Area == "" }), err
			}},
	}
}

type Tenants interface {
	BuyerOf(ctx context.Context, id uuid.UUID) (tenant.Buyer, error)
	Get(ctx context.Context, id uuid.UUID) (tenant.Tenant, error)
}

type Admins interface {
	Admins(ctx context.Context, id uuid.UUID) ([]hospitalauth.Contact, error)
}

// Team names platform reviewers.
type Team interface {
	Names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// Open: the caller sets Files, Box, Mail, Admins, Team and Room.
func Open(data *db.DB, rdb *redis.Client, mods *modules.Service, tenants Tenants) *Service {
	s := &Service{DB: data, Redis: rdb, Modules: mods, Tenants: tenants, Now: time.Now}
	s.Register(ownSteps()...)
	return s
}

func ignoreNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}
