package billing_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// The finance home adds up the way the ledger does: refunds come off, cancelled bills are gone,
// what is owed equals the bills' own due amounts, and only this branch counts.
func TestTrend(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Trend")
	acct := w.as(w.main, "invoice:create", "payment:collect", "payment:refund", "report:finance")
	get := func() map[string]any {
		t.Helper()
		return acct.Do("GET", app+"/billing/trend", nil).Want(t, 200, "").Body
	}
	if d := get(); len(d["days"].([]any)) != 14 || d["duePaise"] != 0.0 || d["dueBills"] != 0.0 || len(d["owed"].([]any)) != 0 {
		t.Fatal(d)
	}
	part, _ := w.billFor(p, 2) // 47300
	w.billFor(p, 1)            // 23700, unpaid
	back, total := w.billFor(p, 1)
	gone, _ := w.billFor(p, 1)
	acct.Do("POST", app+"/bills/"+part+"/payments", pay("payment", "upi", 30000, "")).Want(t, 201, "")
	acct.Do("POST", app+"/bills/"+part+"/refunds", pay("refund", "cash", 1000, "Overcharged")).Want(t, 201, "")
	acct.Do("POST", app+"/bills/"+back+"/payments", pay("payment", "card", total, "")).Want(t, 201, "")
	acct.Do("POST", app+"/bills/"+back+"/refunds", pay("refund", "card", total, "Not done")).Want(t, 201, "")
	acct.Do("POST", app+"/bills/"+gone+"/credit", body{"key": uuid.NewString(), "reason": "Wrong patient"}).Want(t, 201, "")

	d := get()
	days, modes, owed := d["days"].([]any), d["modes"].(map[string]any), d["owed"].([]any)
	last := days[13].(map[string]any)
	if last["day"] != w.monday.Format(time.DateOnly) || last["billedPaise"] != 47300.0+2*23700 || last["collectedPaise"] != 29000.0 {
		t.Fatal(last)
	}
	if modes["upi"] != 30000.0 || modes["cash"] != -1000.0 || modes["card"] != 0.0 || modes["other"] != 0.0 {
		t.Fatal(modes)
	}
	var due float64
	for _, b := range acct.Do("GET", app+"/bills", nil).Want(t, 200, "").Body["bills"].([]any) {
		due += b.(map[string]any)["duePaise"].(float64)
	}
	if d["dueBills"] != 3.0 || d["duePaise"] != due || due != 2*23700.0+18300 || len(owed) != 3 {
		t.Fatal(d, due)
	}
	if a, b := owed[0].(map[string]any), owed[2].(map[string]any); a["duePaise"] != 23700.0 || a["part"] != false || a["patient"] != "Test Trend" || b["duePaise"] != 18300.0 || b["part"] != true {
		t.Fatal(owed)
	}

	// Two days on, the same money is two days back and today is empty.
	w.Ahead += 2 * 24 * time.Hour
	days = w.as(w.main, "report:finance").Do("GET", app+"/billing/trend", nil).Want(t, 200, "").Body["days"].([]any)
	if was, now := days[11].(map[string]any), days[13].(map[string]any); was["day"] != last["day"] || was["collectedPaise"] != 29000.0 || now["billedPaise"] != 0.0 {
		t.Fatal(was, now)
	}

	// Another branch sees none of it; without the permission, nothing at all.
	var other string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Second', false) RETURNING id::text", w.id).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if d := w.as(other, "report:finance").Do("GET", app+"/billing/trend", nil).Want(t, 200, "").Body; d["dueBills"] != 0.0 {
		t.Fatal(d)
	}
	w.as(w.main, "invoice:create", "payment:collect").Do("GET", app+"/billing/trend", nil).Want(t, 403, "forbidden")
	if d := newWorld(t).admin.Do("GET", app+"/billing/trend", nil).Want(t, 200, "").Body; d["dueBills"] != 0.0 {
		t.Fatal(d)
	}
}
