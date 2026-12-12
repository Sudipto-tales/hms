package modules_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/apitest"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/testenv"
)

const base = "/api/v1/platform"

type body = apitest.Body

var ctx = context.Background()

// world is the real API, plus one route per module as later steps will add them.
type world struct {
	*apitest.Server
	owner   *apitest.Browser
	mods    *modules.Service
	tenants *tenant.Service
	app     http.Handler
	slow    chan struct{} // a ?slow request waits for this
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	cfg, _ := testenv.Open(t)
	tenants, err := tenant.Open(cfg, s.Deps, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Server: s, owner: s.As("owner"), mods: modules.Open(s.Deps, tenants), tenants: tenants, slow: make(chan struct{})}
	mux := chi.NewRouter()
	mux.Route(tenant.Prefix, func(r chi.Router) {
		r.Use(tenants.Realm)
		rt := access.NewRouter(r, tenant.Prefix, func(_ http.ResponseWriter, r *http.Request, rule access.Rule) (*http.Request, error) {
			if rule.Public {
				return r, nil
			}
			return r, &httpx.Error{Status: http.StatusUnauthorized, Code: "not_signed_in"}
		})
		for _, m := range modules.Catalogue {
			in := rt.Module(m.Key, w.mods.Gate)
			in.Handle("GET", "/"+m.Key, access.Public(), func(w2 http.ResponseWriter, r *http.Request) error {
				if r.URL.Query().Has("slow") {
					<-w.slow
				}
				if r.URL.Query().Has("crash") {
					panic("crash")
				}
				w2.WriteHeader(http.StatusOK)
				return nil
			})
			in.Handle("GET", "/private/"+m.Key, access.SignedIn(), func(http.ResponseWriter, *http.Request) error { return nil })
		}
		if len(rt.Routes) != 2*len(modules.Catalogue) || rt.Routes[0].Module != "core" {
			t.Fatalf("routes: %v", rt.Routes)
		}
	})
	w.app = mux
	unpause := func() { // the kill switch is shared by every test
		for _, table := range []string{"module_pauses", "tenant_module_pauses"} {
			if _, err := s.Deps.DB.Exec(context.Background(), "DELETE FROM "+table); err != nil {
				t.Error(err)
			}
		}
		s.Deps.Redis.Incr(context.Background(), "modules:changes")
	}
	unpause()
	t.Cleanup(unpause)
	return w
}

// call opens a module's page from a hospital.
func (w *world) call(slug, path string) (code int, errCode string) {
	r := httptest.NewRequest("GET", tenant.Prefix+"/"+path, nil)
	r.Header.Set("Origin", "http://"+slug+".localhost:5173")
	rec := httptest.NewRecorder()
	w.app.ServeHTTP(rec, r)
	for _, c := range []string{"module_disabled", "module_paused", "module_busy", "not_signed_in"} {
		if strings.Contains(rec.Body.String(), c) {
			errCode = c
		}
	}
	return rec.Code, errCode
}

func (w *world) is(t *testing.T, h hospital, module string, code int, errCode string) {
	t.Helper()
	if c, e := w.call(h.slug, module); c != code || e != errCode {
		t.Errorf("%s: %d %s, want %d %s", module, c, e, code, errCode)
	}
}

func (w *world) open(t *testing.T, h hospital, module string) {
	t.Helper()
	w.is(t, h, module, 200, "")
}
func (w *world) shut(t *testing.T, h hospital, module string) {
	t.Helper()
	w.is(t, h, module, 403, "module_disabled")
}
func (w *world) pausedAt(t *testing.T, h hospital, module string) {
	t.Helper()
	w.is(t, h, module, 503, "module_paused")
}

type hospital struct{ id, slug string }

func (h hospital) path() string             { return base + "/tenants/" + h.id }
func (h hospital) module(key string) string { return h.path() + "/modules/" + key }

// hospital adds one, on a plan unless plan is empty.
func (w *world) hospital(t *testing.T, plan string) hospital {
	t.Helper()
	slug := "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	h := hospital{w.AddHospital(slug, "Hospital "+slug), slug}
	if plan != "" {
		w.owner.Do("POST", h.path()+"/plan", body{"planId": w.plan(t, plan)["id"]}).Want(t, 204, "")
	}
	return h
}

func (w *world) plan(t *testing.T, name string) map[string]any {
	t.Helper()
	for _, p := range w.owner.Do("GET", base+"/plans", nil).Want(t, 200, "").Body["plans"].([]any) {
		if m := p.(map[string]any); m["name"] == name {
			return m
		}
	}
	return nil
}

func (w *world) view(t *testing.T, h hospital) (plan map[string]any, mods map[string]map[string]any) {
	t.Helper()
	b := w.owner.Do("GET", h.path()+"/modules", nil).Want(t, 200, "").Body
	mods = map[string]map[string]any{}
	for _, m := range b["modules"].([]any) {
		m := m.(map[string]any)
		mods[m["key"].(string)] = m
	}
	plan, _ = b["plan"].(map[string]any)
	return plan, mods
}

func (w *world) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *world) audited(t *testing.T, target any, action string, want int) {
	t.Helper()
	if n := w.count(t, "SELECT count(*) FROM platform_audit_log WHERE target_id = $1 AND action = $2", target, "platform."+action); n != want {
		t.Errorf("%s: %d audit rows, want %d", action, n, want)
	}
}

func on(reason string) body { return body{"enabled": true, "billed": true, "reason": reason} }

var off = body{"enabled": false, "billed": false, "reason": "not needed"}

func unique(name string) string { return name + " " + uuid.NewString()[:8] }

func version() body {
	return body{"priceMonth": 100000, "priceYear": 1000000, "branches": 1, "users": 5, "storageGb": nil,
		"modules": []string{"patients", "doctors", "appointments"}}
}

func with(b body, changes body) body {
	out := body{}
	for k, v := range b {
		out[k] = v
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
}

// newPlan adds a plan and, if asked, publishes it.
func (w *world) newPlan(t *testing.T, publish bool) map[string]any {
	t.Helper()
	name := unique("Plan")
	w.owner.Do("POST", base+"/plans", with(version(), body{"category": "hospital", "name": name})).Want(t, 204, "")
	p := w.plan(t, name)
	if publish {
		w.owner.Do("POST", base+"/plans/"+p["id"].(string)+"/publish", body{"rev": 1}).Want(t, 204, "")
		p = w.plan(t, name)
	}
	return p
}

func planPath(p map[string]any) string { return base + "/plans/" + p["id"].(string) }

func TestJourney(t *testing.T) {
	w := newWorld(t)
	sun, moon := w.hospital(t, "Hospital Standard"), w.hospital(t, "Hospital Standard")
	w.open(t, sun, "lab")
	w.shut(t, sun, "radiology")

	// An extra, for one hospital only, at once.
	w.owner.Do("PUT", sun.module("radiology"), on("beta")).Want(t, 204, "")
	w.open(t, sun, "radiology")
	w.shut(t, moon, "radiology")
	_, mods := w.view(t, sun)
	o, _ := mods["radiology"]["override"].(map[string]any)
	if mods["radiology"]["on"] != true || mods["radiology"]["inPlan"] != false || o["billed"] != true || o["reason"] != "beta" || o["by"] != "Test owner" {
		t.Errorf("%v", mods["radiology"])
	}

	// Moving up makes the extra part of the plan, so it isn't billed twice.
	w.owner.Do("POST", sun.path()+"/plan", body{"planId": w.plan(t, "Hospital Pro")["id"]}).Want(t, 204, "")
	plan, mods := w.view(t, sun)
	if plan["name"] != "Hospital Pro" || mods["radiology"]["override"] != nil || mods["radiology"]["inPlan"] != true {
		t.Errorf("%v %v", plan, mods["radiology"])
	}
	w.open(t, sun, "ot")

	// The kill switch.
	pro := func(action string, b body) {
		t.Helper()
		w.owner.Do("POST", base+"/modules/lab/"+action, b).Want(t, 204, "")
	}
	pro("pause", body{"scope": "hospital", "tenantId": sun.id, "reason": "wrong results"})
	w.pausedAt(t, sun, "lab")
	w.open(t, moon, "lab")
	pro("pause", body{"scope": "everyone", "reason": "bug"})
	w.pausedAt(t, moon, "lab")
	pro("resume", body{"scope": "everyone", "reason": "fixed"})
	w.open(t, moon, "lab")
	w.pausedAt(t, sun, "lab")
	pro("resume", body{"scope": "hospital", "tenantId": sun.id, "reason": "fixed"})
	w.open(t, sun, "lab")

	w.audited(t, sun.id, "tenant.plan_changed", 2)
	w.audited(t, sun.id, "tenant.module_changed", 1)
}

func TestEveryModuleSwitchesOnAndOff(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Enterprise")
	for _, m := range modules.Catalogue {
		if m.Offers["hospital"] == modules.No {
			w.shut(t, h, m.Key)
			continue
		}
		w.open(t, h, m.Key)
		if c, e := w.call(h.slug, "private/"+m.Key); c != 401 || e != "not_signed_in" {
			t.Errorf("%s without signing in: %d %s", m.Key, c, e)
		}
		if m.Key != modules.Root {
			flip := func(action string) {
				t.Helper()
				w.owner.Do("POST", base+"/modules/"+m.Key+"/"+action, body{"scope": "everyone", "reason": "test"}).Want(t, 204, "")
			}
			flip("pause")
			w.pausedAt(t, h, m.Key)
			w.open(t, h, modules.Root)
			flip("resume")
			w.open(t, h, m.Key)
		}
	}
	// The last needed first: nothing that another module needs goes before it.
	for i := len(modules.Catalogue) - 1; i >= 0; i-- {
		m := modules.Catalogue[i]
		if m.Core || m.Offers["hospital"] == modules.No || m.Key == "patients" { // billing, always on, needs patients
			continue
		}
		w.owner.Do("PUT", h.module(m.Key), off).Want(t, 204, "")
		w.shut(t, h, m.Key)
	}
	for _, m := range modules.Catalogue {
		if !m.Core && m.Offers["hospital"] != modules.No && m.Key != "patients" {
			w.owner.Do("PUT", h.module(m.Key), on("back")).Want(t, 204, "")
			w.open(t, h, m.Key)
		}
	}
	if n := w.count(t, "SELECT count(*) FROM tenant_module_overrides WHERE tenant_id = $1", h.id); n != 0 {
		t.Errorf("%d differences left from the plan", n)
	}
}

func TestOverrides(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Hospital Standard")
	put := func(key string, b any) apitest.Reply { t.Helper(); return w.owner.Do("PUT", h.module(key), b) }

	for what, r := range map[string]apitest.Reply{
		"needs something off":       put("nursing", on("x")), // fine: ipd is on
		"something on needs it":     put("doctors", off),
		"always-on module needs it": put("patients", off),
		"core":                      put("core", off),
		"core staff":                put("staff", off),
		"not offered":               put("khata", on("x")),
	} {
		if what == "needs something off" {
			r.Want(t, 204, "")
		} else if r.Code != 422 || r.Field("enabled") == "" {
			t.Errorf("%s: %d %s", what, r.Code, r.Raw)
		}
	}
	put("nursing", off).Want(t, 204, "")
	put("ipd", off).Want(t, 204, "")
	if r := put("nursing", on("x")).Want(t, 422, "invalid_input"); !strings.Contains(r.Field("enabled"), "Bed management") {
		t.Error(r.Raw)
	}
	put("nonsense", on("x")).Want(t, 404, "not_found")
	put("lab", on("x")).Want(t, 409, "already_done")
	put("radiology", off).Want(t, 409, "already_done")
	put("ot", with(on("x"), body{"billed": false})).Want(t, 204, "")
	if _, m := w.view(t, h); m["ot"]["override"].(map[string]any)["billed"] != false {
		t.Error("billed without being asked")
	}

	for field, values := range map[string][]any{
		"enabled":   {nil, "yes", 1},
		"billed":    {nil, "yes"},
		"reason":    {"", "  ", nil, 5, strings.Repeat("a", 201), "a\x00b", "a\nb", "a\u202eb"},
		"tenant_id": {uuid.NewString()},
	} {
		for _, v := range values {
			if r := put("radiology", with(on("x"), body{field: v})); r.Code != 422 || r.Field(field) == "" {
				t.Errorf("%s=%.20v: %d %s", field, v, r.Code, r.Raw)
			}
		}
	}
	if r := put("radiology", body{"enabled": false, "billed": true, "reason": "x"}); r.Field("billed") == "" {
		t.Error(r.Raw)
	}
	for raw, code := range map[string]int{"": 400, "{": 400, "[]": 400, "{}{}": 400, `{"reason":"` + strings.Repeat("a", 70000) + `"}`: 413} {
		if r := put("radiology", raw); r.Code != code {
			t.Errorf("%.10q: %d", raw, r.Code)
		}
	}
	w.shut(t, h, "radiology")

	// Switched twice at once: saved once.
	codes := w.race(8, func() int { return put("radiology", on("x")).Code })
	if codes[204] != 1 || codes[409] != 7 {
		t.Error(codes)
	}
	// Two changes that only work apart can't both win.
	put("ipd", on("x")).Want(t, 204, "")
	var wg sync.WaitGroup
	wg.Go(func() { put("nursing", on("x")) })
	wg.Go(func() { put("ipd", off) })
	wg.Wait()
	if _, m := w.view(t, h); m["nursing"]["on"] == true && m["ipd"]["on"] != true {
		t.Error("nursing without ipd")
	}

	none := w.hospital(t, "")
	w.owner.Do("PUT", none.module("lab"), on("x")).Want(t, 409, "no_plan")
	for _, id := range []string{uuid.NewString(), "nope"} {
		w.owner.Do("PUT", base+"/tenants/"+id+"/modules/lab", on("x")).Want(t, 404, "not_found")
		w.owner.Do("GET", base+"/tenants/"+id+"/modules", nil).Want(t, 404, "not_found")
	}
}

func (w *world) race(n int, f func() int) map[int]int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range n {
		wg.Go(func() {
			code := f()
			mu.Lock()
			codes[code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	return codes
}

func TestHospitalWithoutAPlan(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "")
	w.open(t, h, "core")
	w.shut(t, h, "patients")
	if plan, _ := w.view(t, h); plan != nil {
		t.Error(plan)
	}
}

func TestMovingPlans(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "")
	move := func(id any) apitest.Reply {
		t.Helper()
		return w.owner.Do("POST", h.path()+"/plan", body{"planId": id})
	}
	draft, p := w.newPlan(t, false), w.newPlan(t, true)

	for _, id := range []any{"", nil, 5, "nope", uuid.NewString(), draft["id"]} {
		if r := move(id); r.Code != 422 || r.Field("planId") == "" {
			t.Errorf("%v: %d %s", id, r.Code, r.Raw)
		}
	}
	if codes := w.race(8, func() int { return move(p["id"]).Code }); codes[204] != 1 || codes[409] != 7 {
		t.Error(codes)
	}
	w.audited(t, h.id, "tenant.plan_changed", 1)
	w.As("owner").Stale().Do("POST", h.path()+"/plan", body{"planId": p["id"]}).Want(t, 403, "reauth_required")
	if got := w.plan(t, p["name"].(string)); got["hospitals"] != 1.0 {
		t.Error(got)
	}

	// Its extras must still work on the new plan.
	w.owner.Do("PUT", h.module("ipd"), on("x")).Want(t, 204, "")
	w.owner.Do("PUT", h.module("nursing"), on("x")).Want(t, 204, "")
	move(w.plan(t, "Hospital Standard")["id"]).Want(t, 204, "") // ipd is in it now, so its extra is dropped
	if r := move(p["id"]).Want(t, 422, "invalid_input"); !strings.Contains(r.Field("planId"), "Nursing") {
		t.Error(r.Raw)
	}
	w.open(t, h, "nursing")

	w.owner.Do("PATCH", planPath(p), body{"name": p["name"], "popular": false, "retired": true}).Want(t, 204, "")
	other := w.hospital(t, "")
	w.owner.Do("POST", other.path()+"/plan", body{"planId": p["id"]}).Want(t, 422, "invalid_input")
}

func TestPlanVersions(t *testing.T) {
	w := newWorld(t)
	p := w.newPlan(t, false)
	name := p["name"].(string)
	publish := func(rev any) apitest.Reply {
		t.Helper()
		return w.owner.Do("POST", planPath(p)+"/publish", body{"rev": rev})
	}
	save := func(changes body) apitest.Reply {
		t.Helper()
		return w.owner.Do("PUT", planPath(p)+"/draft", with(version(), changes))
	}
	d := p["draft"].(map[string]any)
	if p["current"] != nil || d["version"] != 1.0 || d["priceMonth"] != 100000.0 || d["limits"].(map[string]any)["storageGb"] != nil ||
		d["limits"].(map[string]any)["users"] != 5.0 || len(d["modules"].([]any)) != 3 {
		t.Fatalf("%v", p)
	}

	// Someone saved again after this person looked.
	save(body{"priceMonth": 200000}).Want(t, 204, "")
	publish(1).Want(t, 409, "already_done")
	for _, rev := range []any{0, -1, nil, "1", 1.5} {
		publish(rev).Want(t, 422, "invalid_input")
	}
	w.As("owner").Stale().Do("POST", planPath(p)+"/publish", body{"rev": 2}).Want(t, 403, "reauth_required")
	if codes := w.race(8, func() int { return publish(2).Code }); codes[204] != 1 || codes[404] != 7 {
		t.Fatal(codes)
	}
	w.audited(t, p["id"], "plan.published", 1)

	// A hospital keeps the version it has.
	h := w.hospital(t, name)
	save(body{"priceMonth": 300000, "modules": []string{"patients", "doctors", "appointments", "lab", "lab"}}).Want(t, 204, "")
	publish(1).Want(t, 204, "")
	p = w.plan(t, name)
	if c := p["current"].(map[string]any); c["version"] != 2.0 || c["priceMonth"] != 300000.0 || len(c["modules"].([]any)) != 4 || p["draft"] != nil {
		t.Fatalf("%v", p)
	}
	plan, _ := w.view(t, h)
	if plan["version"] != 1.0 || plan["latest"] != 2.0 || plan["priceMonth"] != 200000.0 {
		t.Errorf("%v", plan)
	}
	w.shut(t, h, "lab")
	w.owner.Do("POST", h.path()+"/plan", body{"planId": p["id"]}).Want(t, 204, "")
	w.open(t, h, "lab")

	// Not even the database lets a published version change.
	for _, sql := range []string{"UPDATE plan_versions SET price_month_paise = 1000 WHERE plan_id = $1",
		"UPDATE plan_versions SET published_at = NULL WHERE plan_id = $1", "DELETE FROM plan_versions WHERE plan_id = $1"} {
		if _, err := w.Deps.DB.Exec(ctx, sql, p["id"]); err == nil || !strings.Contains(err.Error(), "cannot change") {
			t.Errorf("%s: %v", sql, err)
		}
	}

	// Discarding a draft leaves the published version.
	save(nil).Want(t, 204, "")
	w.owner.Do("DELETE", planPath(p)+"/draft", nil).Want(t, 204, "")
	w.owner.Do("DELETE", planPath(p)+"/draft", nil).Want(t, 404, "not_found")
	publish(1).Want(t, 404, "not_found")
	if p = w.plan(t, name); p["draft"] != nil || p["current"] == nil {
		t.Errorf("%v", p)
	}
	// A plan that was never published goes altogether.
	never := w.newPlan(t, false)
	w.owner.Do("DELETE", planPath(never)+"/draft", nil).Want(t, 204, "")
	if w.plan(t, never["name"].(string)) != nil {
		t.Error("still there")
	}
}

func TestPlanNames(t *testing.T) {
	w := newWorld(t)
	p := w.newPlan(t, true)
	name := p["name"].(string)
	add := func(changes body) apitest.Reply {
		return w.owner.Do("POST", base+"/plans", with(with(version(), body{"category": "hospital", "name": unique("X")}), changes))
	}
	patch := func(b body) apitest.Reply {
		return w.owner.Do("PATCH", planPath(p), with(body{"name": name, "popular": false, "retired": false}, b))
	}
	for _, v := range []any{"", "  ", nil, 5, strings.Repeat("a", 61), "a\nb", "a\x00b", "a\u202eb", "Hospital Pro", "hospital PRO"} {
		for what, r := range map[string]apitest.Reply{"add": add(body{"name": v}), "edit": patch(body{"name": v})} {
			if r.Code != 422 || r.Field("name") == "" {
				t.Errorf("%s %.20v: %d %s", what, v, r.Code, r.Raw)
			}
		}
	}
	for _, v := range []any{"", nil, "clinic", "nonsense"} { // clinics aren't sold to yet
		if r := add(body{"category": v}); r.Code != 422 || r.Field("category") == "" {
			t.Errorf("%v: %d %s", v, r.Code, r.Raw)
		}
	}
	for _, field := range []string{"popular", "retired"} {
		if r := patch(body{field: nil}); r.Field(field) == "" {
			t.Error(field, r.Raw)
		}
	}
	twice := unique("Twice")
	if codes := w.race(8, func() int { return add(body{"name": twice}).Code }); codes[204] != 1 || codes[422] != 7 {
		t.Error(codes)
	}
	h := w.hospital(t, name)
	renamed := unique("Renamed")
	w.open(t, h, "core") // cached now
	patch(body{"name": renamed, "popular": true}).Want(t, 204, "")
	if got := w.plan(t, renamed); got["popular"] != true || got["id"] != p["id"] {
		t.Error(got)
	}
	w.audited(t, p["id"], "plan.updated", 1)
	for _, id := range []string{uuid.NewString(), "nope"} {
		path := base + "/plans/" + id
		w.owner.Do("PATCH", path, body{"name": "X", "popular": false, "retired": false}).Want(t, 404, "not_found")
		w.owner.Do("PUT", path+"/draft", version()).Want(t, 404, "not_found")
		w.owner.Do("DELETE", path+"/draft", nil).Want(t, 404, "not_found")
		w.owner.Do("POST", path+"/publish", body{"rev": 1}).Want(t, 404, "not_found")
	}
}

func TestPlanInput(t *testing.T) {
	w := newWorld(t)
	p := w.newPlan(t, false)
	for _, at := range []struct {
		method, path string
		extra        body
	}{{"PUT", planPath(p) + "/draft", nil}, {"POST", base + "/plans", body{"category": "hospital", "name": "Never saved"}}} {
		send := func(changes body) apitest.Reply {
			return w.owner.Do(at.method, at.path, with(with(version(), at.extra), changes))
		}
		missing := func(field string) apitest.Reply {
			b := with(version(), at.extra)
			delete(b, field)
			return w.owner.Do(at.method, at.path, b)
		}
		for field, values := range map[string][]any{
			"priceMonth": {0, -1, 99, 1_000_000_001, 1e30, 1.5, "100", true},
			"priceYear":  {0, -1, nil, "x"}, // nil: only one custom price
			"branches":   {0, -1, 100_001, 1 << 40, 1.5, "2"},
			"users":      {0, "x", []int{1}},
			"storageGb":  {0, body{}},
			"modules": {nil, []string{}, "lab", []string{"nonsense"}, []string{"khata", "patients"}, []string{"doctors"}, // billing needs patients
				[]string{"patients", "nursing"}},
			"status":  {"x"},
			"plan_id": {uuid.NewString()},
		} {
			for _, v := range values {
				if r := send(body{field: v}); r.Code != 422 || r.Field(field) == "" {
					t.Errorf("%s %s=%v: %d %s", at.method, field, v, r.Code, r.Raw)
				}
			}
			if field == "status" || field == "plan_id" {
				continue
			}
			if r := missing(field); r.Code != 422 || r.Field(field) == "" {
				t.Errorf("%s without %s: %d %s", at.method, field, r.Code, r.Raw)
			}
		}
		for raw, code := range map[string]int{"": 400, "[]": 400, "{}{}": 400, `{"modules":["` + strings.Repeat("a", 70000) + `"]}`: 413} {
			if r := w.owner.Do(at.method, at.path, raw); r.Code != code {
				t.Errorf("%s %.10q: %d", at.method, raw, r.Code)
			}
		}
	}
	if got := w.plan(t, p["name"].(string))["draft"].(map[string]any); got["rev"] != 1.0 || w.plan(t, "Never saved") != nil {
		t.Error("bad input was saved")
	}
	// A custom price, and no limits.
	w.owner.Do("PUT", planPath(p)+"/draft", with(version(), body{"priceMonth": nil, "priceYear": nil, "branches": nil, "users": nil})).Want(t, 204, "")
	if got := w.plan(t, p["name"].(string))["draft"].(map[string]any); got["priceMonth"] != nil || got["limits"].(map[string]any)["users"] != nil {
		t.Error(got)
	}
}

// Doc 08 §1.1 and §2.1.
func TestTheFirstPlans(t *testing.T) {
	w := newWorld(t)
	for name, want := range map[string]struct {
		month, branches, users, gb any
		has, not                   string
	}{
		"Hospital Standard": {699900.0, 2.0, 75.0, 100.0, "lab ipd emergency payroll dispense", "radiology ot pos purchase tele"},
		"Hospital Pro":      {999900.0, 5.0, 150.0, 200.0, "lab radiology ot pos purchase", "tele insurance"},
		"Enterprise":        {nil, nil, nil, nil, "radiology tele insurance bloodbank ambulance", "khata"},
	} {
		v := w.plan(t, name)["current"].(map[string]any)
		l := v["limits"].(map[string]any)
		if v["priceMonth"] != want.month || l["branches"] != want.branches || l["users"] != want.users || l["storageGb"] != want.gb {
			t.Errorf("%s: %v", name, v)
		}
		var has []string
		for _, m := range v["modules"].([]any) {
			has = append(has, m.(string))
		}
		for _, m := range strings.Fields(want.has) {
			if !slices.Contains(has, m) {
				t.Error(name, "lacks", m)
			}
		}
		for _, m := range strings.Fields(want.not) {
			if slices.Contains(has, m) {
				t.Error(name, "has", m)
			}
		}
		// Every one could be published again as it is.
		for _, m := range has {
			if !slices.ContainsFunc(modules.Catalogue, func(x modules.Module) bool { return x.Key == m && x.Offers["hospital"] != modules.No }) {
				t.Error(name, "has the unknown module", m)
			}
		}
		if h := w.hospital(t, name); true {
			for _, m := range has {
				w.open(t, h, m) // nothing it needs is missing
			}
		}
	}
}

func TestPauseInput(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Hospital Pro")
	send := func(key, action string, b any) apitest.Reply {
		t.Helper()
		return w.owner.Do("POST", base+"/modules/"+key+"/"+action, b)
	}
	all := body{"scope": "everyone", "reason": "bug"}
	for _, action := range []string{"pause", "resume"} {
		for field, values := range map[string][]any{
			"scope":    {"", nil, "all", 5},
			"reason":   {"", nil, 5, strings.Repeat("a", 201), "a\nb"},
			"tenantId": {h.id, 5}, // with "everyone"
			"key":      {"lab"},
		} {
			for _, v := range values {
				if r := send("lab", action, with(all, body{field: v})); r.Code != 422 || r.Field(field) == "" {
					t.Errorf("%s=%v: %d %s", field, v, r.Code, r.Raw)
				}
			}
		}
		for _, id := range []any{"", nil, "nope"} {
			if r := send("lab", action, body{"scope": "hospital", "tenantId": id, "reason": "x"}); r.Code != 422 || r.Field("tenantId") == "" {
				t.Errorf("%v: %d %s", id, r.Code, r.Raw)
			}
		}
		send("lab", action, body{"scope": "hospital", "tenantId": uuid.NewString(), "reason": "x"}).Want(t, 404, "not_found")
		send("nonsense", action, all).Want(t, 404, "not_found")
		send("core", action, all).Want(t, 409, "always_on")
		send("lab", action, "{").Want(t, 400, "bad_json")
		w.As("owner").Stale().Do("POST", base+"/modules/lab/"+action, all).Want(t, 403, "reauth_required")
	}
	send("lab", "resume", all).Want(t, 409, "already_done")
	w.open(t, h, "lab")
	if codes := w.race(8, func() int { return send("lab", "pause", all).Code }); codes[204] != 1 || codes[409] != 7 {
		t.Error(codes)
	}
	one := body{"scope": "hospital", "tenantId": h.id, "reason": "only here"}
	send("radiology", "pause", one).Want(t, 204, "")
	for _, m := range w.As("viewer").Do("GET", base+"/modules", nil).Want(t, 200, "").Body["modules"].([]any) {
		m := m.(map[string]any)
		pauses := m["pauses"].([]any)
		switch m["key"] {
		case "lab":
			if len(pauses) != 1 || pauses[0].(map[string]any)["hospital"] != nil || pauses[0].(map[string]any)["by"] != "Test owner" {
				t.Error(pauses)
			}
		case "radiology":
			if len(pauses) != 1 || pauses[0].(map[string]any)["hospital"].(map[string]any)["slug"] != h.slug || pauses[0].(map[string]any)["reason"] != "only here" {
				t.Error(pauses)
			}
		default:
			if len(pauses) != 0 {
				t.Error(m["key"], pauses)
			}
		}
	}
	if _, m := w.view(t, h); m["radiology"]["paused"] != true || m["radiology"]["on"] != true || m["ot"]["paused"] != false {
		t.Error(m["radiology"], m["ot"])
	}
	send("patients", "pause", one).Want(t, 204, "")
	w.pausedAt(t, h, "appointments")
	w.open(t, h, "doctors")
}

func TestRoles(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Hospital Standard")
	p := w.newPlan(t, false)
	reads := map[string][]string{
		"/plans":                        {"owner", "finance", "support", "viewer", "developer"}, // Developer views too (G5)
		"/tenants/" + h.id + "/modules": {"owner", "finance", "support", "viewer", "developer"},
		"/modules":                      {"owner", "finance", "support", "viewer", "developer"},
		"/modules/hospitals":            {"owner", "developer"},
	}
	everyone := body{"scope": "everyone", "reason": "x"}
	writes := []struct {
		method, path string
		body         body
		allowed      []string
	}{
		{"POST", "/plans", with(version(), body{"category": "hospital", "name": "Nobody"}), nil},
		{"PATCH", "/plans/" + p["id"].(string), body{"name": "Nobody", "popular": true, "retired": true}, nil},
		{"PUT", "/plans/" + p["id"].(string) + "/draft", version(), nil},
		{"DELETE", "/plans/" + p["id"].(string) + "/draft", nil, nil},
		{"POST", "/plans/" + p["id"].(string) + "/publish", body{"rev": 1}, nil},
		{"PUT", "/tenants/" + h.id + "/modules/ot", on("x"), nil},
		{"POST", "/tenants/" + h.id + "/plan", body{"planId": w.plan(t, "Hospital Pro")["id"]}, nil},
		{"POST", "/modules/lab/pause", everyone, []string{"developer"}},
		{"POST", "/modules/lab/resume", everyone, []string{"developer"}},
	}
	for _, role := range platformauth.Roles {
		b := w.As(role)
		for path, allowed := range reads {
			if r := b.Do("GET", base+path, nil); (r.Code == 200) != slices.Contains(allowed, role) || (r.Code != 200 && r.Code != 403) {
				t.Errorf("%s %s: %d", role, path, r.Code)
			}
		}
		for _, x := range writes {
			if role == "owner" {
				continue
			}
			want := 403
			if slices.Contains(x.allowed, role) {
				want = 204
			}
			if r := b.Do(x.method, base+x.path, x.body); r.Code != want {
				t.Errorf("%s %s %s: %d %s", role, x.method, x.path, r.Code, r.Raw)
			}
		}
	}
	// Nor from a hospital's page, nor signed out.
	w.Hospital(h.slug).Do("GET", base+"/plans", nil).Want(t, 403, "wrong_origin")
	w.From(apitest.Console).Do("GET", base+"/plans", nil).Want(t, 401, "not_signed_in")
	if _, m := w.view(t, h); m["ot"]["on"] == true {
		t.Error("a refused change was saved")
	}
}

func TestLimits(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Hospital Standard") // 2 branches
	other := w.hospital(t, "Hospital Standard")
	find := func(h hospital) tenant.Tenant {
		t.Helper()
		x, err := w.tenants.Get(ctx, uuid.MustParse(h.id))
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	// As the branch form will do it in step 12.
	add := func(h hospital, name string) error {
		x := find(h)
		return w.Deps.Data.InTenant(ctx, x.ID, func(tx pgx.Tx) error {
			err := w.mods.RoomFor(ctx, tx, x, modules.Branches, func(ctx context.Context, tx pgx.Tx) (n int, err error) {
				return n, tx.QueryRow(ctx, "SELECT count(*) FROM branches").Scan(&n)
			})
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, $2)", x.ID, name)
			return err
		})
	}
	code := func(err error) string {
		var e *httpx.Error
		if errors.As(err, &e) && e.Status == 402 {
			return e.Code
		}
		return fmt.Sprint(err)
	}
	var mu sync.Mutex
	got := map[string]int{}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			c := code(add(h, fmt.Sprint("Branch ", i)))
			mu.Lock()
			got[c]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got["<nil>"] != 2 || got["limit_reached"] != 6 {
		t.Fatal(got)
	}
	if err := add(other, "Main"); err != nil {
		t.Error("another hospital's limit:", err)
	}
	// Upgrading makes room at once; Enterprise has no limit.
	w.owner.Do("POST", h.path()+"/plan", body{"planId": w.plan(t, "Enterprise")["id"]}).Want(t, 204, "")
	for i := range 4 {
		if err := add(h, fmt.Sprint("More ", i)); err != nil {
			t.Error(err)
		}
	}
	if c := code(add(w.hospital(t, ""), "Main")); c != "no_plan" {
		t.Error(c)
	}
}

func TestOneModuleCantUseUpTheServer(t *testing.T) {
	w := newWorld(t)
	h := w.hospital(t, "Hospital Pro")
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { w.call(h.slug, "lab?slow") })
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if c, e := w.call(h.slug, "lab"); c == 503 && e == "module_busy" {
			break
		}
		if time.Now().After(deadline) {
			t.Error("never busy")
			break
		}
	}
	w.open(t, h, "radiology")
	close(w.slow)
	wg.Wait()
	w.open(t, h, "lab")
	// A crash gives its turn back.
	for range 12 {
		func() {
			defer func() { _ = recover() }()
			w.call(h.slug, "lab?crash")
		}()
	}
	w.open(t, h, "lab")
}

func TestEveryRoutesModuleIsInTheCatalogue(t *testing.T) {
	for _, r := range apitest.New(t).Routes {
		if r.Module != "" && !slices.ContainsFunc(modules.Catalogue, func(m modules.Module) bool { return m.Key == r.Module }) {
			t.Errorf("%s belongs to the unknown module %q", r.Path, r.Module)
		}
	}
}

func TestGateCountsUse(t *testing.T) {
	w := newWorld(t)
	sun := w.hospital(t, "Hospital Standard")
	var mu sync.Mutex
	used := map[string]int{}
	w.mods.Used = func(_ context.Context, id uuid.UUID, module string) {
		mu.Lock()
		defer mu.Unlock()
		used[id.String()+"/"+module]++
	}
	w.open(t, sun, "lab")
	w.open(t, sun, "lab")
	w.shut(t, sun, "radiology") // refused calls aren't use
	mu.Lock()
	defer mu.Unlock()
	if len(used) != 1 || used[sun.id+"/lab"] != 2 {
		t.Fatal(used)
	}
}
