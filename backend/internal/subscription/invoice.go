package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/files"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
)

var (
	errNoSettings = &httpx.Error{Status: http.StatusConflict, Code: "settings_missing", Message: "Fill in Settings → Invoicing first: HMS's legal name, GSTIN and address go on every invoice."}
	errNoPlan     = &httpx.Error{Status: http.StatusConflict, Code: "no_plan", Message: "Choose a plan for this hospital first."}
	errCustom     = &httpx.Error{Status: http.StatusConflict, Code: "custom_price", Message: "This hospital's plan has a custom price, so it can't be invoiced automatically."}
	errNoState    = &httpx.Error{Status: http.StatusConflict, Code: "buyer_state", Message: "Add the hospital's state or GSTIN on its page first: GST depends on it."}
	errInvoiced   = &httpx.Error{Status: http.StatusConflict, Code: "already_invoiced", Message: "The next period is already invoiced."}
	errNoInvoice  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This invoice doesn't exist."}
)

// Party is the seller or the buyer, as the invoice was issued.
type Party struct {
	Name      string `json:"name"`
	GSTIN     string `json:"gstin"`
	State     string `json:"state"`
	StateCode string `json:"stateCode"`
	City      string `json:"city,omitempty"`
	Address   string `json:"address"`
	Email     string `json:"email,omitempty"`
}

func periodOf(renews time.Time, cycle string) (start, end time.Time) {
	start = day(renews)
	return start, day(next(start, cycle)).AddDate(0, 0, -1)
}

// facts are what an invoice needs from other modules. They are read before the subscription is locked: a
// transaction that waits for a second connection could take the whole pool when many run at once.
type facts struct {
	plan    modules.Billing
	hasPlan bool
	buyer   tenant.Buyer
	// A plan change waiting for renewal, the plan it moves to, and what the hospital uses now.
	change  *subdb.PlanChange
	target  modules.PlanOffer
	usage   usage
	dropped string // set by issue when the change no longer fits
}

func (s *Service) factsOf(ctx context.Context, id uuid.UUID) (f *facts, err error) {
	f = &facts{}
	if f.plan, f.hasPlan, err = s.Plans.BillingOf(ctx, id); err != nil {
		return f, err
	}
	if f.buyer, err = s.Tenants.BuyerOf(ctx, id); err != nil {
		return f, err
	}
	var change subdb.PlanChange
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		change, err = q.PendingChange(ctx, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	f.change = &change
	if f.target, err = s.Plans.VersionOf(ctx, change.ToVersionID); err != nil {
		return f, err
	}
	f.usage, err = s.usageOf(ctx, id, f.buyer)
	return f, err
}

// issue makes the invoice for the period starting at the renewal date, inside the caller's transaction, and moves
// a trial or active subscription to due. An invoice that already exists for the period is returned with existed.
// A plan change waiting for renewal prices it, if usage still fits the new plan; else the change is dropped.
func (s *Service) issue(ctx context.Context, tx pgx.Tx, q *subdb.Queries, t tenant.Tenant, f *facts, sub *subdb.Subscription, a *actor) (inv subdb.PlatformInvoice, existed bool, err error) {
	if !f.hasPlan {
		return inv, false, errNoPlan
	}
	now := s.Now()
	b := f.plan
	var change *subdb.PlanChange
	if f.change != nil {
		pending, err := q.LockPendingChange(ctx, t.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return inv, false, err
		}
		if err == nil && pending.ID == f.change.ID && pending.RenewalInvoiceID == nil {
			if why := overLimit(f.target.Limits, f.usage); why != "" {
				if err := s.dropChange(ctx, tx, q, a, pending, "Cancelled at renewal: "+why, now); err != nil {
					return inv, false, err
				}
				f.dropped = why
			} else {
				change = &pending
				b = modules.Billing{Plan: f.target.Name, VersionID: f.target.VersionID, Version: f.target.Version, Cycle: pending.ToCycle,
					PricePaise: f.target.Price(pending.ToCycle), Limits: f.target.Limits}
			}
		}
	}
	if b.PricePaise == nil {
		return inv, false, errCustom
	}
	start, end := periodOf(sub.RenewsAt, b.Cycle)
	inv, err = q.ForPeriod(ctx, subdb.ForPeriodParams{TenantID: t.ID, PeriodStart: start})
	if err == nil {
		return inv, true, s.invoiced(ctx, tx, q, sub, a, inv, now)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return inv, false, err
	}
	desc := fmt.Sprintf("HMS %s (v%d), %s subscription, %s to %s", b.Plan, b.Version, b.Cycle, date(start), date(end))
	inv, err = s.addInvoice(ctx, tx, q, t, f.buyer, a, newInvoice{kind: "renewal", start: start, end: end, due: sub.RenewsAt, taxable: *b.PricePaise, desc: desc})
	if err != nil {
		return inv, false, err
	}
	if change != nil {
		if err := q.LinkRenewal(ctx, subdb.LinkRenewalParams{ID: change.ID, RenewalInvoiceID: &inv.ID}); err != nil {
			return inv, false, err
		}
	}
	if err := s.invoiced(ctx, tx, q, sub, a, inv, now); err != nil {
		return inv, false, err
	}
	if err := s.useCredit(ctx, tx, q, sub, inv, b.Cycle); err != nil {
		return inv, false, err
	}
	inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: inv.ID})
	return inv, false, err
}

type newInvoice struct {
	kind            string
	start, end, due time.Time
	taxable         int64
	desc            string
}

// addInvoice numbers and stores one GST invoice of a single line, inside the caller's transaction.
func (s *Service) addInvoice(ctx context.Context, tx pgx.Tx, q *subdb.Queries, t tenant.Tenant, buyer tenant.Buyer, a *actor, n newInvoice) (inv subdb.PlatformInvoice, err error) {
	set, err := q.Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return inv, errNoSettings
	}
	if err != nil {
		return inv, err
	}
	code, place := placeOf(buyer.GSTIN, buyer.State)
	if code == "" {
		return inv, errNoState
	}
	now := s.Now()
	tax := taxOf(n.taxable, code == set.Gstin[:2])
	fy := fyOf(now)
	seq, err := q.NextNumber(ctx, subdb.NextNumberParams{Prefix: set.InvoicePrefix, Fy: fy})
	if err != nil {
		return inv, err
	}
	seller, err := json.Marshal(Party{Name: set.LegalName, GSTIN: set.Gstin, State: set.State, StateCode: set.Gstin[:2], Address: set.Address, Email: set.Email})
	if err != nil {
		return inv, err
	}
	bought, err := json.Marshal(Party{Name: buyer.Name, GSTIN: buyer.GSTIN, State: place, StateCode: code, City: buyer.City, Address: buyer.Address})
	if err != nil {
		return inv, err
	}
	inv, err = q.AddInvoice(ctx, subdb.AddInvoiceParams{TenantID: t.ID, Number: number(set.InvoicePrefix, fy, seq), IssuedAt: now, DueAt: n.due,
		PeriodStart: n.start, PeriodEnd: n.end, Seller: seller, Buyer: bought, PlaceOfSupply: code + "-" + place,
		TaxablePaise: tax.Taxable, CgstPaise: tax.CGST, SgstPaise: tax.SGST, IgstPaise: tax.IGST, RoundOffPaise: tax.RoundOff, TotalPaise: tax.Total,
		ByUser: a.id(), ByName: a.name(), Kind: n.kind})
	if err != nil {
		return inv, err
	}
	if err := q.AddLine(ctx, subdb.AddLineParams{TenantID: t.ID, InvoiceID: inv.ID, Line: 1, Description: n.desc, Sac: SAC, Quantity: 1,
		UnitPaise: n.taxable, AmountPaise: n.taxable}); err != nil {
		return inv, err
	}
	return inv, record(ctx, tx, a, "invoice.issued", t.ID, map[string]string{"number": inv.Number, "kind": n.kind, "totalPaise": fmt.Sprint(inv.TotalPaise)})
}

func (s *Service) invoiced(ctx context.Context, tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, a *actor, inv subdb.PlatformInvoice, now time.Time) error {
	if sub.Status != Trial && sub.Status != Active {
		return nil
	}
	return move(ctx, tx, q, a, sub, Due, "invoiced", inv.Number, sub.RenewsAt, now)
}

// IssueNow invoices the next period at once, from the console.
func (s *Service) issueNow(ctx context.Context, a *actor, t tenant.Tenant) (inv subdb.PlatformInvoice, err error) {
	f, err := s.factsOf(ctx, t.ID)
	if err != nil {
		return inv, err
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		sub, err := q.Lock(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoSubscription
		}
		if err != nil {
			return err
		}
		var existed bool
		if inv, existed, err = s.issue(ctx, tx, q, t, f, &sub, a); err == nil && existed {
			return errInvoiced
		}
		return err
	})
	if err != nil {
		return inv, err
	}
	s.tellDropped(ctx, t, f)
	return inv, s.forget(ctx, t.ID)
}

// pdfLink stores the invoice's PDF the first time it is asked for, and gives a short-lived link to it.
// The invoice never changes, so neither does its PDF.
func (s *Service) pdfLink(ctx context.Context, tenantID, id uuid.UUID) (string, error) {
	var inv subdb.PlatformInvoice
	var lines []subdb.PlatformInvoiceLine
	err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: tenantID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoInvoice
		}
		if err != nil || inv.PdfKey != nil {
			return err
		}
		lines, err = q.Lines(ctx, subdb.LinesParams{TenantID: tenantID, InvoiceID: id})
		return err
	})
	if err != nil {
		return "", err
	}
	if inv.PdfKey != nil {
		return s.Files.Link(ctx, *inv.PdfKey)
	}
	data, err := renderPDF(inv, lines)
	if err != nil {
		return "", fmt.Errorf("invoice pdf: %w", err)
	}
	f, err := s.Files.Put(ctx, tenantID, "invoices", "application/pdf", "pdf", data)
	if err != nil {
		return "", err
	}
	key := f.Key
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		n, err := q.SetPDF(ctx, subdb.SetPDFParams{TenantID: tenantID, ID: id, PdfKey: &f.Key})
		if err != nil {
			return err
		}
		if n == 0 { // someone else stored it first
			again, err := q.Invoice(ctx, subdb.InvoiceParams{TenantID: tenantID, ID: id})
			if err == nil && again.PdfKey != nil {
				key = *again.PdfKey
			}
			return err
		}
		return files.Record(ctx, tx, tenantID, f, uuid.Nil)
	})
	if err != nil || key != f.Key {
		s.Files.Remove(ctx, f.Key)
	}
	if err != nil {
		return "", err
	}
	return s.Files.Link(ctx, key)
}
