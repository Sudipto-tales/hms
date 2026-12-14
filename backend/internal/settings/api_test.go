package settings_test

import (
	"context"
	"strings"
	"sync"
	"testing"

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

var ctx = context.Background()

type world struct {
	*apitest.Server
	t     *testing.T
	id    string
	slug  string
	admin *apitest.Browser
}

// newWorld is a hospital on Hospital Standard (2 branches), with one branch from the wizard.
func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	slug := "s" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	id := s.AddHospital(slug, "Sun "+slug)
	var plan string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+id+"/plan", body{"planId": plan}).Want(t, 204, "")
	if _, err := s.Deps.DB.Exec(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true)", id); err != nil {
		t.Fatal(err)
	}
	return &world{Server: s, t: t, id: id, slug: slug, admin: s.Admin(slug)}
}

func (w *world) audited(action string) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) steps() map[string]bool {
	w.t.Helper()
	out := map[string]bool{}
	for _, x := range w.admin.Do("GET", app+"/setup", nil).Want(w.t, 200, "").Body["steps"].([]any) {
		m := x.(map[string]any)
		out[m["key"].(string)] = m["done"].(bool)
	}
	return out
}

func (w *world) branches() []map[string]any {
	w.t.Helper()
	var out []map[string]any
	for _, x := range w.admin.Do("GET", app+"/settings/branches", nil).Want(w.t, 200, "").Body["branches"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

var goodProfile = body{"legalName": "Sun Hospitals Pvt Ltd", "regNo": "WB/CE/2019/0042", "phone": "033 2456 7890", "email": "desk@sun.in", "address": "12 Park Street, Kolkata"}

func TestProfileJourney(t *testing.T) {
	w := newWorld(t)
	if st := w.steps(); st["profile"] || st["tax"] || st["doctors"] || st["wards"] || st["items"] || len(st) != 9 {
		t.Fatal(st)
	}
	w.admin.Do("PUT", app+"/settings/profile", goodProfile).Want(t, 200, "")
	r := w.admin.Do("GET", app+"/settings/profile", nil).Want(t, 200, "")
	if p := r.Body["profile"].(map[string]any); p["regNo"] != "WB/CE/2019/0042" || p["address"] != "12 Park Street, Kolkata" {
		t.Fatal(r.Raw)
	}
	if !w.steps()["profile"] || w.audited("settings.profile_saved") != 1 {
		t.Error("profile step not done or not audited")
	}

	for field, v := range map[string]any{"legalName": " ", "regNo": "WB#1", "phone": "abc", "email": "not-an-email", "address": strings.Repeat("a", 301)} {
		b := body{}
		for k, x := range goodProfile {
			b[k] = x
		}
		b[field] = v
		if r := w.admin.Do("PUT", app+"/settings/profile", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %d %s", field, r.Code, r.Raw)
		}
	}
	w.admin.Do("PUT", app+"/settings/profile", `{"legalName":`).Want(t, 400, "bad_json")
	w.admin.Do("PUT", app+"/settings/profile", body{"legalName": "x", "extra": 1}).Want(t, 422, "invalid_input")
}

func TestBranches(t *testing.T) {
	w := newWorld(t)
	bs := w.branches()
	if len(bs) != 1 || bs[0]["main"] != true {
		t.Fatal(bs)
	}
	main := bs[0]["id"].(string)
	if w.steps()["branches"] {
		t.Error("branch with no area counted as done")
	}
	r := w.admin.Do("POST", app+"/settings/branches", body{"name": "Salt Lake", "area": "Sector V"}).Want(t, 201, "")
	lake := r.Body["branch"].(map[string]any)["id"].(string)
	w.admin.Do("POST", app+"/settings/branches", body{"name": "Salt Lake", "area": "Sector V"}).Want(t, 409, "branch_exists")
	// The plan allows 2.
	w.admin.Do("POST", app+"/settings/branches", body{"name": "Howrah", "area": "Shibpur"}).Want(t, 402, "limit_reached")

	w.admin.Do("PUT", app+"/settings/branches/"+main, body{"name": "Park Street", "area": "Park Street", "active": false}).Want(t, 409, "main_branch")
	w.admin.Do("PUT", app+"/settings/branches/"+main, body{"name": "Salt Lake", "area": "x", "active": true}).Want(t, 409, "branch_exists")
	w.admin.Do("PUT", app+"/settings/branches/"+main, body{"name": "Park Street", "area": "Park Street", "active": true}).Want(t, 200, "")
	if !w.steps()["branches"] {
		t.Error("every branch has an area: step should be done")
	}
	w.admin.Do("PUT", app+"/settings/branches/"+lake, body{"name": "Salt Lake", "area": "Sector V", "active": false}).Want(t, 200, "")
	// Closed, it no longer takes a place; opening one again needs a place.
	w.admin.Do("POST", app+"/settings/branches", body{"name": "Howrah", "area": "Shibpur"}).Want(t, 201, "")
	w.admin.Do("PUT", app+"/settings/branches/"+lake, body{"name": "Salt Lake", "area": "Sector V", "active": true}).Want(t, 402, "limit_reached")

	w.admin.Do("PUT", app+"/settings/branches/"+uuid.NewString(), body{"name": "X", "area": "Y", "active": true}).Want(t, 404, "not_found")
	w.admin.Do("PUT", app+"/settings/branches/nope", body{"name": "X", "area": "Y", "active": true}).Want(t, 404, "not_found")
	if r := w.admin.Do("PUT", app+"/settings/branches/"+main, body{"name": "X", "area": "Y"}); r.Code != 422 || r.Field("active") == "" {
		t.Error(r.Raw)
	}
	if r := w.admin.Do("POST", app+"/settings/branches", body{"name": "", "area": ""}); r.Code != 422 || r.Field("name") == "" || r.Field("area") == "" {
		t.Error(r.Raw)
	}
	if w.audited("settings.branch_added") != 2 || w.audited("settings.branch_changed") != 2 {
		t.Error("not audited")
	}
}

// Two admins adding the last branch at once: only one gets it.
func TestLastBranchOnlyOnce(t *testing.T) {
	w := newWorld(t)
	codes := make([]int, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = w.admin.Do("POST", app+"/settings/branches", body{"name": "Branch " + string(rune('A'+i)), "area": "x"}).Code
		}()
	}
	wg.Wait()
	made := 0
	for _, c := range codes {
		if c == 201 {
			made++
		}
	}
	if made != 1 || len(w.branches()) != 2 {
		t.Fatal(codes)
	}
}

func TestTaxAndBilling(t *testing.T) {
	w := newWorld(t)
	r := w.admin.Do("GET", app+"/settings/tax", nil).Want(t, 200, "")
	if r.Body["reviewed"] != false || len(r.Body["rules"].([]any)) != 5 || r.Body["invoicePrefix"] != "INV-" {
		t.Fatal(r.Raw)
	}
	good := body{"invoicePrefix": "sun/", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation", "code": "9993", "exempt": true, "rate": ""},
		{"service": "Medicines", "code": "3004", "exempt": false, "rate": "5"},
		{"service": "Implants", "code": "", "exempt": false, "rate": "0.25"},
	}}
	r = w.admin.Do("PUT", app+"/settings/tax", good).Want(t, 200, "")
	if r.Body["invoicePrefix"] != "SUN/" {
		t.Error(r.Raw)
	}
	r = w.admin.Do("GET", app+"/settings/tax", nil).Want(t, 200, "")
	rules := r.Body["rules"].([]any)
	if r.Body["reviewed"] != true || len(rules) != 3 || rules[1].(map[string]any)["rateBp"] != 500.0 || rules[2].(map[string]any)["rateBp"] != 25.0 || rules[0].(map[string]any)["rateBp"] != 0.0 {
		t.Fatal(r.Raw)
	}
	if !w.steps()["tax"] || w.audited("settings.tax_saved") != 1 {
		t.Error("tax step not done or not audited")
	}

	bad := map[string]body{
		"rules.0.rate":    {"service": "A", "code": "", "exempt": false, "rate": "41"},
		"rules.0.code":    {"service": "A", "code": "12AB", "exempt": true, "rate": ""},
		"rules.0.service": {"service": "", "code": "", "exempt": true, "rate": ""},
	}
	for field, rule := range bad {
		b := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{rule}}
		if r := w.admin.Do("PUT", app+"/settings/tax", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	for _, rate := range []string{"5.555", "-1", "five", "1e1"} {
		b := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"service": "A", "code": "", "exempt": false, "rate": rate}}}
		w.admin.Do("PUT", app+"/settings/tax", b).Want(t, 422, "invalid_input")
	}
	twice := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"service": "A", "exempt": true}, {"service": "a", "exempt": true}}}
	if r := w.admin.Do("PUT", app+"/settings/tax", twice); r.Field("rules.1.service") == "" {
		t.Error(r.Raw)
	}
	for field, v := range map[string]any{"invoicePrefix": "INV 1", "rounding": "up", "fyStart": 7} {
		b := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"service": "A", "exempt": true}}}
		b[field] = v
		if r := w.admin.Do("PUT", app+"/settings/tax", b); r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	if r := w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{}}); r.Field("rules") == "" {
		t.Error(r.Raw)
	}
}

func TestHoursAndHolidays(t *testing.T) {
	w := newWorld(t)
	main := w.branches()[0]["id"].(string)
	path := app + "/settings/hours/" + main
	r := w.admin.Do("GET", path, nil).Want(t, 200, "")
	if h := r.Body["hours"].(map[string]any)["lab"].(map[string]any); h["opens"] != "07:00" || r.Body["saved"] != false {
		t.Fatal(r.Raw)
	}
	hours := body{"opd": body{"opens": "08:30", "closes": "20:00"}, "lab": body{"opens": "00:00", "closes": "23:59"}, "pharmacy": body{"opens": "09:00", "closes": "21:00"}}
	w.admin.Do("PUT", path, body{"hours": hours}).Want(t, 200, "")
	r = w.admin.Do("GET", path, nil).Want(t, 200, "")
	if h := r.Body["hours"].(map[string]any)["opd"].(map[string]any); h["opens"] != "08:30" || r.Body["saved"] != true {
		t.Fatal(r.Raw)
	}
	for name, h := range map[string]body{
		"hours.opd": {"lab": hours["lab"], "pharmacy": hours["pharmacy"]},
		"hours.lab": {"opd": hours["opd"], "lab": body{"opens": "21:00", "closes": "07:00"}, "pharmacy": hours["pharmacy"]},
		"hours":     {"opd": hours["opd"], "lab": hours["lab"], "pharmacy": hours["pharmacy"], "ot": hours["opd"]},
	} {
		if r := w.admin.Do("PUT", path, body{"hours": h}); r.Code != 422 || r.Field(name) == "" {
			t.Errorf("%s: %s", name, r.Raw)
		}
	}
	if r := w.admin.Do("PUT", path, body{"hours": body{"opd": body{"opens": "25:00", "closes": "26:00"}, "lab": hours["lab"], "pharmacy": hours["pharmacy"]}}); r.Field("hours.opd") == "" {
		t.Error(r.Raw)
	}

	r = w.admin.Do("POST", path+"/holidays", body{"name": "Durga Puja", "day": "2027-10-15"}).Want(t, 201, "")
	hid := r.Body["holiday"].(map[string]any)["id"].(string)
	w.admin.Do("POST", path+"/holidays", body{"name": "Again", "day": "2027-10-15"}).Want(t, 409, "holiday_exists")
	if r := w.admin.Do("POST", path+"/holidays", body{"name": "Far", "day": "2040-01-01"}); r.Field("day") == "" {
		t.Error(r.Raw)
	}
	if r := w.admin.Do("POST", path+"/holidays", body{"name": "", "day": "15-10-2027"}); r.Field("name") == "" || r.Field("day") == "" {
		t.Error(r.Raw)
	}
	if days := w.admin.Do("GET", path, nil).Body["holidays"].([]any); len(days) != 1 || days[0].(map[string]any)["day"] != "2027-10-15" {
		t.Fatal(days)
	}
	w.admin.Do("DELETE", app+"/settings/holidays/"+hid, nil).Want(t, 204, "")
	w.admin.Do("DELETE", app+"/settings/holidays/"+hid, nil).Want(t, 404, "not_found")
	w.admin.Do("GET", app+"/settings/hours/"+uuid.NewString(), nil).Want(t, 404, "not_found")
	for _, a := range []string{"settings.hours_saved", "settings.holiday_added", "settings.holiday_removed"} {
		if w.audited(a) != 1 {
			t.Errorf("%s audited %d times", a, w.audited(a))
		}
	}
}

func TestSecurityAndPlan(t *testing.T) {
	w := newWorld(t)
	if r := w.admin.Do("GET", app+"/settings/security", nil).Want(t, 200, ""); r.Body["idleMinutes"] != 30.0 || r.Body["supportAccess"] != "approval" || r.Body["passwordDays"] != 90.0 {
		t.Fatal(r.Raw)
	}
	w.admin.Do("PUT", app+"/settings/security", body{"idleMinutes": 15, "staffSecondCheck": true, "supportAccess": "never", "passwordDays": 180}).Want(t, 200, "")
	// Saving drops the cached answer at once.
	if r := w.admin.Do("GET", app+"/settings/security", nil); r.Body["idleMinutes"] != 15.0 || r.Body["staffSecondCheck"] != true || r.Body["supportAccess"] != "never" || r.Body["passwordDays"] != 180.0 {
		t.Fatal(r.Raw)
	}
	for field, b := range map[string]body{
		"idleMinutes":   {"idleMinutes": 4, "supportAccess": "approval"},
		"supportAccess": {"idleMinutes": 15, "supportAccess": "always"},
	} {
		if r := w.admin.Do("PUT", app+"/settings/security", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	if r := w.admin.Do("PUT", app+"/settings/security", body{"idleMinutes": 61, "supportAccess": "approval"}); r.Field("idleMinutes") == "" {
		t.Error(r.Raw)
	}
	r := w.admin.Do("GET", app+"/settings/plan", nil).Want(t, 200, "")
	if r.Body["plan"] != "Hospital Standard" || r.Body["limits"].(map[string]any)["branches"] != 2.0 {
		t.Fatal(r.Raw)
	}
}

func TestNoPlanYet(t *testing.T) {
	s := apitest.New(t)
	slug := "s" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Bare")
	s.Admin(slug).Do("GET", app+"/settings/plan", nil).Want(t, 402, "no_plan")
}

// Every settings route: staff without the admin role are refused, and so is the signed-out browser.
func TestOnlyAdmins(t *testing.T) {
	w := newWorld(t)
	staff, out := w.Staff(w.slug), w.Hospital(w.slug)
	routes := map[string]string{
		"GET /setup": "", "GET /settings/profile": "", "PUT /settings/profile": "", "GET /settings/branches": "",
		"POST /settings/branches": "", "PUT /settings/branches/" + uuid.NewString(): "", "GET /settings/tax": "", "PUT /settings/tax": "",
		"GET /settings/hours/" + uuid.NewString(): "", "PUT /settings/hours/" + uuid.NewString(): "",
		"POST /settings/hours/" + uuid.NewString() + "/holidays": "", "DELETE /settings/holidays/" + uuid.NewString(): "",
		"GET /settings/security": "", "PUT /settings/security": "", "GET /settings/plan": "",
		"GET /settings/departments": "", "POST /settings/departments": "", "PUT /settings/departments/" + uuid.NewString(): "",
		"GET /settings/tariffs": "", "POST /settings/tariffs": "", "PUT /settings/tariffs/" + uuid.NewString(): "",
		"PUT /settings/tariffs/" + uuid.NewString() + "/branches/" + uuid.NewString(): "", "GET /settings/tariffs.csv": "", "POST /settings/tariffs.csv": "",
		"GET /account": "", "PUT /account/org": "", "PUT /account/contact": "", "PUT /account/bank": "", "PUT /account/kyc/pan": "", "GET /account/kyc/pan/file": "",
	}
	for route := range routes {
		method, path, _ := strings.Cut(route, " ")
		staff.Do(method, app+path, body{}).Want(t, 403, "forbidden")
		out.Do(method, app+path, body{}).Want(t, 401, "not_signed_in")
	}
	// Each person's own account pages, not the hospital's settings (hospitalauth tests them).
	personal := map[string]bool{app + "/account/support-access": true, app + "/account/me": true, app + "/account/owner/transfer": true, app + "/account/owner/transfer/confirm": true}
	n := 0
	for _, r := range w.Routes {
		if strings.HasPrefix(r.Path, app+"/settings") || strings.HasPrefix(r.Path, app+"/account/") && !personal[r.Path] || r.Path == app+"/account" || r.Path == app+"/setup" {
			n++
		}
	}
	if n != len(routes) {
		t.Errorf("%d settings routes, %d tested", n, len(routes))
	}
}

// Another hospital's admin sees only their own settings, and can't touch this one's branches or holidays.
func TestHospitalsAreSeparate(t *testing.T) {
	w := newWorld(t)
	main := w.branches()[0]["id"].(string)
	w.admin.Do("PUT", app+"/settings/profile", goodProfile).Want(t, 200, "")
	hid := w.admin.Do("POST", app+"/settings/hours/"+main+"/holidays", body{"name": "Holi", "day": "2027-03-22"}).Want(t, 201, "").Body["holiday"].(map[string]any)["id"].(string)
	w.admin.Do("PUT", app+"/settings/security", body{"idleMinutes": 5, "supportAccess": "never"}).Want(t, 200, "")

	slug := "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	w.AddHospital(slug, "Moon")
	moon := w.Admin(slug)
	if p := moon.Do("GET", app+"/settings/profile", nil).Want(t, 200, "").Body["profile"].(map[string]any); p["legalName"] != "" {
		t.Error("saw the other hospital's profile")
	}
	if bs := moon.Do("GET", app+"/settings/branches", nil).Want(t, 200, "").Body["branches"].([]any); len(bs) != 0 {
		t.Error(bs)
	}
	moon.Do("GET", app+"/settings/hours/"+main, nil).Want(t, 404, "not_found")
	moon.Do("PUT", app+"/settings/branches/"+main, body{"name": "Taken", "area": "x", "active": true}).Want(t, 404, "not_found")
	moon.Do("POST", app+"/settings/hours/"+main+"/holidays", body{"name": "X", "day": "2027-03-23"}).Want(t, 404, "not_found")
	moon.Do("DELETE", app+"/settings/holidays/"+hid, nil).Want(t, 404, "not_found")
	if r := moon.Do("GET", app+"/settings/security", nil); r.Body["idleMinutes"] != 30.0 {
		t.Error(r.Raw)
	}
	if bs := w.branches(); bs[0]["name"] != "Main" {
		t.Error(bs)
	}
}
