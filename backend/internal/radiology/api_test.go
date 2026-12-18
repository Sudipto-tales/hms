package radiology_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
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
	t              *testing.T
	id, slug, main string
	admin          *apitest.Browser
	docID          string
	doc            *apitest.Browser
	desk           *apitest.Browser // books, orders at the desk, bills
	tech           *apitest.Browser // radiographer
	rad            *apitest.Browser // radiologist
	monday         time.Time
	chest          string // the X-ray service in the price list
	n              int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "x" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
	s.Ahead = time.Until(w.monday)
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true) RETURNING id::text", w.id).Scan(&w.main); err != nil {
		t.Fatal(err)
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""},
	}}).Want(t, 200, "")
	rule := w.admin.Do("GET", app+"/settings/tax", nil).Want(t, 200, "").Body["rules"].([]any)[0].(map[string]any)["id"].(string)
	w.chest = w.admin.Do("POST", app+"/settings/tariffs", body{"code": "XRCHEST", "name": "X-Ray Chest PA", "departmentId": "", "taxRuleId": rule,
		"pricePaise": 45000}).Want(t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
	w.docID, w.doc = w.doctor("Test Doctor Rao")
	w.desk = w.as(w.main, "patient:read", "appointment:read", "appointment:create", "queue:run", "invoice:create", "charge:add", "rad:order", "rad:read")
	w.tech = w.as(w.main, "patient:read", "rad:read", "rad:work")
	w.rad = w.as(w.main, "patient:read", "rad:read", "rad:work", "rad:report")
	return w
}

func (w *world) doctor(name string) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)), "qualification": "MBBS",
		"feePaise": 50000, "followupPaise": 30000, "followupDays": 7, "room": "OPD 3"}).Want(w.t, 201, "")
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

func (w *world) consultation(patient string) string {
	w.t.Helper()
	at := w.monday.Add(time.Duration(60+15*w.n) * time.Minute).Format(time.RFC3339)
	w.n++
	a := w.desk.Do("POST", app+"/appointments", body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.docID, "startsAt": at,
		"visit": "opd", "channel": "desk", "notes": "", "notify": false}).Want(w.t, 201, "").Body["id"].(string)
	w.desk.Do("POST", app+"/appointments/"+a+"/check-in", nil).Want(w.t, 200, "")
	w.desk.Do("POST", app+"/appointments/"+a+"/call", nil).Want(w.t, 200, "")
	return w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) channels() {
	w.t.Helper()
	base := console + "/tenants/" + w.id
	owner := w.As("owner")
	ch := owner.Do("POST", base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": "Main",
		"fields": body{"phone_number_id": "1234567890", "access_token": "test-token-value", "waba_id": "998877665"}}).Want(w.t, 201, "").Body["channel"].(map[string]any)["id"]
	owner.Do("PUT", base+"/routing", body{"routes": []body{{"purpose": "alert", "primary": ch}, {"purpose": "report", "primary": ch}}}).Want(w.t, 204, "")
}

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) sent(template string) int {
	return w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = $2", w.id, template)
}

func (w *world) order(patient, encounter string) body {
	return body{"key": uuid.NewString(), "patientId": patient, "encounterId": encounter, "doctorId": "", "outsideDoctor": "", "modality": "xray", "study": "Chest PA",
		"tariffId": w.chest, "contrast": false, "priority": "routine", "slotAt": w.monday.Add(7 * time.Hour).Format(time.RFC3339), "room": "", "note": ""}
}

func picture(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func list(b *apitest.Browser, t *testing.T, path, key string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, x := range b.Do("GET", app+path, nil).Want(t, 200, "").Body[key].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func sign(version int, critical bool, reason string) body {
	return body{"version": version, "findings": "Opacity in the right lower zone.", "impression": "Right lower lobe pneumonia.", "critical": critical, "reason": reason}
}

// Client demo: Dr. Rao orders a chest X-ray in Rahul's consultation; the radiographer scans and uploads
// the image; the radiologist signs a critical finding: the doctor is alerted, Rahul gets the link.
func TestStudy(t *testing.T) {
	w := newWorld(t)
	w.channels()
	rahul := w.patient("Test Rahul")
	enc := w.consultation(rahul)

	form := w.doc.Do("GET", app+"/radiology/form", nil).Want(t, 200, "").Body
	if form["billing"] != true || len(form["services"].([]any)) != 1 || len(form["doctors"].([]any)) != 1 {
		t.Fatal(form)
	}
	o := w.order(rahul, enc)
	o["contrast"] = true
	made := w.doc.Do("POST", app+"/radiology/orders", o).Want(t, 201, "").Body
	if made["number"] != "RAD-000001" {
		t.Fatal(made)
	}
	if again := w.doc.Do("POST", app+"/radiology/orders", o).Want(t, 200, "").Body; again["id"] != made["id"] {
		t.Fatal(again)
	}
	id := made["id"].(string)
	var charge string
	for _, c := range w.desk.Do("GET", app+"/billing/patients/"+rahul, nil).Want(t, 200, "").Body["charges"].([]any) {
		if m := c.(map[string]any); m["source"] == "radiology" && m["ratePaise"] == 45000.0 && m["doctor"] == "Test Doctor Rao" && m["visitId"] != nil {
			charge = m["id"].(string)
		}
	}
	if charge == "" {
		t.Fatal("no charge")
	}
	wl := list(w.tech, t, "/radiology/worklist", "orders")
	if len(wl) != 1 || wl[0]["room"] != "X-Ray room" || wl[0]["contrast"] != true || wl[0]["orderedBy"] != "Test Doctor Rao" || wl[0]["status"] != "scheduled" {
		t.Fatal(wl)
	}

	// Scan, images, then the report; each step in order.
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", picture(t)).Want(t, 409, "moved_on")
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(0, false, "")).Want(t, 409, "not_ready")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/done", nil).Want(t, 409, "moved_on")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/start", nil).Want(t, 204, "")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/start", nil).Want(t, 409, "moved_on")
	img := w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", picture(t)).Want(t, 201, "").Body["id"].(string)
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", apitest.Upload("not an image")).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/radiology/orders/"+id+"/cancel", body{"reason": "No"}).Want(t, 409, "moved_on")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/done", nil).Want(t, 204, "")
	if u := w.doc.Do("GET", app+"/radiology/images/"+img, nil).Want(t, 200, "").Body["url"].(string); u == "" {
		t.Fatal("no link")
	}

	// The radiographer can't sign; the radiologist signs a critical finding.
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/report", sign(0, true, "")).Want(t, 403, "forbidden")
	bad := sign(0, true, "")
	bad["findings"] = ""
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", bad).Want(t, 422, "invalid_input")
	r := w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(0, true, "")).Want(t, 200, "").Body
	if r["version"] != 1.0 || r["alerted"] != true || r["sent"] != true || w.sent("rad_critical") != 1 || w.sent("rad_report") != 1 {
		t.Fatal(r)
	}
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(0, true, "")).Want(t, 409, "stale")

	// An addendum needs a reason; the first version stays; no second message to the patient.
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(1, false, "")).Want(t, 422, "invalid_input")
	r = w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(1, false, "Compared with the old film")).Want(t, 200, "").Body
	if r["version"] != 2.0 || r["sent"] != false || w.sent("rad_report") != 1 {
		t.Fatal(r)
	}
	st := w.doc.Do("GET", app+"/radiology/orders/"+id, nil).Want(t, 200, "").Body
	if len(st["reports"].([]any)) != 2 || len(st["images"].([]any)) != 1 || st["order"].(map[string]any)["status"] != "reported" || st["canReport"] != false {
		t.Fatal(st)
	}

	// The critical list follows the newest version: version 2 isn't critical, so nothing waits.
	if cs := list(w.doc, t, "/radiology/critical", "criticals"); len(cs) != 0 {
		t.Fatal(cs)
	}
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(2, true, "Re-read: effusion too")).Want(t, 200, "")
	cs := list(w.doc, t, "/radiology/critical", "criticals")
	if len(cs) != 1 || w.sent("rad_critical") != 2 {
		t.Fatal(cs)
	}
	if got := strings.Join(w.doc.Bells(), ", "); got != "rad_critical /radiology, rad_ready /radiology, rad_critical /radiology" {
		t.Fatal(got)
	}
	rep := cs[0]["reportId"].(string)
	w.tech.Do("POST", app+"/radiology/reports/"+rep+"/ack", nil).Want(t, 403, "forbidden")
	w.doc.Do("POST", app+"/radiology/reports/"+rep+"/ack", nil).Want(t, 204, "")
	w.doc.Do("POST", app+"/radiology/reports/"+rep+"/ack", nil).Want(t, 204, "")
	if cs := list(w.doc, t, "/radiology/critical", "criticals"); len(cs) != 0 {
		t.Fatal(cs)
	}

	// The printable report and the patient's link: text only, the newest version.
	sh := w.doc.Do("GET", app+"/radiology/orders/"+id+"/report", nil).Want(t, 200, "").Body
	link, _ := sh["link"].(string)
	if sh["versions"] != 3.0 || sh["images"] != 1.0 || !strings.Contains(link, "/imaging#") || sh["report"].(map[string]any)["reason"] != "Re-read: effusion too" {
		t.Fatal(sh)
	}
	token := link[strings.Index(link, "#")+1:]
	patient := w.Hospital(w.slug)
	pub := patient.Do("POST", app+"/radiology/report", body{"token": token}).Want(t, 200, "")
	if pub.Body["report"].(map[string]any)["version"] != 3.0 || pub.Head.Get("Cache-Control") != "no-store" || strings.Contains(pub.Raw, "uploadedBy") {
		t.Fatal(pub.Raw)
	}
	patient.Do("POST", app+"/radiology/report", body{"token": token + "x"}).Want(t, 404, "not_found")
	patient.Do("POST", app+"/lab/report", body{"token": token}).Want(t, 404, "not_found") // a radiology link opens no lab report
	clock := w.Rad.Now
	w.Rad.Now = func() time.Time { return clock().AddDate(0, 0, 30).Add(time.Hour) }
	patient.Do("POST", app+"/radiology/report", body{"token": token}).Want(t, 404, "not_found")
	w.Rad.Now = clock

	// Signed reports, images and the order's details never change, even through SQL.
	for _, sql := range []string{
		"UPDATE rad_reports SET findings = 'x' WHERE order_id = $1",
		"DELETE FROM rad_reports WHERE order_id = $1",
		"DELETE FROM rad_images WHERE order_id = $1",
		"UPDATE rad_orders SET study = 'Skull' WHERE id = $1",
		"UPDATE rad_orders SET status = 'scanning' WHERE id = $1",
		"DELETE FROM rad_orders WHERE id = $1",
	} {
		if _, err := w.Deps.DB.Exec(ctx, sql, id); err == nil {
			t.Fatal(sql)
		}
	}
}

func TestCancelAndDesk(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Asha")
	o := w.order(p, "")
	o["outsideDoctor"], o["modality"], o["study"], o["room"] = "Dr Outside Sen", "usg", "Whole abdomen", "USG 2"
	id := w.desk.Do("POST", app+"/radiology/orders", o).Want(t, 201, "").Body["id"].(string)
	got := list(w.desk, t, "/radiology/orders?patient="+p, "orders")
	if len(got) != 1 || got[0]["orderedBy"] != "Dr Outside Sen" || got[0]["outside"] != true || got[0]["room"] != "USG 2" {
		t.Fatal(got)
	}
	w.desk.Do("POST", app+"/radiology/orders/"+id+"/cancel", body{"reason": ""}).Want(t, 422, "invalid_input")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/cancel", body{"reason": "x"}).Want(t, 403, "forbidden")
	w.desk.Do("POST", app+"/radiology/orders/"+id+"/cancel", body{"reason": "Patient left"}).Want(t, 204, "")
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/start", nil).Want(t, 409, "moved_on")
	for _, c := range w.desk.Do("GET", app+"/billing/patients/"+p, nil).Want(t, 200, "").Body["charges"].([]any) {
		if m := c.(map[string]any); m["source"] == "radiology" && m["status"] != "cancelled" {
			t.Fatal(m)
		}
	}
	// A billed study is cancelled from Billing.
	id2 := w.desk.Do("POST", app+"/radiology/orders", w.order(p, "")).Want(t, 201, "").Body["id"].(string)
	var ch string
	for _, c := range w.desk.Do("GET", app+"/billing/patients/"+p, nil).Want(t, 200, "").Body["charges"].([]any) {
		if m := c.(map[string]any); m["source"] == "radiology" && m["status"] == "unbilled" {
			ch = m["id"].(string)
		}
	}
	w.desk.Do("POST", app+"/bills", body{"key": uuid.NewString(), "patientId": p, "charges": []body{{"id": ch, "discountPaise": 0}}, "discountNote": "",
		"template": "modern", "choices": body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true,
			"group": "detail", "logo": true, "signature": true, "words": true, "footer": true, "diagnosis": false}}).Want(t, 201, "")
	w.desk.Do("POST", app+"/radiology/orders/"+id2+"/cancel", body{"reason": "Wrong study"}).Want(t, 409, "already_billed")
}

func TestRefusals(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Rahul")
	enc := w.consultation(p)
	w.tech.Do("POST", app+"/radiology/orders", w.order(p, "")).Want(t, 403, "forbidden")
	w.as(w.main, "patient:read").Do("GET", app+"/radiology/worklist", nil).Want(t, 403, "forbidden")
	w.doc.Do("POST", app+"/radiology/orders", w.order(w.patient("Test Other"), enc)).Want(t, 409, "wrong_encounter")
	w.desk.Do("POST", app+"/radiology/orders", w.order(uuid.NewString(), "")).Want(t, 404, "not_found")
	for _, f := range []func(body){
		func(b body) { b["modality"] = "pet" },
		func(b body) { b["study"] = "" },
		func(b body) { b["study"] = strings.Repeat("x", 81) },
		func(b body) { b["priority"] = "stat" },
		func(b body) { b["slotAt"] = "tomorrow" },
		func(b body) { b["slotAt"] = time.Now().AddDate(0, 0, 200).Format(time.RFC3339) },
		func(b body) { b["slotAt"] = time.Now().AddDate(0, 0, -5).Format(time.RFC3339) },
		func(b body) { b["tariffId"] = "" },
		func(b body) { b["tariffId"] = "nope" },
		func(b body) { b["key"] = "" },
		func(b body) { b["doctorId"], b["outsideDoctor"] = w.docID, "Dr X" },
	} {
		o := w.order(p, "")
		f(o)
		w.desk.Do("POST", app+"/radiology/orders", o).Want(t, 422, "invalid_input")
	}
	o := w.order(p, "")
	o["doctorId"] = uuid.NewString()
	w.desk.Do("POST", app+"/radiology/orders", o).Want(t, 404, "not_found")
	o = w.order(p, "")
	o["tariffId"] = uuid.NewString()
	w.desk.Do("POST", app+"/radiology/orders", o).Want(t, 422, "invalid_input")
	w.desk.Do("GET", app+"/radiology/orders", nil).Want(t, 422, "invalid_input")
	w.tech.Do("POST", app+"/radiology/orders/nope/start", nil).Want(t, 404, "not_found")
	w.doc.Do("GET", app+"/radiology/images/"+uuid.NewString(), nil).Want(t, 404, "not_found")

	// Twelve images at most.
	id := w.desk.Do("POST", app+"/radiology/orders", w.order(p, "")).Want(t, 201, "").Body["id"].(string)
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/start", nil).Want(t, 204, "")
	for range 12 {
		w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", picture(t)).Want(t, 201, "")
	}
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", picture(t)).Want(t, 409, "too_many")
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Rahul")
	id := w.desk.Do("POST", app+"/radiology/orders", w.order(p, "")).Want(t, 201, "").Body["id"].(string)
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/start", nil).Want(t, 204, "")
	img := w.tech.Do("POST", app+"/radiology/orders/"+id+"/images", picture(t)).Want(t, 201, "").Body["id"].(string)
	w.tech.Do("POST", app+"/radiology/orders/"+id+"/done", nil).Want(t, 204, "")
	w.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(0, false, "")).Want(t, 200, "")
	link := w.desk.Do("GET", app+"/radiology/orders/"+id+"/report", nil).Want(t, 200, "").Body["link"].(string)
	token := link[strings.Index(link, "#")+1:]

	o := newWorld(t)
	if got := list(o.tech, t, "/radiology/worklist", "orders"); len(got) != 0 {
		t.Fatal(got)
	}
	o.doc.Do("GET", app+"/radiology/orders/"+id, nil).Want(t, 404, "not_found")
	o.doc.Do("GET", app+"/radiology/images/"+img, nil).Want(t, 404, "not_found")
	o.rad.Do("POST", app+"/radiology/orders/"+id+"/report", sign(1, false, "x")).Want(t, 404, "not_found")
	o.desk.Do("POST", app+"/radiology/orders", o.order(p, "")).Want(t, 404, "not_found")
	o.Hospital(o.slug).Do("POST", app+"/radiology/report", body{"token": token}).Want(t, 404, "not_found")

	var far string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'Far') RETURNING id::text", w.id).Scan(&far); err != nil {
		t.Fatal(err)
	}
	away := w.as(far, "patient:read", "rad:read", "rad:work", "rad:report", "rad:order")
	if got := list(away, t, "/radiology/worklist", "orders"); len(got) != 0 {
		t.Fatal(got)
	}
	away.Do("GET", app+"/radiology/orders/"+id, nil).Want(t, 404, "not_found")
	away.Do("GET", app+"/radiology/images/"+img, nil).Want(t, 404, "not_found")
	if got := list(away, t, "/radiology/orders?patient="+p, "orders"); len(got) != 0 {
		t.Fatal(got)
	}
}
