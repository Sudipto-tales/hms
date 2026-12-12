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

	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
)

const (
	// Received amounts above this need a second person while maker–checker works (Doc 08 §7, G14).
	approvalAbove = 50_000_00
	maxPayment    = 1_00_00_000_00 // ₹1 crore: anything larger is a typing mistake
	proofLimit    = 5 << 20
)

// Team is the console's members, from platformauth.
type Team interface {
	WithPermission(ctx context.Context, perm string) ([]platformauth.Member, error)
}

var (
	errNoPayment    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This payment doesn't exist."}
	errDuplicateUTR = &httpx.Error{Status: http.StatusConflict, Code: "duplicate_utr", Message: "A payment with this UTR was already sent. It is waiting for HMS, or already counted."}
	errNotOpen      = &httpx.Error{Status: http.StatusConflict, Code: "invoice_closed", Message: "This invoice is already paid or cancelled."}
	errArchived     = &httpx.Error{Status: http.StatusConflict, Code: "archived", Message: "This subscription is archived."}
	errSelf         = &httpx.Error{Status: http.StatusForbidden, Code: "same_person", Message: "Someone else must approve this: you recorded or verified it."}
)

// checker says whether maker–checker works now: wanted, and two people who can verify.
type checker struct {
	Wanted   bool `json:"wanted"`
	Works    bool `json:"works"`
	Eligible int  `json:"eligible"`
}

func (s *Service) checkerNow(ctx context.Context) (c checker, err error) {
	if err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		rules, err := q.Rules(ctx)
		c.Wanted = rules.MakerChecker
		return err
	}); err != nil {
		return c, err
	}
	members, err := s.Team.WithPermission(ctx, platformauth.PermPayment)
	if err != nil {
		return c, err
	}
	c.Eligible = len(members)
	c.Works = c.Wanted && c.Eligible >= 2
	return c, nil
}

func pgDate(t time.Time) *time.Time { d := day(t); return &d }

func strp(s string) *string { return &s }

// receipt takes the next number of the receipt series, beside the invoices': PREFIX/RC/26-27/00001.
func (s *Service) receipt(ctx context.Context, q *subdb.Queries, now time.Time) (string, error) {
	set, err := q.Settings(ctx)
	if err != nil {
		return "", fmt.Errorf("receipt: %w", err)
	}
	prefix, fy := set.InvoicePrefix+"/RC", fyOf(now)
	seq, err := q.NextNumber(ctx, subdb.NextNumberParams{Prefix: prefix, Fy: fy})
	if err != nil {
		return "", err
	}
	return number(prefix, fy, seq), nil
}

// money is how a decided payment lands. Each field is in paise.
type money struct {
	ToInvoice, Extra, Balance int64
	Paid                      bool
	RenewsAt                  time.Time
	Plan                      string // the plan the payment put the hospital on, if it changed
}

// apply counts a payment against its invoice, inside the caller's transaction, which holds the subscription,
// the submission and the invoice locked in that order. A paid invoice extends the subscription by one cycle.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, p subdb.PaymentSubmission, inv subdb.PlatformInvoice,
	received int64, credited time.Time, account *uuid.UUID, verifier, approver *actor, cycle string) (m money, err error) {
	now := s.Now()
	if inv.Status != "issued" && inv.Status != "partially_paid" {
		return m, errNotOpen
	}
	if sub.Status == Archived {
		return m, errArchived
	}
	balance := inv.TotalPaise - inv.PaidPaise
	m.ToInvoice = min(received, balance)
	m.Extra = received - m.ToInvoice
	m.Balance = balance - m.ToInvoice
	m.Paid = m.Balance == 0
	status, payStatus := "partially_paid", "partial"
	if m.Paid {
		status, payStatus = "paid", "verified"
	}
	if err := q.SetInvoicePaid(ctx, subdb.SetInvoicePaidParams{TenantID: inv.TenantID, ID: inv.ID, Status: status, PaidPaise: inv.PaidPaise + m.ToInvoice}); err != nil {
		return m, err
	}
	rc, err := s.receipt(ctx, q, now)
	if err != nil {
		return m, err
	}
	vBy, vName, vAt := p.VerifiedBy, p.VerifiedName, p.VerifiedAt
	if p.Status == "pending" {
		vBy, vName, vAt = verifier.id(), strp(verifier.name()), &now
	}
	var aBy *uuid.UUID
	var aName *string
	if approver != nil {
		aBy, aName = approver.id(), strp(approver.name())
	}
	decider := verifier
	if approver != nil {
		decider = approver
	}
	if err := q.Apply(ctx, subdb.ApplyParams{ID: p.ID, Status: payStatus, ReceivedPaise: &received, CreditedOn: pgDate(credited), AccountID: account,
		VerifiedBy: vBy, VerifiedName: vName, VerifiedAt: vAt, ApprovedBy: aBy, ApprovedName: aName, ReceiptNumber: &rc,
		DecidedByName: strp(decider.name()), DecidedAt: &now}); err != nil {
		return m, err
	}
	if m.Extra > 0 {
		if err := q.AddCredit(ctx, subdb.AddCreditParams{TenantID: p.TenantID, AmountPaise: m.Extra, SubmissionID: p.ID,
			Note: "Paid more than " + inv.Number, At: now}); err != nil {
			return m, err
		}
	}
	m.RenewsAt = sub.RenewsAt
	if m.Paid {
		c, err := s.applyChange(ctx, tx, q, sub, inv, decider, now)
		if err != nil {
			return m, err
		}
		if c != nil {
			m.Plan = c.ToName
			cycle = c.ToCycle
		}
	}
	if m.Paid && inv.Kind == "renewal" {
		from := sub.RenewsAt
		if today := day(now); today.After(from) {
			from = today
		}
		m.RenewsAt = next(from, cycle)
		if err := move(ctx, tx, q, decider, sub, Active, "paid", inv.Number, m.RenewsAt, now); err != nil {
			return m, err
		}
	}
	return m, record(ctx, tx, decider, "payment.verified", p.TenantID, map[string]string{"payment": p.ID.String(), "invoice": inv.Number,
		"receivedPaise": fmt.Sprint(received), "balancePaise": fmt.Sprint(m.Balance), "creditPaise": fmt.Sprint(m.Extra), "receipt": rc,
		"verifiedBy": derefName(vName), "approvedBy": derefName(aName)})
}

func derefName(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// useCredit pays a new invoice from the hospital's credit, as a payment of its own, so it follows the same rules.
func (s *Service) useCredit(ctx context.Context, tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, inv subdb.PlatformInvoice, cycle string) error {
	balance, err := q.CreditBalance(ctx, inv.TenantID)
	if err != nil || balance <= 0 {
		return err
	}
	use := min(balance, inv.TotalPaise-inv.PaidPaise)
	now := s.Now()
	p, err := q.AddSubmission(ctx, subdb.AddSubmissionParams{TenantID: inv.TenantID, InvoiceID: inv.ID, Source: "credit", Method: "credit",
		AmountPaise: use, PaidOn: day(now), ByName: "HMS", SubmittedAt: now})
	if err != nil {
		return err
	}
	if err := q.AddCredit(ctx, subdb.AddCreditParams{TenantID: inv.TenantID, AmountPaise: -use, SubmissionID: p.ID, Note: "Used on " + inv.Number, At: now}); err != nil {
		return err
	}
	_, err = s.apply(ctx, tx, q, sub, p, inv, use, now, nil, nil, nil, cycle)
	return err
}

// decided is what happens after a payment is counted: the cache is dropped and the admins hear of it.
func (s *Service) decided(ctx context.Context, t tenant.Tenant, inv subdb.PlatformInvoice, received int64, m money) {
	if err := s.forget(ctx, t.ID); err != nil {
		slog.ErrorContext(ctx, "subscription cache", "err", err)
	}
	page := s.Tenants.URL(t) + "/subscription"
	msg := mailer.Message{Subject: "HMS: payment received for " + inv.Number, Text: fmt.Sprintf(
		"Hello,\n\nHMS received %s for invoice %s. The invoice is paid, and %s's subscription now runs until %s.\nYour receipt is on the Subscription page:\n%s\n",
		rupees(received), inv.Number, t.Name, date(m.RenewsAt), page)}
	if m.Plan != "" {
		msg.Text += fmt.Sprintf("\nYour plan is now %s. New modules and limits apply from now.\n", m.Plan)
	}
	if m.Extra > 0 {
		msg.Text += fmt.Sprintf("\nYou paid %s more than the invoice. It is kept as credit for your next invoice.\n", rupees(m.Extra))
	}
	if !m.Paid {
		msg.Subject = "HMS: part payment received for " + inv.Number
		msg.Text = fmt.Sprintf("Hello,\n\nHMS received %s for invoice %s. %s is still due; the subscription is extended once it is paid.\n\nPay the rest: %s\n",
			rupees(received), inv.Number, rupees(m.Balance), page)
	}
	if err := s.mailAdmins(ctx, t, msg); err != nil {
		slog.ErrorContext(ctx, "payment email", "tenant", t.ID, "err", err)
	}
}

// verifyInput is what Finance found in the bank.
type verifyInput struct {
	Received int64
	Credited time.Time
	Account  uuid.UUID
}

// verify decides a pending payment: counted at once, or sent for a second approval.
func (s *Service) verify(ctx context.Context, a *actor, id uuid.UUID, in verifyInput) (result string, err error) {
	p, t, cycle, err := s.paymentFacts(ctx, id)
	if err != nil {
		return "", err
	}
	chk, err := s.checkerNow(ctx)
	if err != nil {
		return "", err
	}
	var inv subdb.PlatformInvoice
	var m money
	err = s.change(ctx, t.ID, func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error {
		if p, err = q.LockSubmission(ctx, id); err != nil {
			return err
		}
		if p.Status != "pending" {
			return errDone
		}
		if p.Source == "console" && p.ByUser != nil && *p.ByUser == a.User.ID && chk.Works {
			return errSelf
		}
		acc, err := q.Account(ctx, in.Account)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !acc.Active) {
			return errNoAccount
		}
		if err != nil {
			return err
		}
		if inv, err = q.LockInvoice(ctx, subdb.LockInvoiceParams{TenantID: t.ID, ID: p.InvoiceID}); err != nil {
			return err
		}
		if chk.Works && in.Received > approvalAbove {
			if inv.Status != "issued" && inv.Status != "partially_paid" {
				return errNotOpen
			}
			result = "approval"
			if err := q.ToApproval(ctx, subdb.ToApprovalParams{ID: p.ID, ReceivedPaise: &in.Received, CreditedOn: pgDate(in.Credited),
				AccountID: &in.Account, VerifiedBy: a.id(), VerifiedName: strp(a.name()), VerifiedAt: &now}); err != nil {
				return err
			}
			if _, err := q.AddApproval(ctx, subdb.AddApprovalParams{TenantID: t.ID, Kind: "payment", SubmissionID: &p.ID, Reason: inv.Number,
				RequestedBy: a.User.ID, RequestedName: a.name(), RequestedAt: now}); err != nil {
				return err
			}
			return record(ctx, tx, a, "payment.sent_for_approval", t.ID, map[string]string{"payment": p.ID.String(), "receivedPaise": fmt.Sprint(in.Received)})
		}
		m, err = s.apply(ctx, tx, q, sub, p, inv, in.Received, in.Credited, &in.Account, a, nil, cycle)
		result = map[bool]string{true: "paid", false: "partial"}[m.Paid]
		return err
	})
	if err != nil || result == "approval" {
		return result, err
	}
	s.decided(ctx, t, inv, in.Received, m)
	return result, nil
}

// paymentFacts are read before anything is locked: the payment's hospital and its billing cycle.
func (s *Service) paymentFacts(ctx context.Context, id uuid.UUID) (p subdb.PaymentSubmission, t tenant.Tenant, cycle string, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		p, err = q.SubmissionByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		return err
	})
	if err != nil {
		return
	}
	if t, err = s.Tenants.Get(ctx, p.TenantID); err != nil {
		return
	}
	b, ok, err := s.Plans.BillingOf(ctx, t.ID)
	if err != nil {
		return
	}
	cycle = "yearly"
	if ok && b.Cycle != "" {
		cycle = b.Cycle
	}
	return
}

// Reasons a proof is turned down, as the demo lists them.
var rejectReasons = []string{"UTR not found in bank statement", "Amount does not match", "Paid into a wrong / old account",
	"Screenshot unclear — send bank statement", "Other"}

func (s *Service) reject(ctx context.Context, a *actor, id uuid.UUID, reason string) error {
	p, t, _, err := s.paymentFacts(ctx, id)
	if err != nil {
		return err
	}
	var inv subdb.PlatformInvoice
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if p, err = q.LockSubmission(ctx, id); err != nil {
			return err
		}
		if p.Status != "pending" {
			return errDone
		}
		if inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: p.InvoiceID}); err != nil {
			return err
		}
		if err := q.Reject(ctx, subdb.RejectParams{ID: p.ID, RejectReason: &reason, DecidedByName: strp(a.name()), DecidedAt: ptr(s.Now())}); err != nil {
			return err
		}
		return record(ctx, tx, a, "payment.rejected", t.ID, map[string]string{"payment": p.ID.String(), "reason": reason})
	})
	if err != nil {
		return err
	}
	msg := mailer.Message{Subject: "HMS: payment proof not accepted for " + inv.Number, Text: fmt.Sprintf(
		"Hello,\n\nHMS couldn't accept the payment of %s (UTR %s) for invoice %s.\nReason: %s\n\nPlease check, then send it again: %s\n",
		rupees(p.AmountPaise), derefName(p.Utr), inv.Number, reason, s.Tenants.URL(t)+"/subscription")}
	if err := s.mailAdmins(ctx, t, msg); err != nil {
		slog.ErrorContext(ctx, "payment email", "tenant", t.ID, "err", err)
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// approve is the second person's yes: the payment is counted, or the subscription switched on.
func (s *Service) approve(ctx context.Context, a *actor, id uuid.UUID, yes bool) error {
	var ap subdb.PaymentApproval
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		ap, err = q.LockApproval(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		return err
	}); err != nil {
		return err
	}
	if yes && ap.RequestedBy == a.User.ID {
		return errSelf
	}
	if ap.Kind == "activation" && !platformauth.Can(a.User.Role, platformauth.PermExtend) {
		return &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "You don't have permission to do this."}
	}
	var p subdb.PaymentSubmission
	var t tenant.Tenant
	cycle := "yearly"
	var err error
	if ap.Kind == "payment" {
		if p, t, cycle, err = s.paymentFacts(ctx, *ap.SubmissionID); err != nil {
			return err
		}
	} else if t, err = s.Tenants.Get(ctx, ap.TenantID); err != nil {
		return err
	}
	var inv subdb.PlatformInvoice
	var m money
	err = s.change(ctx, t.ID, func(tx pgx.Tx, q *subdb.Queries, sub *subdb.Subscription, now time.Time) error {
		if ap, err = q.LockApproval(ctx, id); err != nil {
			return err
		}
		if ap.Status != "pending" {
			return errDone
		}
		status := map[bool]string{true: "approved", false: "declined"}[yes]
		if err := q.DecideApproval(ctx, subdb.DecideApprovalParams{ID: ap.ID, Status: status, DecidedBy: a.id(), DecidedName: strp(a.name()), DecidedAt: &now}); err != nil {
			return err
		}
		if ap.Kind == "activation" {
			if !yes {
				return record(ctx, tx, a, "subscription.switch_on_declined", t.ID, map[string]string{"requestedBy": ap.RequestedName})
			}
			if sub.Status == Archived {
				return errArchived
			}
			return move(ctx, tx, q, a, sub, Active, "switched_on", ap.Reason+" (asked by "+ap.RequestedName+")", *ap.RenewsAt, now)
		}
		if p, err = q.LockSubmission(ctx, *ap.SubmissionID); err != nil {
			return err
		}
		if p.Status != "approval" {
			return errDone
		}
		verifiedIt := p.VerifiedBy != nil && *p.VerifiedBy == a.User.ID
		recordedIt := p.Source == "console" && p.ByUser != nil && *p.ByUser == a.User.ID
		if yes && (verifiedIt || recordedIt) {
			return errSelf
		}
		if !yes {
			if err := q.BackToPending(ctx, p.ID); err != nil {
				return err
			}
			return record(ctx, tx, a, "payment.approval_declined", t.ID, map[string]string{"payment": p.ID.String()})
		}
		if inv, err = q.LockInvoice(ctx, subdb.LockInvoiceParams{TenantID: t.ID, ID: p.InvoiceID}); err != nil {
			return err
		}
		m, err = s.apply(ctx, tx, q, sub, p, inv, *p.ReceivedPaise, *p.CreditedOn, p.AccountID, nil, a, cycle)
		return err
	})
	if err != nil {
		return err
	}
	if yes && ap.Kind == "payment" {
		s.decided(ctx, t, inv, *p.ReceivedPaise, m)
	}
	return nil
}
