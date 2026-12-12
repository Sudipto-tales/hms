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
}

func (s *Service) factsOf(ctx context.Context, id uuid.UUID) (f facts, err error) {
	if f.plan, f.hasPlan, err = s.Plans.BillingOf(ctx, id); err != nil {
		return f, err
	}
	f.buyer, err = s.Tenants.BuyerOf(ctx, id)
	return f, err
}

// issue makes the invoice for the period starting at the renewal date, inside the caller's transaction, and moves
// a trial or active subscription to due. An invoice that already exists for the period is returned with existed.
func (s *Service) issue(ctx context.Context, tx pgx.Tx, q *subdb.Queries, t tenant.Tenant, f facts, sub *subdb.Subscription, a *actor) (inv subdb.PlatformInvoice, existed bool, err error) {
	set, err := q.Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return inv, false, errNoSettings
	}
	if err != nil {
		return inv, false, err
	}
	b, buyer := f.plan, f.buyer
	switch {
	case !f.hasPlan:
		return inv, false, errNoPlan
	case b.PricePaise == nil:
		return inv, false, errCustom
	}
	code, place := placeOf(buyer.GSTIN, buyer.State)
	if code == "" {
		return inv, false, errNoState
	}
	now := s.Now()
	start, end := periodOf(sub.RenewsAt, b.Cycle)
	inv, err = q.ForPeriod(ctx, subdb.ForPeriodParams{TenantID: t.ID, PeriodStart: start})
	if err == nil {
		return inv, true, s.invoiced(ctx, tx, q, sub, a, inv, now)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return inv, false, err
	}

	price := *b.PricePaise
	tax := taxOf(price, code == set.Gstin[:2])
	fy := fyOf(now)
	seq, err := q.NextNumber(ctx, subdb.NextNumberParams{Prefix: set.InvoicePrefix, Fy: fy})
	if err != nil {
		return inv, false, err
	}
	seller, err := json.Marshal(Party{Name: set.LegalName, GSTIN: set.Gstin, State: set.State, StateCode: set.Gstin[:2], Address: set.Address, Email: set.Email})
	if err != nil {
		return inv, false, err
	}
	bought, err := json.Marshal(Party{Name: buyer.Name, GSTIN: buyer.GSTIN, State: place, StateCode: code, City: buyer.City, Address: buyer.Address})
	if err != nil {
		return inv, false, err
	}
	inv, err = q.AddInvoice(ctx, subdb.AddInvoiceParams{TenantID: t.ID, Number: number(set.InvoicePrefix, fy, seq), IssuedAt: now, DueAt: sub.RenewsAt,
		PeriodStart: start, PeriodEnd: end, Seller: seller, Buyer: bought, PlaceOfSupply: code + "-" + place,
		TaxablePaise: tax.Taxable, CgstPaise: tax.CGST, SgstPaise: tax.SGST, IgstPaise: tax.IGST, RoundOffPaise: tax.RoundOff, TotalPaise: tax.Total,
		ByUser: a.id(), ByName: a.name()})
	if err != nil {
		return inv, false, err
	}
	desc := fmt.Sprintf("HMS %s (v%d), %s subscription, %s to %s", b.Plan, b.Version, b.Cycle, date(start), date(end))
	if err := q.AddLine(ctx, subdb.AddLineParams{TenantID: t.ID, InvoiceID: inv.ID, Line: 1, Description: desc, Sac: SAC, Quantity: 1,
		UnitPaise: price, AmountPaise: price}); err != nil {
		return inv, false, err
	}
	if err := record(ctx, tx, a, "invoice.issued", t.ID, map[string]string{"number": inv.Number, "totalPaise": fmt.Sprint(inv.TotalPaise)}); err != nil {
		return inv, false, err
	}
	return inv, false, s.invoiced(ctx, tx, q, sub, a, inv, now)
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
