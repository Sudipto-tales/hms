package subscription

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) paymentRoutes(r *access.Router) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	see := access.Can(platformauth.PermAccountView)
	pay := access.Can(platformauth.PermPayment)
	accounts := access.Can(platformauth.PermAccount).Again()
	r.Handle(get, "/accounts", see, s.handleAccounts)
	r.Handle(post, "/accounts", accounts, s.handleAddAccount)
	r.Handle(post, "/accounts/{account}/default", accounts, s.handleDefaultAccount)
	r.Handle(post, "/accounts/{account}/active", accounts, s.handleAccountActive)
	r.Handle(put, "/settings/payments", access.Can(platformauth.PermSettings).Again(), s.handleSaveRules)
	r.Handle(get, "/payments", see, s.handlePayments)
	r.Handle(get, "/payments/{payment}/proof", see, s.handleConsoleProof)
	r.Handle(post, "/payments/{payment}/verify", pay, s.handleVerify)
	r.Handle(post, "/payments/{payment}/reject", pay, s.handleReject)
	r.Handle(post, "/approvals/{approval}/approve", pay, s.handleApprove(true))
	r.Handle(post, "/approvals/{approval}/decline", pay, s.handleApprove(false))
	r.Handle(post, "/tenants/{id}/payments", pay, s.handleRecord)
	r.Handle(get, "/tenants/{id}/payments/{payment}/receipt", access.Can(platformauth.PermView), s.handleConsoleReceipt)
}

func (s *Service) hospitalPaymentRoutes(r *access.Router) {
	admin := access.Can("subscription:view").WhenEnded()
	r.Handle(http.MethodGet, "/subscription/pay", admin, s.handlePayTo)
	r.Handle(http.MethodPost, "/subscription/payments", admin, s.handleSubmit)
	r.Handle(http.MethodPut, "/subscription/payments/{payment}/proof", admin, s.handleProof)
	r.Handle(http.MethodGet, "/subscription/payments/{payment}/receipt", admin, s.handleHospitalReceipt)
}

var utrPattern = regexp.MustCompile(`^[A-Z0-9]+$`)

func readUTR(f validate.Fields, s *string, shortest int) {
	*s = strings.ToUpper(strings.Join(strings.Fields(*s), ""))
	if len(*s) < shortest || len(*s) > 22 || !utrPattern.MatchString(*s) {
		f.Add("utr", fmt.Sprintf("Use %d to 22 letters or digits.", shortest))
	}
}

func readID(f validate.Fields, field, s string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		f.Add(field, "Choose one.")
	}
	return id
}

// payBody is a payment as the hospital or the console reports it.
type payBody struct {
	InvoiceID   string `json:"invoiceId"`
	UTR         string `json:"utr"`
	Method      string `json:"method"` // the console only; a hospital's follows the account
	AmountPaise int64  `json:"amountPaise"`
	PaidOn      string `json:"paidOn"`
	AccountID   string `json:"accountId"`

	console bool
	today   time.Time
	invoice uuid.UUID
	account uuid.UUID
	paid    time.Time
}

func (b *payBody) Validate(f validate.Fields) {
	b.invoice = readID(f, "invoiceId", b.InvoiceID)
	b.account = readID(f, "accountId", b.AccountID)
	if b.console {
		f.OneOf("method", &b.Method, "upi", "neft", "imps", "rtgs", "cheque")
		readUTR(f, &b.UTR, 6)
	} else {
		readUTR(f, &b.UTR, 10)
	}
	f.Paise("amountPaise", b.AmountPaise, maxPayment)
	b.paid = f.Date("paidOn", b.PaidOn, india, b.today.AddDate(-1, 0, 0), b.today)
}

type paymentOut struct {
	ID             uuid.UUID  `json:"id"`
	Number         string     `json:"number"`
	TenantID       uuid.UUID  `json:"tenantId"`
	TenantName     string     `json:"tenantName,omitempty"`
	TenantSlug     string     `json:"tenantSlug,omitempty"`
	InvoiceID      uuid.UUID  `json:"invoiceId"`
	InvoiceNumber  string     `json:"invoiceNumber"`
	InvoiceTotal   int64      `json:"invoiceTotalPaise"`
	InvoiceBalance int64      `json:"invoiceBalancePaise"`
	Source         string     `json:"source"`
	Method         string     `json:"method"`
	UTR            string     `json:"utr"`
	Amount         int64      `json:"amountPaise"`
	PaidOn         string     `json:"paidOn"`
	AccountID      *uuid.UUID `json:"accountId"`
	AccountLabel   string     `json:"accountLabel"`
	HasProof       bool       `json:"hasProof"`
	ByName         string     `json:"byName"`
	SubmittedAt    time.Time  `json:"submittedAt"`
	Status         string     `json:"status"`
	Received       *int64     `json:"receivedPaise"`
	CreditedOn     string     `json:"creditedOn,omitempty"`
	VerifiedName   string     `json:"verifiedName,omitempty"`
	ApprovedName   string     `json:"approvedName,omitempty"`
	RejectReason   string     `json:"rejectReason,omitempty"`
	DecidedByName  string     `json:"decidedByName,omitempty"`
	DecidedAt      *time.Time `json:"decidedAt"`
	Receipt        string     `json:"receiptNumber,omitempty"`
	// The same UTR on another payment that isn't rejected: in another hospital, or verified already.
	Duplicate         bool `json:"duplicate,omitempty"`
	DuplicateVerified bool `json:"duplicateVerified,omitempty"`
}

func payNumber(n int64) string { return fmt.Sprintf("PAY-%05d", n) }

// view turns rows into what the pages show; invoices and accounts are looked up once.
type view struct {
	invoices map[uuid.UUID]subdb.PlatformInvoice
	accounts map[uuid.UUID]subdb.PaymentAccount
	same     []subdb.SameUTRRow
	tenants  map[uuid.UUID]tenant.Tenant
}

// accountMap is read before any transaction: the hospital's connection may not read HMS's accounts, and a
// transaction must not wait for a second connection.
func (s *Service) accountMap(ctx context.Context) (map[uuid.UUID]subdb.PaymentAccount, error) {
	out := map[uuid.UUID]subdb.PaymentAccount{}
	err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		accs, err := q.Accounts(ctx)
		for _, a := range accs {
			out[a.ID] = a
		}
		return err
	})
	return out, err
}

func viewOf(ctx context.Context, q *subdb.Queries, ps []subdb.PaymentSubmission, accounts map[uuid.UUID]subdb.PaymentAccount) (v view, err error) {
	v.invoices, v.accounts = map[uuid.UUID]subdb.PlatformInvoice{}, accounts
	var ids []uuid.UUID
	var utrs []string
	for _, p := range ps {
		ids = append(ids, p.InvoiceID)
		if p.Utr != nil {
			utrs = append(utrs, *p.Utr)
		}
	}
	invs, err := q.InvoicesByID(ctx, ids)
	if err != nil {
		return v, err
	}
	for _, i := range invs {
		v.invoices[i.ID] = i
	}
	v.same, err = q.SameUTR(ctx, utrs)
	return v, err
}

func dateText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func (v view) out(p subdb.PaymentSubmission) paymentOut {
	inv := v.invoices[p.InvoiceID]
	o := paymentOut{ID: p.ID, Number: payNumber(p.Number), TenantID: p.TenantID, InvoiceID: p.InvoiceID, InvoiceNumber: inv.Number,
		InvoiceTotal: inv.TotalPaise, InvoiceBalance: inv.TotalPaise - inv.PaidPaise, Source: p.Source, Method: p.Method, UTR: derefName(p.Utr),
		Amount: p.AmountPaise, PaidOn: p.PaidOn.Format(time.DateOnly), AccountID: p.AccountID, HasProof: p.ProofKey != nil, ByName: p.ByName,
		SubmittedAt: p.SubmittedAt, Status: p.Status, Received: p.ReceivedPaise, CreditedOn: dateText(p.CreditedOn),
		VerifiedName: derefName(p.VerifiedName), ApprovedName: derefName(p.ApprovedName), RejectReason: derefName(p.RejectReason),
		DecidedByName: derefName(p.DecidedByName), DecidedAt: p.DecidedAt, Receipt: derefName(p.ReceiptNumber)}
	if p.AccountID != nil {
		o.AccountLabel = v.accounts[*p.AccountID].Masked
	}
	if t, ok := v.tenants[p.TenantID]; ok {
		o.TenantName, o.TenantSlug = t.Name, t.Slug
	}
	for _, x := range v.same {
		if x.ID != p.ID && p.Utr != nil && derefName(x.Utr) == *p.Utr {
			o.Duplicate = true
			o.DuplicateVerified = o.DuplicateVerified || x.Status == "verified" || x.Status == "partial"
		}
	}
	return o
}

type approvalOut struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	TenantID      uuid.UUID  `json:"tenantId"`
	TenantName    string     `json:"tenantName"`
	PaymentID     *uuid.UUID `json:"paymentId"`
	Received      *int64     `json:"receivedPaise"`
	RenewsAt      *time.Time `json:"renewsAt"`
	Reason        string     `json:"reason"`
	RequestedBy   uuid.UUID  `json:"requestedBy"`
	RequestedName string     `json:"requestedName"`
	RequestedAt   time.Time  `json:"requestedAt"`
}

func (s *Service) handlePayments(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	hospitals, err := s.Tenants.All(ctx)
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]tenant.Tenant{}
	for _, t := range hospitals {
		byID[t.ID] = t
	}
	chk, err := s.checkerNow(ctx)
	if err != nil {
		return err
	}
	accounts, err := s.accountMap(ctx)
	if err != nil {
		return err
	}
	out, approvals := []paymentOut{}, []approvalOut{}
	var verified30 int64
	since := s.Now().AddDate(0, 0, -30)
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		ps, err := q.Submissions(ctx)
		if err != nil {
			return err
		}
		v, err := viewOf(ctx, q, ps, accounts)
		if err != nil {
			return err
		}
		v.tenants = byID
		received := map[uuid.UUID]*int64{}
		for _, p := range ps {
			out = append(out, v.out(p))
			received[p.ID] = p.ReceivedPaise
			if (p.Status == "verified" || p.Status == "partial") && p.Source != "credit" && p.DecidedAt != nil && p.DecidedAt.After(since) {
				verified30 += *p.ReceivedPaise
			}
		}
		aps, err := q.OpenApprovals(ctx)
		for _, a := range aps {
			o := approvalOut{a.ID, a.Kind, a.TenantID, byID[a.TenantID].Name, a.SubmissionID, nil, a.RenewsAt, a.Reason, a.RequestedBy, a.RequestedName, a.RequestedAt}
			if a.SubmissionID != nil {
				o.Received = received[*a.SubmissionID]
			}
			approvals = append(approvals, o)
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"payments": out, "approvals": approvals, "verified30Paise": verified30,
		"makerChecker": chk, "approvalAbovePaise": approvalAbove, "rejectReasons": rejectReasons, "me": platformauth.From(ctx).User.ID})
	return nil
}

func paymentID(r *http.Request, key string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil {
		return id, errNoPayment
	}
	return id, nil
}

type verifyBody struct {
	ReceivedPaise int64  `json:"receivedPaise"`
	CreditedOn    string `json:"creditedOn"`
	AccountID     string `json:"accountId"`
	Matched       bool   `json:"matched"`

	today    time.Time
	account  uuid.UUID
	credited time.Time
}

func (b *verifyBody) Validate(f validate.Fields) {
	f.Paise("receivedPaise", b.ReceivedPaise, maxPayment)
	b.credited = f.Date("creditedOn", b.CreditedOn, india, b.today.AddDate(-1, 0, 0), b.today)
	b.account = readID(f, "accountId", b.AccountID)
	if !b.Matched {
		f.Add("matched", "Confirm you found this credit in the bank statement.")
	}
}

func (s *Service) handleVerify(w http.ResponseWriter, r *http.Request) error {
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	b := verifyBody{today: day(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	result, err := s.verify(r.Context(), actorOf(r), id, verifyInput{b.ReceivedPaise, b.credited, b.account})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"result": result})
	return nil
}

type rejectBody struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

func (b *rejectBody) Validate(f validate.Fields) {
	f.OneOf("reason", &b.Reason, rejectReasons...)
	f.Note("note", &b.Note, 200)
	if b.Reason == "Other" && b.Note == "" {
		f.Add("note", "Say what is wrong.")
	}
}

func (s *Service) handleReject(w http.ResponseWriter, r *http.Request) error {
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	var b rejectBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	reason := b.Reason
	if b.Note != "" {
		reason += ": " + b.Note
	}
	return done(w, s.reject(r.Context(), actorOf(r), id, reason))
}

func (s *Service) handleApprove(yes bool) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := paymentID(r, "approval")
		if err != nil {
			return err
		}
		return done(w, s.approve(r.Context(), actorOf(r), id, yes))
	}
}

type rulesBody struct {
	MakerChecker *bool `json:"makerChecker"`
}

func (b *rulesBody) Validate(f validate.Fields) {
	if b.MakerChecker == nil {
		f.Add("makerChecker", "This is required.")
	}
}

func (s *Service) handleSaveRules(w http.ResponseWriter, r *http.Request) error {
	var b rulesBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, a := r.Context(), actorOf(r)
	if err := s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if err := q.SetRules(ctx, subdb.SetRulesParams{MakerChecker: *b.MakerChecker, ByName: a.name()}); err != nil {
			return err
		}
		return record(ctx, tx, a, "settings.maker_checker", uuid.Nil, map[string]string{"on": fmt.Sprint(*b.MakerChecker)})
	}); err != nil {
		return err
	}
	s.alertOwners(ctx, a, "switched the second approval of large payments "+map[bool]string{true: "on", false: "off"}[*b.MakerChecker])
	chk, err := s.checkerNow(ctx)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"makerChecker": chk})
	return nil
}

func isDuplicateUTR(err error) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && e.Code == "23505" && e.ConstraintName == "one_utr_a_hospital"
}

// checkPayTo checks the invoice is the hospital's and still open, and the account takes money.
func (s *Service) checkPayTo(ctx context.Context, q *subdb.Queries, tenantID uuid.UUID, b *payBody) (inv subdb.PlatformInvoice, acc subdb.PaymentAccount, err error) {
	inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: tenantID, ID: b.invoice})
	if errors.Is(err, pgx.ErrNoRows) {
		return inv, acc, httpx.Invalid(validate.Fields{"invoiceId": "Choose one of your open invoices."})
	}
	if err != nil {
		return inv, acc, err
	}
	if inv.Status != "issued" && inv.Status != "partially_paid" {
		return inv, acc, errNotOpen
	}
	acc, err = q.Account(ctx, b.account)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !acc.Active {
		return inv, acc, httpx.Invalid(validate.Fields{"accountId": "Choose one of the accounts shown."})
	}
	return inv, acc, err
}

// tellFinance: a new payment waits in the queue.
func (s *Service) tellFinance(ctx context.Context, t tenant.Tenant, p subdb.PaymentSubmission, inv string) {
	members, err := s.Team.WithPermission(ctx, platformauth.PermPayment)
	if err != nil {
		slog.ErrorContext(ctx, "finance alert", "err", err)
		return
	}
	for _, m := range members {
		if err := s.Mail.Send(ctx, mailer.Message{To: m.Email, Subject: "HMS Console: payment to verify from " + t.Name, Text: fmt.Sprintf(
			"Hello %s,\n\n%s says it paid %s (UTR %s) for invoice %s. Match it against the bank statement, then verify it in the console under Payments.\n",
			m.Name, t.Name, rupees(p.AmountPaise), derefName(p.Utr), inv)}); err != nil {
			slog.ErrorContext(ctx, "finance alert", "err", err)
		}
	}
}

func (s *Service) handleSubmit(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t, who := tenant.From(ctx), hospitalauth.From(ctx)
	b := payBody{today: day(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var inv subdb.PlatformInvoice
	var acc subdb.PaymentAccount
	var err error
	// Accounts are HMS's, read through the console's connection; the invoice through the hospital's own.
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		acc, err = q.Account(ctx, b.account)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !acc.Active {
			return httpx.Invalid(validate.Fields{"accountId": "Choose one of the accounts shown."})
		}
		return err
	}); err != nil {
		return err
	}
	method := map[string]string{"upi": "upi", "bank": "bank"}[acc.Kind]
	var p subdb.PaymentSubmission
	err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		q := subdb.New(tx)
		inv, err = q.Invoice(ctx, subdb.InvoiceParams{TenantID: t.ID, ID: b.invoice})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Invalid(validate.Fields{"invoiceId": "Choose one of your open invoices."})
		}
		if err != nil {
			return err
		}
		if inv.Status != "issued" && inv.Status != "partially_paid" {
			return errNotOpen
		}
		p, err = q.AddSubmission(ctx, subdb.AddSubmissionParams{TenantID: t.ID, InvoiceID: inv.ID, Source: "hospital", Method: method,
			Utr: &b.UTR, AmountPaise: b.AmountPaise, PaidOn: b.paid, AccountID: &acc.ID, ByUser: &who.User.ID, ByName: who.User.Name,
			SubmittedAt: s.Now()})
		if isDuplicateUTR(err) {
			return errDuplicateUTR
		}
		if err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: time.Now(), UserID: &who.User.ID, Action: "subscription.payment_sent",
			TargetType: "payment", TargetID: p.ID.String(), Client: httpx.ClientOf(r),
			Details: map[string]string{"invoice": inv.Number, "amountPaise": fmt.Sprint(p.AmountPaise), "utr": b.UTR}})
	})
	if err != nil {
		return err
	}
	s.tellFinance(ctx, t, p, inv.Number)
	v := view{invoices: map[uuid.UUID]subdb.PlatformInvoice{inv.ID: inv}, accounts: map[uuid.UUID]subdb.PaymentAccount{acc.ID: acc}}
	httpx.Write(w, http.StatusCreated, map[string]any{"payment": v.out(p)})
	return nil
}

func (s *Service) handleProof(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := tenant.From(ctx)
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	// Checked before the upload is stored, so another hospital's ID costs nothing.
	if err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		p, err := subdb.New(tx).Submission(ctx, subdb.SubmissionParams{TenantID: t.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		if err == nil && (p.ProofKey != nil || p.Status != "pending") {
			return errDone
		}
		return err
	}); err != nil {
		return err
	}
	data, mime, ext, err := files.Document(w, r, proofLimit)
	if err != nil {
		return err
	}
	f, err := s.Files.Put(ctx, t.ID, "payments", mime, ext, data)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	who := hospitalauth.From(ctx)
	err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		n, err := subdb.New(tx).SetProof(ctx, subdb.SetProofParams{TenantID: t.ID, ID: id, ProofKey: &f.Key})
		if err != nil {
			return err
		}
		if n == 0 {
			return errDone
		}
		if err := files.Record(ctx, tx, t.ID, f, who.User.ID); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: time.Now(), UserID: &who.User.ID, Action: "subscription.proof_added",
			TargetType: "payment", TargetID: id.String(), Client: httpx.ClientOf(r), Details: map[string]string{"type": mime}})
	})
	if err != nil {
		s.Files.Remove(ctx, f.Key)
		return err
	}
	return done(w, nil)
}

func (s *Service) handleConsoleProof(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	var p subdb.PaymentSubmission
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) (err error) {
		p, err = q.SubmissionByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		return err
	}); err != nil {
		return err
	}
	if p.ProofKey == nil {
		return &httpx.Error{Status: http.StatusNotFound, Code: "no_proof", Message: "No file was attached to this payment."}
	}
	link, err := s.Files.Link(ctx, *p.ProofKey)
	if err != nil {
		return err
	}
	writeLink(w, link)
	return nil
}

func (s *Service) handleRecord(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), actorOf(r)
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	b := payBody{console: true, today: day(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var p subdb.PaymentSubmission
	var inv subdb.PlatformInvoice
	var acc subdb.PaymentAccount
	err = s.tx(ctx, func(tx pgx.Tx, q *subdb.Queries) error {
		if inv, acc, err = s.checkPayTo(ctx, q, t.ID, &b); err != nil {
			return err
		}
		p, err = q.AddSubmission(ctx, subdb.AddSubmissionParams{TenantID: t.ID, InvoiceID: inv.ID, Source: "console", Method: b.Method,
			Utr: &b.UTR, AmountPaise: b.AmountPaise, PaidOn: b.paid, AccountID: &acc.ID, ByUser: a.id(), ByName: a.name(), SubmittedAt: s.Now()})
		if isDuplicateUTR(err) {
			return errDuplicateUTR
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, a, "payment.recorded", t.ID, map[string]string{"payment": p.ID.String(), "invoice": inv.Number,
			"amountPaise": fmt.Sprint(p.AmountPaise), "utr": b.UTR, "method": b.Method})
	})
	if err != nil {
		return err
	}
	v := view{invoices: map[uuid.UUID]subdb.PlatformInvoice{inv.ID: inv}, accounts: map[uuid.UUID]subdb.PaymentAccount{acc.ID: acc},
		tenants: map[uuid.UUID]tenant.Tenant{t.ID: t}}
	httpx.Write(w, http.StatusCreated, map[string]any{"payment": v.out(p)})
	return nil
}

// tenantPayments are one hospital's payments and credit, for its own page and its Billing tab.
func tenantPayments(ctx context.Context, q *subdb.Queries, id uuid.UUID, accounts map[uuid.UUID]subdb.PaymentAccount) (out []paymentOut, credit int64, err error) {
	ps, err := q.TenantSubmissions(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	v, err := viewOf(ctx, q, ps, accounts)
	if err != nil {
		return nil, 0, err
	}
	out = []paymentOut{}
	for _, p := range ps {
		o := v.out(p)
		o.Duplicate, o.DuplicateVerified = false, false
		out = append(out, o)
	}
	credit, err = q.CreditBalance(ctx, id)
	return out, credit, err
}

// consolePayments adds the duplicate flags, which look across hospitals.
func (s *Service) consolePayments(ctx context.Context, id uuid.UUID) (out []paymentOut, credit int64, err error) {
	accounts, err := s.accountMap(ctx)
	if err != nil {
		return nil, 0, err
	}
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		ps, err := q.TenantSubmissions(ctx, id)
		if err != nil {
			return err
		}
		v, err := viewOf(ctx, q, ps, accounts)
		if err != nil {
			return err
		}
		out = []paymentOut{}
		for _, p := range ps {
			out = append(out, v.out(p))
		}
		credit, err = q.CreditBalance(ctx, id)
		return err
	})
	return out, credit, err
}

// upiLink is what a UPI app opens: HMS's ID with the amount and the invoice filled in.
func upiLink(vpa, payee string, paise int64, note string) string {
	v := url.Values{"pa": {vpa}, "pn": {payee}, "am": {fmt.Sprintf("%d.%02d", paise/100, paise%100)}, "cu": {"INR"}, "tn": {note}}
	return "upi://pay?" + v.Encode()
}

type payToAccount struct {
	accountOut
	QR string `json:"qr,omitempty"` // a PNG data URL, UPI only
}

func (s *Service) handlePayTo(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := tenant.From(ctx)
	open := []invoiceOut{}
	var credit int64
	err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		q := subdb.New(tx)
		invs, err := q.OpenInvoices(ctx, t.ID)
		for _, i := range invs {
			open = append(open, toInvoice(i))
		}
		if err != nil {
			return err
		}
		credit, err = q.CreditBalance(ctx, t.ID)
		return err
	})
	if err != nil {
		return err
	}
	list, err := s.accounts(ctx, true, true)
	if err != nil {
		return err
	}
	payee := ""
	if err := s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		set, err := q.Settings(ctx)
		if err == nil {
			payee = set.LegalName
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}); err != nil {
		return err
	}
	accs := []payToAccount{}
	for _, a := range list {
		pa := payToAccount{accountOut: a}
		if a.Kind == "upi" && len(open) > 0 {
			if pa.QR, err = qrImage(upiLink(a.VPA, payee, open[0].Total-open[0].Paid, open[0].Number)); err != nil {
				return err
			}
		}
		accs = append(accs, pa)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"invoices": open, "accounts": accs, "payee": payee, "creditPaise": credit})
	return nil
}

func (s *Service) handleConsoleReceipt(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	link, err := s.receiptLink(r.Context(), t.ID, id)
	if err != nil {
		return err
	}
	writeLink(w, link)
	return nil
}

func (s *Service) handleHospitalReceipt(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := tenant.From(ctx)
	id, err := paymentID(r, "payment")
	if err != nil {
		return err
	}
	if err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		_, err := subdb.New(tx).Submission(ctx, subdb.SubmissionParams{TenantID: t.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPayment
		}
		return err
	}); err != nil {
		return err
	}
	link, err := s.receiptLink(ctx, t.ID, id)
	if err != nil {
		return err
	}
	writeLink(w, link)
	return nil
}
