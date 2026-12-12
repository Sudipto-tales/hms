package subscription_test

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

type body = apitest.Body

var ctx = context.Background()

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
	day     = 24 * time.Hour
)

var seller = body{"legalName": "HMS Cloud Private Limited", "gstin": "19AAACH1234M1Z5", "state": "West Bengal",
	"address": "12 Camac Street\nKolkata 700017", "email": "billing@hms.example", "invoicePrefix": "HMS"}

type world struct {
	s     *apitest.Server
	owner *apitest.Browser
	id    string
	slug  string
	base  string
}

func newWorld(t *testing.T) *world {
	s := apitest.New(t)
	w := &world{s: s, owner: s.As("owner")}
	s.Subs.Team = &team{} // the shared test database has many members; a test that wants approvers adds them
	w.owner.Do("PUT", console+"/settings/invoicing", seller).Want(t, 200, "")
	w.id, w.slug = w.hospital(t, "West Bengal", "", "Hospital Pro")
	w.base = console + "/tenants/" + w.id
	return w
}

// hospital adds one on a plan, with its subscription started.
func (w *world) hospital(t *testing.T, state, gstin, plan string) (id, slug string) {
	t.Helper()
	slug = "b" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	id = w.s.AddHospital(slug, "Sun Hospital")
	w.sql(t, "UPDATE tenants SET state = NULLIF($2, ''), gstin = NULLIF($3, ''), city = 'Kolkata', address = '1 Park Street' WHERE id = $1", id, state, gstin)
	var planID string
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = $1", plan).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	w.owner.Do("POST", console+"/tenants/"+id+"/plan", body{"planId": planID}).Want(t, 204, "")
	return id, slug
}

func (w *world) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := w.s.Deps.DB.Exec(ctx, q, args...); err != nil {
		t.Fatal(err)
	}
}

// set puts the subscription in a state, as if time had passed.
func (w *world) set(t *testing.T, id, status string, renews time.Time) {
	t.Helper()
	w.sql(t, "UPDATE subscriptions SET status = $2, renews_at = $3 WHERE tenant_id = $1", id, status, renews)
	w.s.Deps.Redis.Del(ctx, "subscription:"+id)
}

func (w *world) daily(t *testing.T, id string) {
	t.Helper()
	if err := w.s.Subs.Daily(ctx, uuid.MustParse(id)); err != nil {
		t.Fatal(err)
	}
}

func (w *world) status(t *testing.T, id string) (status string) {
	t.Helper()
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT status FROM subscriptions WHERE tenant_id = $1", id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func (w *world) audited(t *testing.T, action, id string) int {
	t.Helper()
	var n int
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action = $1 AND target_id = $2", action, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func subjects(w *world, email string) (out []string) {
	for _, m := range w.s.Mail.To(email) {
		out = append(out, m.Subject)
	}
	return out
}

func list(r apitest.Reply, key string) []any { v, _ := r.Body[key].([]any); return v }

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

var numbered = regexp.MustCompile(`^HMS/[0-9]{2}-[0-9]{2}/([0-9]{5})$`)

// The whole life of one subscription: trial, invoice, reminders, grace, expiry, the Renew screen, switched on again.
func TestJourney(t *testing.T) {
	w := newWorld(t)
	first := w.s.Admin(w.slug)
	mail := first.UserID.String() + "@sun.com"
	if got := w.status(t, w.id); got != "active" {
		t.Fatalf("a plan chosen in the console starts %s", got)
	}
	if w.audited(t, "platform.subscription.started", w.id) != 1 {
		t.Error("start isn't audited")
	}
	renews := time.Now().Add(20 * day)
	w.set(t, w.id, "trial", renews)

	w.daily(t, w.id)
	if w.status(t, w.id) != "trial" || len(w.s.Mail.To(mail)) != 0 {
		t.Fatalf("20 days ahead: %s, %v", w.status(t, w.id), subjects(w, mail))
	}

	w.s.Ahead = 6 * day
	w.daily(t, w.id)
	w.daily(t, w.id) // twice the same day: one invoice, one email
	if w.status(t, w.id) != "due" {
		t.Fatalf("14 days ahead: %s", w.status(t, w.id))
	}
	if got := subjects(w, mail); len(got) != 1 || !strings.Contains(got[0], "renews in 14 days") {
		t.Fatalf("reminders: %v", got)
	}
	admin := w.s.Admin(w.slug)
	r := admin.Do("GET", app+"/subscription", nil).Want(t, 200, "")
	invs := list(r, "invoices")
	if len(invs) != 1 {
		t.Fatalf("invoices: %s", r.Raw)
	}
	inv := obj(invs[0])
	if !numbered.MatchString(inv["number"].(string)) || inv["totalPaise"] != 11798800.0 || inv["taxPaise"] != 1799820.0 || inv["status"] != "issued" {
		t.Errorf("invoice: %v", inv)
	}
	if obj(r.Body["subscription"])["status"] != "due" || obj(r.Body["plan"])["name"] != "Hospital Pro" || obj(r.Body["usage"])["logins"] != 2.0 {
		t.Errorf("subscription page: %s", r.Raw)
	}
	if w.audited(t, "platform.invoice.issued", w.id) != 1 || w.audited(t, "platform.subscription.invoiced", w.id) != 1 {
		t.Error("the invoice isn't audited once")
	}
	invID := inv["id"].(string)

	// Same state: CGST and SGST. The seller and buyer are kept as they were.
	var cgst, sgst, igst, roundOff int64
	var place, sellerName string
	if err := w.s.Deps.DB.QueryRow(ctx, `SELECT cgst_paise, sgst_paise, igst_paise, round_off_paise, place_of_supply, seller->>'name'
		FROM platform_invoices WHERE id = $1`, invID).Scan(&cgst, &sgst, &igst, &roundOff, &place, &sellerName); err != nil {
		t.Fatal(err)
	}
	if cgst != 899910 || sgst != 899910 || igst != 0 || roundOff != -20 || place != "19-West Bengal" || sellerName != "HMS Cloud Private Limited" {
		t.Errorf("tax: %d %d %d %d %s %s", cgst, sgst, igst, roundOff, place, sellerName)
	}

	// The PDF is made once and kept.
	link := admin.Do("GET", app+"/subscription/invoices/"+invID+"/pdf", nil).Want(t, 200, "").Body["url"].(string)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // the signed link the API just gave
	if err != nil {
		t.Fatal(err)
	}
	pdf, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if !strings.HasPrefix(string(pdf), "%PDF") {
		t.Fatalf("not a PDF: %.40q", pdf)
	}
	var key string
	_ = w.s.Deps.DB.QueryRow(ctx, "SELECT pdf_key FROM platform_invoices WHERE id = $1", invID).Scan(&key)
	w.owner.Do("GET", w.base+"/invoices/"+invID+"/pdf", nil).Want(t, 200, "")
	var again string
	_ = w.s.Deps.DB.QueryRow(ctx, "SELECT pdf_key FROM platform_invoices WHERE id = $1", invID).Scan(&again)
	if key == "" || key != again {
		t.Errorf("pdf key %q then %q", key, again)
	}

	// The 7- and 3-day reminders fell on days the run missed: only the 1-day one goes.
	w.s.Ahead = 19*day + time.Hour
	w.daily(t, w.id)
	if got := subjects(w, mail); len(got) != 2 || !strings.Contains(got[1], "renews to") {
		t.Fatalf("reminders: %v", got)
	}

	w.s.Ahead = 20*day + time.Hour
	w.daily(t, w.id)
	admin = w.s.Admin(w.slug)
	if w.status(t, w.id) != "grace" {
		t.Fatalf("after the renewal date: %s", w.status(t, w.id))
	}
	admin.Do("GET", app+"/channels", nil).Want(t, 200, "")
	me := admin.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	if obj(me.Body["subscription"])["status"] != "grace" {
		t.Errorf("me: %s", me.Raw)
	}

	w.s.Ahead = 27*day + time.Hour
	w.daily(t, w.id)
	if w.status(t, w.id) != "expired" || w.audited(t, "platform.subscription.grace_ended", w.id) != 1 {
		t.Fatalf("after grace: %s", w.status(t, w.id))
	}
	if got := subjects(w, mail); len(got) != 4 || !strings.Contains(got[2], "passed its renewal date") || !strings.Contains(got[3], "has ended") {
		t.Errorf("notices: %v", got)
	}
	admin, staff := w.s.Admin(w.slug), w.s.Staff(w.slug)
	admin.Do("GET", app+"/channels", nil).Want(t, 402, "renew_only")
	admin.Do("GET", app+"/subscription", nil).Want(t, 200, "")
	admin.Do("GET", app+"/subscription/invoices/"+invID+"/pdf", nil).Want(t, 200, "")
	staff.Do("GET", app+"/channels", nil).Want(t, 402, "subscription_ended")
	staff.Do("GET", app+"/subscription", nil).Want(t, 403, "forbidden") // admins only, ended or not
	me = staff.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	if obj(me.Body["subscription"])["status"] != "expired" || obj(me.Body["contact"])["name"] != "Test Admin" || obj(me.Body["contact"])["phone"] != "+919830012345" {
		t.Errorf("staff's me: %s", me.Raw)
	}
	if admin.Do("GET", app+"/auth/me", nil).Body["contact"] != nil {
		t.Error("an admin is told to call an admin")
	}

	// Switched on by hand: open again at once, without waiting for the cache.
	on := time.Now().Add(400 * day).In(time.FixedZone("IST", 19800)).Format(time.DateOnly)
	w.owner.Do("POST", w.base+"/subscription/on", body{"reason": "Payment received offline", "renewsOn": on}).Want(t, 204, "")
	admin.Do("GET", app+"/channels", nil).Want(t, 200, "")
	staff.Do("GET", app+"/channels", nil).Want(t, 200, "")
	if w.audited(t, "platform.subscription.switched_on", w.id) != 1 {
		t.Error("switching on isn't audited")
	}
	one := w.owner.Do("GET", w.base+"/subscription", nil).Want(t, 200, "")
	if events := list(one, "events"); len(events) != 5 || obj(events[0])["event"] != "switched_on" || obj(events[0])["byName"] != "Test owner" {
		t.Errorf("events: %v", events)
	}

	// Off again: closed at once.
	w.owner.Do("POST", w.base+"/subscription/off", body{"reason": "Non-payment"}).Want(t, 204, "")
	staff.Do("GET", app+"/channels", nil).Want(t, 402, "subscription_ended")
	w.owner.Do("POST", w.base+"/subscription/off", body{"reason": "Non-payment"}).Want(t, 409, "already_done")
}

func TestIssuedInvoicesNeverChange(t *testing.T) {
	w := newWorld(t)
	w.set(t, w.id, "active", time.Now().Add(10*day))
	id := w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 201, "").Body["invoice"].(map[string]any)["id"]
	for _, q := range []string{
		"UPDATE platform_invoices SET total_paise = total_paise + 100, taxable_paise = taxable_paise + 100 WHERE id = $1",
		"UPDATE platform_invoices SET buyer = '{}' WHERE id = $1",
		"UPDATE platform_invoices SET number = number || 'X' WHERE id = $1",
		"DELETE FROM platform_invoices WHERE id = $1",
		"UPDATE platform_invoice_lines SET amount_paise = 1, unit_paise = 1 WHERE invoice_id = $1",
		"DELETE FROM platform_invoice_lines WHERE invoice_id = $1",
	} {
		if _, err := w.s.Deps.DB.Exec(ctx, q, id); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
	// Its payment state may move (08b).
	w.sql(t, "UPDATE platform_invoices SET status = 'paid', paid_paise = total_paise WHERE id = $1", id)
	w.sql(t, "UPDATE platform_invoices SET pdf_key = 'tenant/x' WHERE id = $1", id)
	if _, err := w.s.Deps.DB.Exec(ctx, "UPDATE platform_invoices SET pdf_key = 'tenant/y' WHERE id = $1", id); err == nil {
		t.Error("a stored PDF was replaced")
	}
	w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 409, "already_invoiced")
}

func TestTaxAcrossStates(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		state, gstin, place string
		igst                bool
	}{
		{"Karnataka", "", "29-Karnataka", true},
		{"West Bengal", "29ABCDE1234F1Z5", "29-Karnataka", true}, // registered in Karnataka
		{"Karnataka", "19ABCDE1234F1Z5", "19-West Bengal", false},
	} {
		id, _ := w.hospital(t, c.state, c.gstin, "Hospital Standard")
		w.set(t, id, "active", time.Now().Add(day))
		inv := w.owner.Do("POST", console+"/tenants/"+id+"/invoices", nil).Want(t, 201, "").Body["invoice"].(map[string]any)
		var igst, cgst int64
		var place string
		if err := w.s.Deps.DB.QueryRow(ctx, "SELECT igst_paise, cgst_paise, place_of_supply FROM platform_invoices WHERE id = $1", inv["id"]).Scan(&igst, &cgst, &place); err != nil {
			t.Fatal(err)
		}
		if place != c.place || (igst > 0) != c.igst || (cgst > 0) == c.igst || inv["totalPaise"] != 8258800.0 {
			t.Errorf("%+v: igst %d cgst %d place %s total %v", c, igst, cgst, place, inv["totalPaise"])
		}
		if w.status(t, id) != "due" {
			t.Errorf("issued by hand: %s", w.status(t, id))
		}
	}
}

func TestInvoiceRefusals(t *testing.T) {
	w := newWorld(t)
	w.set(t, w.id, "active", time.Now().Add(10*day))
	enterprise, _ := w.hospital(t, "West Bengal", "", "Enterprise")
	w.owner.Do("POST", console+"/tenants/"+enterprise+"/invoices", nil).Want(t, 409, "custom_price")
	stateless, _ := w.hospital(t, "", "", "Hospital Pro")
	w.owner.Do("POST", console+"/tenants/"+stateless+"/invoices", nil).Want(t, 409, "buyer_state")
	planless := w.s.AddHospital("p"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], "No plan")
	w.owner.Do("POST", console+"/tenants/"+planless+"/invoices", nil).Want(t, 404, "no_subscription")
	w.owner.Do("POST", console+"/tenants/"+uuid.NewString()+"/invoices", nil).Want(t, 404, "not_found")
	w.owner.Do("GET", w.base+"/invoices/"+uuid.NewString()+"/pdf", nil).Want(t, 404, "not_found")
	w.owner.Do("GET", w.base+"/invoices/nope/pdf", nil).Want(t, 404, "not_found")
	w.s.As("support").Do("POST", w.base+"/invoices", nil).Want(t, 403, "forbidden")
	w.s.As("viewer").Do("POST", w.base+"/invoices", nil).Want(t, 403, "forbidden")

	// No settings: nothing is issued, and the daily run leaves the subscription waiting.
	w.sql(t, "DELETE FROM platform_settings")
	defer w.owner.Do("PUT", console+"/settings/invoicing", seller)
	w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 409, "settings_missing")
	w.daily(t, w.id)
	if w.status(t, w.id) != "active" {
		t.Errorf("invoiced without settings: %s", w.status(t, w.id))
	}
}

// One hospital never sees another's invoice.
func TestInvoicesStayInTheirHospital(t *testing.T) {
	w := newWorld(t)
	w.set(t, w.id, "active", time.Now().Add(10*day))
	inv := w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 201, "").Body["invoice"].(map[string]any)["id"].(string)
	_, other := w.hospital(t, "West Bengal", "", "Hospital Pro")
	stranger := w.s.Admin(other)
	stranger.Do("GET", app+"/subscription/invoices/"+inv+"/pdf", nil).Want(t, 404, "not_found")
	if got := list(stranger.Do("GET", app+"/subscription", nil).Want(t, 200, ""), "invoices"); len(got) != 0 {
		t.Errorf("sees %v", got)
	}
	w.s.Staff(w.slug).Do("GET", app+"/subscription", nil).Want(t, 403, "forbidden")
	w.s.Hospital(w.slug).Do("GET", app+"/subscription", nil).Want(t, 401, "not_signed_in")
}

// GST rule 46: one series without gaps, however many are issued at once.
func TestNumbersHaveNoGaps(t *testing.T) {
	w := newWorld(t)
	const n = 50
	ids := make([]string, n)
	callers := make([]*apitest.Browser, n)
	for i := range ids {
		ids[i], _ = w.hospital(t, "West Bengal", "", "Hospital Standard")
		w.set(t, ids[i], "active", time.Now().Add(5*day))
		callers[i] = w.s.As("finance")
	}
	replies := make([]apitest.Reply, n)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() { replies[i] = callers[i].Do("POST", console+"/tenants/"+ids[i]+"/invoices", nil) })
	}
	wg.Wait()
	var seqs []int
	for _, r := range replies {
		if r.Code != 201 {
			t.Fatalf("%d %s", r.Code, r.Raw)
		}
		m := numbered.FindStringSubmatch(r.Body["invoice"].(map[string]any)["number"].(string))
		v, _ := strconv.Atoi(m[1])
		seqs = append(seqs, v)
	}
	slices.Sort(seqs)
	if seqs[n-1]-seqs[0] != n-1 || len(slices.Compact(slices.Clone(seqs))) != n {
		t.Errorf("numbers: %v", seqs)
	}
}

func TestSettings(t *testing.T) {
	w := newWorld(t)
	r := w.s.As("viewer").Do("GET", console+"/settings/invoicing", nil).Want(t, 200, "")
	if obj(r.Body["settings"])["gstin"] != "19AAACH1234M1Z5" || len(list(r, "states")) != 36 {
		t.Errorf("settings: %s", r.Raw)
	}
	for _, role := range []string{"finance", "support", "viewer", "developer"} {
		w.s.As(role).Do("PUT", console+"/settings/invoicing", seller).Want(t, 403, "forbidden")
	}

	with := func(k string, v any) body {
		b := body{}
		for key, val := range seller {
			b[key] = val
		}
		b[k] = v
		return b
	}
	for _, c := range []struct {
		field string
		value any
	}{
		{"legalName", ""}, {"legalName", strings.Repeat("a", 151)}, {"legalName", "HMS\u202e"},
		{"gstin", ""}, {"gstin", "19AAACH1234M1Z"}, {"gstin", "29AAACH1234M1Z5"}, // registered in Karnataka, state says West Bengal
		{"state", "Atlantis"}, {"state", ""},
		{"address", ""}, {"address", strings.Repeat("a", 301)},
		{"email", "not an email"},
		{"invoicePrefix", ""}, {"invoicePrefix", "H"}, {"invoicePrefix", "HMS/1"}, {"invoicePrefix", "1HMS"}, {"invoicePrefix", "ABCDEFGHI"},
	} {
		r := w.owner.Do("PUT", console+"/settings/invoicing", with(c.field, c.value)).Want(t, 422, "invalid_input")
		if r.Field(c.field) == "" {
			t.Errorf("%s = %v: no message for it, %s", c.field, c.value, r.Raw)
		}
	}
	w.owner.Do("PUT", console+"/settings/invoicing", `{"legalName": 5}`).Want(t, 422, "invalid_input")
	w.owner.Do("PUT", console+"/settings/invoicing", with("extra", 1)).Want(t, 422, "invalid_input")
	w.owner.Do("PUT", console+"/settings/invoicing", `{"legalName":`).Want(t, 400, "bad_json")

	// Lower case is fixed up; saving twice is the same as once.
	low := with("invoicePrefix", " hms ")
	low["gstin"] = "19aaach1234m1z5"
	for range 2 {
		r = w.owner.Do("PUT", console+"/settings/invoicing", low).Want(t, 200, "")
	}
	if s := obj(r.Body["settings"]); s["invoicePrefix"] != "HMS" || s["gstin"] != "19AAACH1234M1Z5" || s["byName"] != "Test owner" {
		t.Errorf("saved: %v", s)
	}
	var n int
	_ = w.s.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action = 'platform.settings.invoicing_saved' AND user_id = $1", w.owner.UserID).Scan(&n)
	if n != 3 {
		t.Errorf("%d saves audited, want 3", n)
	}
	w.owner.Stale().Do("PUT", console+"/settings/invoicing", seller).Want(t, 403, "reauth_required")
}

func TestSwitchRefusals(t *testing.T) {
	w := newWorld(t)
	future := time.Now().Add(30 * day).Format(time.DateOnly)
	for _, c := range []struct {
		role, path string
		b          body
		code       int
		err        string
	}{
		{"support", "/subscription/off", body{"reason": "x"}, 403, "forbidden"},
		{"viewer", "/subscription/off", body{"reason": "x"}, 403, "forbidden"},
		{"finance", "/subscription/on", body{"reason": "x", "renewsOn": future}, 403, "needs_owner"}, // alone: maker–checker can't work
		{"support", "/subscription/remind", nil, 403, "forbidden"},
		{"finance", "/subscription/archive", body{"reason": "x"}, 403, "forbidden"},
		{"owner", "/subscription/off", body{"reason": ""}, 422, "invalid_input"},
		{"owner", "/subscription/on", body{"reason": "x", "renewsOn": "tomorrow"}, 422, "invalid_input"},
		{"owner", "/subscription/on", body{"reason": "x", "renewsOn": time.Now().Add(-day).Format(time.DateOnly)}, 422, "invalid_input"},
		{"owner", "/subscription/on", body{"reason": "x", "renewsOn": time.Now().Add(4 * 366 * day).Format(time.DateOnly)}, 422, "invalid_input"},
		{"owner", "/subscription/archive", body{"reason": "x"}, 409, "too_soon"},
	} {
		w.s.As(c.role).Do("POST", w.base+c.path, c.b).Want(t, c.code, c.err)
	}
	w.s.As("owner").Stale().Do("POST", w.base+"/subscription/off", body{"reason": "x"}).Want(t, 403, "reauth_required")
	w.s.As("owner").Do("POST", console+"/tenants/"+uuid.NewString()+"/subscription/off", body{"reason": "x"}).Want(t, 404, "not_found")
	if w.status(t, w.id) != "active" {
		t.Errorf("a refusal changed it: %s", w.status(t, w.id))
	}

	// Finance may switch off; an archive waits 90 days after the end.
	w.s.As("finance").Do("POST", w.base+"/subscription/off", body{"reason": "Non-payment"}).Want(t, 204, "")
	w.s.Ahead = 98 * day
	w.owner.Do("GET", w.base+"/subscription", nil).Want(t, 200, "")
	w.s.As("owner").Do("POST", w.base+"/subscription/archive", body{"reason": "Closed"}).Want(t, 204, "")
	if w.status(t, w.id) != "archived" {
		t.Errorf("archive: %s", w.status(t, w.id))
	}
}

func TestRemind(t *testing.T) {
	w := newWorld(t)
	admin := w.s.Admin(w.slug)
	w.set(t, w.id, "due", time.Now().Add(4*day))
	w.s.As("finance").Do("POST", w.base+"/subscription/remind", nil).Want(t, 204, "")
	w.owner.Do("POST", w.base+"/subscription/remind", nil).Want(t, 429, "reminded_lately")
	got := subjects(w, admin.UserID.String()+"@sun.com")
	if len(got) != 1 || !strings.Contains(got[0], "renews in 4 days") || w.audited(t, "platform.subscription.reminded", w.id) != 1 {
		t.Errorf("reminder: %v", got)
	}
}

func TestConsoleLists(t *testing.T) {
	w := newWorld(t)
	w.set(t, w.id, "active", time.Now().Add(3*day))
	w.owner.Do("POST", w.base+"/invoices", nil).Want(t, 201, "")
	r := w.s.As("viewer").Do("GET", console+"/subscriptions", nil).Want(t, 200, "")
	var mine map[string]any
	for _, v := range list(r, "subscriptions") {
		if obj(v)["tenantId"] == w.id {
			mine = obj(v)
		}
	}
	if mine == nil || mine["status"] != "due" || mine["daysLeft"] != 3.0 || obj(mine["invoice"])["totalPaise"] != 11798800.0 || obj(mine["plan"])["cycle"] != "yearly" {
		t.Errorf("list: %v", mine)
	}
	w.s.As("developer").Do("GET", console+"/subscriptions", nil).Want(t, 200, "") // view, like Viewer (G5, demo P_PERMS)
	w.s.As("developer").Do("POST", w.base+"/invoices", nil).Want(t, 403, "forbidden")
	w.s.As("viewer").Do("GET", console+"/tenants/"+uuid.NewString()+"/subscription", nil).Want(t, 404, "not_found")
}

// The daily run starts a subscription that a hospital with a plan is missing.
func TestRunStartsWhatIsMissing(t *testing.T) {
	w := newWorld(t)
	w.sql(t, "DELETE FROM subscriptions WHERE tenant_id = $1", w.id)
	if err := w.s.Subs.Run(ctx); err != nil {
		t.Fatal(err)
	}
	// No trial: invoiced at once, and its 7 days of grace to pay have begun.
	if got := w.status(t, w.id); got != "grace" || w.audited(t, "platform.invoice.issued", w.id) != 1 {
		t.Errorf("started and invoiced: %s", got)
	}
	if _, err := w.s.Deps.DB.Exec(ctx, "DELETE FROM subscription_events WHERE tenant_id = $1", w.id); err == nil {
		t.Error("an event was deleted")
	}
}
