package billing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Keys are what the hospital pastes from its gateway dashboard. Only KeyID's first characters
// ever leave the server.
type Keys struct {
	KeyID         string `json:"keyId"`
	KeySecret     string `json:"keySecret"`
	WebhookSecret string `json:"webhookSecret"`
}

type LinkIn struct {
	Ref     string // our link id, echoed back by the gateway
	Amount  int64
	Purpose string
	Phone   string
	Expires time.Time
	Back    string // where the gateway sends the payer afterwards; empty: it stays on its own page
}

// Paid is a verified "link paid" event.
type Paid struct {
	LinkRef   string
	PaymentID string
	Amount    int64
	Method    string // cash|upi|card|other
	Fee, Tax  *int64
	Event     string
}

var (
	errBadKeys = errors.New("the gateway refused these keys")
	errGateway = errors.New("the gateway did not answer")
)

// Gateway is one provider's adapter, like notify's channels.
type Gateway interface {
	Check(ctx context.Context, k Keys) error
	Create(ctx context.Context, k Keys, in LinkIn) (ref, url string, err error)
	Cancel(ctx context.Context, k Keys, ref string) error
}

// Gateways holds the adapters. Fake works only where Local is set (development and tests).
type Gateways struct {
	HTTP        *http.Client
	RazorpayURL string
	Local       bool
	FakeURL     string // where the fake checkout page lives
}

func LiveGateways(local bool) *Gateways {
	return &Gateways{HTTP: &http.Client{Timeout: 10 * time.Second}, RazorpayURL: "https://api.razorpay.com", Local: local}
}

func (g *Gateways) of(provider string) (Gateway, bool) {
	switch provider {
	case "razorpay":
		return razorpay{g}, true
	case "fake":
		return fake{}, g.Local
	}
	return nil, false
}

// signed checks the HMAC-SHA256 (hex) of the raw body: Razorpay's scheme, used by the fake too.
func signed(body []byte, secret, sig string) bool {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	want := hex.EncodeToString(m.Sum(nil))
	return secret != "" && hmac.Equal([]byte(want), []byte(strings.ToLower(strings.TrimSpace(sig))))
}

func sign(body []byte, secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// event reads Razorpay's payment_link.paid shape; other events come back with an empty LinkRef.
func event(body []byte) (Paid, error) {
	var e struct {
		Event   string `json:"event"`
		Payload struct {
			Link struct {
				Entity struct {
					ID string `json:"id"`
				} `json:"entity"`
			} `json:"payment_link"`
			Payment struct {
				Entity struct {
					ID     string `json:"id"`
					Amount int64  `json:"amount"`
					Method string `json:"method"`
					Fee    *int64 `json:"fee"`
					Tax    *int64 `json:"tax"`
				} `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return Paid{}, fmt.Errorf("event: %w", err)
	}
	p := Paid{Event: e.Event}
	if e.Event != "payment_link.paid" {
		return p, nil
	}
	pay := e.Payload.Payment.Entity
	if e.Payload.Link.Entity.ID == "" || pay.ID == "" || pay.Amount < 1 || len(pay.ID) > 60 {
		return p, errors.New("event: missing ids")
	}
	method := map[string]string{"upi": "upi", "card": "card"}[pay.Method]
	if method == "" {
		method = "other"
	}
	p.LinkRef, p.PaymentID, p.Amount, p.Method, p.Fee, p.Tax = e.Payload.Link.Entity.ID, pay.ID, pay.Amount, method, pay.Fee, pay.Tax
	return p, nil
}

type razorpay struct{ g *Gateways }

func (r razorpay) call(ctx context.Context, k Keys, method, path string, body, answer any) error {
	var in io.Reader
	if body != nil {
		js, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("razorpay body: %w", err)
		}
		in = bytes.NewReader(js)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.g.RazorpayURL+path, in)
	if err != nil {
		return fmt.Errorf("razorpay request: %w", err)
	}
	req.SetBasicAuth(k.KeyID, k.KeySecret)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.g.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", errGateway, err) //nolint:errorlint // the cause is only for the log
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errBadKeys
	case res.StatusCode >= 300:
		return fmt.Errorf("%w: status %d", errGateway, res.StatusCode)
	}
	if answer != nil {
		if err := json.Unmarshal(raw, answer); err != nil {
			return fmt.Errorf("%w: answer: %v", errGateway, err) //nolint:errorlint // the cause is only for the log
		}
	}
	return nil
}

func (r razorpay) Check(ctx context.Context, k Keys) error {
	return r.call(ctx, k, http.MethodGet, "/v1/payment_links?count=1", nil, nil)
}

func (r razorpay) Create(ctx context.Context, k Keys, in LinkIn) (string, string, error) {
	body := map[string]any{"amount": in.Amount, "currency": "INR", "accept_partial": false, "description": in.Purpose, "reference_id": in.Ref,
		"expire_by": in.Expires.Unix(), "reminder_enable": false, "notify": map[string]bool{"sms": false, "email": false}}
	if in.Back != "" {
		body["callback_url"], body["callback_method"] = in.Back, "get"
	}
	if in.Phone != "" {
		body["customer"] = map[string]string{"contact": "+91" + in.Phone}
	}
	var out struct {
		ID  string `json:"id"`
		URL string `json:"short_url"`
	}
	if err := r.call(ctx, k, http.MethodPost, "/v1/payment_links", body, &out); err != nil {
		return "", "", err
	}
	if out.ID == "" || !strings.HasPrefix(out.URL, "https://") {
		return "", "", fmt.Errorf("%w: no link", errGateway)
	}
	return out.ID, out.URL, nil
}

func (r razorpay) Cancel(ctx context.Context, k Keys, ref string) error {
	return r.call(ctx, k, http.MethodPost, "/v1/payment_links/"+ref+"/cancel", nil, nil)
}

// fake is a gateway for development and tests: its links open our own fake checkout page.
type fake struct{}

func (fake) Check(_ context.Context, k Keys) error {
	if k.KeySecret == "bad" {
		return errBadKeys
	}
	return nil
}

func (fake) Create(_ context.Context, _ Keys, in LinkIn) (string, string, error) {
	return "plink_fake_" + strings.ReplaceAll(in.Ref, "-", "")[:16], "", nil
}

func (fake) Cancel(context.Context, Keys, string) error { return nil }
