package billing_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/billing"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/testenv"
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
	t              *testing.T
	id, slug, main string
	admin          *apitest.Browser
	docID          string
	doc            *apitest.Browser
	desk           *apitest.Browser // books and bills
	monday         time.Time
	dressing       string // a taxable tariff (18%)
	n              int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "b" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
	s.Ahead = time.Until(w.monday)
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true) RETURNING id::text", w.id).Scan(&w.main); err != nil {
		t.Fatal(err)
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.saveTax()
	w.docID, w.doc = w.doctor("Test Doctor Rao", 50000, 30000, 7)
	w.desk = w.as(w.main, "patient:read", "appointment:read", "appointment:create", "queue:run", "invoice:create", "charge:add")
	return w
}

// saveTax saves the tax list (consultation exempt, an 18% service) and a dressing tariff using it.
func (w *world) saveTax() {
	w.t.Helper()
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""},
		{"service": "Test taxable service", "code": "999312", "exempt": false, "rate": "18"},
	}}).Want(w.t, 200, "")
	var taxed string
	for _, r := range w.admin.Do("GET", app+"/settings/tax", nil).Want(w.t, 200, "").Body["rules"].([]any) {
		if m := r.(map[string]any); m["service"] == "Test taxable service" {
			taxed = m["id"].(string)
		}
	}
	w.dressing = w.admin.Do("POST", app+"/settings/tariffs", body{"code": "DRESS", "name": "Dressing", "departmentId": "", "taxRuleId": taxed,
		"pricePaise": 20050}).Want(w.t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
}

func (w *world) doctor(name string, fee, followup, days int) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)), "qualification": "MBBS",
		"feePaise": fee, "followupPaise": followup, "followupDays": days, "room": "OPD 3"}).Want(w.t, 201, "")
	var s []body
	for d := range 5 {
		s = append(s, body{"weekday": d, "starts": "10:00", "ends": "14:00", "slotMinutes": 15})
	}
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, body{"sessions": s}).Want(w.t, 200, "")
	b := w.SignInAs(w.slug, id)
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) SELECT $1, $2, id, $3 FROM roles WHERE tenant_id = $1 AND system_key = 'doctor'",
		w.id, id, w.main); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = w.main
	return id, b
}

func (w *world) as(branch string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	var role string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO roles (tenant_id, name) VALUES ($1, $2) RETURNING id::text", w.id, "R "+uuid.NewString()[:8]).Scan(&role); err != nil {
		w.t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3)", w.id, role, p); err != nil {
			w.t.Fatal(err)
		}
	}
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, branch); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	return b
}

func (w *world) patient(name string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("96%08d", phones.Add(1)),
		"sex": "M", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

// visit books, checks in, calls and completes a visit with the doctor.
func (w *world) visit(patient, doctor string, doc *apitest.Browser) {
	w.t.Helper()
	at := w.monday.Add(time.Duration(60+15*w.n) * time.Minute).Format(time.RFC3339)
	w.n++
	a := w.desk.Do("POST", app+"/appointments", body{"key": uuid.NewString(), "patientId": patient, "doctorId": doctor, "startsAt": at,
		"visit": "opd", "channel": "desk", "notes": "", "notify": false}).Want(w.t, 201, "").Body["id"].(string)
	w.desk.Do("POST", app+"/appointments/"+a+"/check-in", nil).Want(w.t, 200, "")
	w.desk.Do("POST", app+"/appointments/"+a+"/call", nil).Want(w.t, 200, "")
	w.desk.Do("POST", app+"/appointments/"+a+"/complete", nil).Want(w.t, 200, "")
	_ = doc
}

func charges(b *apitest.Browser, t *testing.T, patient string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, c := range b.Do("GET", app+"/billing/patients/"+patient, nil).Want(t, 200, "").Body["charges"].([]any) {
		out = append(out, c.(map[string]any))
	}
	return out
}

var choices = body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true, "group": "detail",
	"logo": true, "signature": true, "words": true, "footer": true, "diagnosis": false}

func issue(patient string, picks ...body) body {
	c := body{}
	for k, v := range choices {
		c[k] = v
	}
	return body{"key": uuid.NewString(), "patientId": patient, "charges": picks, "discountNote": "", "choices": c, "template": "modern"}
}

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		in    []billing.LineIn
		round bool
		tax   int64
		total int64
		rnd   int64
		title string
	}{
		{[]billing.LineIn{{Qty: 1, Rate: 50000, Exempt: true}}, true, 0, 50000, 0, "bill_of_supply"},
		{[]billing.LineIn{{Qty: 1, Rate: 20050, TaxBP: 1800}}, true, 3609, 23700, 41, "tax_invoice"},
		{[]billing.LineIn{{Qty: 1, Rate: 20050, TaxBP: 1800}}, false, 3609, 23659, 0, "tax_invoice"},
		{[]billing.LineIn{{Qty: 2, Rate: 10000, Discount: 5000, TaxBP: 500}, {Qty: 1, Rate: 50000, Exempt: true}}, true, 750, 65800, 50, "both"},
	} {
		got := billing.Compute(c.in, c.round)
		if got.Tax != c.tax || got.Total != c.total || got.Round != c.rnd || got.Title != c.title {
			t.Errorf("%+v: %+v", c.in, got)
		}
	}
	if a, b := billing.Split(3609); a != 1804 || b != 1805 {
		t.Error(a, b)
	}
	if fy := billing.FY(time.Date(2027, 3, 31, 0, 0, 0, 0, ist), 4); fy != 2026 || billing.FYLabel(fy, 4) != "2627" || billing.FYLabel(2026, 1) != "2026" {
		t.Error(fy)
	}
}

// Client demo: after Rahul's visit, the desk bills the consultation, leaves the dressing for later.
func TestBillBuilder(t *testing.T) {
	w := newWorld(t)
	rahul := w.patient("Test Rahul")
	w.visit(rahul, w.docID, w.doc)
	w.visit(rahul, w.docID, w.doc) // within 7 days: the follow-up fee
	w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": rahul, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "")
	cs := charges(w.desk, t, rahul)
	if len(cs) != 3 || cs[0]["ratePaise"] != 50000.0 || cs[0]["exempt"] != true || cs[0]["doctor"] != "Test Doctor Rao" ||
		cs[1]["ratePaise"] != 30000.0 || !strings.HasPrefix(cs[1]["description"].(string), "Follow-up") || cs[2]["taxBp"] != 1800.0 {
		t.Fatal(cs)
	}
	b := issue(rahul, body{"id": cs[0]["id"], "discountPaise": 0}, body{"id": cs[1]["id"], "discountPaise": 0})
	r := w.desk.Do("POST", app+"/bills", b).Want(t, 201, "").Body
	if r["number"] != "INV-"+billing.FYLabel(billing.FY(w.monday, 4), 4)+"/00001" {
		t.Fatal(r)
	}
	if again := w.desk.Do("POST", app+"/bills", b).Want(t, 200, "").Body; again["id"] != r["id"] {
		t.Fatal(again)
	}
	// The unticked dressing is still waiting; the billed ones show their bill.
	cs = charges(w.desk, t, rahul)
	if cs[0]["status"] != "billed" || cs[0]["billNumber"] != r["number"] || cs[2]["status"] != "unbilled" {
		t.Fatal(cs)
	}
	bill := w.desk.Do("GET", app+"/bills/"+r["id"].(string), nil).Want(t, 200, "").Body
	if bill["title"] != "bill_of_supply" || bill["totalPaise"] != 80000.0 || bill["taxPaise"] != 0.0 || len(bill["lines"].([]any)) != 2 || bill["diagnosis"] != "" {
		t.Fatal(bill)
	}
	if h := bill["header"].(map[string]any); h["patient"].(map[string]any)["name"] != "Test Rahul" || h["hospital"].(map[string]any)["name"] != "Sun Hospital" {
		t.Fatal(h)
	}

	// The dressing next time, with a discount (needs invoice:discount and a reason), at 18%.
	boss := w.as(w.main, "invoice:create", "invoice:discount")
	d := issue(rahul, body{"id": cs[2]["id"], "discountPaise": 50})
	boss.Do("POST", app+"/bills", d).Want(t, 422, "invalid_input")
	d["discountNote"] = "Staff family"
	w.desk.Do("POST", app+"/bills", d).Want(t, 403, "forbidden")
	second := boss.Do("POST", app+"/bills", d).Want(t, 201, "").Body
	got := w.desk.Do("GET", app+"/bills/"+second["id"].(string), nil).Want(t, 200, "").Body
	if got["title"] != "tax_invoice" || got["taxPaise"] != 3600.0 || got["cgstPaise"] != 1800.0 || got["totalPaise"] != 23600.0 || got["discountPaise"] != 50.0 {
		t.Fatal(got)
	}
	if !strings.HasSuffix(second["number"].(string), "/00002") {
		t.Fatal(second)
	}

	// Reprint with other choices: same amounts, audited.
	c2 := body{}
	for k, v := range choices {
		c2[k] = v
	}
	c2["phone"] = true
	re := w.desk.Do("POST", app+"/bills/"+r["id"].(string)+"/reprint", body{"choices": c2, "template": "classic"}).Want(t, 200, "").Body
	if re["totalPaise"] != 80000.0 || re["choices"].(map[string]any)["phone"] != true || re["template"] != "classic" {
		t.Fatal(re)
	}
	// Locked details can't be hidden: the API has no such field.
	c2["gstin"] = false
	w.desk.Do("POST", app+"/bills/"+r["id"].(string)+"/reprint", body{"choices": c2, "template": "classic"}).Want(t, 422, "invalid_input")

	list := w.desk.Do("GET", app+"/bills", nil).Want(t, 200, "").Body
	if len(list["bills"].([]any)) != 2 || list["unbilled"].(map[string]any)["paise"] != 0.0 {
		t.Fatal(list)
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action IN ('bill.issued', 'bill.reprinted', 'charge.added')", w.id).Scan(&n); err != nil || n != 4 {
		t.Fatal(n, err)
	}
}

func TestCancelAndDiagnosis(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Cancel")
	key := uuid.NewString()
	add := body{"key": key, "patientId": p, "tariffId": w.dressing, "qty": 2}
	id := w.desk.Do("POST", app+"/charges", add).Want(t, 201, "").Body["id"]
	w.desk.Do("POST", app+"/charges", add).Want(t, 200, "")
	w.desk.Do("POST", app+"/charges/"+id.(string)+"/cancel", body{"reason": "Not done"}).Want(t, 403, "forbidden")
	mgr := w.as(w.main, "invoice:create", "charge:cancel", "invoice:show_diagnosis")
	mgr.Do("POST", app+"/charges/"+id.(string)+"/cancel", body{"reason": ""}).Want(t, 422, "invalid_input")
	mgr.Do("POST", app+"/charges/"+id.(string)+"/cancel", body{"reason": "Not done"}).Want(t, 204, "")
	mgr.Do("POST", app+"/charges/"+id.(string)+"/cancel", body{"reason": "Again"}).Want(t, 409, "already_billed")
	cs := charges(mgr, t, p)
	if cs[0]["status"] != "cancelled" || cs[0]["cancelReason"] != "Not done" || cs[0]["cancelledBy"] == "" {
		t.Fatal(cs)
	}
	w.desk.Do("POST", app+"/bills", issue(p, body{"id": id, "discountPaise": 0})).Want(t, 409, "already_billed")

	// The diagnosis prints only when ticked by someone allowed to.
	id2 := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"]
	b := issue(p, body{"id": id2, "discountPaise": 0})
	b["choices"].(body)["diagnosis"] = true
	w.desk.Do("POST", app+"/bills", b).Want(t, 403, "forbidden")
	mgr.Do("POST", app+"/bills", b).Want(t, 201, "")
	w.desk.Do("POST", app+"/billing/presets", body{"name": "With dx", "choices": b["choices"], "template": "classic"}).Want(t, 422, "invalid_input")
}

// Done when: two billers billing the same charge at once, only one succeeds; numbers have no gaps.
func TestParallel(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Parallel")
	var ids []any
	for range 6 {
		ids = append(ids, w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"])
	}
	other := w.as(w.main, "invoice:create")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, b := range []*apitest.Browser{w.desk, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = b.Do("POST", app+"/bills", issue(p, body{"id": ids[0], "discountPaise": 0})).Code
		}()
	}
	wg.Wait()
	if slices.Sort(codes); codes[0] != 201 || codes[1] != 409 {
		t.Fatal(codes)
	}
	for i := 1; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.desk.Do("POST", app+"/bills", issue(p, body{"id": ids[i], "discountPaise": 0})).Want(t, 201, "")
		}()
	}
	wg.Wait()
	var seqs []int
	rows, err := w.Deps.DB.Query(ctx, "SELECT seq FROM bills WHERE tenant_id = $1 ORDER BY seq", w.id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s int
		_ = rows.Scan(&s)
		seqs = append(seqs, s)
	}
	for i, s := range seqs {
		if s != i+1 {
			t.Fatal(seqs)
		}
	}
	if len(seqs) != 6 {
		t.Fatal(seqs)
	}
}

func TestIssuedIsFrozen(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Frozen")
	id := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"]
	bill := w.desk.Do("POST", app+"/bills", issue(p, body{"id": id, "discountPaise": 0})).Want(t, 201, "").Body["id"]
	tx, err := testenv.Owner(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	try := func(sql string, arg any) {
		t.Helper()
		if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, arg); err == nil {
			t.Errorf("%s: allowed", sql)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
	try("UPDATE bills SET total_paise = 1 WHERE id = $1", bill)
	try("DELETE FROM bills WHERE id = $1", bill)
	try("UPDATE bill_lines SET rate_paise = 1 WHERE bill_id = $1", bill)
	try("UPDATE charges SET rate_paise = 1 WHERE id = $1", id)
	try("UPDATE charges SET status = 'unbilled' WHERE id = $1", id)
	try("DELETE FROM charges WHERE id = $1", id)
}

func TestRefusalsAndIsolation(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Ours")
	id := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"]
	bill := w.desk.Do("POST", app+"/bills", issue(p, body{"id": id, "discountPaise": 0})).Want(t, 201, "").Body["id"].(string)

	nurse := w.as(w.main, "patient:read")
	nurse.Do("GET", app+"/bills", nil).Want(t, 403, "forbidden")
	nurse.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 1}).Want(t, 403, "forbidden")
	for _, b := range []body{
		{"key": uuid.NewString(), "patientId": p, "tariffId": w.dressing, "qty": 0},
		{"key": uuid.NewString(), "patientId": p, "tariffId": "x", "qty": 1},
		{"key": "x", "patientId": p, "tariffId": w.dressing, "qty": 1000},
	} {
		w.desk.Do("POST", app+"/charges", b).Want(t, 422, "invalid_input")
	}
	w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": p, "tariffId": uuid.NewString(), "qty": 1}).Want(t, 404, "not_found")
	w.desk.Do("POST", app+"/bills", issue(p)).Want(t, 422, "invalid_input")
	bad := issue(p, body{"id": uuid.NewString(), "discountPaise": 0})
	bad["template"] = "fancy"
	w.desk.Do("POST", app+"/bills", bad).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/bills", issue(p, body{"id": uuid.NewString(), "discountPaise": 0})).Want(t, 404, "not_found")

	// Another patient's charge can't go on this patient's bill.
	q := w.patient("Test Other")
	theirs := w.desk.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": q, "tariffId": w.dressing, "qty": 1}).Want(t, 201, "").Body["id"]
	w.desk.Do("POST", app+"/bills", issue(p, body{"id": theirs, "discountPaise": 0})).Want(t, 409, "other_branch")

	// Module paused: 503.
	w.As("owner").Do("POST", console+"/modules/billing/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "test"}).Want(t, 204, "")
	w.desk.Do("GET", app+"/bills", nil).Want(t, 503, "module_paused")
	w.As("owner").Do("POST", console+"/modules/billing/resume", body{"scope": "hospital", "tenantId": w.id, "reason": "test over"}).Want(t, 204, "")

	other := newWorld(t)
	other.desk.Do("GET", app+"/bills/"+bill, nil).Want(t, 404, "not_found")
	other.desk.Do("GET", app+"/billing/patients/"+p, nil).Want(t, 404, "not_found")
	theirP := other.patient("Test Theirs")
	other.desk.Do("POST", app+"/bills", issue(theirP, body{"id": theirs, "discountPaise": 0})).Want(t, 404, "not_found")

	var north string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'North') RETURNING id::text", w.id).Scan(&north); err != nil {
		t.Fatal(err)
	}
	far := w.as(north, "invoice:create", "charge:add")
	far.Do("GET", app+"/bills/"+bill, nil).Want(t, 404, "not_found")
	if cs := far.Do("GET", app+"/billing/patients/"+p, nil).Want(t, 200, "").Body["charges"].([]any); len(cs) != 0 {
		t.Fatal(cs)
	}
}
