package subscription

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
)

// Kinds of plan change (Doc 08 §6, G11): at once, an upgrade paid by the difference, or at the next renewal.
const (
	ChangeNow     = "now"
	ChangeUpgrade = "upgrade"
	ChangeRenewal = "renewal"
)

const upgradeDueIn = 7 * 24 * time.Hour

var (
	errChangeWait = &httpx.Error{Status: http.StatusConflict, Code: "change_wait",
		Message: "The invoice for the next period is already out. Change the plan once it is paid."}
	errChangePending = &httpx.Error{Status: http.StatusConflict, Code: "change_pending",
		Message: "A plan change is already waiting. Cancel it first to choose another."}
	errNoChange     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "No plan change is waiting."}
	errChangeBilled = &httpx.Error{Status: http.StatusConflict, Code: "change_invoiced",
		Message: "An invoice for this change is already out, so it can't be cancelled. It applies once the invoice is paid."}
	errCustomChange = &httpx.Error{Status: http.StatusConflict, Code: "custom_price",
		Message: "This plan has a custom price. Please contact HMS to move to it."}
)

// changeIn is what decides how a plan change happens.
type changeIn struct {
	status           string
	started, renews  time.Time
	now              time.Time
	fromVersion      uuid.UUID
	fromCycle        string
	fromPrice        *int64 // in fromCycle
	toVersion        uuid.UUID
	toCycle          string
	toPrice          *int64 // in toCycle
	toPriceSameCycle *int64 // in fromCycle
}

// changeKind is the rule of step 08c. It never decides money by itself: an upgrade's amount is prorate's.
func changeKind(c changeIn) (string, error) {
	switch {
	case c.fromVersion == c.toVersion && c.fromCycle == c.toCycle:
		return "", modules.ErrSamePlan
	case c.fromPrice == nil || c.toPrice == nil:
		return ChangeNow, nil // nothing to invoice automatically
	case c.status == Trial:
		return ChangeNow, nil
	case c.status != Active:
		return "", errChangeWait
	case c.renews.Equal(c.started):
		return ChangeNow, nil // just started without a trial: nothing paid yet, the first invoice will use the new plan
	case !c.now.Before(c.renews):
		return "", errChangeWait // the renewal invoice is late, not missing
	case c.toCycle == c.fromCycle && *c.toPriceSameCycle > *c.fromPrice:
		if _, _, taxable := prorate(*c.fromPrice, *c.toPriceSameCycle, c.renews, c.now, c.fromCycle); taxable > 0 {
			return ChangeUpgrade, nil
		}
		return ChangeNow, nil
	}
	return ChangeRenewal, nil
}

func prev(renews time.Time, cycle string) time.Time {
	if cycle == "monthly" {
		return renews.AddDate(0, -1, 0)
	}
	return renews.AddDate(-1, 0, 0)
}

// prorate is the difference for the days left of the paid period, to the paisa, halves up.
func prorate(oldPrice, newPrice int64, renews, now time.Time, cycle string) (days, period int, taxable int64) {
	end := day(renews)
	days = daysLeft(renews, now)
	period = int(end.Sub(day(prev(renews, cycle))).Hours()/24 + 0.5)
	if days <= 0 || period <= 0 || newPrice <= oldPrice {
		return max(days, 0), period, 0
	}
	days = min(days, period)
	n := (newPrice - oldPrice) * int64(days)
	return days, period, (2*n + int64(period)) / (2 * int64(period))
}

// usage is what the hospital uses now, checked against a smaller plan.
type usage struct{ logins, branches int64 }

func (s *Service) usageOf(ctx context.Context, id uuid.UUID, buyer tenant.Buyer) (u usage, err error) {
	u.branches = buyer.Branches
	u.logins, err = s.People.Logins(ctx, id)
	return u, err
}

func overLimit(l modules.Limits, u usage) string {
	switch {
	case l.Branches != nil && u.branches > int64(*l.Branches):
		return fmt.Sprintf("the new plan allows %d branches and the hospital has %d", *l.Branches, u.branches)
	case l.Users != nil && u.logins > int64(*l.Users):
		return fmt.Sprintf("the new plan allows %d staff logins and the hospital has %d", *l.Users, u.logins)
	}
	return ""
}

func errOverLimit(why string) error {
	return &httpx.Error{Status: http.StatusConflict, Code: "over_limit",
		Message: "This plan is too small: " + why + ". Switch off what isn't needed first."}
}

// requester is who asks for a change: someone in the console, or the hospital's admin.
type requester struct {
	console  *actor
	hospital *hospitalUser
}

type hospitalUser struct {
	id     uuid.UUID
	name   string
	client httpx.Client
}

func (r requester) source() string {
	if r.console != nil {
		return "console"
	}
	return "hospital"
}

func (r requester) id() uuid.UUID {
	if r.console != nil {
		return r.console.User.ID
	}
	return r.hospital.id
}

func (r requester) name() string {
	if r.console != nil {
		return r.console.User.Name
	}
	return r.hospital.name
}

func (r requester) principal() *platformauth.Principal {
	if r.console != nil {
		return &r.console.Principal
	}
	return nil
}

func (r requester) client() httpx.Client {
	if r.console != nil {
		return r.console.client
	}
	return r.hospital.client
}

// audit records the request in the console's log, and also in the hospital's when its admin asked.
func (r requester) audit(ctx context.Context, tx pgx.Tx, action string, tenantID uuid.UUID, details map[string]string) error {
	if r.hospital != nil {
		if err := audit.Tenant(ctx, tx, tenantID, audit.Event{At: time.Now(), UserID: &r.hospital.id, Action: "subscription." + action,
			TargetType: "subscription", TargetID: tenantID.String(), Client: r.hospital.client, Details: details}); err != nil {
			return err
		}
	}
	details["source"] = r.source()
	details["by"] = r.name()
	return record(ctx, tx, r.console, "subscription."+action, tenantID, details)
}

type side struct {
	Name       string `json:"name"`
	Version    int32  `json:"version"`
	Cycle      string `json:"cycle"`
	PricePaise *int64 `json:"pricePaise"`
}

// Quote is what a change will cost and when it starts, shown before it is confirmed.
type Quote struct {
	Kind         string     `json:"kind"`
	From         side       `json:"from"`
	To           side       `json:"to"`
	Days         int        `json:"days,omitempty"`
	PeriodDays   int        `json:"periodDays,omitempty"`
	TaxablePaise int64      `json:"taxablePaise"`
	TaxPaise     int64      `json:"taxPaise"`
	TotalPaise   int64      `json:"totalPaise"`
	AppliesAt    *time.Time `json:"appliesAt,omitempty"` // renewal: the renewal date
}

// ChangeOut is a pending change, as both sides show it.
type ChangeOut struct {
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	From        string     `json:"from"`
	To          string     `json:"to"`
	FromCycle   string     `json:"fromCycle"`
	ToCycle     string     `json:"toCycle"`
	Source      string     `json:"source"`
	By          string     `json:"by"`
	At          time.Time  `json:"at"`
	InvoiceID   *uuid.UUID `json:"invoiceId"` // the invoice that applies it when paid
	Cancellable bool       `json:"cancellable"`
}

func toChange(c subdb.PlanChange) *ChangeOut {
	inv := c.UpgradeInvoiceID
	if inv == nil {
		inv = c.RenewalInvoiceID
	}
	return &ChangeOut{c.ID, c.Kind, c.FromName, c.ToName, c.FromCycle, c.ToCycle, c.Source, c.ByName, c.RequestedAt, inv, inv == nil}
}

// planned is a change worked out under the subscription's lock.
type planned struct {
	kind   string
	quote  Quote
	target modules.PlanOffer
	cycle  string
	period struct{ start, end time.Time }
	desc   string
}

// changeFacts are read before anything is locked.
type changeFacts struct {
	*facts
	to    modules.PlanOffer
	cycle string
}

func (s *Service) changeFactsOf(ctx context.Context, t tenant.Tenant, plan uuid.UUID, cycle string) (cf changeFacts, err error) {
	if cf.facts, err = s.factsOf(ctx, t.ID); err != nil {
		return cf, err
	}
	if cf.to, err = s.Plans.Target(ctx, t, plan); err != nil {
		return cf, err
	}
	if cycle == "" {
		cycle = cf.plan.Cycle
	}
	if cycle == "" {
		cycle = "yearly"
	}
	cf.cycle = cycle
	if err := s.Plans.Fits(ctx, t, cf.to); err != nil {
		return cf, err
	}
	if cf.change == nil { // factsOf reads usage only for a pending change
		cf.usage, err = s.usageOf(ctx, t.ID, cf.buyer)
	}
	return cf, err
}

func (s *Service) plan(cf changeFacts, sub subdb.Subscription, set *subdb.PlatformSetting, now time.Time) (p planned, err error) {
	from, to := cf.plan, cf.to
	price := func(o modules.Billing, cycle string) *int64 {
		if cycle == "monthly" {
			return o.PriceMonth
		}
		return o.PriceYear
	}
	p.kind, err = changeKind(changeIn{status: sub.Status, started: sub.StartedAt, renews: sub.RenewsAt, now: now,
		fromVersion: from.VersionID, fromCycle: from.Cycle, fromPrice: price(from, from.Cycle),
		toVersion: to.VersionID, toCycle: cf.cycle, toPrice: to.Price(cf.cycle), toPriceSameCycle: to.Price(from.Cycle)})
	if err != nil {
		return p, err
	}
	if why := overLimit(to.Limits, cf.usage); why != "" {
		return p, errOverLimit(why)
	}
	p.target, p.cycle = to, cf.cycle
	p.quote = Quote{Kind: p.kind, From: side{from.Plan, from.Version, from.Cycle, price(from, from.Cycle)},
		To: side{to.Name, to.Version, cf.cycle, to.Price(cf.cycle)}}
	switch p.kind {
	case ChangeRenewal:
		p.quote.AppliesAt = &sub.RenewsAt
	case ChangeUpgrade:
		if set == nil {
			return p, errNoSettings
		}
		code, _ := placeOf(cf.buyer.GSTIN, cf.buyer.State)
		if code == "" {
			return p, errNoState
		}
		var taxable int64
		p.quote.Days, p.quote.PeriodDays, taxable = prorate(*price(from, from.Cycle), *to.Price(from.Cycle), sub.RenewsAt, now, from.Cycle)
		tax := taxOf(taxable, code == set.Gstin[:2])
		p.quote.TaxablePaise, p.quote.TaxPaise, p.quote.TotalPaise = tax.Taxable, tax.Total-tax.Taxable, tax.Total
		p.period.start, p.period.end = day(now), day(sub.RenewsAt).AddDate(0, 0, -1)
		p.desc = fmt.Sprintf("Upgrade from HMS %s (v%d) to %s (v%d), %d of %d days, %s to %s", from.Plan, from.Version, to.Name, to.Version,
			p.quote.Days, p.quote.PeriodDays, date(p.period.start), date(p.period.end))
	}
	return p, nil
}

func (s *Service) settingsOrNil(ctx context.Context, q *subdb.Queries) (*subdb.PlatformSetting, error) {
	set, err := q.Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &set, err
}

// changeResult is what a confirmed change did.
type changeResult struct {
	Quote
	Applied bool       `json:"applied"`
	Change  *ChangeOut `json:"change,omitempty"`
	Invoice *uuid.UUID `json:"invoiceId,omitempty"` // an upgrade's invoice, to pay now
}

// changePlan quotes (preview) or makes a plan change. A hospital with no plan or subscription yet is simply put on it.
func (s *Service) changePlan(ctx context.Context, by requester, t tenant.Tenant, plan uuid.UUID, cycle string, preview bool) (res changeResult, err error) {
	cf, err := s.changeFactsOf(ctx, t, plan, cycle)
	if err != nil {
		return res, err
	}
	if by.hospital != nil && (cf.to.Price(cf.cycle) == nil || !cf.hasPlan || cf.plan.PricePaise == nil) {
		return res, errCustomChange
	}
	ctx = context.WithoutCancel(ctx)
	first := false
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		sub, err := q.Lock(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !cf.hasPlan {
			if preview {
				res.Quote = Quote{Kind: ChangeNow, To: side{cf.to.Name, cf.to.Version, cf.cycle, cf.to.Price(cf.cycle)}}
				return nil
			}
			first = true
			res.Kind, res.Applied = ChangeNow, true
			return s.Plans.ApplyTx(ctx, tx, by.principal(), by.client(), t.ID, cf.to.VersionID, cf.cycle)
		}
		if err != nil {
			return err
		}
		if _, err := q.LockPendingChange(ctx, t.ID); err == nil {
			return errChangePending
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		set, err := s.settingsOrNil(ctx, q)
		if err != nil {
			return err
		}
		now := s.Now()
		p, err := s.plan(cf, sub, set, now)
		if err != nil {
			return err
		}
		res.Quote = p.quote
		if preview {
			return nil
		}
		details := map[string]string{"kind": p.kind, "from": cf.plan.Plan, "to": p.target.Name, "cycle": p.cycle}
		switch p.kind {
		case ChangeNow:
			res.Applied = true
			if err := s.Plans.ApplyTx(ctx, tx, by.principal(), by.client(), t.ID, p.target.VersionID, p.cycle); err != nil {
				return err
			}
			return by.audit(ctx, tx, "plan_change_applied", t.ID, details)
		case ChangeUpgrade:
			inv, err := s.addInvoice(ctx, tx, q, t, cf.buyer, by.console, newInvoice{kind: "upgrade", start: p.period.start, end: p.period.end,
				due: minTime(now.Add(upgradeDueIn), sub.RenewsAt), taxable: p.quote.TaxablePaise, desc: p.desc})
			if err != nil {
				return err
			}
			res.Invoice = &inv.ID
			details["invoice"] = inv.Number
		}
		var invID *uuid.UUID
		if p.kind == ChangeUpgrade {
			invID = res.Invoice
		}
		c, err := q.AddChange(ctx, subdb.AddChangeParams{TenantID: t.ID, Kind: p.kind, FromVersionID: cf.plan.VersionID, ToVersionID: p.target.VersionID,
			FromCycle: cf.plan.Cycle, ToCycle: p.cycle, FromName: cf.plan.Plan, ToName: p.target.Name, UpgradeInvoiceID: invID,
			Source: by.source(), ByUser: by.id(), ByName: by.name(), RequestedAt: now})
		if err != nil {
			return err
		}
		res.Change = toChange(c)
		if err := by.audit(ctx, tx, "plan_change_requested", t.ID, details); err != nil {
			return err
		}
		if p.kind == ChangeUpgrade {
			inv, err := q.Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: *invID})
			if err != nil {
				return err
			}
			// Credit pays it like any invoice, and may apply the change at once.
			if err := s.useCredit(ctx, tx, q, &sub, inv, cf.plan.Cycle); err != nil {
				return err
			}
			if after, err := q.Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: *invID}); err != nil {
				return err
			} else if after.Status == "paid" {
				res.Applied, res.Change = true, nil
			}
		}
		return nil
	})
	if err != nil || preview {
		return res, err
	}
	if first {
		if err := s.Plans.AfterFirstPlan(ctx, t.ID); err != nil {
			return res, err
		}
	}
	if err := s.forget(ctx, t.ID); err != nil {
		return res, err
	}
	if !res.Applied || by.console != nil {
		s.tellChange(ctx, t, res)
	}
	return res, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// tellChange emails the hospital's admins what was asked and what happens next.
func (s *Service) tellChange(ctx context.Context, t tenant.Tenant, res changeResult) {
	page := s.Tenants.URL(t) + "/subscription"
	to := fmt.Sprintf("%s (%s)", res.To.Name, res.To.Cycle)
	var m mailer.Message
	switch {
	case res.Applied:
		m = mailer.Message{Subject: "HMS: your plan is now " + res.To.Name, Text: fmt.Sprintf(
			"Hello,\n\n%s is now on %s. New modules and limits apply from now.\n\n%s\n", t.Name, to, page)}
	case res.Kind == ChangeUpgrade:
		m = mailer.Message{Subject: "HMS: invoice for your upgrade to " + res.To.Name, Text: fmt.Sprintf(
			"Hello,\n\nAn invoice of %s (including GST) is out for %s's upgrade to %s, for the %d days left of this period.\n"+
				"The new plan starts as soon as HMS verifies the payment.\n\nPay it on the Subscription page:\n%s\n", rupees(res.TotalPaise), t.Name, to, res.Days, page)}
	case res.Kind == ChangeRenewal:
		m = mailer.Message{Subject: "HMS: plan change at renewal", Text: fmt.Sprintf(
			"Hello,\n\n%s moves to %s at the next renewal, on %s. The renewal invoice will be priced by it.\n\n%s\n", t.Name, to, date(*res.AppliesAt), page)}
	default:
		return
	}
	if err := s.mailAdmins(ctx, t, m); err != nil {
		slog.ErrorContext(ctx, "plan change email", "tenant", t.ID, "err", err)
	}
}

// tellDropped tells the admins a change waiting for renewal no longer fits, so the renewal keeps the plan.
func (s *Service) tellDropped(ctx context.Context, t tenant.Tenant, f *facts) {
	if f.dropped == "" {
		return
	}
	m := mailer.Message{Subject: "HMS: your plan change was cancelled", Text: fmt.Sprintf(
		"Hello,\n\nThe move to %s at renewal was cancelled: %s. The renewal invoice is for your current plan, %s.\n\n%s\n",
		f.target.Name, f.dropped, f.plan.Plan, s.Tenants.URL(t)+"/subscription")}
	if err := s.mailAdmins(ctx, t, m); err != nil {
		slog.ErrorContext(ctx, "plan change email", "tenant", t.ID, "err", err)
	}
}

func (s *Service) dropChange(ctx context.Context, tx pgx.Tx, q *subdb.Queries, a *actor, c subdb.PlanChange, note string, now time.Time) error {
	if err := q.DecideChange(ctx, subdb.DecideChangeParams{ID: c.ID, Status: "cancelled", DecidedAt: &now, Note: note}); err != nil {
		return err
	}
	return record(ctx, tx, a, "subscription.plan_change_cancelled", c.TenantID, map[string]string{"to": c.ToName, "note": note})
}

// cancelChange drops a change no invoice is tied to yet.
func (s *Service) cancelChange(ctx context.Context, by requester, t tenant.Tenant) error {
	err := s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if _, err := q.Lock(ctx, t.ID); errors.Is(err, pgx.ErrNoRows) {
			return errNoChange
		} else if err != nil {
			return err
		}
		c, err := q.LockPendingChange(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoChange
		}
		if err != nil {
			return err
		}
		if c.UpgradeInvoiceID != nil || c.RenewalInvoiceID != nil {
			return errChangeBilled
		}
		now := s.Now()
		if err := q.DecideChange(ctx, subdb.DecideChangeParams{ID: c.ID, Status: "cancelled", DecidedAt: &now, Note: "Cancelled by " + by.name()}); err != nil {
			return err
		}
		return by.audit(ctx, tx, "plan_change_cancelled", t.ID, map[string]string{"to": c.ToName})
	})
	if err != nil {
		return err
	}
	return s.forget(ctx, t.ID)
}

// applyChange puts the hospital on the plan a paid invoice was for, inside apply's transaction.
func (s *Service) applyChange(ctx context.Context, tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, inv subdb.PlatformInvoice, decider *actor, now time.Time) (*subdb.PlanChange, error) {
	c, err := q.ChangeForInvoice(ctx, subdb.ChangeForInvoiceParams{TenantID: inv.TenantID, UpgradeInvoiceID: &inv.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var by *platformauth.Principal
	client := httpx.Client{}
	if decider != nil {
		by, client = &decider.Principal, decider.client
	}
	if err := s.Plans.ApplyTx(ctx, tx, by, client, inv.TenantID, c.ToVersionID, c.ToCycle); err != nil && !errors.Is(err, modules.ErrSamePlan) {
		return nil, err
	}
	if err := q.DecideChange(ctx, subdb.DecideChangeParams{ID: c.ID, Status: "applied", DecidedAt: &now, Note: "Paid by " + inv.Number}); err != nil {
		return nil, err
	}
	if err := move(ctx, tx, q, decider, sub, sub.Status, "plan_changed", c.FromName+" → "+c.ToName, sub.RenewsAt, now); err != nil {
		return nil, err
	}
	return &c, nil
}
