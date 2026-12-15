package ipd_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

// world: Hospital Pro, one branch, Ward B (₹1,500 a day, beds B-1…B-4) and an ICU (₹6,000, ICU-1…ICU-2),
// Dr. Rao, a nurse (beds + emergency) and the admin. The in-patient clock is the test's to move.
type world struct {
	*apitest.Server
	t                 *testing.T
	id, slug, main    string
	admin, doc, nurse *apitest.Browser
	docID             string
	beds              map[string]string // code → id
	clock             time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	w := &world{Server: s, t: t, slug: "i" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], beds: map[string]string{},
		clock: time.Date(2026, 12, 10, 10, 0, 0, 0, ist)}
	s.IPD.Now = func() time.Time { return w.clock }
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
	rules := w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Room", "code": "9993", "exempt": true}}}).Want(t, 200, "").Body["rules"].([]any)
	tax := rules[0].(map[string]any)["id"].(string)
	for _, x := range []struct {
		name, kind, prefix string
		paise, count       int
	}{{"Ward B", "general", "B-", 150000, 4}, {"ICU", "icu", "ICU-", 600000, 2}} {
		price := w.admin.Do("POST", app+"/settings/tariffs", body{"code": "BED" + x.kind, "name": "Bed-day " + x.name, "taxRuleId": tax, "pricePaise": x.paise}).
			Want(t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
		ward := w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": x.name, "kind": x.kind, "floor": "", "tariffId": price}).Want(t, 201, "").Body["id"].(string)
		w.admin.Do("POST", app+"/wards/"+ward+"/beds", body{"prefix": x.prefix, "from": 1, "count": x.count}).Want(t, 201, "")
	}
	for _, wd := range w.admin.Do("GET", app+"/beds", nil).Want(t, 200, "").Body["wards"].([]any) {
		for _, b := range wd.(map[string]any)["beds"].([]any) {
			m := b.(map[string]any)
			w.beds[m["code"].(string)] = m["id"].(string)
		}
	}
	w.docID, w.doc = w.doctor("Test Doctor Rao")
	w.nurse = w.as(w.main, "patient:read", "bed:manage", "emergency:manage")
	return w
}

func (w *world) doctor(name string) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "General Medicine", "regNo": fmt.Sprintf("WBMC%06d", phones.Add(1)), "qualification": "MBBS",
		"feePaise": 50000, "followupPaise": 30000, "followupDays": 7, "room": "OPD 3"}).Want(w.t, 201, "")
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

func (w *world) admit(patient, bed string) apitest.Reply {
	return w.nurse.Do("POST", app+"/admissions", body{"key": uuid.NewString(), "patientId": patient, "bedId": w.beds[bed], "doctorId": w.docID, "reason": "Pneumonia"})
}

func (w *world) bedStatus(code string) string {
	w.t.Helper()
	var s string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT status FROM beds WHERE id = $1", w.beds[code]).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

// bedCharges: count and sum of a patient's bed-day charges.
func (w *world) bedCharges(patient string) (n int, paise int64) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*), coalesce(sum(qty * rate_paise), 0) FROM charges WHERE tenant_id = $1 AND patient_id = $2 AND source = 'bed' AND status = 'unbilled'",
		w.id, patient).Scan(&n, &paise); err != nil {
		w.t.Fatal(err)
	}
	return n, paise
}

// asApp runs SQL as the app itself, inside the hospital.
func (w *world) asApp(f func(tx pgx.Tx) error) error {
	return w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), f)
}

func (w *world) audited(action string) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// Client demo: admit Rahul to Ward B, move him to the ICU, discharge him with a summary; the bill
// has a bed-day per day at the ward he was in at midnight.
func TestAdmitTransferDischarge(t *testing.T) {
	w := newWorld(t)
	rahul, other := w.patient("Rahul Das"), w.patient("Amit Sen")
	key := uuid.NewString()
	in := body{"key": key, "patientId": rahul, "bedId": w.beds["B-2"], "doctorId": w.docID, "reason": "Pneumonia"}
	adm := w.nurse.Do("POST", app+"/admissions", in).Want(t, 201, "").Body
	if again := w.nurse.Do("POST", app+"/admissions", in).Want(t, 201, "").Body; again["id"] != adm["id"] || !strings.HasPrefix(adm["number"].(string), "IP-") {
		t.Fatal("the same admit twice must give the same admission", adm, again)
	}
	id := adm["id"].(string)
	if w.bedStatus("B-2") != "occupied" {
		t.Fatal("bed not occupied")
	}
	w.admit(rahul, "B-3").Want(t, 409, "already_admitted")
	w.admit(other, "B-2").Want(t, 409, "bed_taken")
	// A bed with a patient can't be set to cleaning or blocked from the board.
	w.nurse.Do("PUT", app+"/beds/"+w.beds["B-2"]+"/status", body{"status": "cleaning", "reason": ""}).Want(t, 409, "occupied")

	list := w.nurse.Do("GET", app+"/admissions", nil).Want(t, 200, "").Body["admitted"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["bed"] != "B-2" || list[0].(map[string]any)["patient"].(map[string]any)["name"] != "Rahul Das" {
		t.Fatal(list)
	}

	w.clock = time.Date(2026, 12, 11, 15, 0, 0, 0, ist)
	w.nurse.Do("POST", app+"/admissions/"+id+"/transfer", body{"bedId": w.beds["ICU-1"], "reason": "Low oxygen", "version": 9}).Want(t, 409, "stale")
	w.nurse.Do("POST", app+"/admissions/"+id+"/transfer", body{"bedId": w.beds["ICU-1"], "reason": "Low oxygen", "version": 1}).Want(t, 200, "")
	w.nurse.Do("POST", app+"/admissions/"+id+"/transfer", body{"bedId": w.beds["ICU-1"], "reason": "Low oxygen", "version": 1}).Want(t, 200, "")
	if w.bedStatus("B-2") != "cleaning" || w.bedStatus("ICU-1") != "occupied" {
		t.Fatal("transfer must free the old bed for cleaning and occupy the new one")
	}

	// The nightly job posts bed-days before today; running it twice adds nothing.
	w.clock = time.Date(2026, 12, 13, 0, 5, 0, 0, ist)
	for range 2 {
		if err := w.IPDJobs.BedDays(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n, paise := w.bedCharges(rahul); n != 3 || paise != 150000+600000*2 {
		t.Fatalf("after the night: %d bed-days, ₹%d", n, paise/100)
	}

	w.clock = time.Date(2026, 12, 13, 10, 0, 0, 0, ist)
	w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "recovered", "version": 2}).Want(t, 409, "needs_summary")
	w.doc.Do("POST", app+"/admissions/"+id+"/advise", nil).Want(t, 200, "")
	sum := body{"diagnosis": "Community-acquired pneumonia", "course": "IV antibiotics, oxygen in ICU", "medications": "Augmentin 625 1-0-1 × 5 days",
		"advice": "Rest", "followUp": "OPD in 7 days", "versions": 0}
	w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 201, "")
	w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 201, "") // the same request again: still one version
	sum["versions"], sum["diagnosis"] = 1, "Pneumonia, right lower lobe"
	if r := w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum); r.Code != 422 || r.Field("changeReason") == "" {
		t.Fatal("a second version needs a reason", r.Code, r.Raw)
	}
	sum["changeReason"] = "X-ray report"
	w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 201, "")
	w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 201, "") // a double submit of version 2
	sum["diagnosis"] = "Something else"
	w.doc.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 409, "stale")
	w.nurse.Do("POST", app+"/admissions/"+id+"/summary", sum).Want(t, 403, "forbidden")

	view := w.nurse.Do("GET", app+"/admissions/"+id, nil).Want(t, 200, "").Body
	if view["versions"] != 2.0 || view["summary"].(map[string]any)["diagnosis"] != "Pneumonia, right lower lobe" || len(view["stays"].([]any)) != 2 {
		t.Fatal(view)
	}
	version := view["admission"].(map[string]any)["version"].(float64)
	w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "recovered", "version": version}).Want(t, 200, "")
	w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "recovered", "version": version}).Want(t, 200, "")
	w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "died", "version": version}).Want(t, 409, "discharged")
	if w.bedStatus("ICU-1") != "cleaning" {
		t.Fatal("discharge must send the bed to cleaning")
	}
	if n, paise := w.bedCharges(rahul); n != 3 || paise != 150000+600000*2 {
		t.Fatalf("discharge day must not be charged: %d bed-days, ₹%d", n, paise/100)
	}
	w.nurse.Do("POST", app+"/admissions/"+id+"/transfer", body{"bedId": w.beds["B-1"], "version": version + 1}).Want(t, 409, "discharged")
	// Signed summaries never change, even in the database.
	if err := w.asApp(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE discharge_summaries SET diagnosis = 'x'")
		return err
	}); err == nil {
		t.Fatal("the app may not change a signed summary")
	}
	if w.audited("ipd.admitted") != 1 || w.audited("ipd.transferred") != 1 || w.audited("ipd.discharged") != 1 || w.audited("ipd.summary_signed") != 2 || w.audited("ipd.viewed") != 1 {
		t.Fatal("every step must be audited once")
	}
}

func TestSameDayDischargeAndMissingPrice(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Day Case")
	id := w.admit(p, "B-1").Want(t, 201, "").Body["id"].(string)
	w.clock = w.clock.Add(6 * time.Hour)
	w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "lama", "version": 1}).Want(t, 200, "")
	if n, paise := w.bedCharges(p); n != 1 || paise != 150000 {
		t.Fatalf("same-day discharge is one day: %d, %d", n, paise)
	}
	// A ward with no price: nothing is charged and the reply says which ward.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE wards SET tariff_id = NULL WHERE tenant_id = $1 AND name = 'ICU'", w.id); err != nil {
		t.Fatal(err)
	}
	q := w.patient("No Price")
	id = w.admit(q, "ICU-2").Want(t, 201, "").Body["id"].(string)
	w.clock = w.clock.AddDate(0, 0, 2)
	r := w.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "died", "version": 1}).Want(t, 200, "")
	if np := r.Body["noPrice"].([]any); len(np) != 1 || np[0] != "ICU" {
		t.Fatal(r.Body)
	}
	if n, _ := w.bedCharges(q); n != 0 {
		t.Fatal("no price, no charge")
	}
}

// Client demo: an unknown accident patient registered in seconds, triaged red; the on-call doctor is
// alerted; later identified and merged with their real record, everything moving with them.
func TestEmergencyUnknownToMerged(t *testing.T) {
	w := newWorld(t)
	bay1 := w.nurse.Do("POST", app+"/er/bays", body{"branchId": w.main, "name": "Bay 1"}).Want(t, 201, "").Body["id"].(string)
	w.nurse.Do("POST", app+"/er/bays", body{"branchId": w.main, "name": "bay 1"}).Want(t, 409, "bay_exists")
	w.nurse.Do("POST", app+"/er/bays", body{"branchId": w.main, "name": "Bay 2"}).Want(t, 201, "")
	w.nurse.Do("PUT", app+"/er/oncall", body{"branchId": w.main, "doctorId": w.docID}).Want(t, 200, "")

	key := uuid.NewString()
	reg := body{"key": key, "branchId": w.main, "name": "", "sex": "M", "age": 30, "arrival": "ambulance", "triage": 1, "complaint": "Road accident, head injury",
		"vitals": "BP 90/60 · HR 120", "mlc": true}
	r := w.nurse.Do("POST", app+"/er", reg).Want(t, 201, "").Body
	if r["alerted"] != true || !strings.HasPrefix(r["number"].(string), "ER-") {
		t.Fatal(r)
	}
	if again := w.nurse.Do("POST", app+"/er", reg).Want(t, 201, "").Body; again["id"] != r["id"] || again["patientId"] != r["patientId"] {
		t.Fatal("the same registration twice must give one visit and one record")
	}
	visit, temp := r["id"].(string), r["patientId"].(string)
	board := w.nurse.Do("GET", app+"/er", nil).Want(t, 200, "").Body
	act := board["active"].([]any)
	if len(act) != 1 || act[0].(map[string]any)["patient"].(map[string]any)["name"] != "Unknown male (~30)" || act[0].(map[string]any)["patient"].(map[string]any)["temporary"] != true {
		t.Fatal(act)
	}
	w.nurse.Do("POST", app+"/er", body{"key": uuid.NewString(), "branchId": w.main, "patientId": temp, "arrival": "walk_in", "triage": 3, "complaint": "Again"}).
		Want(t, 409, "already_in_er")

	w.nurse.Do("POST", app+"/er/"+visit+"/assign", body{"bayId": bay1, "doctorId": w.docID}).Want(t, 200, "")
	walkIn := w.nurse.Do("POST", app+"/er", body{"key": uuid.NewString(), "branchId": w.main, "name": "Sita Roy", "sex": "F", "arrival": "walk_in", "triage": 4,
		"complaint": "Sprained ankle"}).Want(t, 201, "").Body
	if walkIn["alerted"] != false {
		t.Fatal("P4 doesn't alert")
	}
	w.nurse.Do("POST", app+"/er/"+walkIn["id"].(string)+"/assign", body{"bayId": bay1, "doctorId": w.docID}).Want(t, 409, "bay_taken")
	if r := w.nurse.Do("POST", app+"/er/"+walkIn["id"].(string)+"/triage", body{"triage": 2, "vitals": "BP 80/50"}).Want(t, 200, "").Body; r["alerted"] != true {
		t.Fatal("becoming P2 alerts the on-call doctor")
	}
	if r := w.nurse.Do("POST", app+"/er/"+walkIn["id"].(string)+"/close", body{"outcome": "referred", "note": ""}); r.Code != 422 || r.Field("note") == "" {
		t.Fatal("a referral says where to")
	}
	w.nurse.Do("POST", app+"/er/"+walkIn["id"].(string)+"/close", body{"outcome": "referred", "note": "SSKM Hospital"}).Want(t, 200, "")

	// Treated while unknown: a prescription (signed, never edited) and an admission from the ER.
	rx := w.doc.Do("POST", app+"/prescriptions", body{"key": uuid.NewString(), "patientId": temp, "encounterId": "", "diagnosis": "Head injury",
		"advice": "", "lines": []body{{"itemId": "", "drug": "Inj. Tramadol", "frequency": "SOS", "duration": "1 day", "note": ""}}}).Want(t, 201, "").Body["id"].(string)
	adm := w.nurse.Do("POST", app+"/admissions", body{"key": uuid.NewString(), "patientId": temp, "bedId": w.beds["ICU-1"], "doctorId": w.docID,
		"reason": "Head injury observation", "erVisitId": visit}).Want(t, 201, "").Body["id"].(string)
	if after := w.nurse.Do("GET", app+"/er", nil).Want(t, 200, "").Body; len(after["active"].([]any)) != 0 {
		t.Fatal("admitting closes the emergency visit")
	}
	w.clock = w.clock.AddDate(0, 0, 1)
	if err := w.IPDJobs.BedDays(ctx, nil); err != nil {
		t.Fatal(err)
	}

	// Identified as Rahul, who has a record from an earlier visit.
	rahul := w.patient("Rahul Das")
	merger := w.as(w.main, "patient:read", "patient:merge")
	w.nurse.Do("POST", app+"/patients/"+temp+"/merge", body{"into": rahul, "reason": "Wife identified him"}).Want(t, 403, "forbidden")
	w.StaleIn(w.slug, merger).Do("POST", app+"/patients/"+temp+"/merge", body{"into": rahul, "reason": "Wife identified him"}).Want(t, 403, "reauth_required")
	merger = w.SignInAs(w.slug, merger.UserID.String()) // one session per person: the stale one signed the first out
	merger.Branch = w.main
	if r := merger.Do("POST", app+"/patients/"+temp+"/merge", body{"into": temp, "reason": "Wife identified him"}); r.Code != 422 {
		t.Fatal("can't merge into itself", r.Code, r.Raw)
	}
	merger.Do("POST", app+"/patients/"+rahul+"/merge", body{"into": temp, "reason": "Wrong way round"}).Want(t, 409, "not_temporary")
	moved := merger.Do("POST", app+"/patients/"+temp+"/merge", body{"into": rahul, "reason": "Wife identified him"}).Want(t, 200, "").Body["moved"].(map[string]any)
	if moved["inpatient"] != 2.0 || moved["prescriptions"] != 1.0 || moved["billing"] != 1.0 {
		t.Fatal(moved)
	}
	merger.Do("POST", app+"/patients/"+temp+"/merge", body{"into": rahul, "reason": "Wife identified him"}).Want(t, 200, "")
	merger.Do("POST", app+"/patients/"+temp+"/merge", body{"into": w.patient("Someone Else"), "reason": "Oops"}).Want(t, 409, "merged")

	var owner string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT patient_id::text FROM prescriptions WHERE id = $1", rx).Scan(&owner); err != nil || owner != rahul {
		t.Fatal("the prescription must now be Rahul's", owner, err)
	}
	if n, paise := w.bedCharges(rahul); n != 1 || paise != 600000 {
		t.Fatal("the ICU bed-day must be on Rahul's charges", n, paise)
	}
	if v := w.nurse.Do("GET", app+"/admissions/"+adm, nil).Want(t, 200, "").Body["admission"].(map[string]any); v["patient"].(map[string]any)["name"] != "Rahul Das" {
		t.Fatal(v)
	}
	if got := w.admin.Do("GET", app+"/patients/"+temp, nil).Want(t, 200, "").Body; got["mergedInto"] != rahul || got["canMerge"] != false {
		t.Fatal(got)
	}
	// The exception that let the merge move a signed record is closed again.
	if err := w.asApp(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE prescriptions SET patient_id = $1 WHERE id = $2", temp, rx)
		return err
	}); err == nil {
		t.Fatal("an issued prescription must not change outside a merge")
	}
	if w.audited("patient.merged") != 1 {
		t.Fatal("the merge must be audited once")
	}
}

func TestMergeClash(t *testing.T) {
	w := newWorld(t)
	rahul := w.patient("Rahul Das")
	w.admit(rahul, "B-1").Want(t, 201, "")
	temp := w.nurse.Do("POST", app+"/er", body{"key": uuid.NewString(), "branchId": w.main, "sex": "M", "arrival": "walk_in", "triage": 3, "complaint": "Fall"}).
		Want(t, 201, "").Body["patientId"].(string)
	w.admit(temp, "B-2").Want(t, 201, "")
	merger := w.as(w.main, "patient:read", "patient:merge")
	merger.Do("POST", app+"/patients/"+temp+"/merge", body{"into": rahul, "reason": "Identified"}).Want(t, 409, "merge_clash")
	var into *string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT merged_into::text FROM patients WHERE id = $1", temp).Scan(&into); err != nil || into != nil {
		t.Fatal("a refused merge changes nothing")
	}
}

func TestRefusals(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Rahul Das")
	desk := w.as(w.main, "patient:read")
	desk.Do("POST", app+"/admissions", body{"key": uuid.NewString(), "patientId": p, "bedId": w.beds["B-1"], "doctorId": w.docID, "reason": "Fever"}).Want(t, 403, "forbidden")
	desk.Do("GET", app+"/er", nil).Want(t, 403, "forbidden")
	for field, b := range map[string]body{
		"patientId": {"patientId": "x"}, "bedId": {"bedId": ""}, "doctorId": {"doctorId": uuid.NewString()}, "reason": {"reason": "a"},
	} {
		in := body{"key": uuid.NewString(), "patientId": p, "bedId": w.beds["B-1"], "doctorId": w.docID, "reason": "Fever"}
		for k, v := range b {
			in[k] = v
		}
		if r := w.nurse.Do("POST", app+"/admissions", in); r.Code != 422 || r.Field(field) == "" {
			t.Fatal(field, r.Code, r.Raw)
		}
	}
	// A blocked bed takes no one.
	w.nurse.Do("PUT", app+"/beds/"+w.beds["B-4"]+"/status", body{"status": "blocked", "reason": "Repair"}).Want(t, 200, "")
	w.admit(p, "B-4").Want(t, 409, "bed_taken")
	for field, b := range map[string]body{
		"triage": {"triage": 9}, "complaint": {"complaint": ""}, "arrival": {"arrival": "rocket"}, "sex": {"sex": "X"}, "age": {"age": 300},
	} {
		in := body{"key": uuid.NewString(), "branchId": w.main, "sex": "M", "arrival": "walk_in", "triage": 3, "complaint": "Fall"}
		for k, v := range b {
			in[k] = v
		}
		if r := w.nurse.Do("POST", app+"/er", in); r.Code != 422 || r.Field(field) == "" {
			t.Fatal(field, r.Code, r.Raw)
		}
	}
	w.nurse.Do("PUT", app+"/er/oncall", body{"branchId": w.main, "doctorId": w.nurse.UserID}).Want(t, 422, "invalid_input")
}

func TestIsolation(t *testing.T) {
	a, b := newWorld(t), newWorld(t)
	id := a.admit(a.patient("Rahul Das"), "B-1").Want(t, 201, "").Body["id"].(string)
	b.nurse.Do("GET", app+"/admissions/"+id, nil).Want(t, 404, "not_found")
	b.nurse.Do("POST", app+"/admissions/"+id+"/discharge", body{"kind": "lama", "version": 1}).Want(t, 404, "not_found")
	// Another hospital's bed or patient can't be used.
	b.nurse.Do("POST", app+"/admissions", body{"key": uuid.NewString(), "patientId": b.patient("X Y"), "bedId": a.beds["B-2"], "doctorId": b.docID, "reason": "Fever"}).
		Want(t, 422, "invalid_input")
	visit := a.nurse.Do("POST", app+"/er", body{"key": uuid.NewString(), "branchId": a.main, "sex": "F", "arrival": "walk_in", "triage": 3, "complaint": "Fall"}).
		Want(t, 201, "").Body["id"].(string)
	b.nurse.Do("POST", app+"/er/"+visit+"/close", body{"outcome": "discharged"}).Want(t, 404, "not_found")
	if n := len(b.nurse.Do("GET", app+"/er", nil).Want(t, 200, "").Body["active"].([]any)); n != 0 {
		t.Fatal("another hospital's emergency board must be empty")
	}
}

func TestOneBedTwoNurses(t *testing.T) {
	w := newWorld(t)
	p1, p2 := w.patient("One"), w.patient("Two")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, p := range []string{p1, p2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = w.admit(p, "B-1").Code
		}()
	}
	wg.Wait()
	if codes[0]+codes[1] != 201+409 {
		t.Fatal("one bed, one patient", codes)
	}
}
