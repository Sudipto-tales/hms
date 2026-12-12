// Package subscription is module P3 (step 08a): each hospital's subscription, the daily run that moves it,
// HMS's GST invoices to hospitals, and the platform's invoicing settings.
package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
)

// TaskDaily is the Asynq task of the daily run.
const TaskDaily = "subscription:daily"

const cacheFor = time.Minute

type Service struct {
	DB      *db.DB
	Redis   *redis.Client
	Files   *files.Store
	Mail    mailer.Mailer // HMS's own sender: these emails are from HMS, not from the hospital
	Plans   *modules.Service
	Tenants *tenant.Service
	People  *hospitalauth.Service
	Box     *crypto.Box // seals the receiving accounts
	Team    Team
	Now     func() time.Time
}

var errNoSubscription = &httpx.Error{Status: http.StatusNotFound, Code: "no_subscription", Message: "This hospital has no subscription yet. Choose a plan for it first."}

func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx, q *subdb.Queries) error) error {
	return s.DB.AsPlatform(ctx, func(tx pgx.Tx) error { return f(tx, subdb.New(tx)) })
}

// actor is who made a change; nil is the daily run.
type actor struct {
	platformauth.Principal
	client httpx.Client
}

func actorOf(r *http.Request) *actor {
	return &actor{platformauth.From(r.Context()), httpx.ClientOf(r)}
}

func (a *actor) id() *uuid.UUID {
	if a == nil {
		return nil
	}
	return &a.User.ID
}

func (a *actor) name() string {
	if a == nil {
		return "HMS"
	}
	return a.User.Name
}

func record(ctx context.Context, tx pgx.Tx, a *actor, action string, tenant uuid.UUID, details map[string]string) error {
	e := audit.Event{At: time.Now(), UserID: a.id(), Action: "platform." + action, TargetType: "tenant", TargetID: tenant.String(), Details: details}
	if a != nil {
		e.Client = a.client
	}
	return audit.Platform(ctx, tx, e)
}

// Start opens the subscription of a hospital that has just been given a plan. Doing it again changes nothing.
func (s *Service) Start(ctx context.Context, id uuid.UUID) error {
	b, ok, err := s.Plans.BillingOf(ctx, id)
	if err != nil || !ok {
		return err
	}
	now := s.Now()
	status, renews := Active, now // no trial: invoiced at once
	if b.TrialEndsAt != nil && b.TrialEndsAt.After(now) {
		status, renews = Trial, *b.TrialEndsAt
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		_, err := q.Start(ctx, subdb.StartParams{TenantID: id, Status: status, StartedAt: now, RenewsAt: renews})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.AddEvent(ctx, subdb.AddEventParams{TenantID: id, FromStatus: "", ToStatus: status, Event: "started",
			RenewsAt: renews, ByName: "HMS", At: now}); err != nil {
			return err
		}
		return record(ctx, tx, nil, "subscription.started", id, map[string]string{"status": status, "renewsAt": renews.Format(time.RFC3339), "plan": b.Plan})
	})
	if err != nil {
		return fmt.Errorf("subscription start: %w", err)
	}
	return s.forget(ctx, id)
}

// move changes the state in tx, with its event and audit row.
func move(ctx context.Context, tx pgx.Tx, q *subdb.Queries, a *actor, sub *subdb.Subscription, to, event, reason string, renews, now time.Time) error {
	from := sub.Status
	if err := q.Set(ctx, subdb.SetParams{TenantID: sub.TenantID, Status: to, RenewsAt: renews, UpdatedAt: now}); err != nil {
		return err
	}
	if err := q.AddEvent(ctx, subdb.AddEventParams{TenantID: sub.TenantID, FromStatus: from, ToStatus: to, Event: event, Reason: reason,
		RenewsAt: renews, ByUser: a.id(), ByName: a.name(), At: now}); err != nil {
		return err
	}
	sub.Status, sub.RenewsAt = to, renews
	return record(ctx, tx, a, "subscription."+event, sub.TenantID, map[string]string{"from": from, "to": to,
		"renewsAt": renews.Format(time.RFC3339), "reason": reason})
}

// snap is what the gate needs, cached for a minute and dropped on every change.
type snap struct {
	None   bool      `json:"none"`
	Status string    `json:"status"`
	Renews time.Time `json:"renews"`
}

func cacheKey(id uuid.UUID) string { return "subscription:" + id.String() }

func (s *Service) forget(ctx context.Context, id uuid.UUID) error {
	if err := s.Redis.Del(context.WithoutCancel(ctx), cacheKey(id)).Err(); err != nil {
		return fmt.Errorf("subscription cache: %w", err)
	}
	return s.Plans.Changed(ctx) // a payment may have changed the plan
}

func (s *Service) snapOf(ctx context.Context, id uuid.UUID) (sn snap, err error) {
	b, err := s.Redis.Get(ctx, cacheKey(id)).Bytes()
	if err == nil && json.Unmarshal(b, &sn) == nil {
		return sn, nil
	}
	if err != nil && !errors.Is(err, redis.Nil) {
		return sn, fmt.Errorf("subscription cache: %w", err)
	}
	err = s.DB.InTenant(ctx, id, func(tx pgx.Tx) error {
		sub, err := subdb.New(tx).Get(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			sn.None = true
			return nil
		}
		sn.Status, sn.Renews = sub.Status, sub.RenewsAt
		return err
	})
	if err != nil {
		return sn, fmt.Errorf("subscription: %w", err)
	}
	if b, err = json.Marshal(sn); err != nil {
		return sn, err
	}
	return sn, s.Redis.Set(ctx, cacheKey(id), b, cacheFor).Err()
}

// Ended is the gate's question. The clock decides as well as the daily run, so a late run lets no one in.
func (s *Service) Ended(ctx context.Context, t tenant.Tenant) (bool, error) {
	sn, err := s.snapOf(ctx, t.ID)
	if err != nil || sn.None {
		return false, err
	}
	return ended(sn.Status, sn.Renews, s.Now()), nil
}

// Summary is the subscription on the hospital's every page: for the banner and the Renew screen.
type Summary struct {
	Status      string    `json:"status"`
	RenewsAt    time.Time `json:"renewsAt"`
	GraceEndsAt time.Time `json:"graceEndsAt"`
	DaysLeft    int       `json:"daysLeft"`
}

func summaryOf(status string, renews, now time.Time) Summary {
	return Summary{phase(status, renews, now), renews, renews.Add(graceFor), daysLeft(renews, now)}
}

func (s *Service) Summary(ctx context.Context, t tenant.Tenant) (any, error) {
	sn, err := s.snapOf(ctx, t.ID)
	if err != nil || sn.None {
		return nil, err
	}
	return summaryOf(sn.Status, sn.Renews, s.Now()), nil
}

// Run is the daily job: start what is missing, invoice, move states, remind. One hospital's failure doesn't stop the rest.
func (s *Service) Run(ctx context.Context) error {
	var subs []subdb.Subscription
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		subs, err = q.All(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("subscriptions: %w", err)
	}
	have := map[uuid.UUID]bool{}
	for _, sub := range subs {
		have[sub.TenantID] = true
	}
	ids, err := s.Plans.WithPlan(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if !have[id] {
			if err := s.Start(ctx, id); err != nil {
				errs = append(errs, err)
				continue
			}
			have[id] = true
		}
	}
	for id := range have {
		if err := s.daily(ctx, id); err != nil {
			slog.ErrorContext(ctx, "subscription daily run", "tenant", id, "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) daily(ctx context.Context, id uuid.UUID) error {
	t, err := s.Tenants.Get(ctx, id)
	if err != nil {
		return err
	}
	f, err := s.factsOf(ctx, id)
	if err != nil {
		return err
	}
	var sub subdb.Subscription
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) (err error) {
		if sub, err = q.Lock(ctx, id); err != nil {
			return err
		}
		now := s.Now()
		if invoiceDue(sub.Status, sub.RenewsAt, now) {
			_, _, err := s.issue(ctx, tx, q, t, f, &sub, nil)
			var refused *httpx.Error
			if errors.As(err, &refused) {
				// Nothing to retry until someone fixes it; the hospital's Billing tab says why.
				slog.WarnContext(ctx, "renewal invoice not issued", "tenant", id, "why", refused.Code)
			} else if err != nil {
				return err
			}
		}
		if to := phase(sub.Status, sub.RenewsAt, now); to != sub.Status {
			event := map[string]string{Grace: "renewal_passed", Expired: "grace_ended"}[to]
			if err := move(ctx, tx, q, nil, &sub, to, event, "", sub.RenewsAt, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.forget(ctx, id); err != nil {
		return err
	}
	s.tellDropped(ctx, t, f)
	return s.notify(ctx, t, sub)
}

// notify sends what is due today, each once per renewal date.
func (s *Service) notify(ctx context.Context, t tenant.Tenant, sub subdb.Subscription) error {
	now := s.Now()
	var kinds []string
	if r := reminder(sub.Status, sub.RenewsAt, now); r != "" {
		kinds = append(kinds, r)
	}
	switch sub.Status {
	case Grace, Expired:
		kinds = append(kinds, sub.Status)
	}
	if sub.Status == Expired && !now.Before(sub.RenewsAt.Add(graceFor+finalAfter)) {
		kinds = append(kinds, "final")
	}
	if len(kinds) == 0 {
		return nil
	}
	admins, err := s.People.Admins(ctx, t.ID)
	if err != nil {
		return err
	}
	for _, kind := range kinds {
		err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
			n, err := q.Notice(ctx, subdb.NoticeParams{TenantID: t.ID, RenewsAt: sub.RenewsAt, Kind: kind, SentAt: now})
			if err != nil || n == 0 {
				return err
			}
			// Inside the transaction: if the email fails, tomorrow's run tries again.
			return s.send(ctx, admins, notice(kind, t.Name, sub.RenewsAt, s.Tenants.URL(t), daysLeft(sub.RenewsAt, now)))
		})
		if err != nil {
			return fmt.Errorf("notice %s: %w", kind, err)
		}
	}
	return nil
}

func (s *Service) mailAdmins(ctx context.Context, t tenant.Tenant, m mailer.Message) error {
	admins, err := s.People.Admins(ctx, t.ID)
	if err != nil {
		return err
	}
	return s.send(ctx, admins, m)
}

func (s *Service) send(ctx context.Context, admins []hospitalauth.Contact, m mailer.Message) error {
	for _, a := range admins {
		m.To = a.Email
		if err := s.Mail.Send(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func date(t time.Time) string { return t.In(india).Format("2 Jan 2006") }

// notice is an email to a hospital's admins. Any kind but grace, expired and final says how many days are left.
func notice(kind, name string, renews time.Time, url string, left int) mailer.Message {
	page := url + "/subscription"
	switch kind {
	case Grace:
		return mailer.Message{Subject: "HMS: " + name + "'s subscription has passed its renewal date", Text: fmt.Sprintf(
			"Hello,\n\nThe HMS subscription of %s was due for renewal on %s. Everything keeps working until %s.\nAfter that, only admins can sign in, to renew.\n\nYour invoice: %s\n",
			name, date(renews), date(renews.Add(graceFor)), page)}
	case Expired:
		return mailer.Message{Subject: "HMS: " + name + "'s subscription has ended", Text: fmt.Sprintf(
			"Hello,\n\nThe HMS subscription of %s has ended. Your staff can't use HMS until it is renewed.\nNo data has been deleted, and patients can still open their own reports.\n\nRenew: %s\n",
			name, page)}
	case "final":
		return mailer.Message{Subject: "HMS: final notice for " + name, Text: fmt.Sprintf(
			"Hello,\n\nThe HMS subscription of %s ended 90 days ago. Your data is still kept.\nPlease renew, or contact HMS about exporting your data.\n\nRenew: %s\n", name, page)}
	}
	when := fmt.Sprintf("in %d days", left)
	switch {
	case left == 1:
		when = "tomorrow"
	case left < 1:
		when = "today"
	}
	return mailer.Message{Subject: fmt.Sprintf("HMS: %s's subscription renews %s", name, when), Text: fmt.Sprintf(
		"Hello,\n\nThe HMS subscription of %s renews on %s. The invoice is on your Subscription page:\n%s\n", name, date(renews), page)}
}
