// Package billing owns charges, bills and print presets (step 17a). Payments come with 17b.
package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/appointments"
	"hms/internal/audit"
	"hms/internal/billing/billingdb"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/settings"
	"hms/internal/tenant"
)

const listDays = 30

var (
	errNoPatient = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errNoBill    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This bill isn't in your list."}
	errNoCharge  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This charge isn't in your list."}
	errNoTariff  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This service isn't in the price list."}
	errNoPreset  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This print setting isn't saved."}
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
	errTaken     = &httpx.Error{Status: http.StatusConflict, Code: "already_billed", Message: "Someone billed or cancelled one of these charges meanwhile. Reload and try again."}
	errOther     = &httpx.Error{Status: http.StatusConflict, Code: "other_branch", Message: "Bill only this branch's charges, for one patient."}
	errDiagnosis = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "You can't print the diagnosis on bills."}
	errDiscount  = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "You can't give discounts."}
	errForbidden = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Your role doesn't allow this at this branch."}
	errNotTaxed  = &httpx.Error{Status: http.StatusConflict, Code: "tax_not_set", Message: "Save the hospital's tax list in Settings before billing."}
)

type Service struct {
	DB      *db.DB
	Gate    access.Gate
	Tenants *tenant.Service
	Now     func() time.Time
	Pay     *Gateways
	Box     *crypto.Box
}

func Open(data *db.DB, gate access.Gate, tenants *tenant.Service, masterKeys string, pay *Gateways) (*Service, error) {
	box, err := crypto.New(masterKeys)
	if err != nil {
		return nil, fmt.Errorf("billing keys: %w", err)
	}
	return &Service{DB: data, Gate: gate, Tenants: tenants, Now: time.Now, Pay: pay, Box: box}, nil
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("billing", s.Gate)
	bill := access.Can("invoice:create")
	in.Handle(http.MethodGet, "/bills", bill, s.handleList)
	in.Handle(http.MethodGet, "/bills/{id}", bill, s.handleBill)
	in.Handle(http.MethodPost, "/bills", bill, s.handleIssue)
	in.Handle(http.MethodPost, "/bills/{id}/reprint", bill, s.handleReprint)
	in.Handle(http.MethodPost, "/bills/{id}/payments", access.Can("payment:collect"), s.handlePay("payment"))
	in.Handle(http.MethodPost, "/bills/{id}/refunds", access.Can("payment:refund"), s.handlePay("refund"))
	in.Handle(http.MethodPost, "/bills/{id}/credit", access.Can("payment:refund"), s.handleCredit)
	in.Handle(http.MethodGet, "/billing/day", access.Can("report:finance"), s.handleDay)
	in.Handle(http.MethodGet, "/billing/trend", access.Can("report:finance"), s.handleTrend)
	in.Handle(http.MethodGet, "/billing/gateways", access.Can("payment:collect"), s.handleGateways)
	in.Handle(http.MethodPut, "/billing/gateways/{provider}", access.Can("settings:manage").Again(), s.handleSaveGateway)
	in.Handle(http.MethodPost, "/billing/gateways/{provider}/default", access.Can("settings:manage").Again(), s.handleGatewayState("default"))
	in.Handle(http.MethodPost, "/billing/gateways/{provider}/off", access.Can("settings:manage").Again(), s.handleGatewayState("off"))
	in.Handle(http.MethodPost, "/bills/{id}/links", access.Can("payment:collect"), s.handleLink)
	in.Handle(http.MethodGet, "/billing/links", access.Can("payment:collect"), s.handleLinks)
	in.Handle(http.MethodPost, "/billing/links/{id}/cancel", access.Can("payment:collect"), s.handleCancelLink)
	in.Handle(http.MethodGet, "/billing/online", access.Can("report:finance"), s.handleSheet)
	in.Handle(http.MethodPost, "/billing/day/close", access.Can("report:finance"), s.handleClose)
	in.Handle(http.MethodGet, "/billing/patients/{id}", bill, s.handlePatient)
	in.Handle(http.MethodGet, "/billing/services", access.Can("charge:add"), s.handleServices)
	in.Handle(http.MethodPost, "/charges", access.Can("charge:add"), s.handleAdd)
	in.Handle(http.MethodPost, "/charges/{id}/cancel", access.Can("charge:cancel"), s.handleCancel)
	in.Handle(http.MethodPost, "/billing/presets", bill, s.handleSavePreset)
	in.Handle(http.MethodDelete, "/billing/presets/{id}", access.Can("settings:manage"), s.handleDropPreset)
	in.Handle(http.MethodPut, "/billing/presets/{id}/default", access.Can("settings:manage"), s.handleDefault)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *billingdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, billingdb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action, TargetType: "bill", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// here is the branch the person bills at, which they must hold perm at.
func here(ctx context.Context, perm string) (uuid.UUID, error) {
	p := hospitalauth.From(ctx)
	if p.Branch == nil {
		return uuid.Nil, errNoBranch
	}
	if !p.CanAt(perm, p.Branch) {
		return uuid.Nil, errForbidden
	}
	return *p.Branch, nil
}

// VisitDone posts a completed visit's consultation fee: the follow-up fee when the same doctor
// saw the patient within their follow-up days. It runs inside the visit's own transaction, so the
// fee is the one in force when the visit ended; a resend adds nothing.
func VisitDone(ctx context.Context, tx pgx.Tx, v appointments.Visit) error {
	q := billingdb.New(tx)
	fee, err := doctors.FeesOf(ctx, tx, v.DoctorID)
	if errors.Is(err, doctors.ErrNoProfile) {
		return nil
	}
	if err != nil {
		return err
	}
	rate, what := fee.Fee, "Consultation"
	if fee.FollowupDays > 0 {
		last, err := q.LastConsultation(ctx, billingdb.LastConsultationParams{PatientID: v.PatientID, DoctorID: &v.DoctorID, Before: v.ID, Upto: v.StartsAt})
		if err == nil && v.StartsAt.Sub(last) <= time.Duration(fee.FollowupDays)*24*time.Hour {
			rate, what = fee.Followup, "Follow-up consultation"
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("last consultation: %w", err)
		}
	}
	if rate == 0 {
		return nil
	}
	tax, err := settings.ConsultationTax(ctx, tx)
	if err != nil {
		return err
	}
	_, err = q.AddCharge(ctx, billingdb.AddChargeParams{BranchID: v.BranchID, PatientID: v.PatientID, Source: "consultation", SourceRef: v.ID, VisitID: &v.ID,
		DepartmentID: fee.DepartmentID, DoctorID: &v.DoctorID, Description: what + " — " + fee.Name, Code: tax.Code, Qty: 1, RatePaise: rate,
		Exempt: tax.Exempt, TaxBp: int32(tax.RateBP), VisitAt: v.StartsAt}) //nolint:gosec // rate_bp ≤ 4000
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already posted
	}
	if err != nil {
		return fmt.Errorf("add charge: %w", err)
	}
	return nil
}

func uuidsOf(xs []billingdb.Charge, f func(billingdb.Charge) *uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, x := range xs {
		if id := f(x); id != nil && !slices.Contains(out, *id) {
			out = append(out, *id)
		}
	}
	return out
}

// Posted is a charge another module (lab, pharmacy, beds) adds for a service it gave.
type Posted struct {
	Source    string    // "lab"
	Ref       uuid.UUID // the module's own row: one charge per row
	BranchID  uuid.UUID
	PatientID uuid.UUID
	VisitID   *uuid.UUID
	DoctorID  *uuid.UUID
	TariffID  uuid.UUID // the price-list service it is billed as
	Qty       int32
	At        time.Time
	AddedBy   *uuid.UUID
}

// ErrNoPrice: the service isn't in the price list, or is switched off.
var ErrNoPrice = errors.New("no active price")

// Post adds the charge at the branch's price for the service, inside the caller's transaction.
// Posting the same Ref again adds nothing.
func Post(ctx context.Context, tx pgx.Tx, c Posted) error {
	t, err := settings.TariffAt(ctx, tx, c.TariffID, c.BranchID)
	if errors.Is(err, settings.ErrNoTariff) || err == nil && !t.Active {
		return ErrNoPrice
	}
	if err != nil {
		return err
	}
	_, err = billingdb.New(tx).AddCharge(ctx, billingdb.AddChargeParams{BranchID: c.BranchID, PatientID: c.PatientID, Source: c.Source, SourceRef: c.Ref, VisitID: c.VisitID,
		DepartmentID: t.DepartmentID, DoctorID: c.DoctorID, TariffID: &t.ID, Description: t.Name, Code: t.Code, Qty: c.Qty, RatePaise: t.PricePaise,
		Exempt: t.Exempt, TaxBp: int32(t.RateBP), VisitAt: c.At, AddedBy: c.AddedBy}) //nolint:gosec // rate_bp ≤ 4000
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("add charge: %w", err)
	}
	return nil
}

// ErrBilled: the charge is already on a bill; taking it back is a credit note in Billing.
var ErrBilled = errors.New("charge already billed")

// Withdraw cancels a posted charge that is still unbilled. No charge (billing was off): nothing to do.
func Withdraw(ctx context.Context, tx pgx.Tx, source string, ref uuid.UUID, reason string, by uuid.UUID) error {
	q := billingdb.New(tx)
	c, err := q.ChargeBySource(ctx, billingdb.ChargeBySourceParams{Source: source, SourceRef: ref})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("charge: %w", err)
	}
	if c, err = q.LockCharge(ctx, c.ID); err != nil {
		return fmt.Errorf("lock charge: %w", err)
	}
	switch c.Status {
	case "cancelled":
		return nil
	case "billed":
		return ErrBilled
	}
	if err := q.CancelCharge(ctx, billingdb.CancelChargeParams{ID: c.ID, CancelReason: reason, CancelledBy: &by}); err != nil {
		return fmt.Errorf("cancel charge: %w", err)
	}
	return nil
}

// Priced is a charge at a price the module worked out itself (a medicine at its batch MRP):
// Rate is before tax, for Qty of one line.
type Priced struct {
	Source      string
	Ref         uuid.UUID
	BranchID    uuid.UUID
	PatientID   uuid.UUID
	Description string
	Code        string // HSN
	Qty         int32
	RatePaise   int64
	TaxBP       int32
	At          time.Time
	AddedBy     *uuid.UUID
}

// PostPriced adds the charge inside the caller's transaction. Posting the same Ref again adds nothing.
func PostPriced(ctx context.Context, tx pgx.Tx, c Priced) error {
	_, err := billingdb.New(tx).AddCharge(ctx, billingdb.AddChargeParams{BranchID: c.BranchID, PatientID: c.PatientID, Source: c.Source, SourceRef: c.Ref,
		Description: truncate(c.Description, 160), Code: c.Code, Qty: c.Qty, RatePaise: c.RatePaise, Exempt: c.TaxBP == 0, TaxBp: c.TaxBP, VisitAt: c.At, AddedBy: c.AddedBy})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("add charge: %w", err)
	}
	return nil
}
