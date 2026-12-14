package wards_test

import (
	"context"
	"slices"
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
	t           *testing.T
	id, slug    string
	main, north string
	admin       *apitest.Browser
	tax         string
}

func newWorld(t *testing.T) *world { t.Helper(); return worldIn(t, apitest.New(t)) }

func worldIn(t *testing.T, s *apitest.Server) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "w" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var plan string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	for name, at := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(at); err != nil {
			t.Fatal(err)
		}
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	return w
}

// as signs in a staff member holding a role with perms at branch ("" = every branch).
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
	var at any
	if branch != "" {
		at = branch
	}
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, at); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	if branch == "" {
		b.Branch = w.main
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

// roomPrice adds a price-list row for a bed-day and returns its id.
func (w *world) roomPrice(code string, paise int) string {
	w.t.Helper()
	if w.tax == "" {
		rules := w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
			{"service": "Room", "code": "9993", "exempt": true}}}).Want(w.t, 200, "").Body["rules"].([]any)
		w.tax = rules[0].(map[string]any)["id"].(string)
	}
	r := w.admin.Do("POST", app+"/settings/tariffs", body{"code": code, "name": "Bed-day " + code, "taxRuleId": w.tax, "pricePaise": paise}).Want(w.t, 201, "")
	return r.Body["tariff"].(map[string]any)["id"].(string)
}

type ward struct {
	ID         string
	Name       string
	PricePaise any
	Active     bool
	Beds       []map[string]any
}

func board(t *testing.T, b *apitest.Browser, path string) []ward {
	t.Helper()
	var out []ward
	for _, x := range b.Do("GET", app+path, nil).Want(t, 200, "").Body["wards"].([]any) {
		m := x.(map[string]any)
		wd := ward{ID: m["id"].(string), Name: m["name"].(string), PricePaise: m["pricePaise"], Active: m["active"].(bool)}
		for _, bd := range m["beds"].([]any) {
			wd.Beds = append(wd.Beds, bd.(map[string]any))
		}
		out = append(out, wd)
	}
	return out
}

func codes(beds []map[string]any) (out []string) {
	for _, b := range beds {
		out = append(out, b["code"].(string))
	}
	return out
}

// Must be proven: a bed is added, then blocked.
func TestWardJourney(t *testing.T) {
	w := newWorld(t)
	price := w.roomPrice("ROOM-GEN", 150000)
	r := w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "Ward B", "kind": "general", "floor": "2nd", "tariffId": price}).Want(t, 201, "")
	wardID := r.Body["id"].(string)
	w.admin.Do("POST", app+"/wards/"+wardID+"/beds", body{"prefix": "b-", "from": 1, "count": 12}).Want(t, 201, "")
	got := board(t, w.admin, "/beds")
	if len(got) != 1 || got[0].Name != "Ward B" || got[0].PricePaise != 150000.0 || len(got[0].Beds) != 12 {
		t.Fatalf("%+v", got)
	}
	if c := codes(got[0].Beds); c[0] != "B-1" || c[1] != "B-2" || c[11] != "B-12" {
		t.Fatalf("not in number order: %v", c)
	}
	bed12 := got[0].Beds[11]["id"].(string)

	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "blocked", "reason": "Oxygen line repair"}).Want(t, 200, "")
	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "blocked", "reason": "Oxygen line repair"}).Want(t, 200, "") // same again: one audit row
	if b := board(t, w.admin, "/beds")[0].Beds[11]; b["status"] != "blocked" || b["blockReason"] != "Oxygen line repair" {
		t.Fatal(b)
	}
	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "cleaning"}).Want(t, 200, "")
	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "available"}).Want(t, 200, "")

	// Occupied comes only from an admission.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE beds SET status = 'occupied' WHERE id = $1", bed12); err != nil {
		t.Fatal(err)
	}
	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "available"}).Want(t, 409, "occupied")
	w.admin.Do("PUT", app+"/beds/"+bed12+"/active", body{"active": false}).Want(t, 409, "occupied")
	w.admin.Do("PUT", app+"/wards/"+wardID+"/active", body{"active": false}).Want(t, 409, "ward_in_use")
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE beds SET status = 'available' WHERE id = $1", bed12); err != nil {
		t.Fatal(err)
	}

	// Out of use: off the board, still in setup; then back.
	w.admin.Do("PUT", app+"/beds/"+bed12+"/active", body{"active": false}).Want(t, 200, "")
	if n := len(board(t, w.admin, "/beds")[0].Beds); n != 11 {
		t.Fatalf("board shows %d beds", n)
	}
	if n := len(board(t, w.admin, "/wards")[0].Beds); n != 12 {
		t.Fatalf("setup shows %d beds", n)
	}
	w.admin.Do("PUT", app+"/beds/"+bed12+"/status", body{"status": "cleaning"}).Want(t, 409, "bed_removed")
	w.admin.Do("PUT", app+"/beds/"+bed12+"/active", body{"active": true}).Want(t, 200, "")

	// Edit the ward; close and reopen it.
	other := w.roomPrice("ROOM-ICU", 600000)
	w.admin.Do("PUT", app+"/wards/"+wardID, body{"name": "ICU", "kind": "icu", "floor": "3rd", "tariffId": other}).Want(t, 200, "")
	if got := board(t, w.admin, "/beds")[0]; got.Name != "ICU" || got.PricePaise != 600000.0 {
		t.Fatal(got)
	}
	w.admin.Do("PUT", app+"/wards/"+wardID+"/active", body{"active": false}).Want(t, 200, "")
	if n := len(board(t, w.admin, "/beds")); n != 0 {
		t.Fatal("closed ward on the board")
	}
	w.admin.Do("POST", app+"/wards/"+wardID+"/beds", body{"prefix": "B-", "from": 13, "count": 1}).Want(t, 409, "ward_closed")
	w.admin.Do("PUT", app+"/wards/"+wardID+"/active", body{"active": true}).Want(t, 200, "")

	// Checklist step ticks once a bed exists.
	for _, x := range w.admin.Do("GET", app+"/setup", nil).Want(t, 200, "").Body["steps"].([]any) {
		if m := x.(map[string]any); m["key"] == "wards" && m["done"] != true {
			t.Error("wards step not done")
		}
	}
	for _, a := range []string{"wards.ward_added", "wards.beds_added", "wards.ward_saved", "wards.ward_closed", "wards.ward_opened", "wards.bed_removed", "wards.bed_restored"} {
		if w.audited(a) != 1 {
			t.Errorf("%s audited %d times", a, w.audited(a))
		}
	}
	if n := w.audited("wards.bed_status"); n != 3 {
		t.Errorf("bed_status audited %d times", n)
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	good := body{"branchId": w.main, "name": "Ward A", "kind": "general"}
	for field, v := range map[string]any{"name": " ", "kind": "dungeon", "floor": strings.Repeat("f", 31), "tariffId": "nope", "branchId": "x"} {
		b := body{}
		for k, x := range good {
			b[k] = x
		}
		b[field] = v
		if r := w.admin.Do("POST", app+"/wards", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %d %s", field, r.Code, r.Raw)
		}
	}
	w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "A\u200bB", "kind": "general"}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/wards", `{"name":`).Want(t, 400, "bad_json")
	w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "X", "kind": "general", "extra": 1}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": strings.Repeat("A", 2<<20), "kind": "general"}).Want(t, 413, "too_large")
	if r := w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "X", "kind": "general", "tariffId": uuid.NewString()}); r.Field("tariffId") == "" {
		t.Error("unknown price accepted", r.Raw)
	}
	w.admin.Do("POST", app+"/wards", body{"branchId": uuid.NewString(), "name": "X", "kind": "general"}).Want(t, 404, "not_found")
	var n int
	_ = w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM wards WHERE tenant_id = $1", w.id).Scan(&n)
	if n != 0 {
		t.Fatal("bad input saved a ward")
	}

	id := w.admin.Do("POST", app+"/wards", good).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "ward a", "kind": "icu"}).Want(t, 409, "ward_exists")
	w.admin.Do("POST", app+"/wards", body{"branchId": w.north, "name": "Ward A", "kind": "icu"}).Want(t, 201, "") // other branch: fine
	w.admin.Do("PUT", app+"/wards/"+id, body{"branchId": w.north, "name": "Ward A", "kind": "general"}).Want(t, 422, "invalid_input")

	beds := app + "/wards/" + id + "/beds"
	for field, b := range map[string]body{
		"prefix": {"prefix": "a b", "from": 1, "count": 1}, "from": {"prefix": "A", "from": 0, "count": 1},
		"count": {"prefix": "A", "from": 1, "count": 101},
	} {
		if r := w.admin.Do("POST", beds, b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("beds %s: %d %s", field, r.Code, r.Raw)
		}
	}
	if r := w.admin.Do("POST", beds, body{"prefix": "A", "from": 9990, "count": 20}); r.Field("count") == "" {
		t.Error(r.Raw)
	}
	w.admin.Do("POST", beds, body{"prefix": "A", "from": 1, "count": 5}).Want(t, 201, "")
	clash := w.admin.Do("POST", beds, body{"prefix": "a", "from": 4, "count": 5}).Want(t, 409, "bed_exists")
	if !strings.Contains(clash.Raw, "A4, A5") {
		t.Error(clash.Raw)
	}
	_ = w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM beds WHERE tenant_id = $1", w.id).Scan(&n)
	if n != 5 {
		t.Fatalf("%d beds: a refused batch must add none", n)
	}

	bed := board(t, w.admin, "/beds")[0].Beds[0]["id"].(string)
	for _, b := range []body{{"status": "occupied"}, {"status": "blocked"}, {"status": "available", "reason": "x"}, {"status": "blocked", "reason": strings.Repeat("r", 121)}} {
		w.admin.Do("PUT", app+"/beds/"+bed+"/status", b).Want(t, 422, "invalid_input")
	}
	w.admin.Do("PUT", app+"/beds/"+bed+"/active", body{}).Want(t, 422, "invalid_input")
	w.admin.Do("PUT", app+"/beds/"+uuid.NewString()+"/status", body{"status": "cleaning"}).Want(t, 404, "not_found")
}

func TestDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	run := func(method, path string, b body) []int {
		var wg sync.WaitGroup
		out := make([]int, 4)
		for i := range out {
			wg.Go(func() { out[i] = w.admin.Do(method, path, b).Code })
		}
		wg.Wait()
		slices.Sort(out)
		return out
	}
	if c := run("POST", app+"/wards", body{"branchId": w.main, "name": "Ward C", "kind": "general"}); !slices.Equal(c, []int{201, 409, 409, 409}) {
		t.Fatal("ward", c)
	}
	id := board(t, w.admin, "/wards")[0].ID
	if c := run("POST", app+"/wards/"+id+"/beds", body{"prefix": "C", "from": 1, "count": 10}); !slices.Equal(c, []int{201, 409, 409, 409}) {
		t.Fatal("beds", c)
	}
	if n := len(board(t, w.admin, "/beds")[0].Beds); n != 10 {
		t.Fatalf("%d beds", n)
	}
}

func TestRolesAndBranches(t *testing.T) {
	w := newWorld(t)
	mainWard := w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "Main ward", "kind": "general"}).Want(t, 201, "").Body["id"].(string)
	northWard := w.admin.Do("POST", app+"/wards", body{"branchId": w.north, "name": "North ward", "kind": "general"}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/wards/"+mainWard+"/beds", body{"prefix": "M", "from": 1, "count": 2}).Want(t, 201, "")
	w.admin.Do("POST", app+"/wards/"+northWard+"/beds", body{"prefix": "N", "from": 1, "count": 2}).Want(t, 201, "")
	mainBed := board(t, w.admin, "/beds")[0].Beds[0]["id"].(string)
	w.admin.Branch = w.north
	northBed := board(t, w.admin, "/beds")[0].Beds[0]["id"].(string)

	nobody := w.as("", "patient:read")
	nurse := w.as(w.main, "bed:manage")
	planner := w.as(w.main, "ward:manage")
	for _, c := range []struct{ method, path string }{
		{"GET", "/beds"}, {"PUT", "/beds/" + mainBed + "/status"}, {"GET", "/wards"}, {"POST", "/wards"}, {"PUT", "/wards/" + mainWard},
		{"PUT", "/wards/" + mainWard + "/active"}, {"POST", "/wards/" + mainWard + "/beds"}, {"PUT", "/beds/" + mainBed + "/active"},
	} {
		nobody.Do(c.method, app+c.path, body{}).Want(t, 403, "forbidden")
	}
	// The nurse runs the board but can't set up wards.
	if got := board(t, nurse, "/beds"); len(got) != 1 || got[0].Name != "Main ward" {
		t.Fatalf("nurse sees %+v", got)
	}
	nurse.Do("PUT", app+"/beds/"+mainBed+"/status", body{"status": "cleaning"}).Want(t, 200, "")
	nurse.Do("GET", app+"/wards", nil).Want(t, 403, "forbidden")
	nurse.Do("POST", app+"/wards/"+mainWard+"/beds", body{"prefix": "M", "from": 3, "count": 1}).Want(t, 403, "forbidden")
	// Main's people can't reach North's board, wards or beds.
	nurse.Do("GET", app+"/beds?branch="+w.north, nil).Want(t, 404, "not_found")
	nurse.Do("PUT", app+"/beds/"+northBed+"/status", body{"status": "cleaning"}).Want(t, 404, "not_found")
	planner.Do("POST", app+"/wards", body{"branchId": w.north, "name": "X", "kind": "general"}).Want(t, 404, "not_found")
	planner.Do("PUT", app+"/wards/"+northWard, body{"name": "X", "kind": "general"}).Want(t, 404, "not_found")
	planner.Do("POST", app+"/wards/"+northWard+"/beds", body{"prefix": "N", "from": 9, "count": 1}).Want(t, 404, "not_found")
	planner.Do("PUT", app+"/beds/"+northBed+"/active", body{"active": false}).Want(t, 404, "not_found")
	planner.Do("POST", app+"/wards/"+mainWard+"/beds", body{"prefix": "M", "from": 3, "count": 1}).Want(t, 201, "")
	planner.Do("PUT", app+"/beds/"+mainBed+"/status", body{"status": "available"}).Want(t, 403, "forbidden")
	if got := board(t, planner, "/wards"); len(got) != 1 || len(got[0].Beds) != 3 {
		t.Fatalf("planner sees %+v", got)
	}
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	price := w.roomPrice("ROOM-GEN", 150000)
	id := w.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "Ward B", "kind": "general", "tariffId": price}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/wards/"+id+"/beds", body{"prefix": "B", "from": 1, "count": 2}).Want(t, 201, "")
	bed := board(t, w.admin, "/beds")[0].Beds[0]["id"].(string)

	moon := worldIn(t, w.Server)
	if got := board(t, moon.admin, "/beds"); len(got) != 0 {
		t.Fatalf("moon sees %+v", got)
	}
	moon.admin.Do("GET", app+"/beds?branch="+w.main, nil).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/wards/"+id, body{"name": "Taken", "kind": "icu"}).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/wards/"+id+"/active", body{"active": false}).Want(t, 404, "not_found")
	moon.admin.Do("POST", app+"/wards/"+id+"/beds", body{"prefix": "X", "from": 1, "count": 1}).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/beds/"+bed+"/status", body{"status": "blocked", "reason": "x"}).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/beds/"+bed+"/active", body{"active": false}).Want(t, 404, "not_found")
	moon.admin.Do("POST", app+"/wards", body{"branchId": w.main, "name": "Sneaky", "kind": "general"}).Want(t, 404, "not_found")
	if r := moon.admin.Do("POST", app+"/wards", body{"branchId": moon.main, "name": "Mine", "kind": "general", "tariffId": price}); r.Field("tariffId") == "" {
		t.Error("another hospital's price accepted", r.Raw)
	}
	got := board(t, w.admin, "/beds")
	if got[0].Name != "Ward B" || got[0].Beds[0]["status"] != "available" || len(got[0].Beds) != 2 {
		t.Fatalf("sun changed: %+v", got)
	}
}
