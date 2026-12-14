package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/apitest"
	"hms/internal/inventory"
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
	t        *testing.T
	id, slug string
	admin    *apitest.Browser
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	w := &world{Server: s, t: t, slug: "i" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	w.admin = s.Admin(w.slug)
	return w
}

func (w *world) as(perms ...string) *apitest.Browser {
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
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id) VALUES ($1, $2, $3)", w.id, b.UserID, role); err != nil {
		w.t.Fatal(err)
	}
	return b
}

func (w *world) audited(action string) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func dolo(kv ...any) body {
	b := body{"key": uuid.NewString(), "code": "dolo650", "name": "Dolo 650", "kind": "medicine", "generic": "Paracetamol", "manufacturer": "Micro Labs",
		"form": "Tablet", "strength": "650 mg", "hsn": "3004", "gstBp": 500, "schedule": "otc", "barcode": "8901000000011", "baseUnit": "tablet",
		"batchTracked": true, "chargeable": true, "units": []body{{"name": "strip", "perBase": 15}}}
	for i := 0; i+1 < len(kv); i += 2 {
		b[kv[i].(string)] = kv[i+1]
	}
	return b
}

func (w *world) list(b *apitest.Browser, query string) []map[string]any {
	w.t.Helper()
	var out []map[string]any
	for _, x := range b.Do("GET", app+"/items"+query, nil).Want(w.t, 200, "").Body["items"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func names(items []map[string]any) []string {
	var out []string
	for _, x := range items {
		out = append(out, x["name"].(string))
	}
	return out
}

func TestItemList(t *testing.T) {
	w := newWorld(t)
	if len(w.list(w.admin, "")) != 0 {
		t.Fatal("not empty")
	}
	cat := w.admin.Do("POST", app+"/items/categories", body{"name": "Analgesics"}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/items/categories", body{"name": "analgesics"}).Want(t, 409, "category_exists")

	add := dolo("categoryId", cat)
	id := w.admin.Do("POST", app+"/items", add).Want(t, 201, "").Body["id"].(string)
	if again := w.admin.Do("POST", app+"/items", add).Want(t, 200, ""); again.Body["id"] != id {
		t.Fatal("replay made another")
	}
	w.admin.Do("POST", app+"/items", dolo("barcode", "")).Want(t, 409, "code_taken")
	w.admin.Do("POST", app+"/items", dolo("code", "D2")).Want(t, 409, "barcode_taken")
	w.admin.Do("POST", app+"/items", body{"key": uuid.NewString(), "code": "GLV-M", "name": "Gloves, medium", "kind": "consumable", "gstBp": 1800,
		"schedule": "h", "baseUnit": "pair", "batchTracked": false, "chargeable": true, "units": []body{}}).Want(t, 201, "")
	w.admin.Do("POST", app+"/items", dolo("code", "AUG", "name", "Augmentin 625 Duo", "generic", "Amoxicillin + Clavulanic acid", "strength", "625 mg", "schedule", "h", "barcode", "")).Want(t, 201, "")

	one := w.admin.Do("GET", app+"/items/"+id, nil).Want(t, 200, "").Body
	if one["code"] != "DOLO650" || one["units"].([]any)[0].(map[string]any)["perBase"] != 15.0 || one["categoryId"] != cat {
		t.Fatal(one)
	}
	for q, want := range map[string]string{"?q=para": "Dolo 650", "?q=AMOX": "Augmentin 625 Duo", "?q=8901000000011": "Dolo 650", "?q=650+mg": "Dolo 650",
		"?kind=consumable": "Gloves, medium", "?rx=rx": "Augmentin 625 Duo", "?rx=otc": "Dolo 650"} {
		if got := names(w.list(w.admin, q)); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v", q, got)
		}
	}
	// Non-medicines carry no drug schedule whatever is sent.
	if g := w.list(w.admin, "?kind=consumable")[0]; g["schedule"] != "none" {
		t.Fatal(g)
	}

	edit := dolo("version", 1, "gstBp", 1800, "schedule", "h", "categoryId", cat)
	delete(edit, "key")
	w.admin.Do("PUT", app+"/items/"+id, edit).Want(t, 200, "")
	w.admin.Do("PUT", app+"/items/"+id, edit).Want(t, 409, "stale")
	w.admin.Do("PUT", app+"/items/"+id+"/active", body{"active": false}).Want(t, 204, "")
	if got := names(w.list(w.admin, "")); len(got) != 2 {
		t.Fatal("inactive still listed:", got)
	}
	if got := names(w.list(w.admin, "?status=inactive")); len(got) != 1 {
		t.Fatal(got)
	}
	r := w.admin.Do("GET", app+"/items", nil).Want(t, 200, "")
	if c := r.Body["counts"].(map[string]any); c["active"] != 2.0 || c["inactive"] != 1.0 || c["rx"] != 1.0 {
		t.Fatal(c)
	}
	var detail string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT details::text FROM tenant_audit_log WHERE tenant_id = $1 AND action = 'items.edited'", w.id).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, "500→1800") || !strings.Contains(detail, "otc→h") {
		t.Fatal(detail)
	}
	if w.audited("items.added") != 3 || w.audited("items.deactivated") != 1 || w.audited("items.category_added") != 1 {
		t.Fatal("audit")
	}

	// Other modules search through Go.
	err := w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
		found, err := inventory.Search(ctx, tx, "augm", "medicine", 10)
		if err != nil || len(found) != 1 || !found[0].Rx() {
			t.Errorf("search: %v %v", found, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

const head = "code,name,kind,generic,manufacturer,form,strength,base unit,pack 1,size 1,pack 2,size 2,hsn,gst %,schedule,barcode,category,batch tracked,chargeable\n"

func TestUpload(t *testing.T) {
	w := newWorld(t)
	tpl := w.admin.Do("GET", app+"/items.csv", nil).Want(t, 200, "")
	if tpl.Raw != head {
		t.Fatalf("template: %q", tpl.Raw)
	}
	var sb strings.Builder
	sb.WriteString(head)
	for i := range 200 {
		fmt.Fprintf(&sb, "MED%03d,Test Medicine %d,medicine,Test Salt %d,Test Labs,Tablet,%d mg,tablet,strip,10,box,100,3004,5%%,H,89010000%05d,Tablets,,\n", i, i, i, 100+i, i)
	}
	sb.WriteString("GLOVE,\"Gloves, medium\",consumable,,,,,pair,box,50,,,4015,18,,,Consumables,no,yes\n")
	r := w.admin.Do("POST", app+"/items.csv", apitest.CSV(sb.String())).Want(t, 200, "")
	if r.Body["added"] != 201.0 {
		t.Fatal(r.Raw)
	}
	if got := names(w.list(w.admin, "?q=test+salt+17")); len(got) != 11 { // 17, 170–179
		t.Fatal(len(got), got)
	}
	g := w.list(w.admin, "?q=gloves")[0]
	if g["batchTracked"] != false || g["gstBp"] != 1800.0 || g["schedule"] != "none" || len(g["units"].([]any)) != 1 {
		t.Fatal(g)
	}
	m := w.list(w.admin, "?q=med007")[0]
	if m["batchTracked"] != true || m["schedule"] != "h" || len(m["units"].([]any)) != 2 {
		t.Fatal(m)
	}

	// Download, change one price-free field, upload again: rows update by code.
	out := w.admin.Do("GET", app+"/items.csv", nil).Want(t, 200, "").Raw
	again := w.admin.Do("POST", app+"/items.csv", apitest.CSV(strings.Replace(out, "Test Medicine 7,", "Test Medicine Seven,", 1))).Want(t, 200, "")
	if again.Body["added"] != 0.0 || again.Body["updated"] != 201.0 || len(w.list(w.admin, "?q=seven")) != 1 {
		t.Fatal(again.Raw)
	}

	// One bad file changes nothing and names every problem.
	bad := head + "X1,Ok item,medicine,,,,,tablet,,,,,3004,5,OTC,,,,\n" +
		"x 2,,medicine,,,,,tablet,,,,,30,12,Z,!,,maybe,\n" +
		"X1,Dup,linen,,,,,piece,strip,1,,,,0,,,,,\n"
	r = w.admin.Do("POST", app+"/items.csv", apitest.CSV(bad)).Want(t, 422, "csv_invalid")
	f := r.Body["error"].(map[string]any)["fields"].(map[string]any)
	for _, k := range []string{"3.code", "3.name", "3.hsn", "3.gst %", "3.schedule", "3.barcode", "3.batch tracked", "4.code", "4.pack 1"} {
		if f[k] == nil {
			t.Errorf("no problem for %s: %v", k, f)
		}
	}
	if len(w.list(w.admin, "?q=ok+item")) != 0 {
		t.Fatal("a bad file imported rows")
	}
	w.admin.Do("POST", app+"/items.csv", apitest.CSV("name,code\n")).Want(t, 422, "csv_invalid")
	w.admin.Do("POST", app+"/items.csv", body{"x": 1}).Want(t, 415, "not_csv")
	w.admin.Do("POST", app+"/items.csv", apitest.CSV(head+strings.Repeat("x", 2<<20))).Want(t, 413, "too_big")
	// A barcode already on another item is reported against its row.
	r = w.admin.Do("POST", app+"/items.csv", apitest.CSV(head+"NEW1,New,medicine,,,,,tablet,,,,,,5,OTC,8901000000001,,,\n")).Want(t, 422, "csv_invalid")
	if r.Body["error"].(map[string]any)["fields"].(map[string]any)["2.barcode"] == nil {
		t.Fatal(r.Raw)
	}
	if w.audited("items.imported") != 2 {
		t.Fatal("audit")
	}

	// Search stays quick on a full list.
	start := time.Now()
	w.list(w.admin, "?q=salt+19")
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatal("search took", took)
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	for name, b := range map[string]body{
		"no key":        dolo("key", ""),
		"bad code":      dolo("code", "a b"),
		"no name":       dolo("name", " "),
		"bad kind":      dolo("kind", "drug"),
		"bad hsn":       dolo("hsn", "30"),
		"old gst":       dolo("gstBp", 1200),
		"no schedule":   dolo("schedule", ""),
		"bad barcode":   dolo("barcode", "x!"),
		"long unit":     dolo("baseUnit", strings.Repeat("u", 21)),
		"small pack":    dolo("units", []body{{"name": "strip", "perBase": 1}}),
		"same pack":     dolo("units", []body{{"name": "strip", "perBase": 10}, {"name": "Strip", "perBase": 20}}),
		"too many":      dolo("units", []body{{"name": "a", "perBase": 2}, {"name": "b", "perBase": 3}, {"name": "c", "perBase": 4}}),
		"bad category":  dolo("categoryId", "x"),
		"long generic":  dolo("generic", strings.Repeat("g", 121)),
		"control chars": dolo("name", "Dolo\x00"),
	} {
		if r := w.admin.Do("POST", app+"/items", b); r.Code != 422 {
			t.Errorf("%s: %d %s", name, r.Code, r.Raw)
		}
	}
	w.admin.Do("POST", app+"/items", dolo("categoryId", uuid.NewString())).Want(t, 404, "not_found")
	w.admin.Do("GET", app+"/items?kind=drug", nil).Want(t, 422, "invalid_input")
	w.admin.Do("GET", app+"/items?status=gone", nil).Want(t, 422, "invalid_input")
	w.admin.Do("GET", app+"/items/x", nil).Want(t, 404, "not_found")
	w.admin.Do("PUT", app+"/items/"+uuid.NewString()+"/active", body{}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/items/categories", body{"name": ""}).Want(t, 422, "invalid_input")
}

func TestDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	b := dolo()
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = w.admin.Do("POST", app+"/items", b).Code }()
	}
	wg.Wait()
	if n := len(w.list(w.admin, "")); n != 1 {
		t.Fatal(n, codes)
	}
}

func TestRoles(t *testing.T) {
	w := newWorld(t)
	id := w.admin.Do("POST", app+"/items", dolo()).Want(t, 201, "").Body["id"].(string)
	viewer := w.as("stock:view")
	if len(w.list(viewer, "")) != 1 {
		t.Fatal("viewer sees nothing")
	}
	if r := viewer.Do("GET", app+"/items", nil); r.Body["canEdit"] != false {
		t.Fatal(r.Raw)
	}
	viewer.Do("POST", app+"/items", dolo("code", "X")).Want(t, 403, "forbidden")
	viewer.Do("PUT", app+"/items/"+id+"/active", body{"active": false}).Want(t, 403, "forbidden")
	viewer.Do("GET", app+"/items.csv", nil).Want(t, 403, "forbidden")
	viewer.Do("POST", app+"/items/categories", body{"name": "X"}).Want(t, 403, "forbidden")
	nobody := w.as("patient:read")
	nobody.Do("GET", app+"/items", nil).Want(t, 403, "forbidden")
	nobody.Do("GET", app+"/items/"+id, nil).Want(t, 403, "forbidden")
}

func TestIsolation(t *testing.T) {
	w, other := newWorld(t), newWorld(t)
	id := w.admin.Do("POST", app+"/items", dolo()).Want(t, 201, "").Body["id"].(string)
	cat := w.admin.Do("POST", app+"/items/categories", body{"name": "Mine"}).Want(t, 201, "").Body["id"].(string)
	other.admin.Do("GET", app+"/items/"+id, nil).Want(t, 404, "not_found")
	edit := dolo("version", 1)
	delete(edit, "key")
	other.admin.Do("PUT", app+"/items/"+id, edit).Want(t, 404, "not_found")
	other.admin.Do("PUT", app+"/items/"+id+"/active", body{"active": false}).Want(t, 404, "not_found")
	other.admin.Do("POST", app+"/items", dolo("categoryId", cat)).Want(t, 404, "not_found")
	// Codes and barcodes are per hospital.
	other.admin.Do("POST", app+"/items", dolo()).Want(t, 201, "")
	if len(w.list(other.admin, "")) != 1 || strings.Contains(other.admin.Do("GET", app+"/items.csv", nil).Raw, id) {
		t.Fatal("sees the other hospital's items")
	}
}
