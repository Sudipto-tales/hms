package prescriptions_test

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
	t        *testing.T
	id, slug string
	main     string
	admin    *apitest.Browser
	docID    string
	doc      *apitest.Browser
	desk     *apitest.Browser // front desk: uploads paper prescriptions
	monday   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "r" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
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
	w.docID, w.doc = w.doctor("Test Doctor Rao")
	w.desk = w.as(w.main, "patient:read", "appointment:read", "appointment:create", "queue:run", "prescription:read", "prescription:upload")
	return w
}

func (w *world) doctor(name string) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)), "qualification": "MBBS, MD",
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

func (w *world) patient(name, allergies string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("96%08d", phones.Add(1)),
		"sex": "M", "allergies": allergies, "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) item(code, name string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/items", body{"key": uuid.NewString(), "code": code, "name": name, "kind": "medicine", "generic": "Paracetamol",
		"strength": "650 mg", "form": "Tablet", "hsn": "30049099", "gstBp": 500, "schedule": "otc", "baseUnit": "tablet", "batchTracked": true, "chargeable": true,
		"units": []body{}}).Want(w.t, 201, "").Body["id"].(string)
}

// consultation books, checks in and calls the patient, and opens the doctor's consultation.
func (w *world) consultation(patient string, n int) string {
	w.t.Helper()
	at := w.monday.Add(time.Duration(60+15*n) * time.Minute).Format(time.RFC3339)
	a := w.desk.Do("POST", app+"/appointments", body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.docID, "startsAt": at,
		"visit": "opd", "channel": "desk", "notes": "", "notify": false}).Want(w.t, 201, "").Body["id"].(string)
	w.desk.Do("POST", app+"/appointments/"+a+"/check-in", nil).Want(w.t, 200, "")
	w.desk.Do("POST", app+"/appointments/"+a+"/call", nil).Want(w.t, 200, "")
	return w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(w.t, 201, "").Body["id"].(string)
}

func rx(patient, encounter string, lines ...body) body {
	return body{"key": uuid.NewString(), "patientId": patient, "encounterId": encounter, "diagnosis": "Viral fever (A99)", "advice": "Rest, fluids", "lines": lines}
}

func line(item, drug string) body {
	return body{"itemId": item, "drug": drug, "frequency": "1-0-1", "duration": "5 days", "note": "After food"}
}

func picture(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Client demo: Dr. Rao prescribes for Rahul from the item list during his consultation.
func TestTypedPrescription(t *testing.T) {
	w := newWorld(t)
	rahul := w.patient("Test Rahul", "Penicillin")
	enc := w.consultation(rahul, 0)
	dolo := w.item("DOLO650", "Dolo")

	found := w.doc.Do("GET", app+"/prescriptions/drugs?q=parac", nil).Want(t, 200, "").Body
	if found["available"] != true || len(found["drugs"].([]any)) != 1 || found["drugs"].([]any)[0].(map[string]any)["id"] != dolo {
		t.Fatal(found)
	}
	b := rx(rahul, enc, line(dolo, "typed name is replaced"), line("", "Pantoprazole 40 mg"))
	id := w.doc.Do("POST", app+"/prescriptions", b).Want(t, 201, "").Body["id"].(string)
	// A resend issues nothing new.
	if again := w.doc.Do("POST", app+"/prescriptions", b).Want(t, 200, "").Body["id"]; again != id {
		t.Fatal(again)
	}
	got := w.doc.Do("GET", app+"/prescriptions/"+id, nil).Want(t, 200, "").Body
	lines := got["lines"].([]any)
	if got["number"] != "RX-000001" || got["kind"] != "typed" || got["doctor"] != "Test Doctor Rao" || got["doctorQualification"] != "MBBS, MD" ||
		len(lines) != 2 || lines[0].(map[string]any)["drug"] != "Dolo 650 mg" || lines[1].(map[string]any)["itemId"] != "" || got["encounterId"] != enc {
		t.Fatal(got)
	}
	if got["patient"].(map[string]any)["allergies"] != "Penicillin" {
		t.Fatal(got["patient"])
	}
	second := w.doc.Do("POST", app+"/prescriptions", rx(rahul, "", line("", "ORS sachet"))).Want(t, 201, "").Body["id"].(string)
	if n := w.doc.Do("GET", app+"/prescriptions/"+second, nil).Want(t, 200, "").Body["number"]; n != "RX-000002" {
		t.Fatal(n)
	}

	if l := w.doc.Do("GET", app+"/prescriptions?mine=1", nil).Want(t, 200, "").Body["prescriptions"].([]any); len(l) != 2 {
		t.Fatal(l)
	}
	if l := w.desk.Do("GET", app+"/prescriptions?patient="+rahul, nil).Want(t, 200, "").Body["prescriptions"].([]any); len(l) != 2 {
		t.Fatal(l)
	}
	var viewed int
	var leaked bool
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FILTER (WHERE action = 'prescription.viewed'), bool_or(details::text ILIKE '%pantoprazole%' OR details::text ILIKE '%fever%') FROM tenant_audit_log WHERE tenant_id = $1 AND action LIKE 'prescription.%'", w.id).Scan(&viewed, &leaked); err != nil {
		t.Fatal(err)
	}
	if viewed != 2 || leaked {
		t.Fatal(viewed, leaked)
	}

	// Inventory paused: no list, but the doctor still prescribes in free text.
	w.As("owner").Do("POST", console+"/modules/inventory/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "test"}).Want(t, 204, "")
	if d := w.doc.Do("GET", app+"/prescriptions/drugs?q=dolo", nil).Want(t, 200, "").Body; d["available"] != false {
		t.Fatal(d)
	}
	w.doc.Do("POST", app+"/prescriptions", rx(rahul, "", line("", "Dolo 650"))).Want(t, 201, "")
}

func TestPaperPrescription(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Paper", "")
	page := func(b *apitest.Browser) string {
		return b.Do("POST", app+"/prescriptions/pages", picture(t)).Want(t, 201, "").Body["id"].(string)
	}
	p1, p2 := page(w.desk), page(w.desk)
	scan := body{"key": uuid.NewString(), "patientId": p, "doctorId": w.docID, "outsideDoctor": "", "diagnosis": "", "pages": []string{p1, p2}}
	id := w.desk.Do("POST", app+"/prescriptions/scans", scan).Want(t, 201, "").Body["id"].(string)
	w.desk.Do("POST", app+"/prescriptions/scans", scan).Want(t, 200, "")
	got := w.desk.Do("GET", app+"/prescriptions/"+id, nil).Want(t, 200, "").Body
	if got["kind"] != "scan" || got["pages"] != 2.0 || got["doctor"] != "Test Doctor Rao" {
		t.Fatal(got)
	}
	if u := w.desk.Do("GET", app+"/prescriptions/"+id+"/pages/2", nil).Want(t, 200, "").Body["url"].(string); u == "" {
		t.Fatal(u)
	}
	w.desk.Do("GET", app+"/prescriptions/"+id+"/pages/3", nil).Want(t, 404, "not_found")

	// A page already used, or another person's page, can't be attached.
	again := body{"key": uuid.NewString(), "patientId": p, "doctorId": "", "outsideDoctor": "Dr. S. Mukherjee", "diagnosis": "Fever", "pages": []string{p1}}
	w.desk.Do("POST", app+"/prescriptions/scans", again).Want(t, 422, "invalid_input")
	nurse := w.as(w.main, "prescription:upload", "prescription:read")
	again["pages"] = []string{page(nurse)}
	w.desk.Do("POST", app+"/prescriptions/scans", again).Want(t, 422, "invalid_input")
	again["pages"] = []string{page(w.desk)}
	out := w.desk.Do("POST", app+"/prescriptions/scans", again).Want(t, 201, "").Body["id"].(string)
	if d := w.desk.Do("GET", app+"/prescriptions/"+out, nil).Want(t, 200, "").Body; d["outside"] != true || d["doctor"] != "Dr. S. Mukherjee" {
		t.Fatal(d)
	}

	// Bad input.
	w.desk.Do("POST", app+"/prescriptions/pages", apitest.Upload("not a file")).Want(t, 422, "invalid_input")
	for _, b := range []body{
		{"key": uuid.NewString(), "patientId": p, "doctorId": "", "outsideDoctor": "", "diagnosis": "", "pages": []string{page(w.desk)}},
		{"key": uuid.NewString(), "patientId": p, "doctorId": w.docID, "outsideDoctor": "Dr X", "diagnosis": "", "pages": []string{page(w.desk)}},
		{"key": uuid.NewString(), "patientId": p, "doctorId": w.docID, "outsideDoctor": "", "diagnosis": "", "pages": []string{}},
		{"key": "x", "patientId": "y", "doctorId": w.docID, "outsideDoctor": "", "diagnosis": "", "pages": []string{"z"}},
	} {
		w.desk.Do("POST", app+"/prescriptions/scans", b).Want(t, 422, "invalid_input")
	}
	w.desk.Do("POST", app+"/prescriptions/scans", body{"key": uuid.NewString(), "patientId": p, "doctorId": uuid.NewString(), "outsideDoctor": "",
		"diagnosis": "", "pages": []string{page(w.desk)}}).Want(t, 404, "not_found")
}

func TestRefusals(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Refused", "")
	other := w.patient("Test Other", "")
	enc := w.consultation(other, 0)

	// The front desk can't write; a role with prescription:write that isn't a doctor can't sign.
	w.desk.Do("POST", app+"/prescriptions", rx(p, "", line("", "ORS"))).Want(t, 403, "forbidden")
	clerk := w.as(w.main, "prescription:write", "prescription:read")
	clerk.Do("POST", app+"/prescriptions", rx(p, "", line("", "ORS"))).Want(t, 403, "not_a_doctor")
	noRead := w.as(w.main, "patient:read")
	noRead.Do("GET", app+"/prescriptions", nil).Want(t, 403, "forbidden")

	w.doc.Do("POST", app+"/prescriptions", rx(p, enc, line("", "ORS"))).Want(t, 409, "wrong_encounter")
	w.doc.Do("POST", app+"/prescriptions", rx(uuid.NewString(), "", line("", "ORS"))).Want(t, 404, "not_found")
	w.doc.Do("POST", app+"/prescriptions", rx(p, "")).Want(t, 422, "invalid_input")
	w.doc.Do("POST", app+"/prescriptions", rx(p, "", line("nope", "ORS"))).Want(t, 422, "invalid_input")
	w.doc.Do("POST", app+"/prescriptions", rx(p, "", line(uuid.NewString(), "ORS"))).Want(t, 422, "invalid_input")
	w.doc.Do("POST", app+"/prescriptions", rx(p, "", line("", ""))).Want(t, 422, "invalid_input")
	many := make([]body, 31)
	for i := range many {
		many[i] = line("", "ORS")
	}
	w.doc.Do("POST", app+"/prescriptions", rx(p, "", many...)).Want(t, 422, "invalid_input")
	b := rx(p, "", line("", "ORS"))
	b["diagnosis"] = ""
	w.doc.Do("POST", app+"/prescriptions", b).Want(t, 422, "invalid_input")
	w.doc.Do("GET", app+"/prescriptions/nope", nil).Want(t, 404, "not_found")
}

// Done when: an issued prescription can't change, at the database level too.
func TestIssuedIsFrozen(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Frozen", "")
	id := w.doc.Do("POST", app+"/prescriptions", rx(p, "", line("", "ORS"))).Want(t, 201, "").Body["id"].(string)
	tx, err := testenv.Owner(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", w.id); err != nil {
		t.Fatal(err)
	}
	try := func(sql string, ok bool) {
		t.Helper()
		if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
		_, err := tx.Exec(ctx, sql, id)
		if ok != (err == nil) {
			t.Errorf("%s: %v", sql, err)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
	try("UPDATE prescriptions SET diagnosis = 'changed' WHERE id = $1", false)
	try("UPDATE prescriptions SET status = 'sent', diagnosis = 'changed' WHERE id = $1", false)
	try("DELETE FROM prescriptions WHERE id = $1", false)
	try("UPDATE medication_orders SET drug = 'changed' WHERE prescription_id = $1", false)
	try("DELETE FROM medication_orders WHERE prescription_id = $1", false)
	try("UPDATE prescriptions SET status = 'sent' WHERE id = $1", true)
	if _, err := tx.Exec(ctx, "UPDATE prescriptions SET status = 'dispensed' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	try("UPDATE prescriptions SET status = 'issued' WHERE id = $1", false)
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Ours", "")
	id := w.doc.Do("POST", app+"/prescriptions", rx(p, "", line("", "ORS"))).Want(t, 201, "").Body["id"].(string)
	pg := w.desk.Do("POST", app+"/prescriptions/pages", picture(t)).Want(t, 201, "").Body["id"].(string)

	other := newWorld(t)
	other.doc.Do("GET", app+"/prescriptions/"+id, nil).Want(t, 404, "not_found")
	other.doc.Do("POST", app+"/prescriptions", rx(p, "", line("", "ORS"))).Want(t, 404, "not_found")
	theirs := other.patient("Test Theirs", "")
	other.desk.Do("POST", app+"/prescriptions/scans", body{"key": uuid.NewString(), "patientId": theirs, "doctorId": other.docID, "outsideDoctor": "",
		"diagnosis": "", "pages": []string{pg}}).Want(t, 422, "invalid_input")
	if l := other.doc.Do("GET", app+"/prescriptions?patient="+p, nil).Want(t, 200, "").Body["prescriptions"].([]any); len(l) != 0 {
		t.Fatal(l)
	}

	var north string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'North') RETURNING id::text", w.id).Scan(&north); err != nil {
		t.Fatal(err)
	}
	far := w.as(north, "prescription:read")
	far.Do("GET", app+"/prescriptions/"+id, nil).Want(t, 404, "not_found")
	if l := far.Do("GET", app+"/prescriptions?patient="+p, nil).Want(t, 200, "").Body["prescriptions"].([]any); len(l) != 0 {
		t.Fatal(l)
	}
}
