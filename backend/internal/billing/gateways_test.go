package billing_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func hookSign(body []byte, secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

func paidEvent(link string, payID string, paise int) []byte {
	b, _ := json.Marshal(map[string]any{"event": "payment_link.paid", "payload": map[string]any{
		"payment_link": map[string]any{"entity": map[string]any{"id": link}},
		"payment":      map[string]any{"entity": map[string]any{"id": payID, "amount": paise, "method": "upi", "fee": 472, "tax": 72}}}})
	return b
}

// hook posts a webhook as the gateway would: no session, just the signature.
func (w *world) hook(gateway string, body []byte, sig string) int {
	w.t.Helper()
	b := w.From("")
	b.Headers = map[string]string{"X-Razorpay-Signature": sig}
	return b.Do("POST", "/api/v1/hooks/"+w.slug+"/pay/"+gateway, string(body)).Code
}

// A second patient pays through a payment link: the webhook marks the bill paid, once.
func TestPaymentLink(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Online")
	id, total := w.billFor(p, 1)
	admin := w.as(w.main, "settings:manage", "payment:collect", "report:finance", "invoice:create")
	link := body{"key": uuid.NewString(), "kind": "link", "amountPaise": total, "purpose": "", "phone": "9876543210", "validHours": 72}
	admin.Do("POST", app+"/bills/"+id+"/links", link).Want(t, 409, "no_gateway")

	// Connect: wrong keys refused; secrets never come back.
	gw := body{"mode": "test", "keyId": "fake_key_0123456789", "keySecret": "bad", "webhookSecret": "whsec_test_1"}
	w.desk.Do("PUT", app+"/billing/gateways/fake", gw).Want(t, 403, "forbidden")
	admin.Do("PUT", app+"/billing/gateways/fake", gw).Want(t, 422, "bad_keys")
	gw["keySecret"] = "sk_test_secret_value"
	admin.Do("PUT", app+"/billing/gateways/fake", gw).Want(t, 204, "")
	admin.Do("PUT", app+"/billing/gateways/stripe", gw).Want(t, 404, "not_found")
	got := admin.Do("GET", app+"/billing/gateways", nil).Want(t, 200, "")
	raw, _ := json.Marshal(got.Body)
	if strings.Contains(string(raw), "sk_test_secret_value") || strings.Contains(string(raw), "whsec_test_1") || strings.Contains(string(raw), "fake_key_0123456789") {
		t.Fatal("a key came back:", string(raw))
	}
	g := got.Body["gateways"].([]any)[0].(map[string]any)
	if g["isDefault"] != true || g["keyHint"] != "fake_key_012" {
		t.Fatal(g)
	}
	gid := g["id"].(string)
	// Blank secrets keep the saved ones.
	admin.Do("PUT", app+"/billing/gateways/fake", body{"mode": "test", "keyId": "fake_key_0123456789", "keySecret": "", "webhookSecret": ""}).Want(t, 204, "")

	// Links: no more than due; same key twice → one link.
	link["amountPaise"] = total + 1
	admin.Do("POST", app+"/bills/"+id+"/links", link).Want(t, 409, "too_much")
	link["amountPaise"] = total
	l := admin.Do("POST", app+"/bills/"+id+"/links", link).Want(t, 201, "").Body
	admin.Do("POST", app+"/bills/"+id+"/links", link).Want(t, 201, "")
	if l["status"] != "pending" || !strings.Contains(l["url"].(string), "/api/v1/hooks/"+w.slug+"/fake/") {
		t.Fatal(l)
	}
	for _, bad := range []body{{"key": uuid.NewString(), "kind": "link", "amountPaise": 50, "purpose": "", "phone": "", "validHours": 72},
		{"key": uuid.NewString(), "kind": "link", "amountPaise": 100, "purpose": "", "phone": "12345", "validHours": 72},
		{"key": uuid.NewString(), "kind": "link", "amountPaise": 100, "purpose": "", "phone": "", "validHours": 5}} {
		admin.Do("POST", app+"/bills/"+id+"/links", bad).Want(t, 422, "invalid_input")
	}
	ls := admin.Do("GET", app+"/billing/links?bill="+id, nil).Want(t, 200, "").Body["links"].([]any)
	if len(ls) != 1 {
		t.Fatal(ls)
	}
	var ref string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT ref FROM payment_links WHERE tenant_id = $1", w.id).Scan(&ref); err != nil {
		t.Fatal(err)
	}

	// Webhooks: a wrong signature changes nothing; the same event twice records one payment.
	ev := paidEvent(ref, "pay_T1", total)
	if c := w.hook(gid, ev, hookSign(ev, "wrong")); c != 400 {
		t.Fatal(c)
	}
	if c := w.hook(gid, ev, hookSign(ev, "whsec_test_1")); c != 200 {
		t.Fatal(c)
	}
	if c := w.hook(gid, ev, hookSign(ev, "whsec_test_1")); c != 200 {
		t.Fatal(c)
	}
	b := admin.Do("GET", app+"/bills/"+id, nil).Want(t, 200, "").Body
	if b["status"] != "paid" || len(b["payments"].([]any)) != 1 {
		t.Fatal(b)
	}
	if ls := admin.Do("GET", app+"/billing/links", nil).Want(t, 200, "").Body["links"].([]any); ls[0].(map[string]any)["status"] != "paid" {
		t.Fatal(ls)
	}
	admin.Do("POST", app+"/billing/links/"+l["id"].(string)+"/cancel", nil).Want(t, 409, "link_final")

	// The payment sheet: fee and GST off the amount.
	rows := admin.Do("GET", app+"/billing/online", nil).Want(t, 200, "").Body["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["netPaise"] != float64(total-472-72) {
		t.Fatal(rows)
	}
	w.desk.Do("GET", app+"/billing/online", nil).Want(t, 403, "forbidden")
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action IN ('bill.paid_online', 'gateway.saved', 'bill.link_created')", w.id).Scan(&n); err != nil || n != 4 {
		t.Fatal(n, err)
	}
}

// The fake checkout page pays its link through the same signed webhook path.
func TestFakeCheckoutAndCancel(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Fake Pay")
	id, total := w.billFor(p, 2)
	admin := w.as(w.main, "settings:manage", "payment:collect", "invoice:create")
	admin.Do("PUT", app+"/billing/gateways/fake", body{"mode": "test", "keyId": "fake_k", "keySecret": "s", "webhookSecret": "w"}).Want(t, 204, "")
	l := admin.Do("POST", app+"/bills/"+id+"/links", body{"key": uuid.NewString(), "kind": "counter", "amountPaise": 10000, "purpose": "", "phone": "", "validHours": 0}).Want(t, 201, "").Body
	c := admin.Do("POST", app+"/bills/"+id+"/links", body{"key": uuid.NewString(), "kind": "link", "amountPaise": 500, "purpose": "x", "phone": "", "validHours": 24}).Want(t, 201, "").Body
	admin.Do("POST", app+"/billing/links/"+c["id"].(string)+"/cancel", nil).Want(t, 204, "")
	admin.Do("POST", app+"/billing/links/"+c["id"].(string)+"/cancel", nil).Want(t, 409, "link_final")

	page := l["url"].(string)
	page = page[strings.Index(page, "/api/"):]
	if !strings.HasPrefix(page, "/api/v1/hooks/"+w.slug+"/fake/") {
		t.Fatal(page)
	}
	shop := w.From("")
	shop.Headers = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	if c := shop.Do("GET", page, nil).Code; c != 200 {
		t.Fatal(c)
	}
	if c := shop.Do("POST", page, "method=upi").Code; c != 200 {
		t.Fatal(c)
	}
	b := admin.Do("GET", app+"/bills/"+id, nil).Want(t, 200, "").Body
	if b["status"] != "partial" || b["duePaise"] != float64(total-10000) {
		t.Fatal(b)
	}
}

// The Razorpay adapter speaks Razorpay's API: basic auth, payment_links, 401 = bad keys.
func TestRazorpayAdapter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		user, pass, _ := r.BasicAuth()
		if user != "rzp_test_abc" || pass != "secret" {
			rw.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/payment_links":
			_, _ = rw.Write([]byte(`{"items":[]}`))
		case r.Method == "POST" && r.URL.Path == "/v1/payment_links":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["amount"] != 10000.0 || in["currency"] != "INR" {
				rw.WriteHeader(400)
				return
			}
			_, _ = rw.Write([]byte(`{"id":"plink_1","short_url":"https://rzp.io/i/x"}`))
		default:
			rw.WriteHeader(404)
		}
	}))
	defer srv.Close()
	w := newWorld(t)
	w.Bills.Pay.RazorpayURL = srv.URL
	admin := w.as(w.main, "settings:manage", "payment:collect", "invoice:create")
	admin.Do("PUT", app+"/billing/gateways/razorpay", body{"mode": "live", "keyId": "rzp_test_abc", "keySecret": "secret", "webhookSecret": "w"}).Want(t, 422, "invalid_input")
	admin.Do("PUT", app+"/billing/gateways/razorpay", body{"mode": "test", "keyId": "rzp_test_abc", "keySecret": "nope", "webhookSecret": "w"}).Want(t, 422, "bad_keys")
	admin.Do("PUT", app+"/billing/gateways/razorpay", body{"mode": "test", "keyId": "rzp_test_abc", "keySecret": "secret", "webhookSecret": "w"}).Want(t, 204, "")
	id, _ := w.billFor(w.patient("Test Rzp"), 1)
	l := admin.Do("POST", app+"/bills/"+id+"/links", body{"key": uuid.NewString(), "kind": "link", "amountPaise": 10000, "purpose": "", "phone": "9876543210", "validHours": 24}).Want(t, 201, "").Body
	if l["url"] != "https://rzp.io/i/x" {
		t.Fatal(l)
	}
}

func TestGatewayIsolation(t *testing.T) {
	w := newWorld(t)
	admin := w.as(w.main, "settings:manage", "payment:collect", "invoice:create")
	admin.Do("PUT", app+"/billing/gateways/fake", body{"mode": "test", "keyId": "fake_k", "keySecret": "s", "webhookSecret": "w"}).Want(t, 204, "")
	id, total := w.billFor(w.patient("Test Iso Link"), 1)
	l := admin.Do("POST", app+"/bills/"+id+"/links", body{"key": uuid.NewString(), "kind": "link", "amountPaise": total, "purpose": "", "phone": "", "validHours": 24}).Want(t, 201, "").Body
	other := newWorld(t)
	o := other.as(other.main, "settings:manage", "payment:collect", "invoice:create")
	if gs := o.Do("GET", app+"/billing/gateways", nil).Want(t, 200, "").Body["gateways"].([]any); len(gs) != 0 {
		t.Fatal(gs)
	}
	o.Do("POST", app+"/billing/links/"+l["id"].(string)+"/cancel", nil).Want(t, 404, "not_found")
	o.Do("POST", app+"/bills/"+id+"/links", body{"key": uuid.NewString(), "kind": "link", "amountPaise": 100, "purpose": "", "phone": "", "validHours": 24}).Want(t, 404, "not_found")
	if ls := o.Do("GET", app+"/billing/links", nil).Want(t, 200, "").Body["links"].([]any); len(ls) != 0 {
		t.Fatal(ls)
	}
}
