package settings_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"hms/internal/apitest"
)

func (w *world) department(name string) string {
	w.t.Helper()
	main := w.branches()[0]["id"].(string)
	r := w.admin.Do("POST", app+"/settings/departments", body{"branchId": main, "name": name, "location": "OPD 2", "clinical": true, "headId": ""}).Want(w.t, 201, "")
	return r.Body["department"].(map[string]any)["id"].(string)
}

// taxIDs saves the default list and returns each tax type's id by name.
func (w *world) taxIDs() map[string]string {
	w.t.Helper()
	b := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation", "code": "9993", "exempt": true},
		{"service": "Medicines", "code": "3004", "exempt": false, "rate": "5"},
	}}
	out := map[string]string{}
	for _, x := range w.admin.Do("PUT", app+"/settings/tax", b).Want(w.t, 200, "").Body["rules"].([]any) {
		m := x.(map[string]any)
		out[m["service"].(string)] = m["id"].(string)
	}
	return out
}

func TestDepartments(t *testing.T) {
	w := newWorld(t)
	main := w.branches()[0]["id"].(string)
	if w.steps()["departments"] {
		t.Fatal("done before any department")
	}
	add := func(b body) apitest.Reply { return w.admin.Do("POST", app+"/settings/departments", b) }
	r := add(body{"branchId": main, "name": "Cardiology", "location": "OPD 2 · 1st floor", "clinical": true, "headId": w.admin.UserID.String()}).Want(t, 201, "")
	id := r.Body["department"].(map[string]any)["id"].(string)
	add(body{"branchId": main, "name": "cardiology", "clinical": true}).Want(t, 409, "department_exists")
	if r := add(body{"branchId": main, "name": "Lab", "headId": uuid.NewString()}); r.Field("headId") == "" {
		t.Error("a stranger as head:", r.Raw)
	}
	if r := add(body{"branchId": uuid.NewString(), "name": "Lab"}); r.Field("branchId") == "" {
		t.Error(r.Raw)
	}
	if r := add(body{"branchId": main, "name": "", "location": strings.Repeat("x", 101), "headId": "nope"}); r.Field("name") == "" || r.Field("location") == "" || r.Field("headId") == "" {
		t.Error(r.Raw)
	}
	if !w.steps()["departments"] {
		t.Error("departments step not done")
	}

	r = w.admin.Do("GET", app+"/settings/departments?branch="+main, nil).Want(t, 200, "")
	deps := r.Body["departments"].([]any)
	if len(deps) != 1 || deps[0].(map[string]any)["headId"] != w.admin.UserID.String() || len(r.Body["people"].([]any)) != 1 {
		t.Fatal(r.Raw)
	}
	w.admin.Do("GET", app+"/settings/departments?branch=nope", nil).Want(t, 422, "invalid_input")

	w.admin.Do("PUT", app+"/settings/departments/"+id, body{"name": "Cardiology", "location": "", "clinical": true, "headId": "", "active": false}).Want(t, 200, "")
	if w.steps()["departments"] {
		t.Error("an inactive department still counts")
	}
	if r := w.admin.Do("PUT", app+"/settings/departments/"+id, body{"name": "Cardiology"}); r.Field("active") == "" {
		t.Error(r.Raw)
	}
	w.admin.Do("PUT", app+"/settings/departments/"+uuid.NewString(), body{"name": "X", "active": true}).Want(t, 404, "not_found")
	if w.audited("settings.department_added") != 1 || w.audited("settings.department_changed") != 1 {
		t.Error("not audited")
	}
}

func TestTariffs(t *testing.T) {
	w := newWorld(t)
	dep := w.department("Cardiology")
	add := func(b body) apitest.Reply { return w.admin.Do("POST", app+"/settings/tariffs", b) }
	add(body{"code": "CONS-GEN", "name": "Consultation", "taxRuleId": uuid.NewString(), "pricePaise": 50000}).Want(t, 409, "tax_first")
	tax := w.taxIDs()

	r := add(body{"code": "cons-gen", "name": "Consultation", "departmentId": dep, "taxRuleId": tax["Consultation"], "pricePaise": 50000}).Want(t, 201, "")
	id := r.Body["tariff"].(map[string]any)["id"].(string)
	if r.Body["tariff"].(map[string]any)["code"] != "CONS-GEN" {
		t.Error(r.Raw)
	}
	add(body{"code": "CONS-GEN", "name": "Again", "taxRuleId": tax["Consultation"], "pricePaise": 1}).Want(t, 409, "code_exists")
	for field, b := range map[string]body{
		"code":         {"code": "has space", "name": "X", "taxRuleId": tax["Medicines"], "pricePaise": 1},
		"pricePaise":   {"code": "X1", "name": "X", "taxRuleId": tax["Medicines"], "pricePaise": -1},
		"taxRuleId":    {"code": "X2", "name": "X", "taxRuleId": uuid.NewString(), "pricePaise": 1},
		"departmentId": {"code": "X3", "name": "X", "taxRuleId": tax["Medicines"], "departmentId": uuid.NewString(), "pricePaise": 1},
		"name":         {"code": "X4", "name": "", "taxRuleId": tax["Medicines"], "pricePaise": 1},
	} {
		if r := add(b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	if r := add(body{"code": "X5", "name": "X", "taxRuleId": tax["Medicines"], "pricePaise": 100000001}); r.Field("pricePaise") == "" {
		t.Error(r.Raw)
	}
	if !w.steps()["fees"] {
		t.Error("fees step not done")
	}

	// The department card lists its services.
	deps := w.admin.Do("GET", app+"/settings/departments", nil).Body["departments"].([]any)
	if s := deps[0].(map[string]any)["services"].([]any); len(s) != 1 || s[0] != "Consultation" {
		t.Error(deps)
	}

	// A branch's own price, then back to the main one.
	lake := w.admin.Do("POST", app+"/settings/branches", body{"name": "Salt Lake", "area": "Sector V"}).Want(t, 201, "").Body["branch"].(map[string]any)["id"].(string)
	price := func(branch string) map[string]any {
		return w.admin.Do("GET", app+"/settings/tariffs?branch="+branch, nil).Want(t, 200, "").Body["tariffs"].([]any)[0].(map[string]any)
	}
	w.admin.Do("PUT", app+"/settings/tariffs/"+id+"/branches/"+lake, body{"pricePaise": 60000}).Want(t, 204, "")
	if p := price(lake); p["branchPaise"] != 60000.0 || p["pricePaise"] != 50000.0 {
		t.Error(p)
	}
	if p := price(w.branches()[0]["id"].(string)); p["branchPaise"] != nil {
		t.Error("main branch got Salt Lake's price", p)
	}
	w.admin.Do("PUT", app+"/settings/tariffs/"+id+"/branches/"+lake, body{"pricePaise": nil}).Want(t, 204, "")
	if p := price(lake); p["branchPaise"] != nil {
		t.Error(p)
	}
	if r := w.admin.Do("PUT", app+"/settings/tariffs/"+id+"/branches/"+lake, body{"pricePaise": -5}); r.Field("pricePaise") == "" {
		t.Error(r.Raw)
	}
	w.admin.Do("PUT", app+"/settings/tariffs/"+uuid.NewString()+"/branches/"+lake, body{"pricePaise": 1}).Want(t, 404, "not_found")
	w.admin.Do("PUT", app+"/settings/tariffs/"+id+"/branches/"+uuid.NewString(), body{"pricePaise": 1}).Want(t, 404, "not_found")

	w.admin.Do("PUT", app+"/settings/tariffs/"+id, body{"name": "OPD consultation", "departmentId": dep, "taxRuleId": tax["Consultation"], "pricePaise": 55000, "active": true}).Want(t, 204, "")
	w.admin.Do("PUT", app+"/settings/tariffs/"+uuid.NewString(), body{"name": "X", "taxRuleId": tax["Consultation"], "pricePaise": 1, "active": true}).Want(t, 404, "not_found")

	// A tax type still used by a price can't be removed; renaming it keeps the link.
	only := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"id": tax["Medicines"], "service": "Medicines", "exempt": false, "rate": "5"}}}
	w.admin.Do("PUT", app+"/settings/tax", only).Want(t, 409, "tax_in_use")
	renamed := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"id": tax["Medicines"], "service": "Consultation", "exempt": false, "rate": "5"},
		{"id": tax["Consultation"], "service": "Doctor visits", "exempt": true},
	}}
	w.admin.Do("PUT", app+"/settings/tax", renamed).Want(t, 200, "")
	if p := price(lake); p["taxRuleId"] != tax["Consultation"] {
		t.Error("lost its tax type", p)
	}
	for _, a := range []string{"settings.tariff_added", "settings.tariff_changed"} {
		if w.audited(a) != 1 {
			t.Errorf("%s audited %d times", a, w.audited(a))
		}
	}
	if w.audited("settings.branch_price_set") != 2 {
		t.Error("branch prices not audited")
	}
}

const goodCSV = "code,name,department,tax,price,price: Main\n" +
	"CONS-GEN,General consultation,Cardiology,Consultation,500,\n" +
	"ECG,ECG,cardiology,consultation,\"1,250.50\",1300\n"

func TestImportAndExport(t *testing.T) {
	w := newWorld(t)
	w.department("Cardiology")
	w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(goodCSV)).Want(t, 409, "tax_first")
	w.taxIDs()

	r := w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(goodCSV)).Want(t, 200, "")
	if r.Body["added"] != 2.0 || r.Body["updated"] != 0.0 {
		t.Fatal(r.Raw)
	}
	// The same file again updates, adds nothing.
	if r := w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(goodCSV)).Want(t, 200, ""); r.Body["updated"] != 2.0 {
		t.Error(r.Raw)
	}
	main := w.branches()[0]["id"].(string)
	list := w.admin.Do("GET", app+"/settings/tariffs?branch="+main, nil).Body["tariffs"].([]any)
	ecg := list[1].(map[string]any)
	if len(list) != 2 || ecg["code"] != "ECG" || ecg["pricePaise"] != 125050.0 || ecg["branchPaise"] != 130000.0 || ecg["departmentId"] == nil {
		t.Fatal(list)
	}

	// Any bad row: nothing changes, and every problem is listed by row and column.
	bad := "code,name,department,tax,price,price: Nowhere\n" +
		"CONS-GEN,Changed,,Consultation,999,\n" +
		"bad code,,Oncology,GST 99,12.345,x\n" +
		"CONS-GEN,Dup,,Consultation,1,\n"
	r = w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(bad)).Want(t, 422, "csv_invalid")
	for _, k := range []string{"1.price: Nowhere", "3.code", "3.name", "3.department", "3.tax", "3.price", "4.code"} {
		if r.Field(k) == "" {
			t.Errorf("no problem for %s: %s", k, r.Raw)
		}
	}
	list = w.admin.Do("GET", app+"/settings/tariffs", nil).Body["tariffs"].([]any)
	if list[0].(map[string]any)["name"] != "General consultation" {
		t.Error("a bad file changed prices")
	}

	for name, file := range map[string]string{
		"empty":      "",
		"wrong head": "name,code\nx,y\n",
		"no rows":    "code,name,department,tax,price\n",
		"quotes":     "code,name,department,tax,price\nA,\"broken,,Consultation,1\n",
	} {
		if r := w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(file)); r.Code != 422 || len(r.Body["error"].(map[string]any)["fields"].(map[string]any)) == 0 {
			t.Errorf("%s: %s", name, r.Raw)
		}
	}
	w.admin.Do("POST", app+"/settings/tariffs.csv", body{"csv": goodCSV}).Want(t, 415, "not_csv")
	huge := "code,name,department,tax,price\n" + strings.Repeat("A,"+strings.Repeat("x", 100)+",,Consultation,1\n", 11000)
	w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(huge)).Want(t, 413, "too_big")
	many := "code,name,department,tax,price\n"
	for i := range 2001 {
		many += "C" + uuid.NewString()[:8] + string(rune('A'+i%26)) + ",X,,Consultation,1\n"
	}
	if r := w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV(many)); r.Code != 422 || !strings.Contains(r.Raw, "At most 2000 rows") {
		t.Error(r.Code)
	}

	// A name typed as a formula leaves as text.
	w.admin.Do("POST", app+"/settings/tariffs.csv", apitest.CSV("code,name,department,tax,price\nEVIL,\"=HYPERLINK(\"\"x\"\")\",,Consultation,1\n")).Want(t, 200, "")
	out := w.admin.Do("GET", app+"/settings/tariffs.csv", nil).Want(t, 200, "")
	if !strings.HasPrefix(out.Raw, "code,name,department,tax,price,price: Main\n") || !strings.Contains(out.Raw, "ECG,ECG,Cardiology,Consultation,1250.50,1300\n") ||
		!strings.Contains(out.Raw, `"'=HYPERLINK(""x"")"`) || out.Head.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Error(out.Raw)
	}
	if w.audited("settings.tariffs_imported") != 3 {
		t.Error("imports not audited")
	}
}

// Another hospital can't use this one's departments, tax types or prices, even by id.
func TestCatalogueIsTheHospitals(t *testing.T) {
	w := newWorld(t)
	dep := w.department("Cardiology")
	tax := w.taxIDs()
	id := w.admin.Do("POST", app+"/settings/tariffs", body{"code": "ECG", "name": "ECG", "departmentId": dep, "taxRuleId": tax["Consultation"], "pricePaise": 100}).Want(t, 201, "").Body["tariff"].(map[string]any)["id"].(string)

	slug := "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	mid := w.AddHospital(slug, "Moon")
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Moon Main', true)", mid); err != nil {
		t.Fatal(err)
	}
	moon := w.Admin(slug)
	moonTax := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"service": "Consultation", "exempt": true}}}
	moon.Do("PUT", app+"/settings/tax", moonTax).Want(t, 200, "")
	// Sun's tax id sent as Moon's own: refused, Sun's rule untouched.
	steal := body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{{"id": tax["Medicines"], "service": "Mine", "exempt": true}}}
	moon.Do("PUT", app+"/settings/tax", steal).Want(t, 409, "tax_changed")
	if r := moon.Do("POST", app+"/settings/tariffs", body{"code": "X", "name": "X", "taxRuleId": tax["Consultation"], "pricePaise": 1}); r.Field("taxRuleId") == "" {
		t.Error(r.Raw)
	}
	moonRule := moon.Do("GET", app+"/settings/tax", nil).Body["rules"].([]any)[0].(map[string]any)["id"].(string)
	if r := moon.Do("POST", app+"/settings/tariffs", body{"code": "X", "name": "X", "departmentId": dep, "taxRuleId": moonRule, "pricePaise": 1}); r.Field("departmentId") == "" {
		t.Error(r.Raw)
	}
	moon.Do("PUT", app+"/settings/tariffs/"+id, body{"name": "Mine", "taxRuleId": moonRule, "pricePaise": 1, "active": true}).Want(t, 404, "not_found")
	moon.Do("PUT", app+"/settings/departments/"+dep, body{"name": "Mine", "active": true}).Want(t, 404, "not_found")
	if l := moon.Do("GET", app+"/settings/tariffs", nil).Body["tariffs"].([]any); len(l) != 0 {
		t.Error(l)
	}
	if l := moon.Do("GET", app+"/settings/departments", nil).Body["departments"].([]any); len(l) != 0 {
		t.Error(l)
	}
	if out := moon.Do("GET", app+"/settings/tariffs.csv", nil); strings.Contains(out.Raw, "ECG") || strings.Contains(out.Raw, "Main\n") && !strings.Contains(out.Raw, "Moon Main") {
		t.Error(out.Raw)
	}
	// Sun's admin as Moon's department head: not one of Moon's people.
	moonBranch := moon.Do("GET", app+"/settings/branches", nil).Body["branches"].([]any)[0].(map[string]any)["id"].(string)
	if r := moon.Do("POST", app+"/settings/departments", body{"branchId": moonBranch, "name": "Lab", "headId": w.admin.UserID.String()}); r.Field("headId") == "" {
		t.Error(r.Raw)
	}
	if rules := w.admin.Do("GET", app+"/settings/tax", nil).Body["rules"].([]any); rules[1].(map[string]any)["service"] != "Medicines" {
		t.Error("Moon renamed Sun's rule", rules)
	}
}
