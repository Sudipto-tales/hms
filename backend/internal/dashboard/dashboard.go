// Package dashboard is the console's first page: what needs the team's attention, from each
// module's own Go interface. It reads no table itself.
package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/subscription"
	"hms/internal/syscheck"
	"hms/internal/tenant"
)

const (
	cacheKey   = "dashboard:v1"
	cacheFor   = 60 * time.Second
	attentionN = 50
	activityN  = 6
	renewDays  = 7
)

type Service struct {
	Redis   *redis.Client
	Tenants *tenant.Service
	Subs    *subscription.Service
	People  *hospitalauth.Service
	Team    *platformauth.Service
	Checks  Checks // nil: no System Check
	Now     func() time.Time
}

type Checks interface {
	Report(ctx context.Context) (syscheck.Report, error)
	OpenAlerts(ctx context.Context) (int, error)
}

type Item struct {
	Kind     string    `json:"kind"`            // check, setup, approval, payment, reset, grace, expired, renewing
	Check    string    `json:"check,omitempty"` // a failing check's key; Name is its name
	Value    string    `json:"value,omitempty"`
	TenantID uuid.UUID `json:"tenantId,omitzero"`
	Slug     string    `json:"slug,omitempty"`
	Name     string    `json:"name,omitempty"` // the hospital
	Person   string    `json:"person,omitempty"`
	Amount   int64     `json:"amountPaise,omitempty"`
	Method   string    `json:"method,omitempty"`
	UTR      string    `json:"utr,omitempty"`
	DaysLeft int       `json:"daysLeft"`
	Count    int       `json:"count,omitempty"` // approvals waiting
	RenewsAt time.Time `json:"renewsAt,omitzero"`
	Status   string    `json:"status,omitempty"`
}

type Category struct {
	Key      string `json:"key"`
	Live     int    `json:"live"`
	Total    int    `json:"total"`
	MRRPaise int64  `json:"mrrPaise"`
}

type Tiles struct {
	Live      int   `json:"live"`
	Total     int   `json:"total"`
	MRRPaise  int64 `json:"mrrPaise"`
	Payments  *int  `json:"payments"` // null: not for this role
	Requests  *int  `json:"requests"`
	Alerts    *int  `json:"alerts"` // open System Check alerts
	Renewing7 int   `json:"renewing7"`
	Stuck     int   `json:"stuck"`
}

type Board struct {
	Tiles      Tiles          `json:"tiles"`
	Attention  []Item         `json:"attention"`
	Categories []Category     `json:"categories"`
	Subs       map[string]int `json:"subs"` // active, grace, expired
	Activity   []audit.Row    `json:"activity"`
	At         time.Time      `json:"at"`
}

// money and resets are only for roles that act on them.
var (
	moneyKinds = []string{"payment", "approval"}
	resetKinds = []string{"reset"}
	checkKinds = []string{"check"}
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/dashboard", access.Can(platformauth.PermView), s.handle)
}

func (s *Service) handle(w http.ResponseWriter, r *http.Request) error {
	b, err := s.cached(r.Context())
	if err != nil {
		return err
	}
	p := platformauth.From(r.Context())
	money, resets := platformauth.Can(p.User.Role, platformauth.PermAccountView), platformauth.Can(p.User.Role, platformauth.PermReset)
	system := platformauth.Can(p.User.Role, platformauth.PermSystem)
	b.Attention = slices.DeleteFunc(b.Attention, func(i Item) bool {
		return !money && slices.Contains(moneyKinds, i.Kind) || !resets && slices.Contains(resetKinds, i.Kind) || !system && slices.Contains(checkKinds, i.Kind)
	})
	if !system {
		b.Tiles.Alerts = nil
	}
	if !money {
		b.Tiles.Payments = nil
	}
	if !resets {
		b.Tiles.Requests = nil
	}
	httpx.Write(w, http.StatusOK, b)
	return nil
}

func (s *Service) cached(ctx context.Context) (Board, error) {
	var b Board
	raw, err := s.Redis.Get(ctx, cacheKey).Bytes()
	if err == nil && json.Unmarshal(raw, &b) == nil {
		return b, nil
	}
	if err != nil && !errors.Is(err, redis.Nil) {
		slog.Warn("dashboard cache", "err", err)
	}
	if b, err = s.build(ctx); err != nil {
		return b, err
	}
	if raw, err := json.Marshal(b); err == nil {
		if err := s.Redis.Set(ctx, cacheKey, raw, cacheFor).Err(); err != nil {
			slog.Warn("dashboard cache", "err", err)
		}
	}
	return b, nil
}

// Forget drops the cache, for tests and for actions whose result the team expects to see at once.
func (s *Service) Forget(ctx context.Context) error { return s.Redis.Del(ctx, cacheKey).Err() }

func (s *Service) build(ctx context.Context) (b Board, err error) {
	b.At = s.Now()
	hospitals, err := s.Tenants.All(ctx)
	if err != nil {
		return b, fmt.Errorf("dashboard: %w", err)
	}
	billing, err := s.Subs.Board(ctx)
	if err != nil {
		return b, fmt.Errorf("dashboard: %w", err)
	}
	waiting, err := s.People.WaitingResets(ctx)
	if err != nil {
		return b, fmt.Errorf("dashboard: %w", err)
	}
	if b.Activity, err = s.Team.Recent(ctx, activityN); err != nil {
		return b, fmt.Errorf("dashboard: %w", err)
	}
	cats, err := s.Tenants.Categories(ctx)
	if err != nil {
		return b, fmt.Errorf("dashboard: %w", err)
	}
	keys := make([]string, 0, len(cats))
	for _, c := range cats {
		keys = append(keys, c.Code)
	}
	b = assemble(hospitals, billing, waiting, keys, b)
	s.addChecks(ctx, &b)
	return b, nil
}

// addChecks puts failing checks first: an outage comes before any one hospital's work. The
// dashboard still loads when the checker itself has trouble.
func (s *Service) addChecks(ctx context.Context, b *Board) {
	if s.Checks == nil {
		return
	}
	rep, err := s.Checks.Report(ctx)
	if err != nil {
		slog.WarnContext(ctx, "dashboard checks", "err", err)
		return
	}
	var items []Item
	for _, st := range []syscheck.Status{syscheck.Fail, syscheck.Warn} {
		for _, g := range rep.Groups {
			for _, c := range g.Checks {
				if c.Status == st {
					items = append(items, Item{Kind: "check", Check: c.Key, Name: c.Name, Status: string(c.Status), Value: c.Value})
				}
			}
		}
	}
	b.Attention = append(items, b.Attention...)
	if len(b.Attention) > attentionN {
		b.Attention = b.Attention[:attentionN]
	}
	n, err := s.Checks.OpenAlerts(ctx)
	if err != nil {
		slog.WarnContext(ctx, "dashboard alerts", "err", err)
		return
	}
	b.Tiles.Alerts = &n
}

func assemble(hospitals []tenant.Tenant, billing subscription.Board, waiting []hospitalauth.WaitingReset, catKeys []string, b Board) Board {
	byCat := map[string]*Category{}
	for _, k := range catKeys {
		b.Categories = append(b.Categories, Category{Key: k})
	}
	for i := range b.Categories {
		byCat[b.Categories[i].Key] = &b.Categories[i]
	}
	live := map[uuid.UUID]bool{}
	for _, t := range hospitals {
		b.Tiles.Total++
		c := byCat[t.Category]
		if c != nil {
			c.Total++
		}
		switch t.Status {
		case "live":
			b.Tiles.Live++
			live[t.ID] = true
			if c != nil {
				c.Live++
			}
		case "provisioning", "setup":
			b.Tiles.Stuck++
			b.Attention = append(b.Attention, Item{Kind: "setup", TenantID: t.ID, Slug: t.Slug, Name: t.Name, Status: t.Status})
		}
	}
	if billing.Approvals > 0 {
		b.Attention = append(b.Attention, Item{Kind: "approval", Count: billing.Approvals})
	}
	for _, p := range billing.Payments {
		b.Attention = append(b.Attention, Item{Kind: "payment", TenantID: p.TenantID, Slug: p.TenantSlug, Name: p.TenantName, Amount: p.AmountPaise, Method: p.Method, UTR: p.UTR})
	}
	for _, w := range waiting {
		b.Attention = append(b.Attention, Item{Kind: "reset", TenantID: w.TenantID, Name: w.Hospital, Person: w.UserName})
	}
	payments, requests := len(billing.Payments)+billing.Approvals, len(waiting)
	b.Tiles.Payments, b.Tiles.Requests = &payments, &requests
	b.Subs = map[string]int{"active": 0, "grace": 0, "expired": 0}
	cat := map[uuid.UUID]string{}
	for _, t := range hospitals {
		cat[t.ID] = t.Category
	}
	var grace, expired, renewing []Item
	for _, r := range billing.Subscriptions {
		item := Item{TenantID: r.TenantID, Slug: r.Slug, Name: r.Name, DaysLeft: r.DaysLeft, RenewsAt: r.RenewsAt, Status: r.Status}
		switch r.Status {
		case "active", "due":
			b.Subs["active"]++
		case "grace":
			b.Subs["grace"]++
			grace = append(grace, withKind(item, "grace"))
		case "expired", "archived":
			b.Subs["expired"]++
			expired = append(expired, withKind(item, "expired"))
		}
		if (r.Status == "active" || r.Status == "due" || r.Status == "grace") && live[r.TenantID] {
			b.Tiles.MRRPaise += r.MonthlyPaise
			if c := byCat[cat[r.TenantID]]; c != nil {
				c.MRRPaise += r.MonthlyPaise
			}
		}
		if (r.Status == "active" || r.Status == "due" || r.Status == "trial") && r.DaysLeft >= 0 && r.DaysLeft <= renewDays {
			b.Tiles.Renewing7++
			renewing = append(renewing, withKind(item, "renewing"))
		}
	}
	b.Attention = append(append(append(b.Attention, grace...), expired...), renewing...)
	if len(b.Attention) > attentionN {
		b.Attention = b.Attention[:attentionN]
	}
	if b.Attention == nil {
		b.Attention = []Item{}
	}
	return b
}

func withKind(i Item, kind string) Item { i.Kind = kind; return i }
