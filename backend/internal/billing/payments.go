package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/billing/billingdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errClosed   = &httpx.Error{Status: http.StatusConflict, Code: "day_closed", Message: "Today is closed at this branch. Money can't be taken or returned until tomorrow."}
	errTooMuch  = &httpx.Error{Status: http.StatusConflict, Code: "too_much", Message: "That's more than the bill's balance. Reload and check."}
	errCredited = &httpx.Error{Status: http.StatusConflict, Code: "credited", Message: "This bill was cancelled by a credit note."}
	errPaidIn   = &httpx.Error{Status: http.StatusConflict, Code: "paid_in", Message: "Refund what was paid on this bill first, then cancel it."}
	errNotToday = &httpx.Error{Status: http.StatusConflict, Code: "not_today", Message: "Only today, or an earlier day not yet closed, can be closed."}
	errOpenDay  = &httpx.Error{Status: http.StatusConflict, Code: "already_closed", Message: "This day is already closed."}
)

var methods = []string{"cash", "upi", "card", "other"}

// Money is a bill's ledger: what was paid, what went back, what's due.
type Money struct {
	Paid     int64    `json:"paidPaise"`
	Refunded int64    `json:"refundedPaise"`
	Due      int64    `json:"duePaise"`
	Status   string   `json:"status"` // due, partial, paid, refunded, credited
	Credit   string   `json:"creditNumber"`
	Payments []payOut `json:"payments"`
	credited bool
}

type payOut struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Method    string    `json:"method"`
	Amount    int64     `json:"amountPaise"`
	Reference string    `json:"reference"`
	Reason    string    `json:"reason"`
	Number    string    `json:"number"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
}

func moneyOf(total int64, ps []billingdb.Payment, credit *billingdb.CreditNote, names map[uuid.UUID]string) Money {
	m := Money{Payments: []payOut{}}
	for _, p := range ps {
		if p.Kind == "payment" {
			m.Paid += p.AmountPaise
		} else {
			m.Refunded += p.AmountPaise
		}
		m.Payments = append(m.Payments, payOut{p.ID, p.Kind, p.Method, p.AmountPaise, p.Reference, p.Reason, p.Number, byOf(p, names), p.CreatedAt})
	}
	net := m.Paid - m.Refunded
	m.Due = total - net
	switch {
	case credit != nil:
		m.Status, m.Credit, m.Due, m.credited = "credited", credit.Number, 0, true
	case m.Refunded > 0 && net == 0:
		m.Status = "refunded"
	case m.Due <= 0:
		m.Status = "paid"
	case net > 0:
		m.Status = "partial"
	default:
		m.Status = "due"
	}
	return m
}

// ledger reads the money of several bills at once.
func ledger(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, bills []billingdb.Bill) (map[uuid.UUID]Money, error) {
	out := map[uuid.UUID]Money{}
	if len(bills) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(bills))
	for i, b := range bills {
		ids[i] = b.ID
	}
	ps, err := q.PaymentsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("payments: %w", err)
	}
	cs, err := q.CreditOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("credits: %w", err)
	}
	var by []uuid.UUID
	for _, p := range ps {
		if p.CreatedBy != nil {
			by = append(by, *p.CreatedBy)
		}
	}
	names, err := hospitalauth.NamesOf(ctx, tx, by)
	if err != nil {
		return nil, err
	}
	for _, b := range bills {
		var mine []billingdb.Payment
		for _, p := range ps {
			if p.BillID == b.ID {
				mine = append(mine, p)
			}
		}
		var cn *billingdb.CreditNote
		for i := range cs {
			if cs[i].BillID == b.ID {
				cn = &cs[i]
			}
		}
		out[b.ID] = moneyOf(b.TotalPaise, mine, cn, names)
	}
	return out, nil
}

func dayOf(t time.Time) time.Time {
	d := t.In(ist)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// open refuses money on a branch's closed day. It holds the day's lock until the transaction
// ends, so a closing can't slip between the check and the money.
func open(ctx context.Context, q *billingdb.Queries, branch uuid.UUID, day time.Time) error {
	if err := q.LockDay(ctx, billingdb.LockDayParams{Branch: branch, Day: day.Format(time.DateOnly)}); err != nil {
		return fmt.Errorf("lock day: %w", err)
	}
	_, err := q.Closure(ctx, billingdb.ClosureParams{BranchID: branch, Day: day})
	if err == nil {
		return errClosed
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("closure: %w", err)
	}
	return nil
}

// docNumber gives the next receipt, refund or credit-note number: RCT-2627/00001.
func docNumber(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, branch uuid.UUID, kind string, now time.Time) (string, error) {
	rules, err := settings.BillingOf(ctx, tx)
	if err != nil {
		return "", err
	}
	fy := FY(now.In(ist), rules.FYStart)
	n, err := q.NextDoc(ctx, billingdb.NextDocParams{BranchID: branch, Kind: kind, Fy: int16(fy)}) //nolint:gosec // a year
	if err != nil {
		return "", fmt.Errorf("next %s: %w", kind, err)
	}
	pre := map[string]string{"receipt": "RCT-", "refund": "RFD-", "credit": "CN-"}[kind]
	ord, err := branchOrd(ctx, tx, branch)
	if err != nil {
		return "", err
	}
	if ord > 0 {
		return fmt.Sprintf("%s%s-%d/%05d", pre, FYLabel(fy, rules.FYStart), ord+1, n), nil
	}
	return fmt.Sprintf("%s%s/%05d", pre, FYLabel(fy, rules.FYStart), n), nil
}

func branchOrd(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (int, error) {
	brs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return 0, err
	}
	for i, b := range brs {
		if b.ID == branch {
			return i, nil
		}
	}
	return 0, nil
}

type payBody struct {
	Key       string `json:"key"`
	Method    string `json:"method"`
	Amount    int64  `json:"amountPaise"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`

	key  uuid.UUID
	Kind string `json:"-"`
}

func (b *payBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	f.OneOf("method", &b.Method, methods...)
	if b.Amount < 1 || b.Amount > 1000000000 {
		f.Add("amountPaise", "Enter an amount.")
	}
	f.Optional("reference", &b.Reference, 60)
	if b.Kind == "refund" {
		f.Text("reason", &b.Reason, 200)
	} else {
		f.Optional("reason", &b.Reason, 200)
	}
}

// handlePay records money taken (payment:collect) or given back (payment:refund) on a bill.
func (s *Service) handlePay(kind string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error { return s.pay(w, r, kind) }
}

func (s *Service) pay(w http.ResponseWriter, r *http.Request, kind string) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	b := payBody{Kind: kind}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	perm := map[string]string{"payment": "payment:collect", "refund": "payment:refund"}[kind]
	now := s.Now()
	var made billingdb.Payment
	status := http.StatusCreated
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if old, err := q.PaymentByKey(ctx, b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNoBill
		}
		if err := q.LockBill(ctx, id); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		bill, err := q.Bill(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt(perm, &bill.BranchID) {
			return errNoBill
		}
		if err != nil {
			return fmt.Errorf("bill: %w", err)
		}
		day := dayOf(now)
		if err := open(ctx, q, bill.BranchID, day); err != nil {
			return err
		}
		m, err := ledger(ctx, tx, q, []billingdb.Bill{bill})
		if err != nil {
			return err
		}
		money := m[bill.ID]
		switch {
		case money.credited && b.Kind == "payment":
			return errCredited
		case b.Kind == "payment" && b.Amount > money.Due:
			return errTooMuch
		case b.Kind == "refund" && b.Amount > money.Paid-money.Refunded:
			return errTooMuch
		}
		number, err := docNumber(ctx, tx, q, bill.BranchID, map[string]string{"payment": "receipt", "refund": "refund"}[b.Kind], now)
		if err != nil {
			return err
		}
		if made, err = q.AddPayment(ctx, billingdb.AddPaymentParams{BranchID: bill.BranchID, BillID: bill.ID, PatientID: bill.PatientID, Kind: b.Kind, Method: b.Method,
			AmountPaise: b.Amount, Reference: b.Reference, Reason: b.Reason, Number: number, Day: day, ClientKey: b.key, CreatedBy: &p.User.ID}); err != nil {
			return fmt.Errorf("add payment: %w", err)
		}
		return s.record(ctx, tx, r, "bill."+map[string]string{"payment": "paid", "refund": "refunded"}[b.Kind], bill.ID,
			map[string]string{"number": number, "bill": bill.Number, "method": b.Method, "paise": fmt.Sprint(b.Amount)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

type creditBody struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`

	key uuid.UUID
}

func (b *creditBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	f.Text("reason", &b.Reason, 200)
}

// handleCredit cancels a wrong bill with a credit note; its charges come back unbilled, as new
// rows, for a correct bill. Money paid must be refunded first.
func (s *Service) handleCredit(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b creditBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var made billingdb.CreditNote
	status := http.StatusCreated
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if old, err := q.CreditByKey(ctx, b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNoBill
		}
		if err := q.LockBill(ctx, id); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		bill, err := q.Bill(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("payment:refund", &bill.BranchID) {
			return errNoBill
		}
		if err != nil {
			return fmt.Errorf("bill: %w", err)
		}
		day := dayOf(now)
		if err := open(ctx, q, bill.BranchID, day); err != nil {
			return err
		}
		m, err := ledger(ctx, tx, q, []billingdb.Bill{bill})
		if err != nil {
			return err
		}
		switch money := m[bill.ID]; {
		case money.credited:
			return errCredited
		case money.Paid-money.Refunded > 0:
			return errPaidIn
		}
		number, err := docNumber(ctx, tx, q, bill.BranchID, "credit", now)
		if err != nil {
			return err
		}
		if made, err = q.AddCredit(ctx, billingdb.AddCreditParams{BranchID: bill.BranchID, BillID: bill.ID, Number: number, Reason: b.Reason, Day: day,
			ClientKey: b.key, CreatedBy: p.User.ID}); err != nil {
			return fmt.Errorf("add credit: %w", err)
		}
		cs, err := q.ChargesOfBill(ctx, bill.ID)
		if err != nil {
			return fmt.Errorf("charges: %w", err)
		}
		for _, c := range cs {
			if _, err := q.AddCharge(ctx, billingdb.AddChargeParams{BranchID: c.BranchID, PatientID: c.PatientID, Source: "rebill", SourceRef: c.ID, VisitID: c.VisitID,
				DepartmentID: c.DepartmentID, DoctorID: c.DoctorID, TariffID: c.TariffID, Description: c.Description, Code: c.Code, Qty: c.Qty, RatePaise: c.RatePaise,
				Exempt: c.Exempt, TaxBp: c.TaxBp, VisitAt: c.VisitAt, AddedBy: &p.User.ID}); err != nil {
				return fmt.Errorf("rebill: %w", err)
			}
		}
		return s.record(ctx, tx, r, "bill.credited", bill.ID, map[string]string{"number": number, "bill": bill.Number, "paise": fmt.Sprint(bill.TotalPaise)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

// Day is the day-end report: every figure comes from the ledger rows of that day.
type Day struct {
	Date     string           `json:"date"`
	Bills    int              `json:"bills"`
	Billed   int64            `json:"billedPaise"`
	Credited int64            `json:"creditedPaise"`
	In       map[string]int64 `json:"inPaise"`  // by method
	Out      map[string]int64 `json:"outPaise"` // refunds by method
	Net      int64            `json:"netPaise"`
	Cash     int64            `json:"cashPaise"` // what the drawer should hold
	Due      int64            `json:"duePaise"`  // still owed on the day's bills
	Unbilled map[string]int64 `json:"unbilled"`
	Closed   *closedOut       `json:"closed"`
	Rows     []payOut         `json:"rows"`
}

type closedOut struct {
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Counted *int64    `json:"cashCountedPaise"`
	Note    string    `json:"note"`
}

func (s *Service) report(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, branch uuid.UUID, day time.Time) (Day, error) {
	d := Day{Date: day.Format(time.DateOnly), In: map[string]int64{}, Out: map[string]int64{}, Rows: []payOut{}}
	for _, m := range methods {
		d.In[m], d.Out[m] = 0, 0
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, ist)
	bills, err := q.BillsBetween(ctx, billingdb.BillsBetweenParams{BranchID: branch, Since: start, Until: start.AddDate(0, 0, 1)})
	if err != nil {
		return d, fmt.Errorf("bills: %w", err)
	}
	m, err := ledger(ctx, tx, q, bills)
	if err != nil {
		return d, err
	}
	for _, b := range bills {
		d.Bills++
		d.Billed += b.TotalPaise
		d.Due += m[b.ID].Due
	}
	ps, err := q.PaymentsOn(ctx, billingdb.PaymentsOnParams{BranchID: branch, Day: day})
	if err != nil {
		return d, fmt.Errorf("payments: %w", err)
	}
	var by []uuid.UUID
	for _, p := range ps {
		if p.CreatedBy != nil {
			by = append(by, *p.CreatedBy)
		}
	}
	cns, err := q.CreditsOn(ctx, billingdb.CreditsOnParams{BranchID: branch, Day: day})
	if err != nil {
		return d, fmt.Errorf("credits: %w", err)
	}
	for _, c := range cns {
		b, err := q.Bill(ctx, c.BillID)
		if err != nil {
			return d, fmt.Errorf("credited bill: %w", err)
		}
		d.Credited += b.TotalPaise
	}
	c, err := q.Closure(ctx, billingdb.ClosureParams{BranchID: branch, Day: day})
	if err == nil {
		by = append(by, c.ClosedBy)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return d, fmt.Errorf("closure: %w", err)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, by)
	if err != nil {
		return d, err
	}
	for _, p := range ps {
		if p.Kind == "payment" {
			d.In[p.Method] += p.AmountPaise
			d.Net += p.AmountPaise
		} else {
			d.Out[p.Method] += p.AmountPaise
			d.Net -= p.AmountPaise
		}
		d.Rows = append(d.Rows, payOut{p.ID, p.Kind, p.Method, p.AmountPaise, p.Reference, p.Reason, p.Number, byOf(p, names), p.CreatedAt})
	}
	d.Cash = d.In["cash"] - d.Out["cash"]
	open, err := q.UnbilledAt(ctx, branch)
	if err != nil {
		return d, fmt.Errorf("unbilled: %w", err)
	}
	d.Unbilled = map[string]int64{"patients": open.Patients, "paise": open.Paise}
	if err == nil && c.ClosedBy != uuid.Nil {
		d.Closed = &closedOut{names[c.ClosedBy], c.ClosedAt, c.CashCountedPaise, c.Note}
	}
	return d, nil
}

func dayParam(r *http.Request, now time.Time) (time.Time, error) {
	v := r.URL.Query().Get("date")
	if v == "" {
		return dayOf(now), nil
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return d, httpx.Invalid(validate.Fields{"date": "Choose a date."})
	}
	return d, nil
}

func (s *Service) handleDay(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "report:finance")
	if err != nil {
		return err
	}
	day, err := dayParam(r, s.Now())
	if err != nil {
		return err
	}
	var out Day
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		out, err = s.report(ctx, tx, q, branch, day)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type closeBody struct {
	Date    string `json:"date"`
	Counted *int64 `json:"cashCountedPaise"`
	Note    string `json:"note"`

	day time.Time
}

func (b *closeBody) Validate(f validate.Fields) {
	d, err := time.Parse(time.DateOnly, b.Date)
	if err != nil {
		f.Add("date", "Choose a date.")
	}
	b.day = d
	if b.Counted != nil && (*b.Counted < 0 || *b.Counted > 100000000000) {
		f.Add("cashCountedPaise", "Enter the cash counted.")
	}
	f.Optional("note", &b.Note, 300)
}

// handleClose locks a day at this branch: no more money in or out, no more bills, dated that day.
func (s *Service) handleClose(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b closeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "report:finance")
	if err != nil {
		return err
	}
	if b.day.After(dayOf(s.Now())) {
		return errNotToday
	}
	var out Day
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if err := open(ctx, q, branch, b.day); errors.Is(err, errClosed) {
			return errOpenDay
		} else if err != nil {
			return err
		}
		if out, err = s.report(ctx, tx, q, branch, b.day); err != nil {
			return err
		}
		totals, err := json.Marshal(out)
		if err != nil {
			return fmt.Errorf("totals: %w", err)
		}
		if _, err := q.AddClosure(ctx, billingdb.AddClosureParams{BranchID: branch, Day: b.day, Totals: totals, CashCountedPaise: b.Counted, Note: b.Note, ClosedBy: p.User.ID}); err != nil {
			return fmt.Errorf("close: %w", err)
		}
		details := map[string]string{"day": out.Date, "netPaise": fmt.Sprint(out.Net), "cashPaise": fmt.Sprint(out.Cash)}
		if b.Counted != nil {
			details["countedPaise"] = fmt.Sprint(*b.Counted)
		}
		return s.recordDay(ctx, tx, r, branch, details)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) recordDay(ctx context.Context, tx pgx.Tx, r *http.Request, branch uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "billing.day_closed", TargetType: "branch",
		TargetID: branch.String(), Client: httpx.ClientOf(r), Details: details})
}

// byOf names who took a payment; gateway payments have no staff member.
func byOf(p billingdb.Payment, names map[uuid.UUID]string) string {
	if p.CreatedBy == nil {
		return "Online"
	}
	return names[*p.CreatedBy]
}
