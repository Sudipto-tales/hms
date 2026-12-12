package subscription_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
)

// team stands in for the console's members, so a test decides how many can approve.
type team struct{ members []platformauth.Member }

func (tm *team) WithPermission(_ context.Context, perm string) (out []platformauth.Member, _ error) {
	for _, m := range tm.members {
		if platformauth.Can(m.Role, perm) {
			out = append(out, m)
		}
	}
	return out, nil
}

type payWorld struct {
	*world
	team    *team
	finance *apitest.Browser
	admin   *apitest.Browser
	bank    string
	upi     string
}

// newPayWorld: one Owner and one Finance member in the team only when two is asked for.
func newPayWorld(t *testing.T, approvers int) *payWorld {
	w := &payWorld{world: newWorld(t), team: &team{}}
	w.s.Subs.Team = w.team
	w.team.members = append(w.team.members, platformauth.Member{ID: w.owner.UserID, Name: "Test owner", Email: w.owner.UserID.String() + "@hms.com", Role: "owner"})
	w.finance = w.s.As("finance")
	if approvers >= 2 {
		w.team.members = append(w.team.members, platformauth.Member{ID: w.finance.UserID, Name: "Test finance", Email: w.finance.UserID.String() + "@hms.com", Role: "finance"})
	}
	w.sql(t, "UPDATE payment_rules SET maker_checker = true")
	w.admin = w.s.Admin(w.slug)
	w.bank = w.addAccount(t, body{"kind": "bank", "label": "HDFC Collections", "holder": "HMS Cloud Private Limited", "bank": "HDFC Bank",
		"number": "50200012344419", "ifsc": "hdfc0001234", "branch": "Park Street"})
	w.upi = w.addAccount(t, body{"kind": "upi", "label": "UPI", "holder": "HMS Cloud Private Limited", "vpa": "HMSCloud@hdfcbank"})
	return w
}

func (w *payWorld) addAccount(t *testing.T, b body) string {
	t.Helper()
	r := w.owner.Do("POST", console+"/accounts", b).Want(t, 201, "")
	return obj(r.Body["account"])["id"].(string)
}

func (w *payWorld) invoice(t *testing.T) (id string, total int64) {
	t.Helper()
	inv := obj(w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 201, "").Body["invoice"])
	return inv["id"].(string), int64(inv["totalPaise"].(float64))
}

func (w *payWorld) submit(t *testing.T, inv, utr string, paise int64, account string) apitest.Reply {
	t.Helper()
	return w.admin.Do("POST", app+"/subscription/payments", body{"invoiceId": inv, "utr": utr, "amountPaise": paise,
		"paidOn": time.Now().Format(time.DateOnly), "accountId": account})
}

func (w *payWorld) verify(t *testing.T, by *apitest.Browser, id string, paise int64) apitest.Reply {
	t.Helper()
	return by.Do("POST", console+"/payments/"+id+"/verify", body{"receivedPaise": paise, "creditedOn": time.Now().Format(time.DateOnly),
		"accountId": w.bank, "matched": true})
}

func (w *payWorld) one(t *testing.T, q string, args ...any) (out string) {
	t.Helper()
	if err := w.s.Deps.DB.QueryRow(ctx, q, args...).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func renewsOf(w *payWorld, t *testing.T) time.Time {
	t.Helper()
	var at time.Time
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT renews_at FROM subscriptions WHERE tenant_id = $1", w.id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func pngFile(t *testing.T) apitest.Upload {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Proof → verify → extended: part payment first, then the rest with a little extra, which becomes credit.
func TestPaymentJourney(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	if total <= 50_000_00 {
		t.Fatalf("the test needs a plan above the approval limit, got %d", total)
	}
	ownerMail := w.owner.UserID.String() + "@hms.com"
	if got := subjects(w.world, ownerMail); len(got) < 2 || !strings.Contains(got[0], "receiving accounts changed") {
		t.Errorf("owners weren't alerted: %v", got)
	}

	pay := w.admin.Do("GET", app+"/subscription/pay", nil).Want(t, 200, "")
	if n := len(list(pay, "invoices")); n != 1 {
		t.Fatalf("open invoices: %d", n)
	}
	var sawBank, sawQR bool
	for _, a := range list(pay, "accounts") {
		m := obj(a)
		sawBank = sawBank || m["number"] == "50200012344419" && m["ifsc"] == "HDFC0001234"
		sawQR = sawQR || m["vpa"] == "hmscloud@hdfcbank" && strings.HasPrefix(m["qr"].(string), "data:image/png;base64,")
	}
	if !sawBank || !sawQR {
		t.Errorf("pay-to details: bank %v, UPI QR %v", sawBank, sawQR)
	}

	before := renewsOf(w, t)
	first := w.submit(t, inv, "hdfc 0012 3456 78", 30_000_00, w.bank).Want(t, 201, "")
	p1 := obj(first.Body["payment"])
	if p1["utr"] != "HDFC0012345678" || p1["status"] != "pending" || p1["method"] != "bank" {
		t.Fatalf("submitted: %v", p1)
	}
	w.submit(t, inv, "HDFC0012345678", 30_000_00, w.bank).Want(t, 409, "duplicate_utr")
	id1 := p1["id"].(string)
	w.admin.Do("PUT", app+"/subscription/payments/"+id1+"/proof", pngFile(t)).Want(t, 204, "")
	w.admin.Do("PUT", app+"/subscription/payments/"+id1+"/proof", pngFile(t)).Want(t, 409, "already_done")
	if got := subjects(w.world, w.finance.UserID.String()+"@hms.com"); len(got) != 0 {
		t.Errorf("a finance member outside the fake team was mailed: %v", got)
	}
	if got := subjects(w.world, ownerMail); !strings.Contains(strings.Join(got, "|"), "payment to verify") {
		t.Errorf("finance (here the owner) wasn't told of the new payment: %v", got)
	}

	queue := w.finance.Do("GET", console+"/payments", nil).Want(t, 200, "")
	found := false
	for _, p := range list(queue, "payments") {
		if m := obj(p); m["id"] == id1 {
			found = m["hasProof"] == true && m["tenantName"] == "Sun Hospital" && m["accountLabel"] == "HDFC Bank ••••4419"
		}
	}
	if !found {
		t.Error("the queue doesn't show the payment with its proof")
	}
	if url := w.finance.Do("GET", console+"/payments/"+id1+"/proof", nil).Want(t, 200, "").Body["url"]; url == "" {
		t.Error("no proof link")
	}

	if got := w.verify(t, w.finance, id1, 30_000_00).Want(t, 200, "").Body["result"]; got != "partial" {
		t.Fatalf("part payment: %v", got)
	}
	if st := w.one(t, "SELECT status FROM platform_invoices WHERE id = $1", inv); st != "partially_paid" {
		t.Errorf("invoice: %s", st)
	}
	if !renewsOf(w, t).Equal(before) {
		t.Error("a part payment extended the subscription")
	}
	w.verify(t, w.finance, id1, 30_000_00).Want(t, 409, "already_done")

	rest := total - 30_000_00 + 500_00
	p2 := obj(w.submit(t, inv, "123456789012", rest, w.upi).Want(t, 201, "").Body["payment"])
	if p2["method"] != "upi" || p2["invoiceBalancePaise"].(float64) != float64(total-30_000_00) {
		t.Fatalf("second payment: %v", p2)
	}
	if got := w.verify(t, w.finance, p2["id"].(string), rest).Want(t, 200, "").Body["result"]; got != "paid" {
		t.Fatalf("rest: %v", got)
	}
	if w.status(t, w.id) != "active" {
		t.Errorf("status %s", w.status(t, w.id))
	}
	if after := renewsOf(w, t); after.Before(before.AddDate(1, 0, -1)) {
		t.Errorf("renews %v, was %v", after, before)
	}
	page := w.admin.Do("GET", app+"/subscription", nil).Want(t, 200, "")
	if page.Body["creditPaise"].(float64) != 500_00 {
		t.Errorf("credit %v", page.Body["creditPaise"])
	}
	if n := len(list(page, "payments")); n != 2 {
		t.Errorf("hospital sees %d payments", n)
	}
	admins := subjects(w.world, w.admin.UserID.String()+"@sun.com")
	if j := strings.Join(admins, "|"); !strings.Contains(j, "part payment received") || !strings.Contains(j, "payment received for") {
		t.Errorf("admin emails: %v", admins)
	}

	for _, id := range []string{id1, p2["id"].(string)} {
		w.admin.Do("GET", app+"/subscription/payments/"+id+"/receipt", nil).Want(t, 200, "")
	}
	if n := w.one(t, "SELECT count(DISTINCT receipt_number)::text FROM payment_submissions WHERE tenant_id = $1 AND receipt_number ~ '^HMS/RC/[0-9]{2}-[0-9]{2}/[0-9]{5}$'", w.id); n != "2" {
		t.Errorf("receipt numbers: %s", n)
	}
	for _, action := range []string{"platform.payment.verified", "platform.account.added", "platform.subscription.paid"} {
		target := w.id
		if strings.Contains(action, "account") {
			target = uuid.Nil.String()
		}
		if w.audited(t, action, target) == 0 {
			t.Errorf("%s isn't audited", action)
		}
	}
	if n := w.one(t, "SELECT count(*)::text FROM tenant_audit_log WHERE tenant_id = $1 AND action IN ('subscription.payment_sent', 'subscription.proof_added')", w.id); n != "3" {
		t.Errorf("hospital audit rows: %s", n)
	}
	if _, err := w.s.Deps.DB.Exec(ctx, "UPDATE payment_submissions SET received_paise = 1 WHERE id = $1", id1); err == nil {
		t.Error("a decided payment was changed")
	}
	if _, err := w.s.Deps.DB.Exec(ctx, "DELETE FROM payment_submissions WHERE id = $1", id1); err == nil {
		t.Error("a payment was deleted")
	}
	w.admin.Do("POST", app+"/subscription/payments", body{"invoiceId": inv, "utr": "NEWUTR0000001", "amountPaise": 100, "paidOn": time.Now().Format(time.DateOnly),
		"accountId": w.bank}).Want(t, 409, "invoice_closed")
}

func TestRejectAndSendAgain(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	id := obj(w.submit(t, inv, "UTR1234567890", total, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	w.finance.Do("POST", console+"/payments/"+id+"/reject", body{"reason": "Made up"}).Want(t, 422, "invalid_input")
	w.finance.Do("POST", console+"/payments/"+id+"/reject", body{"reason": "Other"}).Want(t, 422, "invalid_input")
	w.finance.Do("POST", console+"/payments/"+id+"/reject", body{"reason": "UTR not found in bank statement", "note": "Nothing on 12 Dec"}).Want(t, 204, "")
	w.finance.Do("POST", console+"/payments/"+id+"/reject", body{"reason": "Other", "note": "again"}).Want(t, 409, "already_done")
	if got := strings.Join(subjects(w.world, w.admin.UserID.String()+"@sun.com"), "|"); !strings.Contains(got, "not accepted") {
		t.Errorf("admin not told: %s", got)
	}
	w.admin.Do("PUT", app+"/subscription/payments/"+id+"/proof", pngFile(t)).Want(t, 409, "already_done")
	w.verify(t, w.finance, id, total).Want(t, 409, "already_done")
	// The same UTR may be sent again once it was turned down.
	w.submit(t, inv, "UTR1234567890", total, w.bank).Want(t, 201, "")
	if w.audited(t, "platform.payment.rejected", w.id) != 1 {
		t.Error("reject isn't audited")
	}
}

func TestMakerChecker(t *testing.T) {
	w := newPayWorld(t, 2)
	inv, total := w.invoice(t)
	id := obj(w.submit(t, inv, "UTR5555500001", total, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	if got := w.verify(t, w.finance, id, total).Want(t, 200, "").Body["result"]; got != "approval" {
		t.Fatalf("above the limit with two approvers: %v", got)
	}
	queue := w.owner.Do("GET", console+"/payments", nil).Want(t, 200, "")
	aps := list(queue, "approvals")
	if len(aps) == 0 || !obj(queue.Body["makerChecker"])["works"].(bool) {
		t.Fatalf("approvals %v, checker %v", aps, queue.Body["makerChecker"])
	}
	var ap string
	for _, a := range aps {
		if m := obj(a); m["paymentId"] == id {
			ap = m["id"].(string)
		}
	}
	w.finance.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 403, "same_person")
	if w.status(t, w.id) == "active" && w.one(t, "SELECT status FROM platform_invoices WHERE id = $1", inv) == "paid" {
		t.Fatal("applied before the second approval")
	}
	// Declined: back in the queue; verified again by the Owner, then the Finance member may approve.
	w.owner.Do("POST", console+"/approvals/"+ap+"/decline", nil).Want(t, 204, "")
	if st := w.one(t, "SELECT status FROM payment_submissions WHERE id = $1", id); st != "pending" {
		t.Fatalf("after decline: %s", st)
	}
	w.verify(t, w.owner, id, total).Want(t, 200, "")
	ap = w.one(t, "SELECT id::text FROM payment_approvals WHERE submission_id = $1 AND status = 'pending'", id)
	w.owner.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 403, "same_person")
	viewer := w.s.As("viewer")
	viewer.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 403, "forbidden")
	w.finance.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 204, "")
	w.finance.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 409, "already_done")
	if st := w.one(t, "SELECT status FROM platform_invoices WHERE id = $1", inv); st != "paid" {
		t.Errorf("invoice %s", st)
	}
	if v, a := w.one(t, "SELECT verified_name FROM payment_submissions WHERE id = $1", id), w.one(t, "SELECT approved_name FROM payment_submissions WHERE id = $1", id); v != "Test owner" || a != "Test finance" {
		t.Errorf("verified by %s, approved by %s", v, a)
	}
	if _, err := w.s.Deps.DB.Exec(ctx, "UPDATE payment_approvals SET decided_by = requested_by WHERE submission_id = $1", id); err == nil {
		t.Error("the database let one person approve their own request")
	}

	// Switching on without payment needs a second person too.
	on := body{"reason": "Paid by cheque, clearing", "renewsOn": time.Now().AddDate(0, 2, 0).Format(time.DateOnly)}
	w.owner.Do("POST", w.base+"/subscription/off", body{"reason": "test"}).Want(t, 204, "")
	if got := w.finance.Do("POST", w.base+"/subscription/on", on).Want(t, 202, ""); got.Body["approval"] != true {
		t.Fatalf("switch on: %v", got.Body)
	}
	w.finance.Do("POST", w.base+"/subscription/on", on).Want(t, 409, "already_asked")
	if w.status(t, w.id) != "expired" {
		t.Fatal("switched on before approval")
	}
	ap = w.one(t, "SELECT id::text FROM payment_approvals WHERE tenant_id = $1 AND kind = 'activation' AND status = 'pending'", w.id)
	w.finance.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 403, "same_person")
	w.owner.Do("POST", console+"/approvals/"+ap+"/approve", nil).Want(t, 204, "")
	if w.status(t, w.id) != "active" {
		t.Errorf("after approval: %s", w.status(t, w.id))
	}

	// One approver only: maker–checker can't work, so the Owner acts alone and Finance can't switch on.
	w.team.members = w.team.members[:1]
	w.owner.Do("POST", w.base+"/subscription/off", body{"reason": "test"}).Want(t, 204, "")
	w.finance.Do("POST", w.base+"/subscription/on", on).Want(t, 403, "needs_owner")
	w.owner.Do("POST", w.base+"/subscription/on", on).Want(t, 204, "")

	// Switched off by an Owner, it no longer asks, even with two.
	w.team.members = append(w.team.members, platformauth.Member{ID: w.finance.UserID, Name: "Test finance", Role: "finance"})
	w.owner.Do("PUT", console+"/settings/payments", body{"makerChecker": false}).Want(t, 200, "")
	w.finance.Do("PUT", console+"/settings/payments", body{"makerChecker": true}).Want(t, 403, "forbidden")
	w.s.As("owner").Stale().Do("PUT", console+"/settings/payments", body{"makerChecker": true}).Want(t, 403, "reauth_required")
	if w.audited(t, "platform.settings.maker_checker", uuid.Nil.String()) == 0 {
		t.Error("the switch isn't audited")
	}
	w.sql(t, "UPDATE payment_rules SET maker_checker = true")
}

// Fifty people press Verify at once: the payment is counted once and the subscription extended once.
func TestVerifyAtOnce(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	id := obj(w.submit(t, inv, "UTR7777700001", total, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	before := renewsOf(w, t)
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := w.finance.Do("POST", console+"/payments/"+id+"/verify", body{"receivedPaise": total, "creditedOn": time.Now().Format(time.DateOnly),
				"accountId": w.bank, "matched": true})
			mu.Lock()
			codes[r.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 1 || codes[409] != 49 {
		t.Fatalf("answers: %v", codes)
	}
	if got := renewsOf(w, t); !got.Equal(before.AddDate(1, 0, 0)) && !got.After(before.AddDate(0, 11, 0)) || got.After(before.AddDate(1, 0, 1)) {
		t.Errorf("renews %v, was %v", got, before)
	}
	if n := w.one(t, "SELECT count(*)::text FROM subscription_events WHERE tenant_id = $1 AND event = 'paid'", w.id); n != "1" {
		t.Errorf("paid events: %s", n)
	}
}

func TestCreditPaysTheNextInvoice(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	id := obj(w.submit(t, inv, "UTR8888800001", total*2, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	w.verify(t, w.finance, id, total*2).Want(t, 200, "")
	if c := w.one(t, "SELECT sum(amount_paise)::text FROM tenant_credits WHERE tenant_id = $1", w.id); c != fmt.Sprint(total) {
		t.Fatalf("credit %s, want %d", c, total)
	}
	next, _ := w.invoice(t)
	if st := w.one(t, "SELECT status FROM platform_invoices WHERE id = $1", next); st != "paid" {
		t.Errorf("the next invoice is %s", st)
	}
	if c := w.one(t, "SELECT sum(amount_paise)::text FROM tenant_credits WHERE tenant_id = $1", w.id); c != "0" {
		t.Errorf("credit left %s", c)
	}
	billing := w.owner.Do("GET", w.base+"/subscription", nil).Want(t, 200, "")
	sawCredit := false
	for _, p := range list(billing, "payments") {
		sawCredit = sawCredit || obj(p)["method"] == "credit" && obj(p)["status"] == "verified"
	}
	if !sawCredit {
		t.Error("the Billing tab doesn't show the credit used")
	}
}

func TestPaymentInput(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	today := time.Now().Format(time.DateOnly)
	ok := body{"invoiceId": inv, "utr": "UTR9999900001", "amountPaise": total, "paidOn": today, "accountId": w.bank}
	with := func(k string, v any) body {
		b := body{}
		for kk, vv := range ok {
			b[kk] = vv
		}
		if v == nil {
			delete(b, k)
		} else {
			b[k] = v
		}
		return b
	}
	for name, c := range map[string]struct {
		b     body
		field string
	}{
		"short utr":     {with("utr", "12345"), "utr"},
		"long utr":      {with("utr", strings.Repeat("A", 23)), "utr"},
		"symbols":       {with("utr", "UTR-12345-678"), "utr"},
		"no utr":        {with("utr", nil), "utr"},
		"zero":          {with("amountPaise", 0), "amountPaise"},
		"negative":      {with("amountPaise", -100), "amountPaise"},
		"huge":          {with("amountPaise", int64(1_00_00_000_01)), "amountPaise"},
		"future":        {with("paidOn", time.Now().AddDate(0, 0, 2).Format(time.DateOnly)), "paidOn"},
		"old":           {with("paidOn", time.Now().AddDate(-2, 0, 0).Format(time.DateOnly)), "paidOn"},
		"bad date":      {with("paidOn", "12/12/2026"), "paidOn"},
		"bad invoice":   {with("invoiceId", "x"), "invoiceId"},
		"other invoice": {with("invoiceId", uuid.NewString()), "invoiceId"},
		"no account":    {with("accountId", uuid.NewString()), "accountId"},
	} {
		if r := w.admin.Do("POST", app+"/subscription/payments", c.b); r.Code != 422 || r.Field(c.field) == "" {
			t.Errorf("%s: %d %s", name, r.Code, r.Raw)
		}
	}
	if r := w.admin.Do("POST", app+"/subscription/payments", with("status", "verified")); r.Code != 422 || r.Field("status") == "" {
		t.Errorf("unknown field: %s", r.Raw)
	}
	w.admin.Do("POST", app+"/subscription/payments", `{"utr": "`+strings.Repeat("A", 70_000)+`"}`).Want(t, 413, "too_large")
	w.admin.Do("POST", app+"/subscription/payments", "not json").Want(t, 400, "bad_json")
	if r := w.admin.Do("POST", app+"/subscription/payments", with("amountPaise", 12.5)); r.Field("amountPaise") == "" {
		t.Errorf("paise as a fraction: %s", r.Raw)
	}
	if n := w.one(t, "SELECT count(*)::text FROM payment_submissions WHERE tenant_id = $1", w.id); n != "0" {
		t.Errorf("bad input saved %s rows", n)
	}

	// An account that was switched off takes nothing more.
	spare := w.addAccount(t, body{"kind": "upi", "label": "Old UPI", "holder": "HMS", "vpa": "old@okaxis"})
	w.owner.Do("POST", console+"/accounts/"+spare+"/active", body{"active": false}).Want(t, 204, "")
	if r := w.admin.Do("POST", app+"/subscription/payments", with("accountId", spare)); r.Field("accountId") == "" {
		t.Errorf("inactive account: %s", r.Raw)
	}

	id := obj(w.admin.Do("POST", app+"/subscription/payments", ok).Want(t, 201, "").Body["payment"])["id"].(string)
	for name, data := range map[string]apitest.Upload{"html": []byte("<html><script>alert(1)</script>"), "empty": {}, "cut pdf": []byte("%PDF-1.7 no end")} {
		if r := w.admin.Do("PUT", app+"/subscription/payments/"+id+"/proof", data); r.Code != 422 {
			t.Errorf("%s proof: %d %s", name, r.Code, r.Raw)
		}
	}
	w.admin.Do("PUT", app+"/subscription/payments/"+id+"/proof", apitest.Upload(append([]byte("%PDF-1.4\n"), make([]byte, 6<<20)...))).Want(t, 413, "too_large")
	w.admin.Do("PUT", app+"/subscription/payments/"+id+"/proof", apitest.Upload([]byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"))).Want(t, 204, "")

	for name, b := range map[string]body{
		"no tick":    {"receivedPaise": total, "creditedOn": today, "accountId": w.bank, "matched": false},
		"zero":       {"receivedPaise": 0, "creditedOn": today, "accountId": w.bank, "matched": true},
		"future":     {"receivedPaise": total, "creditedOn": time.Now().AddDate(0, 0, 3).Format(time.DateOnly), "accountId": w.bank, "matched": true},
		"no account": {"receivedPaise": total, "creditedOn": today, "accountId": "", "matched": true},
	} {
		if r := w.finance.Do("POST", console+"/payments/"+id+"/verify", b); r.Code != 422 {
			t.Errorf("verify %s: %d %s", name, r.Code, r.Raw)
		}
	}
	w.finance.Do("POST", console+"/payments/"+id+"/verify", body{"receivedPaise": total, "creditedOn": today, "accountId": spare, "matched": true}).Want(t, 404, "not_found")

	for name, b := range map[string]body{
		"no kind":   {"label": "X", "holder": "HMS", "vpa": "a@b"},
		"bad vpa":   {"kind": "upi", "label": "X", "holder": "HMS", "vpa": "not a vpa"},
		"bad ifsc":  {"kind": "bank", "label": "X", "holder": "HMS", "bank": "SBI", "number": "123456789", "ifsc": "SBIN123"},
		"short no.": {"kind": "bank", "label": "X", "holder": "HMS", "bank": "SBI", "number": "1234", "ifsc": "SBIN0001234"},
		"no label":  {"kind": "upi", "holder": "HMS", "vpa": "a@okaxis"},
		"control":   {"kind": "upi", "label": "X\u0007", "holder": "HMS", "vpa": "a@okaxis"},
	} {
		if r := w.owner.Do("POST", console+"/accounts", b); r.Code != 422 {
			t.Errorf("account %s: %d %s", name, r.Code, r.Raw)
		}
	}
}

func TestPaymentRolesAndIsolation(t *testing.T) {
	w := newPayWorld(t, 1)
	inv, total := w.invoice(t)
	acc := body{"kind": "upi", "label": "X", "holder": "HMS", "vpa": "x@okaxis"}
	stale := w.s.As("owner").Stale()
	stale.Do("POST", console+"/accounts", acc).Want(t, 403, "reauth_required")
	stale.Do("POST", console+"/accounts/"+w.upi+"/default", nil).Want(t, 403, "reauth_required")
	for _, role := range []string{"finance", "support", "viewer", "developer"} {
		b := w.s.As(role)
		b.Do("POST", console+"/accounts", acc).Want(t, 403, "forbidden")
		b.Do("POST", console+"/accounts/"+w.upi+"/active", body{"active": false}).Want(t, 403, "forbidden")
	}
	for _, role := range []string{"support", "viewer", "developer"} {
		b := w.s.As(role)
		b.Do("GET", console+"/accounts", nil).Want(t, 403, "forbidden")
		b.Do("GET", console+"/payments", nil).Want(t, 403, "forbidden")
	}
	w.finance.Do("GET", console+"/accounts", nil).Want(t, 200, "")
	for _, a := range list(w.finance.Do("GET", console+"/accounts", nil), "accounts") {
		if obj(a)["number"] != nil {
			t.Error("the console list shows a full account number")
		}
	}

	staff := w.s.Staff(w.slug)
	staff.Do("GET", app+"/subscription/pay", nil).Want(t, 403, "forbidden")
	staff.Do("POST", app+"/subscription/payments", body{"invoiceId": inv, "utr": "UTR1111100001", "amountPaise": total,
		"paidOn": time.Now().Format(time.DateOnly), "accountId": w.bank}).Want(t, 403, "forbidden")
	id := obj(w.submit(t, inv, "UTR1111100001", total, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	for _, role := range []string{"support", "viewer", "developer"} {
		w.verify(t, w.s.As(role), id, total).Want(t, 403, "forbidden")
		w.s.As(role).Do("POST", w.base+"/payments", body{}).Want(t, 403, "forbidden")
	}

	// Another hospital can't see, attach to, or pay into this hospital's payment or invoice.
	otherID, otherSlug := w.hospital(t, "West Bengal", "", "Hospital Pro")
	other := w.s.Admin(otherSlug)
	other.Do("PUT", app+"/subscription/payments/"+id+"/proof", pngFile(t)).Want(t, 404, "not_found")
	other.Do("GET", app+"/subscription/payments/"+id+"/receipt", nil).Want(t, 404, "not_found")
	if r := other.Do("POST", app+"/subscription/payments", body{"invoiceId": inv, "utr": "UTR2222200001", "amountPaise": total,
		"paidOn": time.Now().Format(time.DateOnly), "accountId": w.bank}); r.Field("invoiceId") == "" {
		t.Errorf("paid another hospital's invoice: %s", r.Raw)
	}
	if n := len(list(other.Do("GET", app+"/subscription", nil), "payments")); n != 0 {
		t.Errorf("other hospital sees %d payments", n)
	}
	w.owner.Do("GET", console+"/tenants/"+otherID+"/payments/"+id+"/receipt", nil).Want(t, 404, "not_found")
	if r := w.finance.Do("POST", console+"/tenants/"+otherID+"/payments", body{"invoiceId": inv, "utr": "CHQ123456", "method": "cheque",
		"amountPaise": total, "paidOn": time.Now().Format(time.DateOnly), "accountId": w.bank}); r.Field("invoiceId") == "" {
		t.Errorf("recorded against another hospital's invoice: %s", r.Raw)
	}

	// The same UTR at another hospital is allowed but flagged.
	otherInv := obj(w.owner.Do("POST", console+"/tenants/"+otherID+"/invoices", nil).Want(t, 201, "").Body["invoice"])["id"].(string)
	twin := obj(other.Do("POST", app+"/subscription/payments", body{"invoiceId": otherInv, "utr": "UTR1111100001", "amountPaise": total,
		"paidOn": time.Now().Format(time.DateOnly), "accountId": w.bank}).Want(t, 201, "").Body["payment"])["id"]
	flagged := 0
	for _, p := range list(w.finance.Do("GET", console+"/payments", nil), "payments") {
		if m := obj(p); (m["id"] == id || m["id"] == twin) && m["duplicate"] == true {
			flagged++
		}
	}
	if flagged != 2 {
		t.Errorf("duplicate UTR flagged on %d payments", flagged)
	}

	// Console records a cheque; a hospital whose subscription ended can still pay.
	rec := w.finance.Do("POST", w.base+"/payments", body{"invoiceId": inv, "utr": "CHQ123456", "method": "cheque", "amountPaise": 1000_00,
		"paidOn": time.Now().Format(time.DateOnly), "accountId": w.bank}).Want(t, 201, "")
	if obj(rec.Body["payment"])["source"] != "console" {
		t.Error("recorded payment source")
	}
	w.owner.Do("POST", w.base+"/subscription/off", body{"reason": "test"}).Want(t, 204, "")
	w.admin.Do("GET", app+"/subscription/pay", nil).Want(t, 200, "")
	w.submit(t, inv, "UTR3333300001", 500_00, w.upi).Want(t, 201, "")
}

func TestReceivingAccounts(t *testing.T) {
	w := newPayWorld(t, 1)
	accs := list(w.owner.Do("GET", console+"/accounts", nil).Want(t, 200, ""), "accounts")
	var bank map[string]any
	for _, a := range accs {
		if obj(a)["id"] == w.bank {
			bank = obj(a)
		}
	}
	if bank == nil || bank["last4"] != "4419" || bank["ifsc"] != "HDFC0001234" || bank["masked"] != "HDFC Bank ••••4419" {
		t.Fatalf("bank account: %v", bank)
	}
	var raw []byte
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT details FROM payment_accounts WHERE id = $1", w.bank).Scan(&raw); err != nil || bytes.Contains(raw, []byte("50200012344419")) {
		t.Errorf("account number stored in the clear (%v)", err)
	}

	w.owner.Do("POST", console+"/accounts/"+w.upi+"/default", nil).Want(t, 204, "")
	w.owner.Do("POST", console+"/accounts/"+w.upi+"/default", nil).Want(t, 409, "already_done")
	w.owner.Do("POST", console+"/accounts/"+w.upi+"/active", body{"active": false}).Want(t, 409, "is_default")
	w.owner.Do("POST", console+"/accounts/"+w.bank+"/active", body{"active": false}).Want(t, 204, "")
	w.owner.Do("POST", console+"/accounts/"+w.bank+"/default", nil).Want(t, 409, "inactive")
	w.owner.Do("POST", console+"/accounts/"+w.bank+"/active", body{}).Want(t, 422, "invalid_input")
	w.owner.Do("POST", console+"/accounts/"+uuid.NewString()+"/default", nil).Want(t, 404, "not_found")
	if n := w.one(t, "SELECT count(*)::text FROM payment_accounts WHERE is_default"); n != "1" {
		t.Errorf("%s default accounts", n)
	}
	for _, a := range []string{"made_default", "switched_off"} {
		if w.audited(t, "platform.account."+a, uuid.Nil.String()) == 0 {
			t.Errorf("%s isn't audited", a)
		}
	}
	if n := len(w.s.Mail.To(w.owner.UserID.String() + "@hms.com")); n < 4 {
		t.Errorf("owner alerts: %d", n)
	}
	// Details moved to another row no longer open: they are bound to their own account.
	var own []byte
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT details FROM payment_accounts WHERE id = $1", w.upi).Scan(&own); err != nil {
		t.Fatal(err)
	}
	w.sql(t, "UPDATE payment_accounts SET details = $2 WHERE id = $1", w.upi, raw)
	w.owner.Do("GET", console+"/accounts", nil).Want(t, 500, "server_error")
	w.sql(t, "UPDATE payment_accounts SET details = $2 WHERE id = $1", w.upi, own)
	w.owner.Do("GET", console+"/accounts", nil).Want(t, 200, "")
}
