package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/billing/billingdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errNoGateway  = &httpx.Error{Status: http.StatusConflict, Code: "no_gateway", Message: "Connect a payment gateway first (Payments › Gateways)."}
	errKeys       = &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "bad_keys", Message: "The gateway refused these keys. Copy them again from its dashboard."}
	errDown       = &httpx.Error{Status: http.StatusBadGateway, Code: "gateway_down", Message: "The gateway didn't answer. Try again in a minute."}
	errNoLink     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "That payment link wasn't found."}
	errLinkFinal  = &httpx.Error{Status: http.StatusConflict, Code: "link_final", Message: "This link is already paid or cancelled."}
	errNoProvider = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "That gateway isn't available."}
)

func gatewayErr(err error) error {
	switch {
	case errors.Is(err, errBadKeys):
		return errKeys
	case errors.Is(err, errGateway):
		slog.Warn("payment gateway", "err", err)
		return errDown
	}
	return err
}

type gatewayOut struct {
	ID        uuid.UUID  `json:"id"`
	Provider  string     `json:"provider"`
	Mode      string     `json:"mode"`
	KeyHint   string     `json:"keyHint"`
	Enabled   bool       `json:"enabled"`
	Default   bool       `json:"isDefault"`
	LastEvent string     `json:"lastEvent"`
	LastAt    *time.Time `json:"lastEventAt"`
	Webhook   string     `json:"webhookUrl"`
}

// hookURL is an address on the hospital's own domain that a gateway (no browser, no session) can call.
func (s *Service) hookURL(ctx context.Context, path string) string {
	t := tenant.From(ctx)
	return s.Tenants.URL(t) + HooksPrefix + "/" + t.Slug + path
}

const HooksPrefix = "/api/v1/hooks"

// HookRoutes are for payment gateways: the hospital comes from the path, and each request
// proves itself by signature instead of a session.
func (s *Service) HookRoutes(r chi.Router) {
	r.Post("/pay/{gateway}", s.hook(s.handleWebhook))
	r.Get("/fake/{ref}", s.hook(s.handleFakePage))
	r.Post("/fake/{ref}", s.hook(s.handleFakePage))
}

func (s *Service) hook(h func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		leave, err := s.Gate(r, "billing")
		if err == nil {
			defer leave()
			err = h(w, r)
		}
		if err != nil {
			httpx.Fail(w, r, err)
		}
	}
}

func (s *Service) handleGateways(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []gatewayOut{}
	err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		gs, err := q.Gateways(ctx)
		if err != nil {
			return fmt.Errorf("gateways: %w", err)
		}
		for _, g := range gs {
			out = append(out, gatewayOut{g.ID, g.Provider, g.Mode, g.KeyHint, g.Enabled, g.IsDefault, g.LastEvent, g.LastEventAt, s.hookURL(ctx, "/pay/"+g.ID.String())})
		}
		return nil
	})
	if err != nil {
		return err
	}
	providers := []string{"razorpay"}
	if s.Pay.Local {
		providers = append(providers, "fake")
	}
	httpx.Write(w, http.StatusOK, map[string]any{"gateways": out, "providers": providers})
	return nil
}

type gatewayBody struct {
	Mode          string `json:"mode"`
	KeyID         string `json:"keyId"`
	KeySecret     string `json:"keySecret"`
	WebhookSecret string `json:"webhookSecret"`
}

func (b *gatewayBody) Validate(f validate.Fields) {
	f.OneOf("mode", &b.Mode, "test", "live")
	f.Text("keyId", &b.KeyID, 60)
	f.Optional("keySecret", &b.KeySecret, 120)
	f.Optional("webhookSecret", &b.WebhookSecret, 120)
	if b.Mode == "live" && strings.HasPrefix(b.KeyID, "rzp_test_") || b.Mode == "test" && strings.HasPrefix(b.KeyID, "rzp_live_") {
		f.Add("keyId", "This key is for the other mode.")
	}
}

// handleSaveGateway connects or updates a gateway. Secrets are write-only: blank keeps the saved one.
// The keys are tried against the gateway before saving.
func (s *Service) handleSaveGateway(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	provider := chi.URLParam(r, "provider")
	gw, ok := s.Pay.of(provider)
	if !ok {
		return errNoProvider
	}
	var b gatewayBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var old *billingdb.PaymentGateway
	var keys Keys
	if err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		g, err := q.GatewayOf(ctx, provider)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		old = &g
		keys, err = s.keys(g)
		return err
	}); err != nil {
		return err
	}
	f := validate.Fields{}
	if b.KeySecret != "" {
		keys.KeySecret = b.KeySecret
	}
	if b.WebhookSecret != "" {
		keys.WebhookSecret = b.WebhookSecret
	}
	keys.KeyID = b.KeyID
	if keys.KeySecret == "" {
		f.Add("keySecret", "Paste the key secret.")
	}
	if keys.WebhookSecret == "" {
		f.Add("webhookSecret", "Paste the webhook secret.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	if err := gw.Check(ctx, keys); err != nil {
		return gatewayErr(err)
	}
	id := uuid.New()
	if old != nil {
		id = old.ID
	}
	js, _ := json.Marshal(keys)
	sealed, keyID, err := s.Box.Seal(js, id.String())
	if err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	hint := keys.KeyID
	if len(hint) > 12 {
		hint = hint[:12]
	}
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		n, err := q.CountDefault(ctx)
		if err != nil {
			return fmt.Errorf("default: %w", err)
		}
		if _, err := q.SaveGateway(ctx, billingdb.SaveGatewayParams{ID: id, Provider: provider, Mode: b.Mode, KeyHint: hint, Secrets: sealed, SecretsKey: keyID,
			IsDefault: n == 0 || old != nil && old.IsDefault, UpdatedBy: p.User.ID, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("save gateway: %w", err)
		}
		return s.recordGateway(ctx, tx, r, "gateway.saved", id, map[string]string{"provider": provider, "mode": b.Mode})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) keys(g billingdb.PaymentGateway) (Keys, error) {
	var k Keys
	plain, err := s.Box.Open(g.Secrets, g.SecretsKey, g.ID.String())
	if err != nil {
		return k, fmt.Errorf("open keys: %w", err)
	}
	if err := json.Unmarshal(plain, &k); err != nil {
		return k, fmt.Errorf("keys: %w", err)
	}
	return k, nil
}

// handleGatewayState makes a gateway the default, or switches it off.
func (s *Service) handleGatewayState(action string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		provider := chi.URLParam(r, "provider")
		err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
			g, err := q.GatewayOf(ctx, provider)
			if errors.Is(err, pgx.ErrNoRows) {
				return errNoProvider
			}
			if err != nil {
				return fmt.Errorf("gateway: %w", err)
			}
			switch action {
			case "default":
				if !g.Enabled {
					return errNoGateway
				}
				if err := q.ClearDefaultGateway(ctx); err != nil {
					return fmt.Errorf("clear: %w", err)
				}
				err = q.SetGateway(ctx, billingdb.SetGatewayParams{ID: g.ID, Enabled: true, IsDefault: true})
			case "off":
				err = q.SetGateway(ctx, billingdb.SetGatewayParams{ID: g.ID, Enabled: false, IsDefault: false})
			}
			if err != nil {
				return fmt.Errorf("set gateway: %w", err)
			}
			return s.recordGateway(ctx, tx, r, "gateway."+action, g.ID, map[string]string{"provider": provider})
		})
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Service) recordGateway(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action, TargetType: "gateway", TargetID: id.String(),
		Client: httpx.ClientOf(r), Details: details})
}

type linkBody struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"` // link (sent to the patient) or counter (QR on the counter screen)
	Amount  int64  `json:"amountPaise"`
	Purpose string `json:"purpose"`
	Phone   string `json:"phone"`
	Hours   int    `json:"validHours"`

	key uuid.UUID
}

func (b *linkBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	f.OneOf("kind", &b.Kind, "link", "counter")
	if b.Amount < 100 || b.Amount > 1000000000 {
		f.Add("amountPaise", "Enter at least ₹1.")
	}
	f.Optional("purpose", &b.Purpose, 120)
	f.Optional("phone", &b.Phone, 10)
	if b.Phone != "" && !mobile(b.Phone) {
		f.Add("phone", "Enter a 10-digit mobile number.")
	}
	if b.Kind == "link" && b.Hours != 24 && b.Hours != 72 && b.Hours != 168 {
		f.Add("validHours", "Choose how long the link works.")
	}
}

func mobile(v string) bool {
	if len(v) != 10 || v[0] < '6' {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

type linkOut struct {
	ID        uuid.UUID  `json:"id"`
	BillID    uuid.UUID  `json:"billId"`
	Bill      string     `json:"billNumber"`
	Patient   string     `json:"patient"`
	Kind      string     `json:"kind"`
	Amount    int64      `json:"amountPaise"`
	Purpose   string     `json:"purpose"`
	Phone     string     `json:"phone"`
	URL       string     `json:"url"`
	Status    string     `json:"status"` // pending, paid, cancelled, expired
	Provider  string     `json:"provider"`
	Mode      string     `json:"mode"`
	ExpiresAt time.Time  `json:"expiresAt"`
	PaidAt    *time.Time `json:"paidAt"`
	By        string     `json:"by"`
	CreatedAt time.Time  `json:"createdAt"`
}

func (s *Service) linkOf(l billingdb.PaymentLink, b billingdb.Bill, g billingdb.PaymentGateway, by string, now time.Time) linkOut {
	var h Header
	_ = json.Unmarshal(b.Header, &h)
	st := l.Status
	if st == "pending" && now.After(l.ExpiresAt) {
		st = "expired"
	}
	return linkOut{l.ID, l.BillID, b.Number, h.Patient.Name, l.Kind, l.AmountPaise, l.Purpose, l.Phone, l.Url, st, g.Provider, g.Mode, l.ExpiresAt, l.PaidAt, by, l.CreatedAt}
}

// handleLink asks the default gateway for a payment link (or a counter QR) for part or all of a bill's due.
func (s *Service) handleLink(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b linkBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	billID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoBill
	}
	now := s.Now()
	var (
		existing *billingdb.PaymentLink
		bill     billingdb.Bill
		gw       billingdb.PaymentGateway
		keys     Keys
	)
	// First the checks; the gateway call happens outside any transaction.
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if l, err := q.LinkByKey(ctx, b.key); err == nil {
			existing = &l
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		bill, err = q.Bill(ctx, billID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("payment:collect", &bill.BranchID) {
			return errNoBill
		}
		if err != nil {
			return fmt.Errorf("bill: %w", err)
		}
		m, err := ledger(ctx, tx, q, []billingdb.Bill{bill})
		if err != nil {
			return err
		}
		switch money := m[bill.ID]; {
		case money.credited:
			return errCredited
		case b.Amount > money.Due:
			return errTooMuch
		}
		gw, err = q.DefaultGateway(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoGateway
		}
		if err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		keys, err = s.keys(gw)
		return err
	})
	if err != nil {
		return err
	}
	if existing == nil {
		adapter, ok := s.Pay.of(gw.Provider)
		if !ok {
			return errNoGateway
		}
		id := uuid.New()
		expires := now.Add(time.Duration(b.Hours) * time.Hour)
		if b.Kind == "counter" {
			expires = now.Add(20 * time.Minute)
		}
		purpose := b.Purpose
		if purpose == "" {
			purpose = "Bill " + bill.Number
		}
		ref, url, err := adapter.Create(ctx, keys, LinkIn{Ref: id.String(), Amount: b.Amount, Purpose: purpose, Phone: b.Phone, Expires: expires})
		if err != nil {
			return gatewayErr(err)
		}
		if url == "" {
			url = s.hookURL(ctx, "/fake/"+ref)
		}
		err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
			l, err := q.AddLink(ctx, billingdb.AddLinkParams{ID: id, BranchID: bill.BranchID, BillID: bill.ID, GatewayID: gw.ID, Kind: b.Kind, AmountPaise: b.Amount,
				Purpose: purpose, Phone: b.Phone, Ref: ref, Url: url, ExpiresAt: expires, ClientKey: b.key, CreatedBy: &p.User.ID, CreatedAt: now})
			if errors.Is(err, pgx.ErrNoRows) { // the same form sent twice at once: keep the first
				l, err = q.LinkByKey(ctx, b.key)
			}
			if err != nil {
				return fmt.Errorf("add link: %w", err)
			}
			existing = &l
			return s.record(ctx, tx, r, "bill.link_created", bill.ID, map[string]string{"link": l.ID.String(), "kind": b.Kind, "paise": fmt.Sprint(b.Amount), "provider": gw.Provider})
		})
		if err != nil {
			return err
		}
	} else if err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		var err error
		if bill, err = q.Bill(ctx, existing.BillID); err != nil {
			return fmt.Errorf("bill: %w", err)
		}
		gw, err = q.GatewayByID(ctx, existing.GatewayID)
		return err
	}); err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, s.linkOf(*existing, bill, gw, p.User.Name, now))
	return nil
}

func (s *Service) handleLinks(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "payment:collect")
	if err != nil {
		return err
	}
	q0 := r.URL.Query()
	now := s.Now()
	out := []linkOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		var ls []billingdb.PaymentLink
		var err error
		if bill := q0.Get("bill"); bill != "" {
			id, perr := uuid.Parse(bill)
			if perr != nil {
				return httpx.Invalid(validate.Fields{"bill": "Choose a bill."})
			}
			ls, err = q.LinksOfBill(ctx, billingdb.LinksOfBillParams{BranchID: branch, BillID: id})
		} else {
			ls, err = q.LinksAt(ctx, billingdb.LinksAtParams{BranchID: branch, Since: now.AddDate(0, 0, -30)})
		}
		if err != nil {
			return fmt.Errorf("links: %w", err)
		}
		return s.linksOut(ctx, tx, q, ls, now, &out)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"links": out})
	return nil
}

func (s *Service) linksOut(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, ls []billingdb.PaymentLink, now time.Time, out *[]linkOut) error {
	bills, gws, by := map[uuid.UUID]billingdb.Bill{}, map[uuid.UUID]billingdb.PaymentGateway{}, []uuid.UUID{}
	for _, l := range ls {
		if l.CreatedBy != nil {
			by = append(by, *l.CreatedBy)
		}
	}
	names, err := hospitalauth.NamesOf(ctx, tx, by)
	if err != nil {
		return err
	}
	for _, l := range ls {
		if _, ok := bills[l.BillID]; !ok {
			b, err := q.Bill(ctx, l.BillID)
			if err != nil {
				return fmt.Errorf("bill: %w", err)
			}
			bills[l.BillID] = b
		}
		if _, ok := gws[l.GatewayID]; !ok {
			g, err := q.GatewayByID(ctx, l.GatewayID)
			if err != nil {
				return fmt.Errorf("gateway: %w", err)
			}
			gws[l.GatewayID] = g
		}
		who := "Patient portal"
		if l.CreatedBy != nil {
			who = names[*l.CreatedBy]
		}
		*out = append(*out, s.linkOf(l, bills[l.BillID], gws[l.GatewayID], who, now))
	}
	return nil
}

func (s *Service) handleCancelLink(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoLink
	}
	var (
		l    billingdb.PaymentLink
		gw   billingdb.PaymentGateway
		keys Keys
	)
	err = s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		l, err = q.Link(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("payment:collect", &l.BranchID) {
			return errNoLink
		}
		if err != nil {
			return fmt.Errorf("link: %w", err)
		}
		if l.Status != "pending" {
			return errLinkFinal
		}
		if gw, err = q.GatewayByID(ctx, l.GatewayID); err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		keys, err = s.keys(gw)
		return err
	})
	if err != nil {
		return err
	}
	if adapter, ok := s.Pay.of(gw.Provider); ok && s.Now().Before(l.ExpiresAt) {
		if err := adapter.Cancel(ctx, keys, l.Ref); err != nil {
			return gatewayErr(err)
		}
	}
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		n, err := q.CancelLink(ctx, billingdb.CancelLinkParams{ID: l.ID, CancelledBy: &p.User.ID})
		if err != nil {
			return fmt.Errorf("cancel link: %w", err)
		}
		if n == 0 { // paid in the meantime
			return errLinkFinal
		}
		return s.record(ctx, tx, r, "bill.link_cancelled", l.BillID, map[string]string{"link": l.ID.String()})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleWebhook takes the gateway's signed "paid" event. Bad signatures are refused; a repeated
// event finds its payment already there and changes nothing.
func (s *Service) handleWebhook(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	gid, err := uuid.Parse(chi.URLParam(r, "gateway"))
	if err != nil {
		return errNoProvider
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "Too large."}
	}
	sig := r.Header.Get("X-Razorpay-Signature")
	if err := s.receive(ctx, gid, body, sig); err != nil {
		return err
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

var errBadSignature = &httpx.Error{Status: http.StatusBadRequest, Code: "bad_signature", Message: "Signature doesn't match."}

func (s *Service) receive(ctx context.Context, gid uuid.UUID, body []byte, sig string) error {
	now := s.Now()
	return s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		gw, err := q.GatewayByID(ctx, gid)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoProvider
		}
		if err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		keys, err := s.keys(gw)
		if err != nil {
			return err
		}
		if !signed(body, keys.WebhookSecret, sig) {
			slog.Warn("payment webhook: bad signature", "gateway", gw.ID)
			return errBadSignature
		}
		ev, err := event(body)
		if err != nil {
			return httpx.Invalid(validate.Fields{"event": "Unreadable event."})
		}
		if err := q.GatewaySeen(ctx, billingdb.GatewaySeenParams{ID: gw.ID, LastEvent: ev.Event, LastEventAt: &now}); err != nil {
			return fmt.Errorf("seen: %w", err)
		}
		if ev.LinkRef == "" {
			return nil
		}
		l, err := q.LinkByRef(ctx, billingdb.LinkByRefParams{GatewayID: gw.ID, Ref: ev.LinkRef})
		if errors.Is(err, pgx.ErrNoRows) {
			slog.Warn("payment webhook: unknown link", "gateway", gw.ID)
			return nil
		}
		if err != nil {
			return fmt.Errorf("link: %w", err)
		}
		if err := q.LockBill(ctx, l.BillID); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		if _, err := q.PaymentByRef(ctx, billingdb.PaymentByRefParams{GatewayID: &gw.ID, GatewayRef: &ev.PaymentID}); err == nil {
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by ref: %w", err)
		}
		bill, err := q.Bill(ctx, l.BillID)
		if err != nil {
			return fmt.Errorf("bill: %w", err)
		}
		// The money has arrived, so it is always recorded: on today, or the next day still open.
		day := dayOf(now)
		for range 7 {
			if err := open(ctx, q, bill.BranchID, day); errors.Is(err, errClosed) {
				day = day.AddDate(0, 0, 1)
				continue
			} else if err != nil {
				return err
			}
			break
		}
		number, err := docNumber(ctx, tx, q, bill.BranchID, "receipt", now)
		if err != nil {
			return err
		}
		pay, err := q.AddOnline(ctx, billingdb.AddOnlineParams{BranchID: bill.BranchID, BillID: bill.ID, PatientID: bill.PatientID, Method: ev.Method, AmountPaise: ev.Amount,
			Reference: ev.PaymentID, Number: number, Day: day, ClientKey: uuid.New(), GatewayID: &gw.ID, GatewayRef: &ev.PaymentID, LinkID: &l.ID,
			FeePaise: ev.Fee, FeeTaxPaise: ev.Tax, CreatedAt: now})
		if err != nil {
			return fmt.Errorf("add online: %w", err)
		}
		if l.Status == "pending" {
			if _, err := q.LinkPaid(ctx, billingdb.LinkPaidParams{ID: l.ID, PaidAt: &now}); err != nil {
				return fmt.Errorf("link paid: %w", err)
			}
		}
		return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: now, Action: "bill.paid_online", TargetType: "bill", TargetID: bill.ID.String(),
			Details: map[string]string{"number": pay.Number, "bill": bill.Number, "method": ev.Method, "paise": fmt.Sprint(ev.Amount), "provider": gw.Provider}})
	})
}

// The fake gateway's checkout page: development and tests only. It sends itself a signed
// webhook, exactly like Razorpay would.
var fakePage = template.Must(template.New("fake").Parse(`<!doctype html><html><head><meta name="viewport" content="width=device-width"><title>Fake gateway</title></head>
<body style="font-family:system-ui;max-width:360px;margin:40px auto;padding:0 16px">
<p style="color:#b45309;font-size:12px">FAKE GATEWAY · development only · no money moves</p>
{{if .Done}}<h1>Paid ✓</h1><p>You can close this page.</p>{{else if .Gone}}<h1>This link is closed</h1>{{else}}
<h1>Pay ₹{{.Rupees}}</h1><p>{{.Purpose}}</p>
<form method="post"><button name="method" value="upi" style="padding:12px 20px">Pay by UPI</button> <button name="method" value="card" style="padding:12px 20px">Pay by card</button></form>{{end}}
{{if .Back}}<p><a href="{{.Back}}">Back to the hospital</a></p>{{end}}</body></html>`))

func (s *Service) handleFakePage(w http.ResponseWriter, r *http.Request) error {
	if !s.Pay.Local {
		return errNoProvider
	}
	ctx, ref := r.Context(), chi.URLParam(r, "ref")
	var l billingdb.PaymentLink
	var gw billingdb.PaymentGateway
	err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		g, err := q.GatewayOf(ctx, "fake")
		if err != nil {
			return errNoLink
		}
		gw = g
		l, err = q.LinkByRef(ctx, billingdb.LinkByRefParams{GatewayID: g.ID, Ref: ref})
		if err != nil {
			return errNoLink
		}
		return nil
	})
	if err != nil {
		return err
	}
	done := l.Status == "paid"
	if r.Method == http.MethodPost && l.Status == "pending" {
		keys, err := s.inKeys(ctx, gw)
		if err != nil {
			return err
		}
		method := r.FormValue("method")
		fee := l.AmountPaise * 2 / 100
		tax := fee * 18 / 100
		body, _ := json.Marshal(map[string]any{"event": "payment_link.paid", "payload": map[string]any{
			"payment_link": map[string]any{"entity": map[string]any{"id": l.Ref, "status": "paid"}},
			"payment":      map[string]any{"entity": map[string]any{"id": "pay_fake_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:14], "amount": l.AmountPaise, "method": method, "fee": fee, "tax": tax}}}})
		if err := s.receive(ctx, gw.ID, body, sign(body, keys.WebhookSecret)); err != nil {
			return err
		}
		done = true
	}
	back := ""
	if l.PortalAccount != nil {
		back = s.Tenants.URL(tenant.From(ctx)) + "/portal/bills?back=1"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return fakePage.Execute(w, map[string]any{"Done": done, "Gone": !done && (l.Status != "pending" || s.Now().After(l.ExpiresAt)),
		"Rupees": fmt.Sprintf("%d.%02d", l.AmountPaise/100, l.AmountPaise%100), "Purpose": l.Purpose, "Back": back})
}

func (s *Service) inKeys(_ context.Context, g billingdb.PaymentGateway) (Keys, error) {
	return s.keys(g)
}

// Sheet is the online payments of a period: amount, the gateway's fee and its GST, and what settles.
type sheetRow struct {
	ID       uuid.UUID `json:"id"`
	At       time.Time `json:"at"`
	Number   string    `json:"number"`
	Bill     string    `json:"billNumber"`
	Patient  string    `json:"patient"`
	Method   string    `json:"method"`
	Provider string    `json:"provider"`
	Ref      string    `json:"reference"`
	Amount   int64     `json:"amountPaise"`
	Fee      int64     `json:"feePaise"`
	Tax      int64     `json:"feeTaxPaise"`
	Net      int64     `json:"netPaise"`
}

func (s *Service) handleSheet(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "report:finance")
	if err != nil {
		return err
	}
	now := s.Now()
	to := dayOf(now)
	from := to.AddDate(0, 0, -29)
	f := validate.Fields{}
	if v := r.URL.Query().Get("from"); v != "" {
		if from, err = time.Parse(time.DateOnly, v); err != nil {
			f.Add("from", "Choose a date.")
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if to, err = time.Parse(time.DateOnly, v); err != nil {
			f.Add("to", "Choose a date.")
		}
	}
	if len(f) == 0 && (to.Before(from) || to.Sub(from) > 366*24*time.Hour) {
		f.Add("to", "Choose up to a year, ending after the start.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	rows := []sheetRow{}
	err = s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		ps, err := q.OnlineBetween(ctx, billingdb.OnlineBetweenParams{BranchID: branch, FromDay: from, ToDay: to})
		if err != nil {
			return fmt.Errorf("online: %w", err)
		}
		for _, p := range ps {
			var h Header
			_ = json.Unmarshal(p.Header, &h)
			row := sheetRow{ID: p.ID, At: p.CreatedAt, Number: p.Number, Bill: p.BillNumber, Patient: h.Patient.Name, Method: p.Method, Provider: p.Provider, Ref: p.Reference, Amount: p.AmountPaise}
			if p.FeePaise != nil {
				row.Fee = *p.FeePaise
			}
			if p.FeeTaxPaise != nil {
				row.Tax = *p.FeeTaxPaise
			}
			row.Net = row.Amount - row.Fee - row.Tax
			rows = append(rows, row)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly), "rows": rows})
	return nil
}
