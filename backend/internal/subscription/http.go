package subscription

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	view := access.Can(platformauth.PermView)
	manage := access.Can(platformauth.PermSubscription)
	r.Handle(get, "/settings/invoicing", view, s.handleSettings)
	r.Handle(put, "/settings/invoicing", access.Can(platformauth.PermSettings).Again(), s.handleSaveSettings)
	r.Handle(get, "/subscriptions", view, s.handleList)
	r.Handle(get, "/tenants/{id}/subscription", view, s.handleOne)
	r.Handle(post, "/tenants/{id}/subscription/off", manage.Again(), s.handleOff)
	r.Handle(post, "/tenants/{id}/subscription/on", access.Can(platformauth.PermExtend).Again(), s.handleOn)
	r.Handle(post, "/tenants/{id}/subscription/archive", access.Can(platformauth.PermTenant).Again(), s.handleArchive)
	r.Handle(post, "/tenants/{id}/subscription/remind", manage, s.handleRemind)
	r.Handle(post, "/tenants/{id}/invoices", manage, s.handleIssue)
	r.Handle(get, "/tenants/{id}/invoices/{invoice}/pdf", view, s.handleConsolePDF)
	s.paymentRoutes(r)
	s.changeRoutes(r)
}

func (s *Service) HospitalRoutes(r *access.Router) {
	admin := access.Can("subscription:view").WhenEnded()
	r.Handle(http.MethodGet, "/subscription", admin, s.handleHospital)
	r.Handle(http.MethodGet, "/subscription/invoices/{invoice}/pdf", admin, s.handleHospitalPDF)
	s.hospitalPaymentRoutes(r)
	s.hospitalChangeRoutes(r)
}

// Settings

type settingsBody struct {
	LegalName string `json:"legalName"`
	GSTIN     string `json:"gstin"`
	State     string `json:"state"`
	Address   string `json:"address"`
	Email     string `json:"email"`
	Prefix    string `json:"invoicePrefix"`
}

var prefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,7}$`)

func (b *settingsBody) Validate(f validate.Fields) {
	f.Text("legalName", &b.LegalName, 150)
	f.GSTIN("gstin", &b.GSTIN)
	if b.GSTIN == "" {
		f.Add("gstin", "This is required.")
	}
	f.OneOf("state", &b.State, validate.States...)
	if f["gstin"] == "" && f["state"] == "" && b.GSTIN[:2] != stateCodes[b.State] {
		f.Add("gstin", "This GSTIN is registered in another state. Check the state or the GSTIN.")
	}
	f.Note("address", &b.Address, 300)
	if b.Address == "" {
		f.Add("address", "This is required.")
	}
	if b.Email = strings.TrimSpace(b.Email); b.Email != "" {
		f.Email("email", &b.Email)
	}
	b.Prefix = strings.ToUpper(strings.TrimSpace(b.Prefix))
	if !prefixPattern.MatchString(b.Prefix) {
		f.Add("invoicePrefix", "Use 2 to 8 capital letters or digits, starting with a letter.")
	}
}

type settingsOut struct {
	settingsBody
	ByName    string    `json:"byName"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func toSettings(r subdb.PlatformSetting) *settingsOut {
	return &settingsOut{settingsBody{r.LegalName, r.Gstin, r.State, r.Address, r.Email, r.InvoicePrefix}, r.ByName, r.UpdatedAt}
}

func (s *Service) handleSettings(w http.ResponseWriter, r *http.Request) error {
	var out *settingsOut
	err := s.tx(r.Context(), func(_ pgx.Tx, q *subdb.Queries) error {
		row, err := q.Settings(r.Context())
		if err == nil {
			out = toSettings(row)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	chk, err := s.checkerNow(r.Context())
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"settings": out, "states": validate.States, "makerChecker": chk, "approvalAbovePaise": approvalAbove})
	return nil
}

func (s *Service) handleSaveSettings(w http.ResponseWriter, r *http.Request) error {
	var b settingsBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	a := actorOf(r)
	var out *settingsOut
	err := s.tx(r.Context(), func(tx pgx.Tx, q *subdb.Queries) error {
		old, err := q.Settings(r.Context())
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		row, err := q.SaveSettings(r.Context(), subdb.SaveSettingsParams{LegalName: b.LegalName, Gstin: b.GSTIN, State: b.State, Address: b.Address,
			Email: b.Email, InvoicePrefix: b.Prefix, ByUser: a.User.ID, ByName: a.User.Name})
		if err != nil {
			return err
		}
		out = toSettings(row)
		return record(r.Context(), tx, a, "settings.invoicing_saved", uuid.Nil, map[string]string{
			"legalName": b.LegalName, "gstin": b.GSTIN, "state": b.State, "invoicePrefix": b.Prefix,
			"was": strings.Join([]string{old.LegalName, old.Gstin, old.State, old.InvoicePrefix}, " | ")})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"settings": out})
	return nil
}

// Console views

type invoiceOut struct {
	ID          uuid.UUID `json:"id"`
	Number      string    `json:"number"`
	IssuedAt    time.Time `json:"issuedAt"`
	DueAt       time.Time `json:"dueAt"`
	PeriodStart string    `json:"periodStart"`
	PeriodEnd   string    `json:"periodEnd"`
	Taxable     int64     `json:"taxablePaise"`
	Tax         int64     `json:"taxPaise"`
	Total       int64     `json:"totalPaise"`
	Paid        int64     `json:"paidPaise"`
	Status      string    `json:"status"`
	ByName      string    `json:"byName"`
	Kind        string    `json:"kind"`
}

func toInvoice(i subdb.PlatformInvoice) invoiceOut {
	return invoiceOut{i.ID, i.Number, i.IssuedAt, i.DueAt, i.PeriodStart.Format(time.DateOnly), i.PeriodEnd.Format(time.DateOnly),
		i.TaxablePaise, i.CgstPaise + i.SgstPaise + i.IgstPaise, i.TotalPaise, i.PaidPaise, i.Status, i.ByName, i.Kind}
}

type planOut struct {
	PlanID     uuid.UUID      `json:"planId"`
	VersionID  uuid.UUID      `json:"versionId"`
	Name       string         `json:"name"`
	Version    int32          `json:"version"`
	Cycle      string         `json:"cycle"`
	PricePaise *int64         `json:"pricePaise"`
	Limits     modules.Limits `json:"limits"`
}

type listItem struct {
	TenantID uuid.UUID `json:"tenantId"`
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Summary
	Plan    *planOut    `json:"plan"`
	Invoice *invoiceOut `json:"invoice"` // the latest
}

func (s *Service) planOf(ctx context.Context, id uuid.UUID) (*planOut, error) {
	b, ok, err := s.Plans.BillingOf(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	return &planOut{b.PlanID, b.VersionID, b.Plan, b.Version, b.Cycle, b.PricePaise, b.Limits}, nil
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	out, err := s.list(r.Context())
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"subscriptions": out})
	return nil
}

func (s *Service) list(ctx context.Context) ([]listItem, error) {
	var subs []subdb.Subscription
	latest := map[uuid.UUID]subdb.PlatformInvoice{}
	err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		if subs, err = q.All(ctx); err != nil {
			return err
		}
		invs, err := q.LatestInvoices(ctx)
		for _, i := range invs {
			latest[i.TenantID] = i
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	hospitals, err := s.Tenants.All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]tenant.Tenant{}
	for _, t := range hospitals {
		byID[t.ID] = t
	}
	now := s.Now()
	out := []listItem{}
	for _, sub := range subs {
		t, ok := byID[sub.TenantID]
		if !ok {
			continue
		}
		item := listItem{TenantID: t.ID, Slug: t.Slug, Name: t.Name, Summary: summaryOf(sub.Status, sub.RenewsAt, now)}
		if item.Plan, err = s.planOf(ctx, t.ID); err != nil {
			return nil, err
		}
		if i, ok := latest[t.ID]; ok {
			v := toInvoice(i)
			item.Invoice = &v
		}
		out = append(out, item)
	}
	return out, nil
}

type eventOut struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	Event    string    `json:"event"`
	Reason   string    `json:"reason"`
	RenewsAt time.Time `json:"renewsAt"`
	ByName   string    `json:"byName"`
	At       time.Time `json:"at"`
}

func (s *Service) hospitalOf(r *http.Request) (tenant.Tenant, error) {
	id, err := tenant.IDOf(r)
	if err != nil {
		return tenant.Tenant{}, err
	}
	return s.Tenants.Get(r.Context(), id)
}

func (s *Service) handleOne(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	var sub subdb.Subscription
	var change *ChangeOut
	events, invoices := []eventOut{}, []invoiceOut{}
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		if sub, err = q.Get(ctx, t.ID); err != nil {
			return err
		}
		if change, err = pendingOut(ctx, q, t.ID); err != nil {
			return err
		}
		evs, err := q.Events(ctx, t.ID)
		for _, e := range evs {
			events = append(events, eventOut{e.FromStatus, e.ToStatus, e.Event, e.Reason, e.RenewsAt, e.ByName, e.At})
		}
		if err != nil {
			return err
		}
		invs, err := q.Invoices(ctx, t.ID)
		for _, i := range invs {
			invoices = append(invoices, toInvoice(i))
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoSubscription
	}
	if err != nil {
		return err
	}
	plan, err := s.planOf(ctx, t.ID)
	if err != nil {
		return err
	}
	payments, credit, err := s.consolePayments(ctx, t.ID)
	if err != nil {
		return err
	}
	chk, err := s.checkerNow(ctx)
	if err != nil {
		return err
	}
	now := s.Now()
	httpx.Write(w, http.StatusOK, map[string]any{"subscription": summaryOf(sub.Status, sub.RenewsAt, now), "startedAt": sub.StartedAt,
		"plan": plan, "events": events, "invoices": invoices, "payments": payments, "creditPaise": credit, "makerChecker": chk, "change": change,
		"canArchive": sub.Status == Expired && !now.Before(sub.RenewsAt.Add(graceFor+finalAfter))})
	return nil
}

// Console actions

type reasonBody struct {
	Reason string `json:"reason"`
}

func (b *reasonBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

type onBody struct {
	Reason   string `json:"reason"`
	RenewsOn string `json:"renewsOn"` // a date: the subscription renews at the start of it, in India
	renews   time.Time
}

func (b *onBody) Validate(f validate.Fields) {
	f.Text("reason", &b.Reason, 200)
	d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(b.RenewsOn), india)
	if err != nil {
		f.Add("renewsOn", "Enter a date.")
	}
	b.renews = d
}

var errDone = &httpx.Error{Status: http.StatusConflict, Code: "already_done", Message: "Someone already changed this. Please reload the page."}

// change locks the subscription, runs f, and drops the cached state once committed.
func (s *Service) change(ctx context.Context, id uuid.UUID, f func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error) error {
	err := s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		sub, err := q.Lock(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoSubscription
		}
		if err != nil {
			return err
		}
		return f(tx, q, &sub, s.Now())
	})
	if err != nil {
		return err
	}
	return s.forget(ctx, id)
}

func done(w http.ResponseWriter, err error) error {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func (s *Service) handleOff(w http.ResponseWriter, r *http.Request) error {
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	return done(w, s.change(r.Context(), t.ID, func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error {
		if ended(sub.Status, sub.RenewsAt, now) {
			return errDone
		}
		return move(r.Context(), tx, q, actorOf(r), sub, Expired, "switched_off", b.Reason, sub.RenewsAt, now)
	}))
}

func (s *Service) handleOn(w http.ResponseWriter, r *http.Request) error {
	var b onBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	a := actorOf(r)
	chk, err := s.checkerNow(r.Context())
	if err != nil {
		return err
	}
	// Without a second person, only an Owner may give access that nobody paid for.
	if !chk.Works && a.User.Role != platformauth.RoleOwner {
		return &httpx.Error{Status: http.StatusForbidden, Code: "needs_owner", Message: "Only an Owner can switch a subscription on while second approval isn't working."}
	}
	asked := false
	err = s.change(r.Context(), t.ID, func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error {
		today := day(now)
		if !b.renews.After(today) || b.renews.After(today.AddDate(3, 0, 0)) {
			return httpx.Invalid(validate.Fields{"renewsOn": "Choose a date after today and within 3 years."})
		}
		if sub.Status == Archived {
			return errArchived
		}
		if !chk.Works {
			return move(r.Context(), tx, q, a, sub, Active, "switched_on", b.Reason, b.renews, now)
		}
		asked = true
		_, err := q.AddApproval(r.Context(), subdb.AddApprovalParams{TenantID: t.ID, Kind: "activation", RenewsAt: &b.renews, Reason: b.Reason,
			RequestedBy: a.User.ID, RequestedName: a.name(), RequestedAt: now})
		var e *pgconn.PgError
		if errors.As(err, &e) && e.Code == "23505" {
			return &httpx.Error{Status: http.StatusConflict, Code: "already_asked", Message: "Switching this subscription on is already waiting for a second approval."}
		}
		if err != nil {
			return err
		}
		return record(r.Context(), tx, a, "subscription.switch_on_asked", t.ID, map[string]string{"renewsAt": b.renews.Format(time.RFC3339), "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	if asked {
		httpx.Write(w, http.StatusAccepted, map[string]bool{"approval": true})
		return nil
	}
	return done(w, nil)
}

func (s *Service) handleArchive(w http.ResponseWriter, r *http.Request) error {
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	return done(w, s.change(r.Context(), t.ID, func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error {
		if sub.Status != Expired || now.Before(sub.RenewsAt.Add(graceFor+finalAfter)) {
			return &httpx.Error{Status: http.StatusConflict, Code: "too_soon", Message: "A subscription can be archived 90 days after it ended."}
		}
		return move(r.Context(), tx, q, actorOf(r), sub, Archived, "archived", b.Reason, sub.RenewsAt, now)
	}))
}

func (s *Service) handleIssue(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	inv, err := s.issueNow(r.Context(), actorOf(r), t)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"invoice": toInvoice(inv)})
	return nil
}

var errRemindedLately = &httpx.Error{Status: http.StatusTooManyRequests, Code: "reminded_lately", Message: "A reminder went to this hospital in the last hour."}

func (s *Service) handleRemind(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	var sub subdb.Subscription
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		sub, err = q.Get(ctx, t.ID)
		return err
	}); errors.Is(err, pgx.ErrNoRows) {
		return errNoSubscription
	} else if err != nil {
		return err
	}
	ok, err := s.Redis.SetNX(ctx, "subscription:reminded:"+t.ID.String(), "1", time.Hour).Result()
	if err != nil {
		return fmt.Errorf("reminder limit: %w", err)
	}
	if !ok {
		return errRemindedLately
	}
	now := s.Now()
	kind := phase(sub.Status, sub.RenewsAt, now)
	if kind != Grace && kind != Expired && kind != Archived {
		kind = "soon"
	}
	if kind == Archived {
		kind = Expired
	}
	if err := s.mailAdmins(ctx, t, notice(kind, t.Name, sub.RenewsAt, s.Tenants.URL(t), daysLeft(sub.RenewsAt, now))); err != nil {
		s.Redis.Del(context.WithoutCancel(ctx), "subscription:reminded:"+t.ID.String())
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "email_failed", Message: "The email could not be sent. Please try again in a moment."}
	}
	return done(w, s.tx(ctx, func(tx pgx.Tx, _ *subdb.Queries) error {
		return record(ctx, tx, actorOf(r), "subscription.reminded", t.ID, map[string]string{"kind": kind})
	}))
}

func invoiceID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "invoice"))
	if err != nil {
		return id, errNoInvoice
	}
	return id, nil
}

func writeLink(w http.ResponseWriter, url string) {
	httpx.Write(w, http.StatusOK, map[string]string{"url": url})
}

func (s *Service) handleConsolePDF(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := invoiceID(r)
	if err != nil {
		return err
	}
	url, err := s.pdfLink(r.Context(), t.ID, id)
	if err != nil {
		return err
	}
	writeLink(w, url)
	return nil
}

// Hospital pages

func (s *Service) handleHospital(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := tenant.From(ctx)
	accounts, err := s.accountMap(ctx)
	if err != nil {
		return err
	}
	var sub *Summary
	var change *ChangeOut
	invoices, payments := []invoiceOut{}, []paymentOut{}
	var credit int64
	err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		q := subdb.New(tx)
		row, err := q.Get(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		v := summaryOf(row.Status, row.RenewsAt, s.Now())
		sub = &v
		invs, err := q.Invoices(ctx, t.ID)
		for _, i := range invs {
			invoices = append(invoices, toInvoice(i))
		}
		if err != nil {
			return err
		}
		if payments, credit, err = tenantPayments(ctx, q, t.ID, accounts); err != nil {
			return err
		}
		change, err = pendingOut(ctx, q, t.ID)
		return err
	})
	if err != nil {
		return err
	}
	plan, err := s.planOf(ctx, t.ID)
	if err != nil {
		return err
	}
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return err
	}
	logins, err := s.People.Logins(ctx, t.ID)
	if err != nil {
		return err
	}
	offers, err := s.Plans.Offers(ctx, t.Category)
	if err != nil {
		return err
	}
	if offers == nil {
		offers = []modules.PlanOffer{}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"subscription": sub, "plan": plan, "invoices": invoices, "payments": payments, "creditPaise": credit,
		"usage": map[string]int64{"logins": logins, "branches": buyer.Branches}, "gstin": buyer.GSTIN, "legalName": buyer.Name,
		"change": change, "offers": offers})
	return nil
}

func (s *Service) handleHospitalPDF(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := tenant.From(ctx)
	id, err := invoiceID(r)
	if err != nil {
		return err
	}
	// Checked through the hospital's own connection, so row-level security proves the invoice is theirs.
	if err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		_, err := subdb.New(tx).Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoInvoice
		}
		return err
	}); err != nil {
		return err
	}
	url, err := s.pdfLink(ctx, t.ID, id)
	if err != nil {
		return err
	}
	writeLink(w, url)
	return nil
}
