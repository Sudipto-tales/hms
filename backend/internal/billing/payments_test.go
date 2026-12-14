package billing_test

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/testenv"
)

func pay(_, method string, paise int, reason string) body {
	return body{"key": uuid.NewString(), "method": method, "amountPaise": paise, "reference": "", "reason": reason}
}

// billFor issues a bill of n dressings (₹236.59 each with 18% GST, total rounded).
func (w *world) billFor(p string, n int) (string, int) {
	w.t.Helper()
	var picks []body
	for range n {
		id := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(w.t, 201, "").Body["id"]
		picks = append(picks, body{"id": id, "discountPaise": 0})
	}
	r := w.desk.Do("POST", app+"/bills", issue(p, picks...)).Want(w.t, 201, "").Body
	got := w.desk.Do("GET", app+"/bills/"+r["id"].(string), nil).Want(w.t, 200, "").Body
	return r["id"].(string), int(got["totalPaise"].(float64))
}

// Client demo: Amit takes ₹500 by UPI, the rest in cash; a refund needs payment:refund; the
// day-end report equals the ledger, and closing locks the day.
func TestCounter(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Payer")
	id, total := w.billFor(p, 2)
	if total != 47300 {
		t.Fatal(total)
	}
	cashier := w.as(w.main, "invoice:create", "payment:collect")
	base := app + "/bills/" + id + "/payments"
	refunds := app + "/bills/" + id + "/refunds"
	w.desk.Do("POST", base, pay("payment", "upi", 100, "")).Want(t, 403, "forbidden")
	first := pay("payment", "upi", 20000, "")
	first["reference"] = "UPI123"
	r := cashier.Do("POST", base, first).Want(t, 201, "").Body
	if n, _ := r["number"].(string); !strings.HasPrefix(n, "RCT-") || len(n) <= 4 {
		t.Fatal(r)
	}
	cashier.Do("POST", base, first).Want(t, 200, "")
	if b := cashier.Do("GET", app+"/bills/"+id, nil).Want(t, 200, "").Body; b["status"] != "partial" || b["duePaise"] != 27300.0 || len(b["payments"].([]any)) != 1 {
		t.Fatal(b)
	}
	cashier.Do("POST", base, pay("payment", "cash", 27301, "")).Want(t, 409, "too_much")
	cashier.Do("POST", base, pay("payment", "cash", 27300, "")).Want(t, 201, "")
	if b := cashier.Do("GET", app+"/bills/"+id, nil).Want(t, 200, "").Body; b["status"] != "paid" || b["duePaise"] != 0.0 {
		t.Fatal(b)
	}

	// Refunds: payment:refund, a reason, no more than was paid.
	cashier.Do("POST", refunds, pay("refund", "cash", 1000, "Overcharged")).Want(t, 403, "forbidden")
	acct := w.as(w.main, "invoice:create", "payment:collect", "payment:refund", "report:finance")
	acct.Do("POST", refunds, pay("refund", "cash", 1000, "")).Want(t, 422, "invalid_input")
	acct.Do("POST", refunds, pay("refund", "cash", 47301, "Too much")).Want(t, 409, "too_much")
	acct.Do("POST", refunds, pay("refund", "cash", 1000, "Overcharged")).Want(t, 201, "")

	// Bad input.
	for _, b := range []body{pay("payment", "cheque", 1, ""), pay("payment", "cash", 0, ""), {"key": "x", "method": "cash", "amountPaise": 1, "reference": "", "reason": ""},
		{"key": uuid.NewString(), "kind": "refund", "method": "cash", "amountPaise": 1, "reference": "", "reason": ""}} {
		cashier.Do("POST", base, b).Want(t, 422, "invalid_input")
	}

	// A second bill left unpaid; the day-end report adds up from the ledger.
	w.billFor(p, 1)
	d := acct.Do("GET", app+"/billing/day", nil).Want(t, 200, "").Body
	in, out := d["inPaise"].(map[string]any), d["outPaise"].(map[string]any)
	if d["bills"] != 2.0 || d["billedPaise"] != 47300.0+23700 || in["upi"] != 20000.0 || in["cash"] != 27300.0 || out["cash"] != 1000.0 ||
		d["netPaise"] != 46300.0 || d["cashPaise"] != 26300.0 || d["duePaise"] != 23700.0+1000 || len(d["rows"].([]any)) != 3 {
		t.Fatal(d)
	}
	var ledger int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT coalesce(sum(CASE WHEN kind = 'payment' THEN amount_paise ELSE -amount_paise END), 0) FROM payments WHERE tenant_id = $1", w.id).Scan(&ledger); err != nil || float64(ledger) != d["netPaise"] {
		t.Fatal(ledger, err)
	}
	cashier.Do("GET", app+"/billing/day", nil).Want(t, 403, "forbidden")

	// Close the day: then no money, no bills, no second closing.
	today := d["date"].(string)
	acct.Do("POST", app+"/billing/day/close", body{"date": "2999-01-01", "cashCountedPaise": nil, "note": ""}).Want(t, 409, "not_today")
	acct.Do("POST", app+"/billing/day/close", body{"date": today, "cashCountedPaise": 26300, "note": "Drawer ok"}).Want(t, 204, "")
	acct.Do("POST", app+"/billing/day/close", body{"date": today, "cashCountedPaise": 26300, "note": ""}).Want(t, 409, "already_closed")
	cashier.Do("POST", base, pay("payment", "cash", 100, "")).Want(t, 409, "day_closed")
	c := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"]
	w.desk.Do("POST", app+"/bills", issue(p, body{"id": c, "discountPaise": 0})).Want(t, 409, "day_closed")
	if d := acct.Do("GET", app+"/billing/day?date="+today, nil).Want(t, 200, "").Body; d["closed"] == nil {
		t.Fatal(d)
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action IN ('bill.paid', 'bill.refunded', 'billing.day_closed')", w.id).Scan(&n); err != nil || n != 4 {
		t.Fatal(n, err)
	}
}

// A wrong bill: refund it, cancel it with a credit note, and its charges can be billed again.
func TestCreditNote(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Credit")
	id, total := w.billFor(p, 1)
	acct := w.as(w.main, "invoice:create", "payment:collect", "payment:refund")
	acct.Do("POST", app+"/bills/"+id+"/payments", pay("payment", "card", total, "")).Want(t, 201, "")
	cn := body{"key": uuid.NewString(), "reason": "Wrong patient"}
	acct.Do("POST", app+"/bills/"+id+"/credit", cn).Want(t, 409, "paid_in")
	w.desk.Do("POST", app+"/bills/"+id+"/credit", cn).Want(t, 403, "forbidden")
	acct.Do("POST", app+"/bills/"+id+"/refunds", pay("refund", "card", total, "Wrong patient")).Want(t, 201, "")
	acct.Do("POST", app+"/bills/"+id+"/credit", body{"key": uuid.NewString(), "reason": ""}).Want(t, 422, "invalid_input")
	r := acct.Do("POST", app+"/bills/"+id+"/credit", cn).Want(t, 201, "").Body
	acct.Do("POST", app+"/bills/"+id+"/credit", cn).Want(t, 200, "")
	acct.Do("POST", app+"/bills/"+id+"/credit", body{"key": uuid.NewString(), "reason": "Again"}).Want(t, 409, "credited")
	acct.Do("POST", app+"/bills/"+id+"/payments", pay("payment", "cash", 100, "")).Want(t, 409, "credited")
	if b := acct.Do("GET", app+"/bills/"+id, nil).Want(t, 200, "").Body; b["status"] != "credited" || b["creditNumber"] != r["number"] {
		t.Fatal(b)
	}
	cs := charges(w.desk, t, p)
	var again any
	for _, c := range cs {
		if c["source"] == "rebill" && c["status"] == "unbilled" {
			again = c["id"]
		}
	}
	if again == nil {
		t.Fatal(cs)
	}
	w.desk.Do("POST", app+"/bills", issue(p, body{"id": again, "discountPaise": 0})).Want(t, 201, "")
}

// Two cashiers taking the last rupees at once: only one succeeds; receipt numbers have no gaps.
func TestParallelPayments(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Race")
	id, total := w.billFor(p, 1)
	a := w.as(w.main, "invoice:create", "payment:collect")
	b := w.as(w.main, "invoice:create", "payment:collect")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, br := range []*apitest.Browser{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = br.Do("POST", app+"/bills/"+id+"/payments", pay("payment", "cash", total, "")).Code
		}()
	}
	wg.Wait()
	if slices.Sort(codes); codes[0] != 201 || codes[1] != 409 {
		t.Fatal(codes)
	}
	var n, max int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*), max(last) FROM doc_sequences d WHERE tenant_id = $1 AND kind = 'receipt'", w.id).Scan(&n, &max); err != nil {
		t.Fatal(err)
	}
	var paid int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM payments WHERE tenant_id = $1", w.id).Scan(&paid); err != nil || paid != max {
		t.Fatal(paid, max, err)
	}
}

func TestLedgerIsFrozen(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Frozen Pay")
	id, total := w.billFor(p, 1)
	w.as(w.main, "payment:collect").Do("POST", app+"/bills/"+id+"/payments", pay("payment", "cash", total, "")).Want(t, 201, "")
	tx, err := testenv.Owner(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, sql := range []string{"UPDATE payments SET amount_paise = 1 WHERE bill_id = $1", "DELETE FROM payments WHERE bill_id = $1"} {
		if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, id); err == nil {
			t.Errorf("%s: allowed", sql)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPaymentIsolation(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Ours Pay")
	id, total := w.billFor(p, 1)
	other := newWorld(t)
	other.as(other.main, "payment:collect").Do("POST", app+"/bills/"+id+"/payments", pay("payment", "cash", total, "")).Want(t, 404, "not_found")
	var north string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'North') RETURNING id::text", w.id).Scan(&north); err != nil {
		t.Fatal(err)
	}
	w.as(north, "payment:collect").Do("POST", app+"/bills/"+id+"/payments", pay("payment", "cash", total, "")).Want(t, 404, "not_found")
}
