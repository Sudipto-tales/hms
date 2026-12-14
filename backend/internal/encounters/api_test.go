package encounters_test

import (
	"context"
	"fmt"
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
	doc      *apitest.Browser // the doctor, signed in
	desk     *apitest.Browser // books and runs the queue
	monday   time.Time
}

// newWorld: a Monday 09:00 in India; Dr. Rao sees patients 10:00–14:00 at Main.
func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "e" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)}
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
	w.desk = w.as(w.main, "patient:read", "appointment:read", "appointment:create", "queue:run")
	return w
}

// doctor adds a doctor with hours at Main and signs them in with the Doctor role.
func (w *world) doctor(name string) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)),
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

// as signs in a staff member holding a role with perms at branch.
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
		"sex": "M", "allergies": "Penicillin", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

// visit books the patient at 10:00 + 15×n today (the clock is 09:00), checks them in and calls them to doctor.
func (w *world) visit(patient string, n int, call bool) string {
	w.t.Helper()
	at := w.monday.Add(time.Duration(60+15*n) * time.Minute).Format(time.RFC3339)
	a := w.desk.Do("POST", app+"/appointments", body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.docID, "startsAt": at,
		"visit": "opd", "channel": "desk", "notes": "", "notify": false}).Want(w.t, 201, "").Body["id"].(string)
	w.desk.Do("POST", app+"/appointments/"+a+"/check-in", nil).Want(w.t, 200, "")
	if call {
		w.desk.Do("POST", app+"/appointments/"+a+"/call", nil).Want(w.t, 200, "")
	}
	return a
}

func draft(rev float64, dx ...string) body {
	var ds []body
	for _, c := range dx {
		ds = append(ds, body{"code": c, "kind": "provisional"})
	}
	return body{"rev": rev, "vitals": body{"bp": "150/95", "pulse": "82", "temp": "98.6", "spo2": "97", "weight": "72.5"},
		"notes": body{"complaint": "Headache for 3 days", "history": "Known hypertensive", "exam": "Alert", "plan": "Review in 7 days"}, "diagnoses": ds}
}

// Client demo: Dr. Rao opens Rahul from the queue, records vitals and notes, diagnoses I10, signs;
// then adds an addendum, and the history shows both versions.
func TestConsultation(t *testing.T) {
	w := newWorld(t)
	rahul := w.patient("Test Rahul")
	a := w.visit(rahul, 0, true)

	today := w.doc.Do("GET", app+"/encounters/today?mine=1", nil).Want(t, 200, "").Body
	if v := today["visits"].([]any); len(v) != 1 || v[0].(map[string]any)["encounter"] != nil || today["canWrite"] != true {
		t.Fatal(today)
	}
	id := w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 201, "").Body["id"].(string)
	// Opening again gives the same consultation.
	if again := w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 200, "").Body["id"]; again != id {
		t.Fatal(again)
	}

	codes := w.doc.Do("GET", app+"/icd10?q=hypertension", nil).Want(t, 200, "").Body["codes"].([]any)
	if len(codes) == 0 || codes[0].(map[string]any)["code"] != "I10" {
		t.Fatal(codes)
	}
	if c := w.doc.Do("GET", app+"/icd10?q=i10", nil).Want(t, 200, "").Body["codes"].([]any); c[0].(map[string]any)["code"] != "I10" {
		t.Fatal(c)
	}

	e := w.doc.Do("GET", app+"/encounters/"+id, nil).Want(t, 200, "").Body
	if e["status"] != "open" || e["canEdit"] != true || e["patient"].(map[string]any)["allergies"] != "Penicillin" {
		t.Fatal(e)
	}
	rev := w.doc.Do("PUT", app+"/encounters/"+id, draft(e["rev"].(float64), "I10")).Want(t, 200, "").Body["rev"].(float64)
	e = w.doc.Do("GET", app+"/encounters/"+id, nil).Want(t, 200, "").Body
	v := e["vitals"].(map[string]any)
	if v["bp"] != "150/95" || v["temp"] != "98.6" || v["weight"] != "72.5" || e["diagnoses"].([]any)[0].(map[string]any)["title"] != "Essential (primary) hypertension" {
		t.Fatal(e)
	}
	// A save from an older screen is refused.
	w.doc.Do("PUT", app+"/encounters/"+id, draft(rev-1, "I10")).Want(t, 409, "stale")
	// Signing needs a diagnosis.
	w.doc.Do("POST", app+"/encounters/"+id+"/sign", draft(rev)).Want(t, 409, "no_diagnosis")
	w.doc.Do("POST", app+"/encounters/"+id+"/sign", draft(rev, "I10", "R51")).Want(t, 200, "")

	// The visit is complete now.
	if s := w.desk.Do("GET", app+"/appointments/"+a, nil).Want(t, 200, "").Body["appointment"].(map[string]any)["status"]; s != "completed" {
		t.Fatal(s)
	}
	// Signed: no edit, no second sign, by any route.
	w.doc.Do("PUT", app+"/encounters/"+id, draft(rev+1, "I10")).Want(t, 409, "signed")
	w.doc.Do("POST", app+"/encounters/"+id+"/sign", draft(rev+1, "I10")).Want(t, 409, "signed")

	key := uuid.NewString()
	w.doc.Do("POST", app+"/encounters/"+id+"/addenda", body{"key": key, "body": "Lab results reviewed, dose adjusted"}).Want(t, 201, "")
	// A resend adds nothing.
	w.doc.Do("POST", app+"/encounters/"+id+"/addenda", body{"key": key, "body": "Lab results reviewed, dose adjusted"}).Want(t, 200, "")
	e = w.doc.Do("GET", app+"/encounters/"+id, nil).Want(t, 200, "").Body
	if e["version"] != 2.0 || len(e["addenda"].([]any)) != 1 || e["signedBy"] != "Test Doctor Rao" || e["canEdit"] != false || e["canAddendum"] != true ||
		len(e["diagnoses"].([]any)) != 2 {
		t.Fatal(e)
	}
	if e["notes"].(map[string]any)["complaint"] != "Headache for 3 days" {
		t.Fatal(e["notes"])
	}

	// Every open is audited; the log holds no clinical words.
	var opens int
	var leaked bool
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FILTER (WHERE action = 'encounter.viewed'), bool_or(details::text ILIKE '%headache%') FROM tenant_audit_log WHERE tenant_id = $1 AND action LIKE 'encounter.%'", w.id).Scan(&opens, &leaked); err != nil {
		t.Fatal(err)
	}
	if opens != 3 || leaked {
		t.Fatal(opens, leaked)
	}

	// The next visit shows this one in its history; the patient's list has both.
	b := w.visit(rahul, 1, true)
	id2 := w.doc.Do("POST", app+"/encounters", body{"appointmentId": b}).Want(t, 201, "").Body["id"].(string)
	past := w.doc.Do("GET", app+"/encounters/"+id2, nil).Want(t, 200, "").Body["past"].([]any)
	if len(past) != 1 || past[0].(map[string]any)["id"] != id || past[0].(map[string]any)["status"] != "signed" {
		t.Fatal(past)
	}
	if l := w.doc.Do("GET", app+"/encounters?patient="+rahul, nil).Want(t, 200, "").Body["encounters"].([]any); len(l) != 2 {
		t.Fatal(l)
	}
}

// Done when: signed records can't be edited, tested at the database level too.
func TestSignedIsFrozenInTheDatabase(t *testing.T) {
	w := newWorld(t)
	a := w.visit(w.patient("Test Frozen"), 0, true)
	id := w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 201, "").Body["id"].(string)
	w.doc.Do("POST", app+"/encounters/"+id+"/addenda", body{"key": uuid.NewString(), "body": "Too early"}).Want(t, 409, "not_signed")
	w.doc.Do("POST", app+"/encounters/"+id+"/sign", draft(1, "I10")).Want(t, 200, "")
	w.doc.Do("POST", app+"/encounters/"+id+"/addenda", body{"key": uuid.NewString(), "body": "Addendum"}).Want(t, 201, "")

	// The database owner, not the app: even it can't change a signed record.
	tx, err := testenv.Owner(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", w.id); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"UPDATE encounters SET complaint = 'changed' WHERE id = $1",
		"UPDATE encounters SET status = 'open', signed_at = NULL, signed_by = NULL WHERE id = $1",
		"DELETE FROM encounter_diagnoses WHERE encounter_id = $1",
		"INSERT INTO encounter_diagnoses (tenant_id, encounter_id, code, kind, position) VALUES (current_tenant_id(), $1, 'R51', 'final', 5)",
		"UPDATE encounter_addenda SET body = 'changed' WHERE encounter_id = $1",
	} {
		if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, id); err == nil || !strings.Contains(err.Error(), "insert-only") && !strings.Contains(err.Error(), "cannot change") {
			t.Errorf("%s: %v", sql, err)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{"DELETE FROM encounters WHERE id = $1", "DELETE FROM encounter_addenda WHERE encounter_id = $1"} {
		if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, id); err == nil {
			t.Errorf("%s was allowed", sql)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT s"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRefusals(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Refused")
	waiting := w.visit(p, 0, false)
	w.doc.Do("POST", app+"/encounters", body{"appointmentId": waiting}).Want(t, 409, "not_called")
	a := w.visit(w.patient("Test Called"), 1, true)

	// Another doctor can't open or write it.
	_, other := w.doctor("Test Doctor Sen")
	other.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 403, "not_your_patient")
	id := w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 201, "").Body["id"].(string)
	other.Do("GET", app+"/encounters/"+id, nil).Want(t, 200, "") // the Doctor role reads records
	other.Do("PUT", app+"/encounters/"+id, draft(1, "I10")).Want(t, 403, "not_your_patient")
	other.Do("POST", app+"/encounters/"+id+"/sign", draft(1, "I10")).Want(t, 403, "not_your_patient")

	// Wrong role: the desk can't read or write consultations.
	w.desk.Do("GET", app+"/encounters/"+id, nil).Want(t, 403, "forbidden")
	w.desk.Do("GET", app+"/encounters/today", nil).Want(t, 403, "forbidden")
	w.desk.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 403, "forbidden")
	nurse := w.as(w.main, "encounter:read")
	nurse.Do("GET", app+"/encounters/"+id, nil).Want(t, 200, "")
	nurse.Do("PUT", app+"/encounters/"+id, draft(1)).Want(t, 403, "forbidden")

	// Bad input.
	bad := draft(1, "ZZZ.9")
	w.doc.Do("PUT", app+"/encounters/"+id, bad).Want(t, 422, "invalid_input")
	for _, v := range []body{{"bp": "80/120"}, {"bp": "high"}, {"pulse": "7"}, {"temp": "120"}, {"spo2": "101"}, {"weight": "-1"}, {"pulse": "72.5"}} {
		d := draft(1, "I10")
		d["vitals"] = v
		if r := w.doc.Do("PUT", app+"/encounters/"+id, d).Want(t, 422, "invalid_input"); len(r.Body["error"].(map[string]any)["fields"].(map[string]any)) != 1 {
			t.Error(v, r.Raw)
		}
	}
	d := draft(1, "I10", "I10")
	w.doc.Do("PUT", app+"/encounters/"+id, d).Want(t, 422, "invalid_input")
	d = draft(1)
	d["notes"].(body)["plan"] = strings.Repeat("x", 4001)
	w.doc.Do("PUT", app+"/encounters/"+id, d).Want(t, 422, "invalid_input")
	w.doc.Do("PUT", app+"/encounters/"+id, body{"rev": 1, "extra": true}).Want(t, 422, "invalid_input")
	w.doc.Do("POST", app+"/encounters", body{"appointmentId": "nope"}).Want(t, 422, "invalid_input")
	w.doc.Do("GET", app+"/encounters/nope", nil).Want(t, 404, "not_found")
	w.doc.Do("POST", app+"/encounters/"+id+"/addenda", body{"key": "x", "body": ""}).Want(t, 422, "invalid_input")

	// Double submit: two saves with the same rev, one wins.
	w.doc.Do("PUT", app+"/encounters/"+id, draft(1, "I10")).Want(t, 200, "")
	w.doc.Do("PUT", app+"/encounters/"+id, draft(1, "I10")).Want(t, 409, "stale")

	// Module paused for this hospital: refused, records kept.
	w.As("owner").Do("POST", console+"/modules/emr/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "test"}).Want(t, 204, "")
	w.doc.Do("GET", app+"/encounters/"+id, nil).Want(t, 503, "module_paused")
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	a := w.visit(w.patient("Test Ours"), 0, true)
	id := w.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 201, "").Body["id"].(string)

	other := newWorld(t)
	other.doc.Do("GET", app+"/encounters/"+id, nil).Want(t, 404, "not_found")
	other.doc.Do("PUT", app+"/encounters/"+id, draft(1, "I10")).Want(t, 404, "not_found")
	other.doc.Do("POST", app+"/encounters", body{"appointmentId": a}).Want(t, 404, "not_found")
	if l := other.doc.Do("GET", app+"/encounters/today", nil).Want(t, 200, "").Body["visits"].([]any); len(l) != 0 {
		t.Fatal(l)
	}

	// A role limited to another branch sees nothing here.
	var north string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'North') RETURNING id::text", w.id).Scan(&north); err != nil {
		t.Fatal(err)
	}
	far := w.as(north, "encounter:read")
	far.Do("GET", app+"/encounters/"+id, nil).Want(t, 404, "not_found")
}
