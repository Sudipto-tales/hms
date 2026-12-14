package lab_test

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
	desk           *apitest.Browser // front desk: books, orders at the lab desk, bills
	tech           *apitest.Browser // collects samples
	monday         time.Time
	tariff         map[string]string // by code: LCBC, LESR, LURN
	n              int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	w := &world{Server: s, t: t, slug: "l" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist),
		tariff: map[string]string{}}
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
	w.prices()
	w.docID, w.doc = w.doctor("Test Doctor Rao")
	w.desk = w.as(w.main, "patient:read", "appointment:read", "appointment:create", "queue:run", "invoice:create", "charge:add", "lab:order", "lab:read")
	w.tech = w.as(w.main, "patient:read", "lab:read", "lab:result")
	return w
}

// prices saves the tax list and three lab services in the price list.
func (w *world) prices() {
	w.t.Helper()
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""},
	}}).Want(w.t, 200, "")
	rule := w.admin.Do("GET", app+"/settings/tax", nil).Want(w.t, 200, "").Body["rules"].([]any)[0].(map[string]any)["id"].(string)
	for code, price := range map[string]int{"LCBC": 35000, "LESR": 10000, "LURN": 15000} {
		w.tariff[code] = w.admin.Do("POST", app+"/settings/tariffs", body{"code": code, "name": "Test " + code, "departmentId": "", "taxRuleId": rule,
			"pricePaise": price}).Want(w.t, 201, "").Body["tariff"].(map[string]any)["id"].(string)
	}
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

// consultation books, checks in and calls the patient, and opens the doctor's consultation.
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

func cbc(tariff string) body {
	return body{"code": "cbc", "name": "Complete Blood Count", "section": "Haematology", "sample": "blood", "tariffId": tariff, "tatHours": 4, "active": true,
		"parameters": []body{
			{"name": "Haemoglobin", "unit": "g/dL", "kind": "number", "normal": "", "ranges": []body{
				{"sex": "M", "ageFrom": "18y", "ageTo": "", "low": "13", "high": "17", "critLow": "7", "critHigh": "20"},
				{"sex": "F", "ageFrom": "18y", "ageTo": "", "low": "12", "high": "15", "critLow": "7", "critHigh": "20"},
				{"sex": "", "ageFrom": "", "ageTo": "18y", "low": "11", "high": "16", "critLow": "", "critHigh": ""},
			}},
			{"name": "Platelets", "unit": "10^3/µL", "kind": "number", "normal": "", "ranges": []body{{"low": "150", "high": "410"}}},
		}}
}

func simple(code, sample, tariff string) body {
	return body{"code": code, "name": "Test " + code, "section": "Clinical pathology", "sample": sample, "tariffId": tariff, "tatHours": 2, "active": true,
		"parameters": []body{{"name": "Result", "unit": "", "kind": "text", "normal": "Negative"}}}
}

func (w *world) catalogue() (cbcID, esrID, urnID string) {
	w.t.Helper()
	cbcID = w.admin.Do("POST", app+"/lab/catalogue", cbc(w.tariff["LCBC"])).Want(w.t, 201, "").Body["id"].(string)
	esr := simple("ESR", "blood", w.tariff["LESR"])
	esr["parameters"] = []body{{"name": "ESR", "unit": "mm/hr", "kind": "number", "ranges": []body{{"high": "20"}}}}
	esrID = w.admin.Do("POST", app+"/lab/catalogue", esr).Want(w.t, 201, "").Body["id"].(string)
	urnID = w.admin.Do("POST", app+"/lab/catalogue", simple("URINE-RE", "urine", w.tariff["LURN"])).Want(w.t, 201, "").Body["id"].(string)
	return
}

func order(patient, encounter string, tests ...string) body {
	return body{"key": uuid.NewString(), "patientId": patient, "encounterId": encounter, "doctorId": "", "outsideDoctor": "", "priority": "routine",
		"note": "", "tests": tests}
}

func items(b *apitest.Browser, t *testing.T, query string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, x := range b.Do("GET", app+"/lab/"+query, nil).Want(t, 200, "").Body["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func charges(b *apitest.Browser, t *testing.T, patient string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, c := range b.Do("GET", app+"/billing/patients/"+patient, nil).Want(t, 200, "").Body["charges"].([]any) {
		m := c.(map[string]any)
		if m["source"] == "lab" {
			out[m["description"].(string)] = m
		}
	}
	return out
}

func byCode(xs []map[string]any, code string) map[string]any {
	for _, x := range xs {
		if x["code"] == code {
			return x
		}
	}
	return nil
}

// Client demo: Dr. Rao orders a CBC (and ESR, urine) in Rahul's consultation. Each test posts its
// charge; the lab tech collects one blood tube for CBC and ESR under one barcode.
func TestOrderCollect(t *testing.T) {
	w := newWorld(t)
	cbcID, esrID, urnID := w.catalogue()
	rahul := w.patient("Test Rahul")
	enc := w.consultation(rahul)

	list := w.doc.Do("GET", app+"/lab/tests", nil).Want(t, 200, "").Body["tests"].([]any)
	if len(list) != 3 || list[2].(map[string]any)["code"] != "CBC" || list[2].(map[string]any)["pricePaise"] != 35000.0 || list[2].(map[string]any)["priced"] != true {
		t.Fatal(list)
	}
	o := order(rahul, enc, cbcID, esrID, urnID)
	o["doctorId"] = uuid.NewString() // the consultation's doctor wins
	o["priority"] = "urgent"
	made := w.doc.Do("POST", app+"/lab/orders", o).Want(t, 201, "").Body
	if made["number"] != "LAB-000001" {
		t.Fatal(made)
	}
	if again := w.doc.Do("POST", app+"/lab/orders", o).Want(t, 200, "").Body; again["id"] != made["id"] {
		t.Fatal(again)
	}
	cs := charges(w.desk, t, rahul)
	if len(cs) != 3 || cs["Test LCBC"]["ratePaise"] != 35000.0 || cs["Test LCBC"]["doctor"] != "Test Doctor Rao" || cs["Test LCBC"]["visitId"] == nil || cs["Test LCBC"]["status"] != "unbilled" {
		t.Fatal(cs)
	}

	wl := items(w.tech, t, "worklist")
	if len(wl) != 3 {
		t.Fatal(wl)
	}
	c := byCode(wl, "CBC")
	if c["status"] != "ordered" || c["priority"] != "urgent" || c["orderedBy"] != "Test Doctor Rao" || c["patient"].(map[string]any)["name"] != "Test Rahul" {
		t.Fatal(c)
	}
	label := w.tech.Do("POST", app+"/lab/items/"+c["id"].(string)+"/collect", nil).Want(t, 200, "").Body
	if label["sample"] != "S00000001" || label["order"] != "LAB-000001" || fmt.Sprint(label["tests"]) != "[CBC ESR]" || label["kind"] != "blood" {
		t.Fatal(label)
	}
	// ESR went into the same tube; collecting it again is refused.
	e := byCode(items(w.tech, t, "worklist"), "ESR")
	if e["status"] != "collected" || e["sampleNumber"] != "S00000001" {
		t.Fatal(e)
	}
	w.tech.Do("POST", app+"/lab/items/"+e["id"].(string)+"/collect", nil).Want(t, 409, "moved_on")
	w.tech.Do("POST", app+"/lab/items/"+c["id"].(string)+"/start", nil).Want(t, 204, "")
	w.tech.Do("POST", app+"/lab/items/"+c["id"].(string)+"/start", nil).Want(t, 409, "moved_on")

	// A collected test can't be cancelled; the urine can, and its charge goes with it.
	w.desk.Do("POST", app+"/lab/items/"+e["id"].(string)+"/cancel", body{"reason": "Doctor changed mind"}).Want(t, 409, "moved_on")
	u := byCode(wl, "URINE-RE")
	w.desk.Do("POST", app+"/lab/items/"+u["id"].(string)+"/cancel", body{"reason": ""}).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/lab/items/"+u["id"].(string)+"/cancel", body{"reason": "Patient can't give a sample"}).Want(t, 204, "")
	w.desk.Do("POST", app+"/lab/items/"+u["id"].(string)+"/cancel", body{"reason": "Again"}).Want(t, 409, "moved_on")
	if cs := charges(w.desk, t, rahul); cs["Test LURN"]["status"] != "cancelled" || cs["Test LCBC"]["status"] != "unbilled" {
		t.Fatal(cs)
	}

	// The consultation and the patient record list the order's tests.
	if got := items(w.doc, t, "orders?encounter="+enc); len(got) != 3 || got[0]["code"] != "CBC" || got[0]["status"] != "processing" || byCode(got, "URINE-RE")["cancelReason"] == "" {
		t.Fatal(got)
	}
	if got := items(w.desk, t, "orders?patient="+rahul); len(got) != 3 {
		t.Fatal(got)
	}

	// The lab desk: an outside doctor's slip, or a hospital doctor named; a billed test can't be cancelled here.
	walk := order(rahul, "", esrID)
	walk["outsideDoctor"] = "Dr Outside Sen"
	w.desk.Do("POST", app+"/lab/orders", walk).Want(t, 201, "")
	named := order(rahul, "", urnID)
	named["doctorId"] = w.docID
	n2 := w.desk.Do("POST", app+"/lab/orders", named).Want(t, 201, "").Body
	if n2["number"] != "LAB-000003" {
		t.Fatal(n2)
	}
	got := items(w.desk, t, "orders?patient="+rahul)
	if got[0]["orderedBy"] != "Test Doctor Rao" || got[0]["outside"] != false || got[1]["orderedBy"] != "Dr Outside Sen" || got[1]["outside"] != true {
		t.Fatal(got)
	}
	var urn map[string]any
	for _, c := range w.desk.Do("GET", app+"/billing/patients/"+rahul, nil).Want(t, 200, "").Body["charges"].([]any) {
		if m := c.(map[string]any); m["description"] == "Test LURN" && m["status"] == "unbilled" {
			urn = m
		}
	}
	w.desk.Do("POST", app+"/bills", body{"key": uuid.NewString(), "patientId": rahul, "charges": []body{{"id": urn["id"], "discountPaise": 0}}, "discountNote": "",
		"template": "modern", "choices": body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true,
			"group": "detail", "logo": true, "signature": true, "words": true, "footer": true, "diagnosis": false}}).Want(t, 201, "")
	w.desk.Do("POST", app+"/lab/items/"+got[0]["id"].(string)+"/cancel", body{"reason": "Wrong test"}).Want(t, 409, "already_billed")
}

func TestCatalogue(t *testing.T) {
	w := newWorld(t)
	b := cbc(w.tariff["LCBC"])
	id := w.admin.Do("POST", app+"/lab/catalogue", b).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/lab/catalogue", b).Want(t, 409, "code_taken")

	bad := []func(body){
		func(b body) { b["code"] = "c b c" },
		func(b body) { b["name"] = "" },
		func(b body) { b["sample"] = "hair" },
		func(b body) { b["tatHours"] = 0 },
		func(b body) { b["tariffId"] = uuid.NewString() },
		func(b body) { b["parameters"] = []body{} },
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "5", "high": "1"}}}}
		},
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "x"}}}}
		},
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "1", "ageFrom": "5q"}}}}
		},
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "1", "ageFrom": "18y", "ageTo": "6m"}}}}
		},
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "10", "critLow": "12"}}}}
		},
		func(b body) { b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{}}}} },
		func(b body) { b["parameters"] = []body{{"name": "A", "kind": "blob"}} },
		func(b body) { b["parameters"] = []body{{"name": "A", "kind": "text"}, {"name": "a", "kind": "text"}} },
		func(b body) {
			b["parameters"] = []body{{"name": "A", "kind": "number", "ranges": []body{{"low": "1", "sex": "X"}}}}
		},
	}
	for i, f := range bad {
		x := cbc(w.tariff["LCBC"])
		x["code"] = fmt.Sprintf("BAD%d", i)
		f(x)
		w.admin.Do("POST", app+"/lab/catalogue", x).Want(t, 422, "invalid_input")
	}

	// Editing: rename and stop; the code can't be taken from another test.
	w.admin.Do("POST", app+"/lab/catalogue", simple("ESR", "blood", w.tariff["LESR"])).Want(t, 201, "")
	b["name"], b["active"] = "CBC with indices", false
	w.admin.Do("PUT", app+"/lab/catalogue/"+id, b).Want(t, 204, "")
	b["code"] = "ESR"
	w.admin.Do("PUT", app+"/lab/catalogue/"+id, b).Want(t, 409, "code_taken")
	w.admin.Do("PUT", app+"/lab/catalogue/"+uuid.NewString(), simple("NEW", "blood", w.tariff["LESR"])).Want(t, 404, "not_found")
	cat := w.admin.Do("GET", app+"/lab/catalogue", nil).Want(t, 200, "").Body
	tests := cat["tests"].([]any)
	if len(tests) != 2 || len(cat["services"].([]any)) != 3 {
		t.Fatal(cat)
	}
	var saved map[string]any
	for _, x := range tests {
		if m := x.(map[string]any); m["id"] == id {
			saved = m
		}
	}
	p := saved["parameters"].([]any)[0].(map[string]any)
	if saved["name"] != "CBC with indices" || saved["active"] != false || saved["code"] != "CBC" || len(p["ranges"].([]any)) != 3 {
		t.Fatal(saved)
	}
	// A stopped test can't be ordered and isn't offered.
	if got := w.desk.Do("GET", app+"/lab/tests", nil).Want(t, 200, "").Body["tests"].([]any); len(got) != 1 {
		t.Fatal(got)
	}
	w.desk.Do("POST", app+"/lab/orders", order(w.patient("Test Asha"), "", id)).Want(t, 422, "invalid_input")
}

func TestCSV(t *testing.T) {
	w := newWorld(t)
	head := "code,name,section,sample,service code,hours,active,parameter,unit,kind,normal,sex,age from,age to,low,high,critical low,critical high\n"
	good := head +
		"CBC,Complete Blood Count,Haematology,blood,LCBC,4,yes,Haemoglobin,g/dL,number,,male,18y,,13,17,7,20\n" +
		"CBC,,,,,,,Haemoglobin,,,,female,18y,,12,15,7,20\n" +
		"CBC,,,,,,,Platelets,10^3/µL,number,,,,,150,410,,\n" +
		"URINE-RE,Urine routine,Clinical pathology,urine,LURN,2,yes,Sugar,,text,Negative,,,,,,,\n"
	r := w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV(good)).Want(t, 200, "").Body
	if r["tests"] != 2.0 || r["added"] != 2.0 {
		t.Fatal(r)
	}
	out := w.admin.Do("GET", app+"/lab/catalogue/export", nil)
	if out.Code != 200 || !strings.HasPrefix(out.Head.Get("Content-Type"), "text/csv") || strings.Count(out.Raw, "\n") != 5 || !strings.Contains(out.Raw, "CBC,,,,,,,Haemoglobin,,,,female,18y,,12,15,7,20") {
		t.Fatal(out.Raw)
	}
	// Same file back: all updated, none added.
	if r := w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV(out.Raw)).Want(t, 200, "").Body; r["added"] != 0.0 || r["updated"] != 2.0 {
		t.Fatal(r)
	}

	// One wrong row: nothing imported, the problem named by row and column.
	wrong := head + "ESR,ESR,Haematology,blood,LESR,2,yes,ESR,mm/hr,number,,,,,abc,20,,\n" + "PT,PT,Haematology,blood,NOPE,2,maybe,PT,s,number,,,,,11,14,,\n"
	bad := w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV(wrong)).Want(t, 422, "csv_invalid")
	if bad.Field("2.low") == "" || bad.Field("3.service code") == "" || bad.Field("3.active") == "" {
		t.Fatal(bad.Raw)
	}
	w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV("name,price\nx,1\n")).Want(t, 422, "csv_invalid")
	w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV(head)).Want(t, 422, "csv_invalid")
	w.admin.Do("POST", app+"/lab/catalogue/import", "code\n").Want(t, 415, "not_csv")
	w.admin.Do("POST", app+"/lab/catalogue/import", apitest.CSV(head+strings.Repeat("X,"+strings.Repeat("a", 200)+"\n", 6000))).Want(t, 413, "too_big")
	if n := len(w.admin.Do("GET", app+"/lab/catalogue", nil).Want(t, 200, "").Body["tests"].([]any)); n != 2 {
		t.Fatal(n)
	}
	// Spreadsheet formulas never go out as formulas.
	x := simple("F1", "blood", w.tariff["LESR"])
	x["name"] = "=HYPERLINK(1)"
	w.admin.Do("POST", app+"/lab/catalogue", x).Want(t, 201, "")
	if raw := w.admin.Do("GET", app+"/lab/catalogue/export", nil).Raw; !strings.Contains(raw, "'=HYPERLINK") {
		t.Fatal(raw)
	}
}

func TestRefusals(t *testing.T) {
	w := newWorld(t)
	cbcID, esrID, _ := w.catalogue()
	p := w.patient("Test Rahul")
	enc := w.consultation(p)

	// Roles: the tech can't order or set up; the desk can't collect or set up; no lab:read, no worklist.
	w.tech.Do("POST", app+"/lab/orders", order(p, "", cbcID)).Want(t, 403, "forbidden")
	w.tech.Do("GET", app+"/lab/catalogue", nil).Want(t, 403, "forbidden")
	w.desk.Do("POST", app+"/lab/catalogue", simple("X1", "blood", w.tariff["LESR"])).Want(t, 403, "forbidden")
	w.desk.Do("POST", app+"/lab/catalogue/import", apitest.CSV("x")).Want(t, 403, "forbidden")
	w.as(w.main, "patient:read").Do("GET", app+"/lab/worklist", nil).Want(t, 403, "forbidden")
	w.doc.Do("POST", app+"/lab/orders", order(p, enc, cbcID)).Want(t, 201, "")
	x := items(w.tech, t, "worklist")[0]["id"].(string)
	w.desk.Do("POST", app+"/lab/items/"+x+"/collect", nil).Want(t, 403, "forbidden")
	w.tech.Do("POST", app+"/lab/items/"+x+"/cancel", body{"reason": "No"}).Want(t, 403, "forbidden")

	// Bad input.
	other := w.patient("Test Other")
	w.doc.Do("POST", app+"/lab/orders", order(other, enc, cbcID)).Want(t, 409, "wrong_encounter")
	w.desk.Do("POST", app+"/lab/orders", order(uuid.NewString(), "", cbcID)).Want(t, 404, "not_found")
	named := order(p, "", cbcID)
	named["doctorId"] = uuid.NewString()
	w.desk.Do("POST", app+"/lab/orders", named).Want(t, 404, "not_found")
	named["doctorId"], named["outsideDoctor"] = w.docID, "Dr Outside"
	w.desk.Do("POST", app+"/lab/orders", named).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/lab/orders", order(p, "")).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", cbcID, cbcID)).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", "nope")).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", uuid.NewString())).Want(t, 422, "invalid_input")
	many := make([]string, 31)
	for i := range many {
		many[i] = uuid.NewString()
	}
	w.desk.Do("POST", app+"/lab/orders", order(p, "", many...)).Want(t, 422, "invalid_input")
	noKey := order(p, "", esrID)
	noKey["key"] = ""
	w.desk.Do("POST", app+"/lab/orders", noKey).Want(t, 422, "invalid_input")
	pr := order(p, "", esrID)
	pr["priority"] = "stat"
	w.desk.Do("POST", app+"/lab/orders", pr).Want(t, 422, "invalid_input")
	w.desk.Do("GET", app+"/lab/orders", nil).Want(t, 422, "invalid_input")
	w.tech.Do("POST", app+"/lab/items/nope/collect", nil).Want(t, 404, "not_found")
	w.tech.Do("POST", app+"/lab/items/"+uuid.NewString()+"/collect", nil).Want(t, 404, "not_found")

	// A service switched off in the price list can't be ordered while Billing is on.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE settings_tariffs SET active = false WHERE id = $1", w.tariff["LESR"]); err != nil {
		t.Fatal(err)
	}
	w.desk.Do("POST", app+"/lab/orders", order(p, "", esrID)).Want(t, 422, "invalid_input")

	// No branch chosen: nothing to order at.
	nb := w.as(w.main, "patient:read", "lab:order", "lab:read")
	nb.Branch = ""
	w.desk.Do("GET", app+"/lab/worklist", nil).Want(t, 200, "")
	if r := nb.Do("GET", app+"/lab/worklist", nil); r.Code == 200 {
		t.Fatal(r.Raw)
	}
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	cbcID, _, _ := w.catalogue()
	p := w.patient("Test Rahul")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", cbcID)).Want(t, 201, "")
	x := items(w.tech, t, "worklist")[0]["id"].(string)

	// Another hospital sees nothing of this one, and can't order its tests for its patients.
	o := newWorld(t)
	o.catalogue()
	if got := items(o.tech, t, "worklist"); len(got) != 0 {
		t.Fatal(got)
	}
	o.tech.Do("POST", app+"/lab/items/"+x+"/collect", nil).Want(t, 404, "not_found")
	o.desk.Do("POST", app+"/lab/items/"+x+"/cancel", body{"reason": "x"}).Want(t, 404, "not_found")
	o.admin.Do("PUT", app+"/lab/catalogue/"+cbcID, cbc(o.tariff["LCBC"])).Want(t, 404, "not_found")
	o.desk.Do("POST", app+"/lab/orders", order(p, "", cbcID)).Want(t, 404, "not_found")
	if got := items(o.desk, t, "orders?patient="+p); len(got) != 0 {
		t.Fatal(got)
	}

	// Another branch of the same hospital: not its worklist, not its tests to collect.
	var far string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'Far') RETURNING id::text", w.id).Scan(&far); err != nil {
		t.Fatal(err)
	}
	tech := w.as(far, "patient:read", "lab:read", "lab:result")
	if got := items(tech, t, "worklist"); len(got) != 0 {
		t.Fatal(got)
	}
	tech.Do("POST", app+"/lab/items/"+x+"/collect", nil).Want(t, 404, "not_found")
	if got := items(tech, t, "orders?patient="+p); len(got) != 0 {
		t.Fatal(got)
	}
}

// Two people collecting the same tube at once: one barcode, one sample.
func TestCollectTwice(t *testing.T) {
	w := newWorld(t)
	cbcID, esrID, _ := w.catalogue()
	p := w.patient("Test Rahul")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", cbcID, esrID)).Want(t, 201, "")
	wl := items(w.tech, t, "worklist")
	other := w.as(w.main, "patient:read", "lab:read", "lab:result")
	done := make(chan int, 2)
	for i, b := range []*apitest.Browser{w.tech, other} {
		go func() { done <- b.Do("POST", app+"/lab/items/"+wl[i]["id"].(string)+"/collect", nil).Code }()
	}
	codes := []int{<-done, <-done}
	if codes[0]+codes[1] != 200+409 || codes[0] != 200 && codes[1] != 200 {
		t.Fatal(codes)
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM lab_samples WHERE tenant_id = $1", w.id).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Ordered tests never change, and an item never moves back, even through SQL.
func TestFrozen(t *testing.T) {
	w := newWorld(t)
	cbcID, _, _ := w.catalogue()
	p := w.patient("Test Rahul")
	w.desk.Do("POST", app+"/lab/orders", order(p, "", cbcID)).Want(t, 201, "")
	x := items(w.tech, t, "worklist")[0]["id"].(string)
	w.tech.Do("POST", app+"/lab/items/"+x+"/collect", nil).Want(t, 200, "")
	for _, sql := range []string{
		"UPDATE lab_order_items SET status = 'ordered' WHERE id = $1",
		"UPDATE lab_order_items SET name = 'Other' WHERE id = $1",
		"DELETE FROM lab_order_items WHERE id = $1",
		"UPDATE lab_orders SET priority = 'urgent' WHERE id = (SELECT order_id FROM lab_order_items WHERE id = $1)",
		"DELETE FROM lab_samples WHERE order_id = (SELECT order_id FROM lab_order_items WHERE id = $1)",
	} {
		if _, err := w.Deps.DB.Exec(ctx, sql, x); err == nil {
			t.Fatal(sql)
		}
	}
}
