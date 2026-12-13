package subscription_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/apitest"
)

// planIDs and their current yearly price, read from the database: other tests publish new versions.
func (w *payWorld) planOf(t *testing.T, name string) (id string, year int64) {
	t.Helper()
	var y *int64
	defer func() {
		if y != nil {
			year = *y
		}
	}()
	if err := w.s.Deps.DB.QueryRow(ctx, `SELECT p.id::text, v.price_year_paise FROM plans p JOIN plan_versions v ON v.plan_id = p.id
		WHERE p.name = $1 AND v.published_at IS NOT NULL ORDER BY v.version DESC LIMIT 1`, name).Scan(&id, &y); err != nil {
		t.Fatal(err)
	}
	return id, year
}

func (w *payWorld) onPlan(t *testing.T) string {
	t.Helper()
	return w.one(t, "SELECT p.name FROM tenant_plans tp JOIN plan_versions v ON v.id = tp.plan_version_id JOIN plans p ON p.id = v.plan_id WHERE tp.tenant_id = $1", w.id)
}

// paid makes the hospital active with a paid period ending in `left` days.
func (w *payWorld) paid(t *testing.T, left int) time.Time {
	t.Helper()
	// Noon IST, left calendar days ahead: days are counted by Indian date, so near midnight "+N days" could land a day later.
	ist := time.FixedZone("IST", 19800)
	y, m, d := time.Now().In(ist).Date()
	renews := time.Date(y, m, d+left, 12, 0, 0, 0, ist)
	w.sql(t, "UPDATE subscriptions SET status = 'active', renews_at = $2::timestamptz, started_at = $2::timestamptz - interval '1 year' WHERE tenant_id = $1", w.id, renews)
	w.s.Deps.Redis.Del(ctx, "subscription:"+w.id)
	return renews
}

func (w *payWorld) pay(t *testing.T, inv string, paise int64, utr string) {
	t.Helper()
	id := obj(w.submit(t, inv, utr, paise, w.bank).Want(t, 201, "").Body["payment"])["id"].(string)
	w.verify(t, w.finance, id, paise).Want(t, 200, "")
}

func paise(v any) int64 { f, _ := v.(float64); return int64(f) }

func newChangeWorld(t *testing.T, plan string) *payWorld {
	w := newPayWorld(t, 1)
	if plan != "Hospital Pro" {
		id, _ := w.planOf(t, plan)
		w.owner.Do("POST", w.base+"/plan", body{"planId": id}).Want(t, 204, "") // nothing paid yet: at once
	}
	return w
}

func TestUpgradeAppliesOnlyOncePaid(t *testing.T) {
	w := newChangeWorld(t, "Hospital Standard")
	stdID, std := w.planOf(t, "Hospital Standard")
	proID, pro := w.planOf(t, "Hospital Pro")
	renews := w.paid(t, 100)
	mail := w.admin.UserID.String() + "@sun.com"

	q := w.admin.Do("GET", app+"/subscription/plan-change?planId="+proID, nil).Want(t, 200, "")
	if q.Body["kind"] != "upgrade" || q.Body["days"] != 100.0 {
		t.Fatalf("quote: %s", q.Raw)
	}
	period := float64(renews.Sub(renews.AddDate(-1, 0, 0)).Hours() / 24)
	want := int64((float64(pro-std)*100)/period + 0.5)
	if got := paise(q.Body["taxablePaise"]); got < want-1 || got > want+1 { // the period's length in India's days, ±1 paisa
		t.Errorf("upgrade taxable %d, want about %d", got, want)
	}

	r := w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": proID}).Want(t, 200, "")
	inv, _ := r.Body["invoiceId"].(string)
	if r.Body["applied"] != false || inv == "" || paise(r.Body["totalPaise"]) != paise(q.Body["totalPaise"]) {
		t.Fatalf("upgrade: %s", r.Raw)
	}
	if got := w.onPlan(t); got != "Hospital Standard" {
		t.Fatalf("upgraded before paying: %s", got)
	}
	if k := w.one(t, "SELECT kind || ' ' || total_paise FROM platform_invoices WHERE id = $1", inv); k != "upgrade "+fmt.Sprint(paise(q.Body["totalPaise"])) {
		t.Errorf("invoice %s", k)
	}
	if !slices.Contains(subjects(w.world, mail), "HMS: invoice for your upgrade to Hospital Pro") {
		t.Errorf("emails: %v", subjects(w.world, mail))
	}
	before := onModules(t, w.admin)
	page := w.admin.Do("GET", app+"/subscription", nil).Want(t, 200, "")
	if c := obj(page.Body["change"]); c["to"] != "Hospital Pro" || c["cancellable"] != false || c["invoiceId"] != inv {
		t.Errorf("hospital page change: %v", page.Body["change"])
	}
	if c := obj(w.owner.Do("GET", w.base+"/subscription", nil).Body["change"]); c["kind"] != "upgrade" || c["source"] != "hospital" {
		t.Errorf("console change: %v", c)
	}

	w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": stdID, "cycle": "monthly"}).Want(t, 409, "change_pending")
	w.admin.Do("DELETE", app+"/subscription/plan-change", nil).Want(t, 409, "change_invoiced")

	total := paise(q.Body["totalPaise"])
	w.pay(t, inv, total/2, "UTR5550000001")
	if got := w.onPlan(t); got != "Hospital Standard" {
		t.Fatalf("upgraded on a part payment: %s", got)
	}
	w.pay(t, inv, total-total/2, "UTR5550000002")
	if got := w.onPlan(t); got != "Hospital Pro" {
		t.Fatalf("paid, still on %s", got)
	}
	if got := renewsOf(w, t); !got.Equal(renews) {
		t.Errorf("paying an upgrade moved the renewal: %v → %v", renews, got)
	}
	if st := w.one(t, "SELECT status FROM plan_changes WHERE upgrade_invoice_id = $1", inv); st != "applied" {
		t.Errorf("change %s", st)
	}
	if n := w.audited(t, "platform.tenant.plan_changed", w.id); n < 2 {
		t.Errorf("plan change audited %d times", n)
	}
	if w.admin.Do("GET", app+"/subscription", nil).Body["change"] != nil {
		t.Error("an applied change still shows as waiting")
	}
	// The hospital's menus follow at once: the module cache was dropped.
	if on := onModules(t, w.admin); on <= before {
		t.Errorf("auth/me shows %d modules on, was %d", on, before)
	}
}

func TestDowngradeAtRenewal(t *testing.T) {
	w := newChangeWorld(t, "Hospital Pro")
	stdID, std := w.planOf(t, "Hospital Standard")
	renews := w.paid(t, 40)

	r := w.owner.Do("POST", w.base+"/plan", body{"planId": stdID}).Want(t, 202, "")
	if r.Body["kind"] != "renewal" || obj(r.Body["change"])["cancellable"] != true {
		t.Fatalf("downgrade: %s", r.Raw)
	}
	if got := w.onPlan(t); got != "Hospital Pro" {
		t.Fatalf("downgraded at once: %s", got)
	}
	if n := w.one(t, "SELECT count(*)::text FROM platform_invoices WHERE tenant_id = $1", w.id); n != "0" {
		t.Errorf("a downgrade issued %s invoices", n)
	}

	// 15 days ahead the renewal invoice goes out at the new plan's price.
	w.s.Ahead = 26 * day
	w.daily(t, w.id)
	w.s.Ahead = 0
	var inv string
	var taxable int64
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT id::text, taxable_paise FROM platform_invoices WHERE tenant_id = $1 AND kind = 'renewal'", w.id).Scan(&inv, &taxable); err != nil {
		t.Fatal(err)
	}
	if taxable != std {
		t.Errorf("renewal priced %d, want Standard's %d", taxable, std)
	}
	w.owner.Do("DELETE", w.base+"/plan-change", nil).Want(t, 409, "change_invoiced")
	if got := w.onPlan(t); got != "Hospital Pro" {
		t.Fatalf("downgraded before the renewal was paid: %s", got)
	}
	total, _ := strconv.ParseInt(w.one(t, "SELECT total_paise::text FROM platform_invoices WHERE id = $1", inv), 10, 64)
	w.pay(t, inv, total, "UTR6660000001")
	if got := w.onPlan(t); got != "Hospital Standard" {
		t.Errorf("renewal paid, still on %s", got)
	}
	if got := renewsOf(w, t); !got.Equal(renews.AddDate(1, 0, 0)) && got.Sub(renews) < 364*day {
		t.Errorf("renews %v, was %v", got, renews)
	}
}

func TestCycleSwitchAtRenewal(t *testing.T) {
	w := newChangeWorld(t, "Hospital Pro")
	proID, _ := w.planOf(t, "Hospital Pro")
	w.paid(t, 30)
	w.owner.Do("POST", w.base+"/plan", body{"planId": proID}).Want(t, 409, "already_done")
	r := w.owner.Do("POST", w.base+"/plan", body{"planId": proID, "cycle": "monthly"}).Want(t, 202, "")
	if r.Body["kind"] != "renewal" || obj(r.Body["to"])["cycle"] != "monthly" {
		t.Fatalf("cycle switch: %s", r.Raw)
	}
	w.owner.Do("DELETE", w.base+"/plan-change", nil).Want(t, 204, "")
	w.owner.Do("DELETE", w.base+"/plan-change", nil).Want(t, 404, "not_found")
	if n := w.audited(t, "platform.subscription.plan_change_cancelled", w.id); n != 1 {
		t.Errorf("cancel audited %d times", n)
	}
}

func TestUsageMustFitASmallerPlan(t *testing.T) {
	w := newChangeWorld(t, "Hospital Pro")
	stdID, _ := w.planOf(t, "Hospital Standard")
	var most int
	if err := w.s.Deps.DB.QueryRow(ctx, `SELECT v.max_branches FROM plan_versions v WHERE v.plan_id = $1 AND published_at IS NOT NULL
		ORDER BY version DESC LIMIT 1`, stdID).Scan(&most); err != nil {
		t.Fatal(err)
	}
	branches := func(n int) {
		t.Helper()
		w.sql(t, "DELETE FROM branches WHERE tenant_id = $1 AND name LIKE 'Extra %'", w.id)
		for i := range n {
			w.sql(t, "INSERT INTO branches (tenant_id, name) VALUES ($1, $2)", w.id, fmt.Sprintf("Extra %d", i))
		}
	}
	w.paid(t, 40)
	branches(most + 1)
	if r := w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": stdID}).Want(t, 409, "over_limit"); !strings.Contains(r.Raw, "branches") {
		t.Errorf("no reason given: %s", r.Raw)
	}
	branches(0)
	w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": stdID}).Want(t, 200, "")

	branches(most + 1) // added again before the renewal
	w.s.Ahead = 26 * day
	w.daily(t, w.id)
	if st := w.one(t, "SELECT status FROM plan_changes WHERE tenant_id = $1", w.id); st != "cancelled" {
		t.Errorf("change %s", st)
	}
	_, pro := w.planOf(t, "Hospital Pro")
	if got := w.one(t, "SELECT taxable_paise::text FROM platform_invoices WHERE tenant_id = $1 AND kind = 'renewal'", w.id); got != fmt.Sprint(pro) {
		t.Errorf("renewal priced %s, want Pro's %d", got, pro)
	}
	if !slices.Contains(subjects(w.world, w.admin.UserID.String()+"@sun.com"), "HMS: your plan change was cancelled") {
		t.Error("admins not told")
	}
}

func TestCreditPaysAnUpgradeAtOnce(t *testing.T) {
	w := newChangeWorld(t, "Hospital Standard")
	proID, _ := w.planOf(t, "Hospital Pro")
	w.paid(t, 100)
	inv, total := w.invoice(t) // the next period, paid twice over: the rest is credit
	w.pay(t, inv, total*2, "UTR7770000001")
	w.paid(t, 100)
	r := w.owner.Do("POST", w.base+"/plan", body{"planId": proID}).Want(t, 204, "")
	_ = r
	if got := w.onPlan(t); got != "Hospital Pro" {
		t.Errorf("credit paid it, still on %s", got)
	}
}

func TestChangeRules(t *testing.T) {
	w := newChangeWorld(t, "Hospital Standard")
	proID, _ := w.planOf(t, "Hospital Pro")
	entID, _ := w.planOf(t, "Enterprise")

	// Trial: at once, even from the hospital.
	w.set(t, w.id, "trial", time.Now().Add(10*day))
	r := w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": proID}).Want(t, 200, "")
	if r.Body["applied"] != true || w.onPlan(t) != "Hospital Pro" {
		t.Errorf("trial: %s", r.Raw)
	}

	for _, st := range []string{"due", "grace", "expired"} {
		w.set(t, w.id, st, time.Now().Add(5*day))
		w.owner.Do("POST", w.base+"/plan", body{"planId": w.one(t, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'")}).Want(t, 409, "change_wait")
	}
	w.paid(t, 50)
	w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": entID}).Want(t, 409, "custom_price")
	w.owner.Do("POST", w.base+"/plan", body{"planId": entID}).Want(t, 204, "") // the console may: no invoice is possible
	w.admin.Do("GET", app+"/subscription/plan-change?planId="+proID, nil).Want(t, 409, "custom_price")
}

// §2.1: validation, roles, isolation, double submit.
func TestChangeInput(t *testing.T) {
	w := newChangeWorld(t, "Hospital Standard")
	proID, _ := w.planOf(t, "Hospital Pro")
	w.paid(t, 60)
	for _, b := range []body{{}, {"planId": ""}, {"planId": 5}, {"planId": "nope"}, {"planId": proID, "cycle": "weekly"}, {"planId": proID, "cycle": 1}} {
		if r := w.admin.Do("POST", app+"/subscription/plan-change", b); r.Code != 422 && r.Code != 400 {
			t.Errorf("%v: %d %s", b, r.Code, r.Raw)
		}
		if r := w.owner.Do("POST", w.base+"/plan", b); r.Code != 422 && r.Code != 400 {
			t.Errorf("console %v: %d %s", b, r.Code, r.Raw)
		}
	}
	w.admin.Do("GET", app+"/subscription/plan-change?planId=nope", nil).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": "00000000-0000-0000-0000-000000000000"}).Want(t, 422, "invalid_input")

	// Roles: only the Owner in the console, only admins in the hospital.
	for _, role := range []string{"finance", "support", "viewer", "developer"} {
		b := w.s.As(role)
		b.Do("POST", w.base+"/plan", body{"planId": proID}).Want(t, 403, "forbidden")
		b.Do("GET", w.base+"/plan-change?planId="+proID, nil).Want(t, 403, "forbidden")
		b.Do("DELETE", w.base+"/plan-change", nil).Want(t, 403, "forbidden")
	}
	w.s.As("owner").Stale().Do("POST", w.base+"/plan", body{"planId": proID}).Want(t, 403, "reauth_required")
	staff := w.s.Staff(w.slug)
	staff.Do("POST", app+"/subscription/plan-change", body{"planId": proID}).Want(t, 403, "forbidden")
	staff.Do("DELETE", app+"/subscription/plan-change", nil).Want(t, 403, "forbidden")

	// Double submit: one change, the rest refused.
	var mu sync.Mutex
	codes := map[int]int{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := w.admin.Do("POST", app+"/subscription/plan-change", body{"planId": proID})
			mu.Lock()
			codes[r.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 1 || codes[409] != 7 {
		t.Errorf("answers %v", codes)
	}
	if n := w.one(t, "SELECT count(*)::text FROM platform_invoices WHERE tenant_id = $1 AND kind = 'upgrade'", w.id); n != "1" {
		t.Errorf("%s upgrade invoices", n)
	}

	// Isolation: another hospital's admin sees and cancels nothing of this one.
	otherID, otherSlug := w.hospital(t, "West Bengal", "", "Hospital Pro")
	other := w.s.Admin(otherSlug)
	if other.Do("GET", app+"/subscription", nil).Want(t, 200, "").Body["change"] != nil {
		t.Error("another hospital sees this change")
	}
	other.Do("DELETE", app+"/subscription/plan-change", nil).Want(t, 404, "not_found")
	if n := w.one(t, "SELECT count(*)::text FROM plan_changes WHERE tenant_id = $1", otherID); n != "0" {
		t.Error(n)
	}
	assertOwnChanges(t, w)
}

// Row-level security: the hospital's own connection reads only its own plan changes.
func assertOwnChanges(t *testing.T, w *payWorld) {
	t.Helper()
	var n int
	err := w.s.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM plan_changes").Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	var all int
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM plan_changes WHERE tenant_id = $1", w.id).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if n != all {
		t.Errorf("the hospital's connection reads %d changes, it has %d", n, all)
	}
}

func onModules(t *testing.T, b *apitest.Browser) (n int) {
	t.Helper()
	for _, st := range obj(b.Do("GET", app+"/auth/me", nil).Want(t, 200, "").Body["modules"]) {
		if st == "on" {
			n++
		}
	}
	return n
}
