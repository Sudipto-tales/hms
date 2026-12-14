package syscheck

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/subscription"
	"hms/internal/tenant"
	"hms/internal/usage"
)

// Facts are the other modules' answers the per-hospital checks need, through their Go functions.
type Facts struct {
	Tenants  func(context.Context) ([]tenant.Tenant, error)
	Subs     func(context.Context) (subscription.Board, error)
	Channels func(context.Context, time.Time) (map[uuid.UUID]notify.ChannelHealth, int, int, error)
	Admins   func(context.Context) (map[uuid.UUID]hospitalauth.AdminSafety, error)
	Failed   func(context.Context) ([]uuid.UUID, error)
	Storage  func(context.Context, tenant.Tenant) (usage.Storage, error)
	// Ledger: stock balances that differed from the stock ledger at the last nightly check. Nil: not checked.
	Ledger func(context.Context, tenant.Tenant) (int32, error)
	Now    func() time.Time
}

type Problem struct {
	Key    string `json:"key"`
	Status Status `json:"status"`
	Text   string `json:"text"`
}

type HospitalRow struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Slug     string    `json:"slug"`
	Status   Status    `json:"status"`
	Problems []Problem `json:"problems"`
}

type hospitalFacts struct {
	sub      string // "" when it has none
	channels notify.ChannelHealth
	admins   hospitalauth.AdminSafety
	failed   bool
	storage  usage.Storage
	ledger   int32
}

// judgeHospital: Doc 13's per-hospital check. Live hospitals only.
func judgeHospital(f hospitalFacts) []Problem {
	var out []Problem
	add := func(key string, s Status, text string) { out = append(out, Problem{key, s, text}) }
	switch f.sub {
	case "trial", "active", "due":
	case "grace":
		add("subscription", Warn, "Subscription in its grace period")
	case "":
		add("subscription", Fail, "No subscription")
	default:
		add("subscription", Fail, "Subscription expired")
	}
	if f.channels.Failing > 0 {
		add("channels", Warn, fmt.Sprintf("%d of its own messaging channels failing", f.channels.Failing))
	} else if f.channels.Total > 0 && f.channels.Verified == 0 {
		add("channels", Warn, "Its own messaging channels aren’t verified")
	}
	switch {
	case f.admins.Active == 0:
		add("admin", Fail, "No active Tenant Admin")
	case f.admins.NoQuestion > 0:
		add("admin", Warn, "Tenant Admin without second check (no security question)")
	}
	if f.failed {
		add("provisioning", Fail, "A provisioning step failed")
	}
	switch {
	case f.storage.Full:
		add("usage", Fail, "Storage full")
	case f.storage.Warn:
		add("usage", Warn, fmt.Sprintf("Storage at %d%%", f.storage.Percent))
	}
	if f.ledger > 0 {
		add("stock", Fail, fmt.Sprintf("%d stock balances differ from the stock ledger", f.ledger))
	}
	return out
}

func (f Facts) Hospitals(ctx context.Context) ([]HospitalRow, error) {
	all, err := f.Tenants(ctx)
	if err != nil {
		return nil, err
	}
	board, err := f.Subs(ctx)
	if err != nil {
		return nil, err
	}
	subs := map[uuid.UUID]string{}
	for _, r := range board.Subscriptions {
		subs[r.TenantID] = r.Status
	}
	channels, _, _, err := f.Channels(ctx, f.Now().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	admins, err := f.Admins(ctx)
	if err != nil {
		return nil, err
	}
	failed, err := f.Failed(ctx)
	if err != nil {
		return nil, err
	}
	var out []HospitalRow
	for _, t := range all {
		if t.Status != "live" {
			continue
		}
		st, err := f.Storage(ctx, t)
		if err != nil {
			return nil, err
		}
		var ledger int32
		if f.Ledger != nil {
			if ledger, err = f.Ledger(ctx, t); err != nil {
				return nil, err
			}
		}
		ps := judgeHospital(hospitalFacts{subs[t.ID], channels[t.ID], admins[t.ID], slices.Contains(failed, t.ID), st, ledger})
		row := HospitalRow{ID: t.ID, Name: t.Name, Slug: t.Slug, Status: OK, Problems: ps}
		for _, p := range ps {
			row.Status = Worse(row.Status, p.Status)
		}
		if row.Problems == nil {
			row.Problems = []Problem{}
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b HospitalRow) int {
		if d := rank[b.Status] - rank[a.Status]; d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (f Facts) checks() []Check {
	return []Check{
		{Key: "hospitals.setup", Group: "hospitals", Name: "Per-hospital check", Every: 15 * time.Minute, Severity: Warning,
			Threshold: "every live hospital: subscription on, channels working, a Tenant Admin with a second check, no failed step, storage under its limit, stock balances equal to the stock ledger",
			Runbook:   "Open the Hospitals tab: each problem links to the hospital. Most are fixed with the hospital's admin.", Run: f.hospitals},
		{Key: "providers.channels", Group: "providers", Name: "Tenant channels", Every: 5 * time.Minute, Severity: Warning,
			Threshold: "no failing channel; ≥ 95% delivered in the last hour",
			Runbook:   "Open the hospital's Channels tab and send a test. A provider outage hits several hospitals at once: check its status page.", Run: f.channels},
	}
}

func (f Facts) hospitals(ctx context.Context) Result {
	rows, err := f.Hospitals(ctx)
	if err != nil {
		return unknown(err)
	}
	return judgeHospitals(rows)
}

func judgeHospitals(rows []HospitalRow) Result {
	n := 0
	for _, r := range rows {
		if len(r.Problems) > 0 {
			n++
		}
	}
	v := fmt.Sprintf("%d of %d live with problems", n, len(rows))
	if n > 0 {
		// A hospital's own problem is the team's work, not an outage: a warning, never an alert.
		return Bad(Warn, v, "see the Hospitals tab")
	}
	return Okay(v)
}

func (f Facts) channels(ctx context.Context) Result {
	health, sent, failed, err := f.Channels(ctx, f.Now().Add(-time.Hour))
	if err != nil {
		return unknown(err)
	}
	failing := 0
	for _, h := range health {
		if h.Failing > 0 {
			failing++
		}
	}
	return judgeChannels(failing, sent, failed)
}

func judgeChannels(failingHospitals, sent, failed int) Result {
	total := sent + failed
	rate := 100
	if total > 0 {
		rate = 100 * sent / total
	}
	v := fmt.Sprintf("%d%% delivered (%d) · %d hospitals with a failing channel", rate, total, failingHospitals)
	// Below 20 messages an hour a few failures say little.
	switch {
	case total >= 20 && rate < 80:
		return Bad(Fail, v, "many messages failing")
	case total >= 20 && rate < 95:
		return Bad(Warn, v, "deliveries below 95%")
	case failingHospitals > 0:
		return Bad(Warn, v, "see the Hospitals tab")
	}
	return Okay(v)
}

// AddHospitals adds the per-hospital checks and the Hospitals tab.
func (a *API) AddHospitals(f Facts) {
	a.facts = &f
	a.Register(f.checks()...)
}

func (a *API) handleHospitals(w http.ResponseWriter, r *http.Request) error {
	if a.facts == nil {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Per-hospital checks aren't set up."}
	}
	rows, err := a.facts.Hospitals(r.Context())
	if err != nil {
		return err
	}
	if rows == nil {
		rows = []HospitalRow{}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"hospitals": rows})
	return nil
}
