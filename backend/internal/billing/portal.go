package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/billing/billingdb"
	"hms/internal/httpx"
	"hms/internal/tenant"
)

// Bills as their patient sees them on the portal (step 23), and paying them online.

var (
	errNothingDue = &httpx.Error{Status: http.StatusConflict, Code: "nothing_due", Message: "This bill has nothing left to pay."}
	errTooSmall   = &httpx.Error{Status: http.StatusConflict, Code: "too_small", Message: "Less than ₹1 is left. Please pay it at the hospital."}
	errNoOnline   = &httpx.Error{Status: http.StatusConflict, Code: "no_gateway", Message: "This hospital doesn't take payments online yet. Please pay at the billing desk."}
)

// portalHours is how long a payment page opened from the portal works.
const portalHours = 24

// forPatient leaves out which staff member issued the bill or took the money, and their notes.
func forPatient(bs []billOut) []billOut {
	for i := range bs {
		bs[i].IssuedBy = ""
		for j := range bs[i].Payments {
			bs[i].Payments[j].By, bs[i].Payments[j].Reason = "", ""
		}
	}
	return bs
}

// PatientBill is a bill without the hospital's internal details.
type PatientBill = billOut

// OfPatient lists a patient's bills, newest first.
func OfPatient(ctx context.Context, tx pgx.Tx, patient uuid.UUID) ([]PatientBill, error) {
	q := billingdb.New(tx)
	rows, err := q.BillsOf(ctx, patient)
	if err != nil {
		return nil, fmt.Errorf("bills: %w", err)
	}
	out, err := billView(ctx, tx, q, rows, true)
	return forPatient(out), err
}

func ownBill(ctx context.Context, q *billingdb.Queries, id, patient uuid.UUID) (billingdb.Bill, error) {
	b, err := q.Bill(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && b.PatientID != patient {
		return billingdb.Bill{}, errNoBill
	}
	if err != nil {
		return b, fmt.Errorf("bill: %w", err)
	}
	return b, nil
}

// PatientBillOf reads the patient's own bill.
func PatientBillOf(ctx context.Context, tx pgx.Tx, id, patient uuid.UUID) (PatientBill, error) {
	q := billingdb.New(tx)
	b, err := ownBill(ctx, q, id, patient)
	if err != nil {
		return PatientBill{}, err
	}
	out, err := billView(ctx, tx, q, []billingdb.Bill{b}, true)
	if err != nil {
		return PatientBill{}, err
	}
	return forPatient(out)[0], nil
}

// PaysOnline says whether the hospital has a gateway to pay through.
func PaysOnline(ctx context.Context, tx pgx.Tx) (bool, error) {
	_, err := billingdb.New(tx).DefaultGateway(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// PayOnline gives the gateway's page for all that is due on the patient's own bill. Asking again
// while that page still works gives the same one, so two taps can't pay twice. The gateway is called
// outside any transaction; the money is recorded only by its signed webhook.
func (s *Service) PayOnline(ctx context.Context, id, patient, account uuid.UUID, phone, back string, c httpx.Client) (string, error) {
	now := s.Now()
	var (
		bill  billingdb.Bill
		gw    billingdb.PaymentGateway
		keys  Keys
		due   int64
		key   uuid.UUID
		again string
		stale []billingdb.PaymentLink
	)
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		var err error
		if bill, err = ownBill(ctx, q, id, patient); err != nil {
			return err
		}
		m, err := ledger(ctx, tx, q, []billingdb.Bill{bill})
		if err != nil {
			return err
		}
		switch due = m[bill.ID].Due; {
		case m[bill.ID].credited || due <= 0:
			return errNothingDue
		case due < 100:
			return errTooSmall
		}
		gw, err = q.DefaultGateway(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoOnline
		}
		if err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		links, err := q.PortalLinks(ctx, bill.ID)
		if err != nil {
			return fmt.Errorf("links: %w", err)
		}
		// Two requests at once count the same links, so they make the same key and the first one wins.
		key = uuid.NewSHA1(bill.ID, fmt.Appendf(nil, "portal/%d", len(links)))
		for _, l := range links {
			switch {
			case l.Status != "pending" || !now.Before(l.ExpiresAt):
			case l.AmountPaise == due && l.GatewayID == gw.ID && l.ExpiresAt.Sub(now) > 10*time.Minute:
				again = l.Url
			default:
				stale = append(stale, l)
			}
		}
		keys, err = s.keys(gw)
		return err
	})
	if err != nil || again != "" {
		return again, err
	}
	// An older page for another amount must not be payable as well.
	for _, l := range stale {
		if err := s.closeLink(ctx, l); err != nil {
			return "", err
		}
	}
	adapter, ok := s.Pay.of(gw.Provider)
	if !ok {
		return "", errNoOnline
	}
	link := uuid.New()
	expires := now.Add(portalHours * time.Hour)
	phone = strings.TrimPrefix(phone, "+91")
	purpose := "Bill " + bill.Number
	ref, url, err := adapter.Create(ctx, keys, LinkIn{Ref: link.String(), Amount: due, Purpose: purpose, Phone: phone, Expires: expires, Back: back})
	if err != nil {
		return "", gatewayErr(err)
	}
	if url == "" {
		url = s.hookURL(ctx, "/fake/"+ref)
	}
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		l, err := q.AddPortalLink(ctx, billingdb.AddPortalLinkParams{ID: link, BranchID: bill.BranchID, BillID: bill.ID, GatewayID: gw.ID, AmountPaise: due,
			Purpose: purpose, Phone: phone, Ref: ref, Url: url, ExpiresAt: expires, ClientKey: key, PortalAccount: &account, CreatedAt: now})
		if errors.Is(err, pgx.ErrNoRows) {
			if l, err = q.LinkByKey(ctx, key); err != nil {
				return fmt.Errorf("by key: %w", err)
			}
			url = l.Url
			return nil
		}
		if err != nil {
			return fmt.Errorf("add link: %w", err)
		}
		return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: now, Action: "bill.link_created", TargetType: "bill", TargetID: bill.ID.String(), Client: c,
			Details: map[string]string{"link": l.ID.String(), "paise": fmt.Sprint(due), "provider": gw.Provider, "by": "patient portal", "account": account.String()}})
	})
	return url, err
}

// closeLink cancels a link at its gateway, then here.
func (s *Service) closeLink(ctx context.Context, l billingdb.PaymentLink) error {
	var gw billingdb.PaymentGateway
	var keys Keys
	err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		var err error
		if gw, err = q.GatewayByID(ctx, l.GatewayID); err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		keys, err = s.keys(gw)
		return err
	})
	if err != nil {
		return err
	}
	if adapter, ok := s.Pay.of(gw.Provider); ok {
		if err := adapter.Cancel(ctx, keys, l.Ref); err != nil {
			return gatewayErr(err)
		}
	}
	return s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		_, err := q.CancelLink(ctx, billingdb.CancelLinkParams{ID: l.ID})
		return err
	})
}
