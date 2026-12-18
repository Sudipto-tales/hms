package reports_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
)

type body = apitest.Body

var (
	ctx    = context.Background()
	phones atomic.Int64
	ist    = time.FixedZone("IST", 5*3600+1800)
)

type world struct {
	*apitest.Server
	t                          *testing.T
	id, slug, main, doc, cloth string
	admin                      *apitest.Browser
	start                      time.Time
	n                          int
}

// newWorld starts on a weekday in the middle of a month, so "this month" holds the days a test moves through.
func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 1)
	for n.Day() < 3 || n.Day() > 25 || n.Weekday() > time.Wednesday || n.Weekday() == time.Sunday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "r" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], start: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
	s.Ahead = time.Until(w.start)
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var plan string
	w.one("SELECT id::text FROM plans WHERE name = 'Hospital Pro'", &plan)
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	w.one("INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true) RETURNING id::text", &w.main, w.id)
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""},
		{"service": "Test taxable service", "code": "999312", "exempt": false, "rate": "18"}}}).Want(t, 200, "")
	var taxed string
	for _, r := range w.admin.Do("GET", app+"/settings/tax", nil).Want(t, 200, "").Body["rules"].([]any) {
		if m := r.(map[string]any); m["service"] == "Test taxable service" {
			taxed = m["id"].(string)
		}
	}
	w.cloth = w.admin.Do("POST", app+"/settings/tariffs", body{"code": "DRESS", "name": "Dressing", "departmentId": "", "taxRuleId": taxed, "pricePaise": 10000}).Want(t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
	w.doc = w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": "Test Doctor Rao", "phone": phone(), "branchId": w.main, "login": body{"mode": "none"}}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+w.doc+"/profile", body{"specialty": "Cardiology", "regNo": "TEST" + phone()[4:], "qualification": "MBBS", "feePaise": 50000, "followupPaise": 30000, "followupDays": 7, "room": "1"}).Want(t, 201, "")
	var sessions []body
	for d := range 7 {
		sessions = append(sessions, body{"weekday": d, "starts": "10:00", "ends": "14:00", "slotMinutes": 15})
	}
	w.admin.Do("PUT", app+"/doctors/"+w.doc+"/schedule/"+w.main, body{"sessions": sessions}).Want(t, 200, "")
	return w
}

func phone() string { return fmt.Sprintf("95%08d", phones.Add(1)) }

func (w *world) one(sql string, to any, args ...any) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(to); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) as(branch string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	var role, done string
	w.one("INSERT INTO roles (tenant_id, name) VALUES ($1, $2) RETURNING id::text", &role, w.id, "R "+uuid.NewString()[:8])
	for _, p := range perms {
		w.one("INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3) RETURNING perm", &done, w.id, role, p)
	}
	w.one("INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4) RETURNING ''", &done, w.id, b.UserID, role, branch)
	b.Branch = branch
	return b
}

func (w *world) patient() string {
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": "Test Person", "phone": phone(), "sex": "M", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

// visit books and completes a visit today, which posts the doctor's ₹500 fee.
func (w *world) visit(patient string) {
	w.t.Helper()
	today := w.start.AddDate(0, 0, int(w.People.Now().Sub(w.start).Hours()/24+0.5))
	a := w.admin.Do("POST", app+"/appointments", body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.doc, "startsAt": today.Add(time.Duration(60+15*w.n) * time.Minute).Format(time.RFC3339),
		"visit": "opd", "channel": "desk", "notes": "", "notify": false}).Want(w.t, 201, "").Body["id"].(string)
	w.n++
	for _, step := range []string{"check-in", "call", "complete"} {
		w.admin.Do("POST", app+"/appointments/"+a+"/"+step, nil).Want(w.t, 200, "")
	}
}

// bill issues everything unbilled for the patient, with one dressing (₹118 with GST) added.
func (w *world) bill(patient string) string {
	w.t.Helper()
	w.admin.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": patient, "tariffId": w.cloth, "qty": 1}).Want(w.t, 201, "")
	var picks []body
	for _, c := range w.admin.Do("GET", app+"/billing/patients/"+patient, nil).Want(w.t, 200, "").Body["charges"].([]any) {
		if c := c.(map[string]any); c["status"] == "unbilled" {
			picks = append(picks, body{"id": c["id"], "discountPaise": 0})
		}
	}
	choices := body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true, "group": "detail", "logo": true, "signature": true, "words": true, "footer": true, "diagnosis": false}
	return w.admin.Do("POST", app+"/bills", body{"key": uuid.NewString(), "patientId": patient, "charges": picks, "choices": choices, "template": "classic", "discountNote": ""}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) pay(bill, method string, paise int) {
	w.t.Helper()
	w.admin.Do("POST", app+"/bills/"+bill+"/payments", body{"key": uuid.NewString(), "method": method, "amountPaise": paise, "reference": "", "reason": ""}).Want(w.t, 201, "")
}

// counter puts one ₹200 counter sale, ₹50 of it returned, and one sale on a patient's bill straight into the ledger.
func (w *world) counter() {
	w.t.Helper()
	by, at := w.admin.UserID, w.People.Now()
	var place, shop, sale, back, x string
	w.one("INSERT INTO stock_locations (tenant_id, branch_id, name, kind, created_by) VALUES ($1, $2, 'Shop', 'pharmacy', $3) RETURNING id::text", &place, w.id, w.main, by)
	w.one("INSERT INTO pharmacies (tenant_id, branch_id, location_id, name, created_by) VALUES ($1, $2, $3, 'Shop', $4) RETURNING id::text", &shop, w.id, w.main, place, by)
	add := "INSERT INTO pharmacy_sales (tenant_id, number, pharmacy_id, branch_id, kind, settle, patient_id, gross_paise, discount_paise, taxable_paise, tax_paise, round_paise, total_paise, client_key, sold_by, sold_at) VALUES ($1, $2, $3, $4, 'pos', $5, $6, 20000, 0, 20000, 0, 0, 20000, gen_random_uuid(), $7, $8) RETURNING id::text"
	w.one(add, &sale, w.id, "PHB-000001", shop, w.main, "counter", nil, by, at)
	w.one(add, &x, w.id, "PHB-000002", shop, w.main, "charges", w.patient(), by, at)
	w.one("INSERT INTO sale_returns (tenant_id, number, sale_id, reason, total_paise, client_key, by_user, at) VALUES ($1, 'PCN-000001', $2, 'Wrong', 5000, gen_random_uuid(), $3, $4) RETURNING id::text", &back, w.id, sale, by, at)
	money := "INSERT INTO pharmacy_payments (tenant_id, sale_id, return_id, kind, method, amount_paise, by_user, at) VALUES ($1, $2, $3, $4, 'cash', $5, $6, $7) RETURNING id::text"
	w.one(money, &x, w.id, sale, nil, "payment", 20000, by, at)
	w.one(money, &x, w.id, sale, back, "refund", 5000, by, at)
}

func (w *world) build() {
	w.t.Helper()
	if err := w.FigureJobs.Build(ctx, tenant.Tenant{ID: uuid.MustParse(w.id), Slug: w.slug}); err != nil {
		w.t.Fatal(err)
	}
}

func named(list any, name string) map[string]any {
	for _, x := range list.([]any) {
		if m := x.(map[string]any); m["name"] == name {
			return m
		}
	}
	return map[string]any{}
}

// The figures equal the ledgers, before and after the nightly job has run, and a credit note changes
// its own day, not the day of the bill.
func TestAnalytics(t *testing.T) {
	w := newWorld(t)
	acct := w.as(w.main, "report:finance")
	get := func(period string) map[string]any {
		t.Helper()
		return acct.Do("GET", app+"/analytics?period="+period, nil).Want(t, 200, "").Body
	}
	if d := get("month"); d["now"].(map[string]any)["revenuePaise"] != 0.0 || len(d["departments"].([]any)) != 0 || d["stock"] != nil {
		t.Fatal(d)
	}
	one, two := w.patient(), w.patient()
	w.visit(one)
	first := w.bill(one) // 50000 + 11800
	w.pay(first, "upi", 40000)
	second := w.bill(two) // 11800
	w.counter()

	check := func(when string, d map[string]any) {
		t.Helper()
		now := d["now"].(map[string]any)
		if now["revenuePaise"] != 61800.0+11800+15000 || now["counterPaise"] != 15000.0 || now["takenPaise"] != 55000.0 || now["bills"] != 3.0 || now["visits"] != 1.0 || now["averagePaise"] != 29533.0 {
			t.Fatal(when, now)
		}
		if d["duePaise"] != 21800.0+11800 || d["dueBills"] != 2.0 {
			t.Fatal(when, d["duePaise"], d["dueBills"])
		}
		if a, b := named(d["modes"], "upi"), named(d["modes"], "cash"); a["paise"] != 40000.0 || b["paise"] != 15000.0 {
			t.Fatal(when, d["modes"])
		}
		var whole float64
		for _, p := range d["departments"].([]any) {
			whole += p.(map[string]any)["paise"].(float64)
		}
		if s := named(d["services"], "Dressing"); whole != now["revenuePaise"] || s["paise"] != 23600.0 || s["count"] != 2.0 || named(d["services"], "@counter")["paise"] != 15000.0 {
			t.Fatal(when, d["departments"], d["services"])
		}
		docs := d["doctors"].([]any)
		if len(docs) != 1 || docs[0].(map[string]any)["name"] != "Test Doctor Rao" || docs[0].(map[string]any)["specialty"] != "Cardiology" || docs[0].(map[string]any)["seen"] != 1.0 || docs[0].(map[string]any)["paise"] != 50000.0 {
			t.Fatal(when, docs)
		}
		var line float64
		for _, b := range d["series"].([]any) {
			line += b.(map[string]any)["revenuePaise"].(float64)
		}
		if line != now["revenuePaise"] {
			t.Fatal(when, d["series"])
		}
	}
	for _, p := range []string{"month", "quarter", "year"} {
		check("live "+p, get(p))
	}

	// A day later the nightly job has put it in the daily totals: the same answer, and building again adds nothing.
	w.Ahead += 24 * time.Hour
	acct = w.as(w.main, "report:finance")
	w.admin = w.Admin(w.slug)
	w.admin.Branch = w.main
	w.build()
	w.build()
	var rows int
	w.one("SELECT count(*) FROM report_days WHERE tenant_id = $1", &rows, w.id)
	if rows == 0 {
		t.Fatal("nothing was built")
	}
	for _, p := range []string{"month", "quarter", "year"} {
		check("built "+p, get(p))
	}

	// Credited today: today goes down, yesterday stays.
	w.admin.Do("POST", app+"/bills/"+second+"/credit", body{"key": uuid.NewString(), "reason": "Wrong patient"}).Want(t, 201, "")
	d := get("month")
	now := d["now"].(map[string]any)
	if now["revenuePaise"] != 61800.0+15000 || now["reversedPaise"] != 11800.0+5000 || now["bills"] != 2.0 || named(d["services"], "Dressing")["paise"] != 11800.0 || d["dueBills"] != 1.0 {
		t.Fatal(now, d["services"])
	}
	series := d["series"].([]any)
	if a, b := series[len(series)-2].(map[string]any), series[len(series)-1].(map[string]any); a["revenuePaise"] != 88600.0 || b["revenuePaise"] != -11800.0 {
		t.Fatal(a, b)
	}

	// The job skips nobody and reports no error for hospitals without figures.
	if err := w.FigureJobs.Daily(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyticsExport(t *testing.T) {
	w := newWorld(t)
	p := w.patient()
	w.pay(w.bill(p), "cash", 11800)
	acct := w.as(w.main, "report:finance")
	r := acct.Do("GET", app+"/analytics/export?period=month&format=csv", nil).Want(t, 200, "")
	in := csv.NewReader(strings.NewReader(strings.TrimPrefix(r.Raw, "\ufeff")))
	in.FieldsPerRecord = -1
	rows, err := in.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, row := range rows {
		seen[row[0]] = row[len(row)-1]
		if len(row) == 3 && row[0] == "Collected" {
			seen["Collected"] = row[1]
		}
	}
	if seen["Collected"] != "118.00" || seen["Dressing"] != "118.00" || seen["Cash"] != "118.00" || strings.Contains(r.Raw, "Test Person") {
		t.Fatal(r.Raw)
	}
	if pdf := acct.Do("GET", app+"/analytics/export?period=year&format=pdf", nil).Want(t, 200, "").Raw; !strings.HasPrefix(pdf, "%PDF-") {
		t.Fatal(pdf[:20])
	}
	var logged int
	w.one("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = 'report.exported'", &logged, w.id)
	if logged != 2 {
		t.Fatal(logged)
	}
	acct.Do("GET", app+"/analytics/export?period=month&format=xls", nil).Want(t, 422, "invalid_input")
	acct.Do("GET", app+"/analytics?period=decade", nil).Want(t, 422, "invalid_input")
}

// Another branch, another hospital and another role see none of it; stock value needs stock:view too.
func TestAnalyticsRefusals(t *testing.T) {
	w := newWorld(t)
	w.bill(w.patient())
	var other string
	w.one("INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Second', false) RETURNING id::text", &other, w.id)
	none := func(b *apitest.Browser) {
		t.Helper()
		d := b.Do("GET", app+"/analytics?period=year", nil).Want(t, 200, "").Body
		if n := d["now"].(map[string]any); n["revenuePaise"] != 0.0 || d["dueBills"] != 0.0 || len(d["services"].([]any)) != 0 {
			t.Fatal(d)
		}
	}
	none(w.as(other, "report:finance"))
	w.Ahead += 24 * time.Hour
	w.build()
	none(w.as(other, "report:finance"))
	none(newWorld(t).admin)
	for _, path := range []string{"/analytics", "/analytics/export?format=csv"} {
		w.as(w.main, "invoice:create", "stock:view").Do("GET", app+path, nil).Want(t, 403, "forbidden")
	}
	if d := w.as(w.main, "report:finance", "stock:view").Do("GET", app+"/analytics", nil).Want(t, 200, "").Body; d["stock"].(map[string]any)["paise"] != 0.0 {
		t.Fatal(d["stock"])
	}
}
