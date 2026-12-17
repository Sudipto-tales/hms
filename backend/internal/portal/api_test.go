package portal_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/portal"
	"hms/internal/tenant"
)

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
	pp      = portal.Prefix
)

type body = apitest.Body
type httpCookie = http.Cookie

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
	monday         time.Time
	tariff, cbc    string
	phone          string // Rahul's
	rahul, mother  string
	stranger       string
}

func (w *world) newPhone() string { return fmt.Sprintf("95%08d", phones.Add(1)) }

// newWorld is a hospital on a Monday 09:00 with a doctor (10:00–14:00), SMS-like codes, the fake
// gateway, Rahul, his mother with another number, and a stranger.
func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "p" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
	s.Ahead = time.Until(w.monday)
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	owner := s.As("owner")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	owner.Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true) RETURNING id::text", w.id).Scan(&w.main); err != nil {
		t.Fatal(err)
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""}}}).Want(t, 200, "")
	rule := w.admin.Do("GET", app+"/settings/tax", nil).Want(t, 200, "").Body["rules"].([]any)[0].(map[string]any)["id"].(string)
	w.tariff = w.admin.Do("POST", app+"/settings/tariffs", body{"code": "T1", "name": "Test service", "departmentId": "", "taxRuleId": rule,
		"pricePaise": 45000}).Want(t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
	w.admin.Do("PUT", app+"/billing/gateways/fake", body{"mode": "test", "keyId": "fake_key_0123456789", "keySecret": "sk_test_secret_value", "webhookSecret": "whsec_test_1"}).Want(t, 204, "")
	w.docID = w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": "Test Doctor Rao", "phone": w.newPhone(), "branchId": w.main, "login": body{"mode": "none"}}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+w.docID+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)), "feePaise": 50000, "followupPaise": 30000,
		"followupDays": 7, "room": "OPD 3"}).Want(t, 201, "")
	var days []body
	for d := range 5 {
		days = append(days, body{"weekday": d, "starts": "10:00", "ends": "14:00", "slotMinutes": 15})
	}
	w.admin.Do("PUT", app+"/doctors/"+w.docID+"/schedule/"+w.main, body{"sessions": days}).Want(t, 200, "")
	w.doc = s.SignInAs(w.slug, w.docID)
	if _, err := s.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) SELECT $1, $2, id, $3 FROM roles WHERE tenant_id = $1 AND system_key = 'doctor'", w.id, w.docID, w.main); err != nil {
		t.Fatal(err)
	}
	w.doc.Branch = w.main
	w.cbc = w.admin.Do("POST", app+"/lab/catalogue", body{"code": "CBC", "name": "Complete Blood Count", "section": "Haematology", "sample": "blood", "tariffId": w.tariff, "tatHours": 4, "active": true,
		"parameters": []body{{"name": "Haemoglobin", "unit": "g/dL", "kind": "number", "normal": "", "ranges": []body{{"low": "12", "high": "17"}}}}}).Want(t, 201, "").Body["id"].(string)
	w.phone = w.newPhone()
	w.rahul, w.mother, w.stranger = w.patient("Test Rahul", w.phone), w.patient("Test Sunita", w.newPhone()), w.patient("Test Stranger", w.newPhone())
	return w
}

// whatsapp gives the hospital a channel for codes; nothing is delivered in tests.
func (w *world) whatsapp() {
	w.t.Helper()
	base, owner := console+"/tenants/"+w.id, w.As("owner")
	ch := owner.Do("POST", base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": "Main",
		"fields": body{"phone_number_id": "1234567890", "access_token": "test-token-value", "waba_id": "998877665"}}).Want(w.t, 201, "").Body["channel"].(map[string]any)["id"]
	owner.Do("PUT", base+"/routing", body{"routes": []body{{"purpose": "otp", "primary": ch}, {"purpose": "appointment", "primary": ch}}}).Want(w.t, 204, "")
	owner.Do("POST", base+"/templates", body{"key": portal.CodeTemplate, "channel": "whatsapp", "body": "{{code}} is your code for {{hospital}}.", "ref": "portal_v1", "approved": true}).Want(w.t, 201, "")
}

func (w *world) patient(name, phone string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": phone, "sex": "M", "dob": "1990-01-02", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) text(sql string, args ...any) (v string) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, sql, append([]any{w.id}, args...)...).Scan(&v); err != nil {
		w.t.Fatal(sql, err)
	}
	return v
}

func (w *world) count(sql string, args ...any) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, sql, append([]any{w.id}, args...)...).Scan(&n); err != nil {
		w.t.Fatal(sql, err)
	}
	return n
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.Deps.DB.Exec(ctx, sql, append([]any{w.id}, args...)...); err != nil {
		w.t.Fatal(sql, err)
	}
}

func (w *world) audited(action string) int {
	return w.count("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", action)
}

func (w *world) mrn(patient string) string {
	return w.text("SELECT mrn FROM patients WHERE tenant_id = $1 AND id = $2", patient)
}

// lastCode is the code in the newest message to a phone.
func (w *world) lastCode(phone string) string {
	return w.text("SELECT data->>'code' FROM notification_log WHERE tenant_id = $1 AND template = 'portal_code' AND phone = $2 ORDER BY at DESC LIMIT 1", "+91"+phone)
}

// in signs a person in the way they would: number, code.
func (w *world) in(phone string) *apitest.Browser {
	w.t.Helper()
	b := w.Hospital(w.slug)
	ticket := b.Do("POST", pp+"/auth/code", body{"phone": phone}).Want(w.t, 200, "").Body["ticket"]
	b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": w.lastCode(phone)}).Want(w.t, 204, "")
	return b
}

func (w *world) at(days, h, m int) string {
	d := w.monday.AddDate(0, 0, days)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, ist).Format(time.RFC3339)
}

func (w *world) booking(at string) body {
	return body{"key": uuid.NewString(), "doctorId": w.docID, "startsAt": at, "notes": ""}
}

func list(r apitest.Reply, key string) (out []map[string]any) {
	for _, x := range r.Body[key].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// labReport orders a CBC; released only when done.
func (w *world) labReport(patient string, done bool) string {
	w.t.Helper()
	order := w.doc.Do("POST", app+"/lab/orders", body{"key": uuid.NewString(), "patientId": patient, "encounterId": "", "doctorId": "", "outsideDoctor": "", "priority": "routine", "note": "",
		"tests": []string{w.cbc}}).Want(w.t, 201, "").Body["id"].(string)
	item := w.text("SELECT id::text FROM lab_order_items WHERE tenant_id = $1 AND order_id = $2", order)
	w.admin.Do("POST", app+"/lab/items/"+item+"/collect", nil).Want(w.t, 200, "")
	w.admin.Do("POST", app+"/lab/items/"+item+"/start", nil).Want(w.t, 204, "")
	w.admin.Do("POST", app+"/lab/items/"+item+"/results", body{"version": 0, "values": []string{"9.1"}, "remark": ""}).Want(w.t, 200, "")
	if done {
		w.admin.Do("POST", app+"/lab/items/"+item+"/verify", body{"version": 1}).Want(w.t, 200, "")
	}
	return order
}

func picture(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (w *world) scan(patient string, done bool) string {
	w.t.Helper()
	id := w.doc.Do("POST", app+"/radiology/orders", body{"key": uuid.NewString(), "patientId": patient, "encounterId": "", "doctorId": "", "outsideDoctor": "", "modality": "xray", "study": "Chest PA",
		"tariffId": w.tariff, "contrast": false, "priority": "routine", "slotAt": w.at(0, 16, phonesMinute()), "room": "", "note": ""}).Want(w.t, 201, "").Body["id"].(string)
	if done {
		w.exec("UPDATE rad_orders SET status = 'reported' WHERE tenant_id = $1 AND id = $2", id)
		w.exec(`INSERT INTO rad_reports (tenant_id, order_id, version, findings, impression, critical, reason, signed_by, signed_at) VALUES ($1, $2, 1, 'Clear lungs.', 'Normal.', false, '', $3, now())`, id, w.docID)
	}
	return id
}

func phonesMinute() int { return int(phones.Add(1) % 60) }

func (w *world) paper(patient string) string {
	w.t.Helper()
	page := w.admin.Do("POST", app+"/prescriptions/pages", picture(w.t)).Want(w.t, 201, "").Body["id"].(string)
	return w.admin.Do("POST", app+"/prescriptions/scans", body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.docID, "outsideDoctor": "", "diagnosis": "", "pages": []string{page}}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) bill(patient string) string {
	w.t.Helper()
	c := w.admin.Do("POST", app+"/charges", body{"key": uuid.NewString(), "patientId": patient, "tariffId": w.tariff, "qty": 1}).Want(w.t, 201, "").Body["id"]
	return w.admin.Do("POST", app+"/bills", body{"key": uuid.NewString(), "patientId": patient, "charges": []body{{"id": c, "discountPaise": 0}}, "discountNote": "", "template": "modern",
		"choices": body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true, "group": "detail", "logo": true, "signature": true,
			"words": true, "footer": true, "diagnosis": false}}).Want(w.t, 201, "").Body["id"].(string)
}

// Client demo: Rahul enters his phone, gets a code, sees his CBC report and pays his bill by UPI;
// his mother shows up under the family switcher once the hospital approves.
func TestJourney(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	order, bill := w.labReport(w.rahul, true), w.bill(w.rahul)
	b := w.in(w.phone)

	me := b.Do("GET", pp+"/auth/me", nil).Want(t, 200, "")
	people := list(me, "people")
	if len(people) != 1 || people[0]["id"] != w.rahul || people[0]["relation"] != "" || people[0]["phone"] != w.phone[6:] || me.Body["readOnly"] != false || strings.Contains(me.Raw, w.phone) {
		t.Fatal(me.Raw)
	}
	mine := pp + "/p/" + w.rahul
	card := b.Do("GET", mine+"/card", nil).Want(t, 200, "").Body
	if card["token"] == "" || card["card"].(map[string]any)["mrn"] != w.mrn(w.rahul) {
		t.Fatal(card)
	}

	// The report: listed as ready, opened, logged.
	if o := list(b.Do("GET", mine+"/lab", nil).Want(t, 200, ""), "orders"); len(o) != 1 || o[0]["id"] != order || len(o[0]["ready"].([]any)) != 1 {
		t.Fatal(o)
	}
	rep := b.Do("GET", mine+"/lab/"+order, nil).Want(t, 200, "")
	if !strings.Contains(rep.Raw, "9.1") || w.audited("lab.report_opened") != 1 {
		t.Fatal(rep.Raw)
	}

	// The bill: one page to pay on however often it is asked for, and paid only by the gateway's word.
	bills := b.Do("GET", mine+"/bills", nil).Want(t, 200, "")
	if x := list(bills, "bills"); len(x) != 1 || x[0]["duePaise"] != 45000.0 || x[0]["issuedBy"] != "" || bills.Body["payOnline"] != true {
		t.Fatal(bills.Raw)
	}
	var wg sync.WaitGroup
	urls := make([]any, 5)
	for i := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			urls[i] = b2(b).Do("POST", mine+"/bills/"+bill+"/pay", nil).Body["url"]
		}()
	}
	wg.Wait()
	if len(slices.Compact(urls)) != 1 || urls[0] == nil || w.count("SELECT count(*) FROM payment_links WHERE tenant_id = $1") != 1 {
		t.Fatal(urls)
	}
	page := urls[0].(string)
	page = page[strings.Index(page, "/api/"):]
	if p := w.From("").Do("GET", page, nil); !strings.Contains(p.Raw, "/portal/bills") || !strings.Contains(p.Raw, "450.00") {
		t.Fatal(p.Raw)
	}
	if d := b.Do("GET", mine+"/bills/"+bill, nil).Want(t, 200, "").Body; d["status"] != "due" {
		t.Fatal("paid before the gateway said so")
	}
	w.From("").Do("POST", page, "method=upi").Want(t, 200, "")
	if d := b.Do("GET", mine+"/bills/"+bill, nil).Want(t, 200, "").Body; d["status"] != "paid" || d["payments"].([]any)[0].(map[string]any)["by"] != "" {
		t.Fatal(d)
	}
	b.Do("POST", mine+"/bills/"+bill+"/pay", nil).Want(t, 409, "nothing_due")
	// Staff see who made the link.
	if l := list(w.admin.Do("GET", app+"/billing/links", nil).Want(t, 200, ""), "links"); len(l) != 1 || l[0]["by"] != "Patient portal" || l[0]["status"] != "paid" {
		t.Fatal(l)
	}

	// His mother: nothing until approved, everything after, nothing once removed.
	hers := pp + "/p/" + w.mother
	b.Do("GET", hers+"/bills", nil).Want(t, 404, "not_found")
	ask := b.Do("POST", pp+"/links", body{"mrn": strings.ToLower(w.mrn(w.mother)), "relation": "mother"}).Want(t, 201, "")
	if strings.Contains(ask.Raw, "Sunita") {
		t.Fatal("the reply names the patient")
	}
	b.Do("GET", hers+"/bills", nil).Want(t, 404, "not_found")
	waiting := list(w.admin.Do("GET", app+"/portal/requests", nil).Want(t, 200, ""), "requests")
	if len(waiting) != 1 || waiting[0]["patient"].(map[string]any)["name"] != "Test Sunita" || waiting[0]["askers"].([]any)[0].(map[string]any)["name"] != "Test Rahul" {
		t.Fatal(waiting)
	}
	id := waiting[0]["id"].(string)
	w.admin.Do("POST", app+"/portal/requests/"+id+"/approve", nil).Want(t, 204, "")
	w.admin.Do("POST", app+"/portal/requests/"+id+"/approve", nil).Want(t, 409, "already_decided")
	b.Do("GET", hers+"/bills", nil).Want(t, 200, "")
	if p := list(b.Do("GET", pp+"/auth/me", nil).Want(t, 200, ""), "people"); len(p) != 2 || p[1]["id"] != w.mother || p[1]["relation"] != "mother" {
		t.Fatal(p)
	}
	b.Do("POST", pp+"/links", body{"mrn": w.mrn(w.mother), "relation": "mother"}).Want(t, 409, "already_linked")
	w.admin.Do("POST", app+"/portal/requests/"+id+"/remove", body{"reason": "Family asked"}).Want(t, 204, "")
	b.Do("GET", hers+"/bills", nil).Want(t, 404, "not_found")
	for _, a := range []string{"portal.signed_in", "portal.link_requested", "portal.link_approved", "portal.link_removed", "bill.link_created"} {
		if w.audited(a) != 1 {
			t.Error(a, w.audited(a))
		}
	}
	if w.audited("portal.record_opened") != 2 { // once per patient per visit
		t.Error("opened", w.audited("portal.record_opened"))
	}

	b.Do("POST", pp+"/auth/logout", nil).Want(t, 204, "")
	b.Do("GET", pp+"/auth/me", nil).Want(t, 401, "not_signed_in")
}

// b2 is the same person in another tab: the jar isn't safe to share between goroutines.
func b2(b *apitest.Browser) *apitest.Browser {
	c := *b
	c.Jar = map[string]*httpCookie{}
	for k, v := range b.Jar {
		c.Jar[k] = v
	}
	return &c
}

// The point of the step: someone signed in can't reach anybody else by changing IDs anywhere.
func TestCantReachOthers(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	b := w.in(w.phone)
	type things struct{ lab, scan, rx, bill, visit string }
	build := func(p, phone string, hour int) things {
		x := things{w.labReport(p, true), w.scan(p, true), w.paper(p), w.bill(p), ""}
		x.visit = w.in(phone).Do("POST", pp+"/p/"+p+"/appointments", w.booking(w.at(1, hour, 0))).Want(t, 201, "").Body["id"].(string)
		return x
	}
	strangerPhone := strings.TrimPrefix(w.text("SELECT phone FROM patients WHERE tenant_id = $1 AND id = $2", w.stranger), "+91")
	own := build(w.rahul, w.phone2(), 10)
	theirs := build(w.stranger, strangerPhone, 11)

	type call struct {
		method, path string
		body         any
	}
	calls := func(p string, x things) []call {
		base := pp + "/p/" + p
		return []call{{"GET", base + "/card", nil}, {"GET", base + "/appointments", nil}, {"GET", base + "/prescriptions", nil}, {"GET", base + "/lab", nil}, {"GET", base + "/scans", nil}, {"GET", base + "/bills", nil},
			{"GET", base + "/prescriptions/" + x.rx + "/pages/1", nil}, {"GET", base + "/lab/" + x.lab, nil}, {"GET", base + "/scans/" + x.scan, nil}, {"GET", base + "/bills/" + x.bill, nil},
			{"POST", base + "/bills/" + x.bill + "/pay", nil}, {"POST", base + "/appointments/" + x.visit + "/move", body{"startsAt": w.at(1, 12, 0)}}, {"POST", base + "/appointments/" + x.visit + "/cancel", nil}}
	}
	// Someone else's patient ID: not there, whatever comes after it.
	for _, c := range append(calls(w.stranger, theirs), calls(uuid.NewString(), own)...) {
		b.Do(c.method, c.path, c.body).Want(t, 404, "not_found")
	}
	b.Do("POST", pp+"/p/"+w.stranger+"/appointments", w.booking(w.at(2, 10, 0))).Want(t, 404, "not_found")
	// Their own patient ID with someone else's report, page, bill or visit.
	for _, c := range calls(w.rahul, theirs)[6:] {
		b.Do(c.method, c.path, c.body).Want(t, 404, "not_found")
	}
	if w.count("SELECT count(*) FROM payment_links WHERE tenant_id = $1") != 0 || w.text("SELECT status FROM appointments WHERE tenant_id = $1 AND id = $2", theirs.visit) != "booked" {
		t.Fatal("something of the stranger's changed")
	}
	// Every list holds only their own.
	for _, c := range calls(w.rahul, own) {
		r := b.Do(c.method, c.path, c.body)
		if r.Code >= 300 {
			t.Errorf("%s %s: %s", c.method, c.path, r.Raw)
		}
		for _, secret := range []string{w.stranger, theirs.lab, theirs.scan, theirs.rx, theirs.bill, theirs.visit, "Test Stranger"} {
			if strings.Contains(r.Raw, secret) {
				t.Errorf("%s shows another patient", c.path)
			}
		}
	}

	// Each realm's session is worth nothing in the other.
	w.admin.Do("GET", pp+"/auth/me", nil).Want(t, 401, "not_signed_in")
	b.Do("GET", app+"/patients/"+w.rahul, nil).Want(t, 401, "not_signed_in")
	for name, c := range b.Jar {
		as := w.Hospital(w.slug)
		as.Cookie = &httpCookie{Name: strings.Replace(name, "hms_pp_", "hms_ts_", 1), Value: c.Value}
		as.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	}
	for _, c := range []*httpCookie{w.admin.Cookie} {
		as := w.Hospital(w.slug)
		as.Cookie = &httpCookie{Name: strings.Replace(c.Name, "hms_ts_", "hms_pp_", 1), Value: c.Value}
		as.Do("GET", pp+"/auth/me", nil).Want(t, 401, "not_signed_in")
	}

	// Another hospital: the same person, the same cookie value, nothing.
	other := "q" + w.slug[1:]
	otherID := w.AddHospital(other, "Star Hospital")
	var planID string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	w.As("owner").Do("POST", console+"/tenants/"+otherID+"/plan", body{"planId": planID}).Want(t, 204, "")
	for _, c := range b.Jar {
		as := w.Hospital(other)
		as.Cookie = &httpCookie{Name: "hms_pp_" + strings.ReplaceAll(otherID, "-", ""), Value: c.Value}
		as.Do("GET", pp+"/auth/me", nil).Want(t, 401, "not_signed_in")
		as.Do("GET", pp+"/p/"+w.rahul+"/bills", nil).Want(t, 401, "not_signed_in")
	}

	// Every route but the sign-in ones needs a session.
	public := []string{"/door", "/auth/code", "/auth/verify"}
	n := 0
	for _, r := range w.Routes {
		path, ok := strings.CutPrefix(r.Path, pp)
		if !ok {
			continue
		}
		n++
		if r.Rule.Public != slices.Contains(public, path) {
			t.Errorf("%s: public %v", path, r.Rule.Public)
		}
		if !r.Rule.Public {
			w.Hospital(w.slug).Do(r.Method, r.Path, nil).Want(t, 401, "not_signed_in")
		}
	}
	if n < 20 {
		t.Fatal("portal routes are missing:", n)
	}
}

// phone2 ends the one-minute wait so the same person can sign in on another device.
func (w *world) phone2() string {
	w.noWait()
	return w.phone
}

func (w *world) noWait() {
	if keys := w.Deps.Redis.Keys(ctx, "portal:"+w.id+":wait:*").Val(); len(keys) > 0 {
		w.Deps.Redis.Del(ctx, keys...)
	}
}

// The hospital's own changes reach an open session at once.
func TestAccessFollowsThePhone(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	b := w.in(w.phone)
	wife := w.patient("Test Priya", w.phone)
	if p := list(b.Do("GET", pp+"/auth/me", nil).Want(t, 200, ""), "people"); len(p) != 2 || p[1]["id"] != wife {
		t.Fatal(p)
	}
	w.exec("UPDATE patients SET phone = $3 WHERE tenant_id = $1 AND id = $2", wife, "+91"+w.newPhone())
	b.Do("GET", pp+"/p/"+wife+"/card", nil).Want(t, 404, "not_found")
	// An approved relative goes when the number is nobody's here any more.
	b.Do("POST", pp+"/links", body{"mrn": w.mrn(w.mother), "relation": "mother"}).Want(t, 201, "")
	id := list(w.admin.Do("GET", app+"/portal/requests", nil), "requests")[0]["id"].(string)
	w.admin.Do("POST", app+"/portal/requests/"+id+"/approve", nil).Want(t, 204, "")
	b.Do("GET", pp+"/p/"+w.mother+"/card", nil).Want(t, 200, "")
	w.exec("UPDATE patients SET phone = $3 WHERE tenant_id = $1 AND id = $2", w.rahul, "+91"+w.newPhone())
	b.Do("GET", pp+"/p/"+w.mother+"/card", nil).Want(t, 401, "not_signed_in")
	b.Do("GET", pp+"/auth/me", nil).Want(t, 401, "not_signed_in")
}

func TestCodes(t *testing.T) {
	w := newWorld(t)
	b := w.Hospital(w.slug)
	if d := b.Do("GET", pp+"/door", nil).Want(t, 200, "").Body; d["canSend"] != false {
		t.Fatal(d)
	}
	b.Do("POST", pp+"/auth/code", body{"phone": w.phone}).Want(t, 409, "no_channel")
	w.whatsapp()
	if d := b.Do("GET", pp+"/door", nil).Want(t, 200, "").Body; d["canSend"] != true {
		t.Fatal(d)
	}
	for _, bad := range []any{body{"phone": ""}, body{"phone": "12345"}, body{"phone": "1234567890"}, body{"phone": w.phone, "more": 1}, body{"phone": 5}} {
		if r := b.Do("POST", pp+"/auth/code", bad); r.Code != 422 && r.Code != 400 {
			t.Error(bad, r.Raw)
		}
	}
	b.Do("POST", pp+"/auth/verify", body{"ticket": "x", "code": "12"}).Want(t, 422, "invalid_input")
	b.Do("POST", pp+"/auth/verify", body{"ticket": "x", "code": "123456"}).Want(t, 410, "code_gone")

	// A number that is nobody's gets the same reply and no message.
	known := b.Do("POST", pp+"/auth/code", body{"phone": w.phone}).Want(t, 200, "")
	nobody := b.Do("POST", pp+"/auth/code", body{"phone": "9123456780"}).Want(t, 200, "")
	if len(known.Body) != len(nobody.Body) || known.Body["wait"] != nobody.Body["wait"] || w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = 'portal_code'") != 1 {
		t.Fatal(known.Raw, nobody.Raw)
	}
	b.Do("POST", pp+"/auth/verify", body{"ticket": nobody.Body["ticket"], "code": "000000"}).Want(t, 422, "invalid")
	// Asking again at once: refused alike for both.
	b.Do("POST", pp+"/auth/code", body{"phone": w.phone}).Want(t, 429, "too_soon")
	b.Do("POST", pp+"/auth/code", body{"phone": "9123456780"}).Want(t, 429, "too_soon")

	// The code works once, with its own ticket, and five wrong tries end it.
	code := w.lastCode(w.phone)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	b.Do("POST", pp+"/auth/verify", body{"ticket": nobody.Body["ticket"], "code": code}).Want(t, 422, "invalid")
	b.Do("POST", pp+"/auth/verify", body{"ticket": known.Body["ticket"], "code": code}).Want(t, 204, "")
	b.Do("POST", pp+"/auth/verify", body{"ticket": known.Body["ticket"], "code": code}).Want(t, 410, "code_gone")
	again := func() apitest.Reply {
		w.noWait()
		return b.Do("POST", pp+"/auth/code", body{"phone": w.phone})
	}
	ticket := again().Want(t, 200, "").Body["ticket"]
	code = w.lastCode(w.phone)
	for range 4 {
		b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": wrong}).Want(t, 422, "invalid")
	}
	b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": wrong}).Want(t, 410, "code_gone")
	b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": code}).Want(t, 410, "code_gone")

	// Its time runs out.
	ticket = again().Want(t, 200, "").Body["ticket"]
	w.Ahead += 6 * time.Minute
	b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": w.lastCode(w.phone)}).Want(t, 410, "code_gone")

	// Per phone: the fourth in 15 minutes is refused, from any address.
	again().Want(t, 429, "too_many_tries")
	// Per address: many different numbers.
	var last apitest.Reply
	for i := range 40 {
		last = b.Do("POST", pp+"/auth/code", body{"phone": fmt.Sprintf("94%08d", i)})
	}
	last.Want(t, 429, "too_many_tries")
	for range 70 {
		last = b.Do("POST", pp+"/auth/verify", body{"ticket": "x", "code": "123456"})
	}
	last.Want(t, 429, "too_many_tries")

	// No code, ticket or token is stored readable.
	for _, k := range w.Deps.Redis.Keys(ctx, "portal:"+w.id+":*").Val() {
		if strings.Contains(k, w.phone) || strings.Contains(k, ticket.(string)) {
			t.Error("readable key", k)
		}
	}
}

// Two people who share a number are both signed in; leaving it idle ends a session.
func TestSessions(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	a := w.in(w.phone)
	b := w.in(w.phone2())
	a.Do("GET", pp+"/auth/me", nil).Want(t, 200, "")
	b.Do("GET", pp+"/auth/me", nil).Want(t, 200, "")
	w.Ahead += 31 * time.Minute
	a.Do("GET", pp+"/auth/me", nil).Want(t, 401, "idle_timeout")
}

func TestBooking(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	b := w.in(w.phone)
	mine := pp + "/p/" + w.rahul + "/appointments"
	if d := list(b.Do("GET", pp+"/doctors", nil).Want(t, 200, ""), "doctors"); len(d) != 1 || d[0]["feePaise"] != 50000.0 || d[0]["branches"].([]any)[0] != "Main" {
		t.Fatal(d)
	}
	day := w.monday.AddDate(0, 0, 1).Format(time.DateOnly)
	slots := pp + "/doctors/" + w.docID + "/slots?day="
	if s := list(b.Do("GET", slots+day, nil).Want(t, 200, ""), "slots"); len(s) != 16 {
		t.Fatal(len(s))
	}
	b.Do("GET", slots+"x", nil).Want(t, 422, "invalid_input")
	b.Do("GET", pp+"/doctors/"+uuid.NewString()+"/slots?day="+day, nil).Want(t, 404, "not_found")

	// The same form twice, at the same moment: one booking.
	form := w.booking(w.at(1, 10, 0))
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = b2(b).Do("POST", mine, form).Code }()
	}
	wg.Wait()
	if n := w.count("SELECT count(*) FROM appointments WHERE tenant_id = $1 AND channel = 'online'"); n != 1 || slices.Max(codes) != 201 {
		t.Fatal(n, codes)
	}
	if w.audited("appointment.booked") != 1 || w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = 'appointment_booked'") != 1 {
		t.Fatal("logged or sent more than once")
	}
	first := list(b.Do("GET", mine, nil).Want(t, 200, ""), "appointments")[0]
	if first["doctor"] != "Test Doctor Rao" || first["canChange"] != true {
		t.Fatal(first)
	}
	if s := list(b.Do("GET", slots+day, nil).Want(t, 200, ""), "slots"); len(s) != 15 {
		t.Fatal("a taken slot is offered")
	}
	// Staff see it, and who made it.
	if v := w.admin.Do("GET", app+"/appointments/"+first["id"].(string), nil); v.Code == 200 && !strings.Contains(v.Raw, "Patient portal") {
		t.Error(v.Raw)
	}

	// Refusals.
	other := w.in(strings.TrimPrefix(w.text("SELECT phone FROM patients WHERE tenant_id = $1 AND id = $2", w.stranger), "+91"))
	other.Do("POST", pp+"/p/"+w.stranger+"/appointments", w.booking(w.at(1, 10, 0))).Want(t, 409, "slot_taken")
	other.Do("POST", pp+"/p/"+w.stranger+"/appointments", form).Want(t, 409, "already_sent")
	b.Do("POST", mine, w.booking(w.at(1, 11, 0))).Want(t, 409, "already_booked")
	b.Do("POST", mine, w.booking(w.at(2, 9, 0))).Want(t, 409, "slot_unavailable")
	b.Do("POST", mine, w.booking(w.at(-3, 10, 0))).Want(t, 409, "slot_unavailable")
	b.Do("POST", mine, w.booking(w.at(70, 10, 0))).Want(t, 409, "too_far")
	for field, v := range map[string]any{"key": "x", "doctorId": "", "startsAt": "tomorrow", "notes": strings.Repeat("x", 201)} {
		bad := w.booking(w.at(2, 10, 0))
		bad[field] = v
		if r := b.Do("POST", mine, bad).Want(t, 422, "invalid_input"); r.Field(field) == "" {
			t.Error(field, r.Raw)
		}
	}
	bad := w.booking(w.at(2, 10, 0))
	bad["channel"] = "desk"
	if r := b.Do("POST", mine, bad); r.Code != 400 && r.Code != 422 {
		t.Error("an unknown field is accepted", r.Raw)
	}
	b.Do("POST", mine, w.booking(w.at(2, 10, 0))).Want(t, 201, "")
	b.Do("POST", mine, w.booking(w.at(3, 10, 0))).Want(t, 201, "")
	b.Do("POST", mine, w.booking(w.at(4, 10, 0))).Want(t, 409, "too_many_bookings")

	// Change and cancel.
	id := mine + "/" + first["id"].(string)
	b.Do("POST", id+"/move", body{"startsAt": w.at(2, 11, 0)}).Want(t, 409, "already_booked")
	b.Do("POST", id+"/move", body{"startsAt": "x"}).Want(t, 422, "invalid_input")
	b.Do("POST", id+"/move", body{"startsAt": w.at(1, 12, 30)}).Want(t, 204, "")
	b.Do("POST", id+"/move", body{"startsAt": w.at(1, 12, 30)}).Want(t, 204, "")
	if w.audited("appointment.moved") != 1 {
		t.Error("a repeated move is logged again")
	}
	b.Do("POST", id+"/cancel", nil).Want(t, 204, "")
	b.Do("POST", id+"/cancel", nil).Want(t, 409, "too_late")
	if s := list(b.Do("GET", slots+day, nil).Want(t, 200, ""), "slots"); len(s) != 16 {
		t.Fatal("cancelling didn't free the slot")
	}
	// A visit the desk has checked in, or whose time has passed, is out of their hands.
	second := w.text("SELECT id::text FROM appointments WHERE tenant_id = $1 AND status = 'booked' ORDER BY starts_at LIMIT 1")
	w.Ahead += 49*time.Hour + 30*time.Minute
	w.noWait()
	b = w.in(w.phone)
	b.Do("POST", mine+"/"+second+"/cancel", nil).Want(t, 409, "too_late")
}

// Results nobody has verified and studies nobody has signed are never shown, not even their numbers.
func TestOnlyFinishedReports(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	order, study := w.labReport(w.rahul, false), w.scan(w.rahul, false)
	b := w.in(w.phone)
	mine := pp + "/p/" + w.rahul
	l := b.Do("GET", mine+"/lab", nil).Want(t, 200, "")
	if o := list(l, "orders"); len(o) != 1 || len(o[0]["ready"].([]any)) != 0 || len(o[0]["pending"].([]any)) != 1 || strings.Contains(l.Raw, "9.1") {
		t.Fatal(l.Raw)
	}
	b.Do("GET", mine+"/lab/"+order, nil).Want(t, 404, "not_found")
	if x := list(b.Do("GET", mine+"/scans", nil).Want(t, 200, ""), "studies"); len(x) != 1 || x[0]["ready"] != false {
		t.Fatal(x)
	}
	b.Do("GET", mine+"/scans/"+study, nil).Want(t, 404, "not_found")
}

func TestFamilyRequests(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	b := w.in(w.phone)
	for field, bad := range map[string]body{"mrn": {"mrn": "12", "relation": "mother"}, "relation": {"mrn": "MRN-000001", "relation": "boss"}} {
		if r := b.Do("POST", pp+"/links", bad).Want(t, 422, "invalid_input"); r.Field(field) == "" {
			t.Error(field, r.Raw)
		}
	}
	// A number nobody has gets the reply a real one gets.
	real := b.Do("POST", pp+"/links", body{"mrn": w.mrn(w.mother), "relation": "mother"}).Want(t, 201, "")
	b.Do("POST", pp+"/links", body{"mrn": w.mrn(w.mother), "relation": "mother"}).Want(t, 409, "already_asked")
	fake := b.Do("POST", pp+"/links", body{"mrn": "ZZZ-999999", "relation": "mother"}).Want(t, 201, "")
	if len(real.Body) != len(fake.Body) {
		t.Fatal(real.Raw, fake.Raw)
	}
	reqs := app + "/portal/requests"
	fakeID, realID := fake.Body["id"].(string), real.Body["id"].(string)
	w.admin.Do("POST", reqs+"/"+fakeID+"/approve", nil).Want(t, 409, "no_patient")
	w.admin.Do("POST", reqs+"/"+fakeID+"/reject", body{"reason": " "}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", reqs+"/"+fakeID+"/reject", body{"reason": "No such MRN"}).Want(t, 204, "")
	w.admin.Do("POST", reqs+"/"+fakeID+"/approve", nil).Want(t, 409, "already_decided")
	w.admin.Do("POST", reqs+"/"+uuid.NewString()+"/approve", nil).Want(t, 404, "not_found")
	w.admin.Do("GET", reqs+"?status=all", nil).Want(t, 422, "invalid_input")
	if me := b.Do("GET", pp+"/auth/me", nil).Want(t, 200, ""); strings.Contains(me.Raw, "No such MRN") || len(me.Body["requests"].([]any)) != 2 {
		t.Fatal(me.Raw)
	}

	// Roles and hospitals.
	w.doc.Do("GET", reqs, nil).Want(t, 403, "forbidden")
	w.doc.Do("POST", reqs+"/"+realID+"/approve", nil).Want(t, 403, "forbidden")
	other := "q" + w.slug[1:]
	otherID := w.AddHospital(other, "Star Hospital")
	w.As("owner").Do("POST", console+"/tenants/"+otherID+"/plan", body{"planId": w.text("SELECT id::text FROM plans WHERE name = 'Hospital Pro' AND $1 <> ''")}).Want(t, 204, "")
	w.Admin(other).Do("POST", reqs+"/"+realID+"/approve", nil).Want(t, 404, "not_found")

	// Another person can't take it back; the one who asked can, twice.
	stranger := w.in(strings.TrimPrefix(w.text("SELECT phone FROM patients WHERE tenant_id = $1 AND id = $2", w.stranger), "+91"))
	stranger.Do("DELETE", pp+"/links/"+realID, nil).Want(t, 404, "not_found")
	b.Do("DELETE", pp+"/links/"+realID, nil).Want(t, 204, "")
	b.Do("DELETE", pp+"/links/"+realID, nil).Want(t, 204, "")
	w.admin.Do("POST", reqs+"/"+realID+"/approve", nil).Want(t, 409, "already_decided")
	// Five may wait at once.
	for i := range 5 {
		b.Do("POST", pp+"/links", body{"mrn": fmt.Sprintf("ZZZ-%06d", i), "relation": "other"}).Want(t, 201, "")
	}
	b.Do("POST", pp+"/links", body{"mrn": "ZZZ-000009", "relation": "other"}).Want(t, 409, "too_many_requests")
}

// The subscription has ended: patients still see everything, and change nothing.
func TestReadOnlyWhenEnded(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	bill := w.bill(w.rahul)
	w.exec("UPDATE subscriptions SET status = 'expired', renews_at = $2 WHERE tenant_id = $1", time.Now().AddDate(-1, 0, 0))
	w.Deps.Redis.Del(ctx, "subscription:"+w.id)
	if d := w.Hospital(w.slug).Do("GET", pp+"/door", nil).Want(t, 200, "").Body; d["readOnly"] != true {
		t.Fatal(d)
	}
	b := w.in(w.phone)
	if me := b.Do("GET", pp+"/auth/me", nil).Want(t, 200, "").Body; me["readOnly"] != true {
		t.Fatal(me)
	}
	mine := pp + "/p/" + w.rahul
	for _, p := range []string{"/card", "/appointments", "/prescriptions", "/lab", "/scans", "/bills", "/bills/" + bill} {
		b.Do("GET", mine+p, nil).Want(t, 200, "")
	}
	b.Do("POST", mine+"/appointments", w.booking(w.at(1, 10, 0))).Want(t, 403, "read_only")
	b.Do("POST", mine+"/bills/"+bill+"/pay", nil).Want(t, 403, "read_only")
	b.Do("POST", pp+"/links", body{"mrn": w.mrn(w.mother), "relation": "mother"}).Want(t, 403, "read_only")
	b.Do("POST", pp+"/auth/logout", nil).Want(t, 204, "")
}

func TestModules(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	b := w.in(w.phone)
	owner := w.As("owner")
	pause := func(m string) {
		owner.Do("POST", console+"/modules/"+m+"/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "test"}).Want(t, 204, "")
	}
	pause("lab")
	b.Do("GET", pp+"/p/"+w.rahul+"/lab", nil).Want(t, 503, "module_paused")
	b.Do("GET", pp+"/p/"+w.rahul+"/bills", nil).Want(t, 200, "")
	if me := b.Do("GET", pp+"/auth/me", nil).Want(t, 200, "").Body; me["modules"].(map[string]any)["lab"] != "paused" {
		t.Fatal(me)
	}
	pause("portal")
	b.Do("GET", pp+"/auth/me", nil).Want(t, 503, "module_paused")
	w.Hospital(w.slug).Do("GET", pp+"/door", nil).Want(t, 503, "module_paused")
}

// A changed amount closes the old page and opens one for what is left.
func TestPayAfterPartPayment(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	bill := w.bill(w.rahul)
	b := w.in(w.phone)
	pay := pp + "/p/" + w.rahul + "/bills/" + bill + "/pay"
	first := b.Do("POST", pay, nil).Want(t, 200, "").Body["url"]
	w.admin.Do("POST", app+"/bills/"+bill+"/payments", body{"key": uuid.NewString(), "method": "cash", "amountPaise": 20000, "reference": ""}).Want(t, 201, "")
	second := b.Do("POST", pay, nil).Want(t, 200, "").Body["url"]
	if first == second || w.count("SELECT count(*) FROM payment_links WHERE tenant_id = $1 AND status = 'pending' AND amount_paise = 25000") != 1 ||
		w.count("SELECT count(*) FROM payment_links WHERE tenant_id = $1 AND status = 'cancelled'") != 1 {
		t.Fatal(first, second)
	}
}

func TestLocalCodesGoToTheTestInbox(t *testing.T) {
	w := newWorld(t)
	w.Portal.LocalMail = w.Mail
	b := w.Hospital(w.slug)
	ticket := b.Do("POST", pp+"/auth/code", body{"phone": w.phone}).Want(t, 200, "").Body["ticket"]
	m := w.Mail.To(w.phone + "@portal.local")
	if len(m) != 1 {
		t.Fatal(m)
	}
	code := m[0].Text[strings.Index(m[0].Text, "is ")+3:][:6]
	b.Do("POST", pp+"/auth/verify", body{"ticket": ticket, "code": code}).Want(t, 204, "")
}
