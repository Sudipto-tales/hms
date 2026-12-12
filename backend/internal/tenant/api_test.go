package tenant_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/session"
	"hms/internal/tenant"
)

const (
	list = "/api/v1/platform/tenants"
	pub  = "/api/v1/app/tenant"
)

type body = apitest.Body

func newSlug() string { return "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20] }

type made struct{ id, slug string }

func create(t *testing.T, b *apitest.Browser) made {
	t.Helper()
	slug := newSlug()
	return made{b.AddHospital(slug, "Hospital "+slug), slug}
}

// add is the wizard's answer, with some of it changed.
func add(s *apitest.Server, changes body) body {
	b := s.Wizard(newSlug())
	for k, v := range changes {
		b[k] = v
	}
	return b
}

func (m made) path() string   { return list + "/" + m.id }
func (m made) status() string { return m.path() + "/status" }
func (m made) off() body {
	return body{"status": "inactive", "reason": "non_payment", "note": "3 months", "confirm": m.slug}
}

var on = body{"status": "active", "reason": "payment_received", "note": "", "confirm": ""}

func find(t *testing.T, b *apitest.Browser, id string) map[string]any {
	t.Helper()
	for _, x := range b.Do("GET", list, nil).Want(t, 200, "").Body["tenants"].([]any) {
		if m := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func exec(t *testing.T, s *apitest.Server, sql string, args ...any) {
	t.Helper()
	if _, err := s.Deps.DB.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *apitest.Server, sql string, args ...any) (n int) {
	t.Helper()
	if err := s.Deps.DB.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func audited(t *testing.T, s *apitest.Server, id, action string) int {
	t.Helper()
	return count(t, s, "SELECT count(*) FROM platform_audit_log WHERE target_id = $1 AND action = $2", id, "platform.tenant."+action)
}

func TestJourney(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	sun, moon := create(t, owner), create(t, owner)

	if m := find(t, owner, sun.id); m["name"] != "Hospital "+sun.slug || m["slug"] != sun.slug || m["status"] != "setup" ||
		m["category"] != "hospital" || m["lastChange"] != nil {
		t.Fatalf("%v", m)
	}
	for _, h := range []made{sun, moon} {
		r := s.Hospital(h.slug).Do("GET", pub, nil).Want(t, 200, "")
		if len(r.Body) != 4 || r.Body["theme"] != nil || r.Body["name"] != "Hospital "+h.slug || r.Body["slug"] != h.slug || r.Body["status"] != "setup" {
			t.Fatal(r.Raw)
		}
	}
	s.Hospital(newSlug()).Do("GET", pub, nil).Want(t, 404, "hospital_not_found")

	owner.Do("POST", moon.status(), moon.off()).Want(t, 200, "")
	s.Hospital(moon.slug).Do("GET", pub, nil).Want(t, 423, "hospital_suspended")
	s.Hospital(sun.slug).Do("GET", pub, nil).Want(t, 200, "")
	last := find(t, owner, moon.id)["lastChange"].(map[string]any)
	if last["to"] != "inactive" || last["reason"] != "non_payment" || last["note"] != "3 months" || last["by"] != "Test owner" {
		t.Fatalf("%v", last)
	}

	owner.Do("POST", moon.status(), on).Want(t, 200, "")
	s.Hospital(moon.slug).Do("GET", pub, nil).Want(t, 200, "")
	for _, action := range []string{"deactivated", "reactivated"} {
		if audited(t, s, moon.id, action) != 1 {
			t.Error("audit", action)
		}
	}
	if n := count(t, s, "SELECT count(*) FROM tenant_status_events WHERE tenant_id = $1", moon.id); n != 2 {
		t.Error("status events:", n)
	}
}

func TestDeletedAndUnfinishedHospitalsDontExist(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	for _, status := range []string{"deleted", "provisioning"} {
		h := create(t, owner)
		exec(t, s, "UPDATE tenants SET status = $1 WHERE id = $2", status, h.id)
		s.Hospital(h.slug).Do("GET", pub, nil).Want(t, 404, "hospital_not_found")
		if status == "deleted" {
			if find(t, owner, h.id) != nil {
				t.Error("still listed")
			}
			owner.Do("PATCH", h.path(), body{"name": "x", "slug": h.slug}).Want(t, 404, "not_found")
			owner.Do("POST", h.status(), on).Want(t, 404, "not_found")
		} else {
			owner.Do("POST", h.status(), h.off()).Want(t, 409, "already_done")
		}
	}
}

func TestSlugs(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	taken := create(t, owner)
	bad := []string{"ab", strings.Repeat("a", 31), "1sun", "-sun", "sun-", "su--n", "xn--sun", "su_n", "su.n", "su n", "sún", "sun/",
		taken.slug, strings.ToUpper(taken.slug)}
	bad = append(bad, strings.Fields("www api admin app mail smtp status docs help support cdn static assets dev staging test demo Admin")...)
	for _, slug := range bad {
		if r := owner.Do("POST", list, add(s, body{"slug": slug})); r.Code != 422 || r.Field("slug") == "" {
			t.Errorf("%q: %d %s", slug, r.Code, r.Raw)
		}
	}
	// Only the slugs tried: other packages add hospitals at the same time. The taken one stays one.
	if n := count(t, s, "SELECT count(*) FROM tenants WHERE lower(slug) = ANY($1)", lowered(bad)); n != 1 {
		t.Errorf("%d tenants with these slugs, want only the taken one", n)
	}
	slug := newSlug()
	r := owner.Do("POST", list, add(s, body{"name": " Sun ", "slug": " " + strings.ToUpper(slug) + " "})).Want(t, 201, "")
	if m := r.Body["tenant"].(map[string]any); m["slug"] != slug || m["name"] != "Sun" {
		t.Error(r.Raw)
	}
}

func TestDoubleSubmitSavesOnce(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	slug := newSlug()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { owner.Do("POST", list, add(s, body{"slug": slug})) })
	}
	wg.Wait()
	if n := count(t, s, "SELECT count(*) FROM tenants WHERE slug = $1", slug); n != 1 {
		t.Fatal(n)
	}
	h := create(t, owner)
	var mu sync.Mutex
	codes := map[int]int{}
	for range 8 {
		wg.Go(func() {
			r := owner.Do("POST", h.status(), h.off())
			mu.Lock()
			codes[r.Code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[200] != 1 || codes[409] != 7 || audited(t, s, h.id, "deactivated") != 1 {
		t.Fatal(codes)
	}
}

func TestEdit(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h, other := create(t, owner), create(t, owner)
	s.Hospital(h.slug).Do("GET", pub, nil).Want(t, 200, "") // cached now

	owner.Do("PATCH", h.path(), body{"name": "New name", "slug": h.slug}).Want(t, 200, "")
	if r := s.Hospital(h.slug).Do("GET", pub, nil); r.Body["name"] != "New name" {
		t.Error("old name still shown:", r.Raw)
	}
	moved := newSlug()
	owner.Do("PATCH", h.path(), body{"name": "New name", "slug": moved}).Want(t, 200, "")
	s.Hospital(h.slug).Do("GET", pub, nil).Want(t, 404, "hospital_not_found")
	s.Hospital(moved).Do("GET", pub, nil).Want(t, 200, "")

	for _, slug := range []string{other.slug, "admin", "x"} {
		if r := owner.Do("PATCH", h.path(), body{"name": "X", "slug": slug}).Want(t, 422, "invalid_input"); r.Field("slug") == "" {
			t.Error(slug, r.Raw)
		}
	}
	exec(t, s, "UPDATE tenants SET status = 'live', live_at = now() WHERE id = $1", h.id)
	if r := owner.Do("PATCH", h.path(), body{"name": "X", "slug": newSlug()}).Want(t, 422, "invalid_input"); r.Field("slug") == "" {
		t.Error("slug changed after go-live:", r.Raw)
	}
	owner.Do("PATCH", h.path(), body{"name": "Live name", "slug": moved}).Want(t, 200, "")
	if m := find(t, owner, h.id); m["name"] != "Live name" || m["slugFixed"] != true {
		t.Error(m)
	}
	for _, id := range []string{uuid.NewString(), "nope", "1' OR '1'='1"} {
		path := list + "/" + strings.ReplaceAll(id, " ", "%20")
		owner.Do("PATCH", path, body{"name": "X", "slug": newSlug()}).Want(t, 404, "not_found")
		owner.Do("POST", path+"/status", on).Want(t, 404, "not_found")
	}
	if n := audited(t, s, h.id, "updated"); n != 3 {
		t.Error("audit rows:", n)
	}
}

func TestStatus(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h := create(t, owner)
	post := func(b *apitest.Browser, changes body) apitest.Reply {
		out := h.off()
		for k, v := range changes {
			out[k] = v
		}
		return b.Do("POST", h.status(), out)
	}

	for field, values := range map[string][]any{
		"status":  {"", "live", "deleted", nil, 1},
		"reason":  {"", "because", "payment_received", nil},
		"note":    {strings.Repeat("a", 501), "a\x00b", "a\u202eb", 5},
		"confirm": {"", "wrong", strings.ToUpper(h.slug), nil, 5},
		"tenant_id": {
			uuid.NewString()},
	} {
		for _, v := range values {
			if r := post(owner, body{field: v}); r.Code != 422 || r.Field(field) == "" {
				t.Errorf("%s=%.20v: %d %s", field, v, r.Code, r.Raw)
			}
		}
	}
	for _, reason := range []string{"other", "security"} {
		if r := post(owner, body{"reason": reason, "note": "  "}); r.Field("note") == "" {
			t.Errorf("%s without a note: %d %s", reason, r.Code, r.Raw)
		}
	}
	owner.Do("POST", h.status(), on).Want(t, 409, "already_done")
	stale := s.As("owner").Stale()
	post(stale, nil).Want(t, 403, "reauth_required")
	if m := find(t, owner, h.id); m["status"] != "setup" {
		t.Fatal(m)
	}

	post(owner, body{"reason": "other", "note": "line one\nline two"}).Want(t, 200, "")
	owner.Do("POST", h.status(), on).Want(t, 200, "")
	// A hospital that was live comes back live.
	exec(t, s, "UPDATE tenants SET status = 'live', live_at = now() WHERE id = $1", h.id)
	post(owner, nil).Want(t, 200, "")
	owner.Do("POST", h.status(), on).Want(t, 200, "")
	if m := find(t, owner, h.id); m["status"] != "live" {
		t.Fatal(m)
	}
}

func TestDeactivationEndsOnlyThatHospitalsSessions(t *testing.T) {
	s := apitest.New(t)
	ctx := context.Background()
	owner := s.As("owner")
	h, other := create(t, owner), create(t, owner)
	signIn := func(m made) (store *session.Store, tokens []string) {
		store = &session.Store{Redis: s.Deps.Redis, Realm: tenant.SessionRealm(uuid.MustParse(m.id)), Idle: time.Hour, Absolute: time.Hour, Now: time.Now}
		for range 3 {
			token, _, err := store.Create(ctx, uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			tokens = append(tokens, token)
		}
		return store, tokens
	}
	gone, goneTokens := signIn(h)
	stay, stayTokens := signIn(other)
	started := time.Now()
	owner.Do("POST", h.status(), h.off()).Want(t, 200, "")
	s.Hospital(h.slug).Do("GET", pub, nil).Want(t, 423, "hospital_suspended")
	if took := time.Since(started); took > time.Second {
		t.Error("took", took)
	}
	check := func(store *session.Store, tokens []string, want session.State) {
		t.Helper()
		for _, token := range tokens {
			if got, _, err := store.Touch(ctx, token); err != nil || got != want {
				t.Errorf("session is %s, want %s (%v)", got, want, err)
			}
		}
	}
	check(gone, goneTokens, session.None)
	check(stay, stayTokens, session.Active)
}

func TestBadBodies(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h := create(t, owner)
	before := count(t, s, "SELECT count(*) FROM tenants")
	for _, at := range [][2]string{{"POST", list}, {"PATCH", h.path()}} {
		send := func(b any) apitest.Reply {
			if m, ok := b.(body); ok && at[0] == "POST" {
				b = add(s, m)
			}
			return owner.Do(at[0], at[1], b)
		}
		for _, name := range []any{"", "  ", strings.Repeat("a", 101), "a\nb", "a\x00b", "a\u202eb", nil, 5, []string{"x"}} {
			if r := send(body{"name": name, "slug": newSlug()}); r.Code != 422 || r.Field("name") == "" {
				t.Errorf("%v name %.20q: %d %s", at, fmt.Sprint(name), r.Code, r.Raw)
			}
		}
		for _, slug := range []any{"", nil, 5, true} {
			if r := send(body{"name": "X", "slug": slug}); r.Code != 422 || r.Field("slug") == "" {
				t.Errorf("%v slug %v: %d %s", at, slug, r.Code, r.Raw)
			}
		}
		for _, extra := range []string{"id", "status", "category", "tenant_id", "live_at"} {
			if r := send(body{"name": "X", "slug": newSlug(), extra: "x"}); r.Code != 422 || r.Field(extra) == "" {
				t.Errorf("%v extra %s: %d %s", at, extra, r.Code, r.Raw)
			}
		}
		for raw, code := range map[string]int{"": 400, "{": 400, "[]": 400, "{}{}": 400, `{"name":"` + strings.Repeat("a", 70000) + `"}`: 413} {
			if r := send(raw); r.Code != code {
				t.Errorf("%v %.10q: %d %s", at, raw, r.Code, r.Raw)
			}
		}
	}
	if n := count(t, s, "SELECT count(*) FROM tenants"); n != before || find(t, owner, h.id)["name"] != "Hospital "+h.slug {
		t.Error("bad input was saved")
	}
}

func TestRoles(t *testing.T) {
	s := apitest.New(t)
	h := create(t, s.As("owner"))
	for _, role := range platformauth.Roles {
		b := s.As(role)
		if r := b.Do("GET", list, nil); r.Code != 200 { // every role, Developer too (G5)
			t.Errorf("%s list: %d", role, r.Code)
		}
		if role == "owner" {
			continue
		}
		b.Do("POST", list, add(s, nil)).Want(t, 403, "forbidden")
		b.Do("PATCH", h.path(), body{"name": "X", "slug": h.slug}).Want(t, 403, "forbidden")
		b.Do("POST", h.status(), h.off()).Want(t, 403, "forbidden")
	}
	if m := find(t, s.As("viewer"), h.id); m["status"] != "setup" || m["name"] != "Hospital "+h.slug {
		t.Error(m)
	}
}

func TestRealmsStayApart(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	h := create(t, owner)

	owner.Origin = "http://" + h.slug + ".localhost:5173"
	owner.Do("GET", list, nil).Want(t, 403, "wrong_origin")
	owner.Do("POST", list, body{"name": "X", "slug": newSlug()}).Want(t, 403, "wrong_origin")

	for _, origin := range []string{"", "null", apitest.Console, "http://localhost:5173", "http://" + h.slug + ".localhost",
		"https://" + h.slug + ".localhost:5173", "http://" + h.slug + ".localhost:5173.evil.com", "http://" + h.slug + ".evil.com",
		"http://a." + h.slug + ".localhost:5173", "http://x@" + h.slug + ".localhost:5173", "http://.localhost:5173"} {
		r := s.From(origin).Do("GET", pub, nil).Want(t, 403, "wrong_origin")
		if r.Head.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%q got CORS headers", origin)
		}
	}

	for slug, code := range map[string]int{h.slug: 200, newSlug(): 404} {
		b := s.Hospital(slug)
		r := b.Do("GET", pub, nil)
		if r.Code != code || r.Head.Get("Access-Control-Allow-Origin") != b.Origin || r.Head.Get("Access-Control-Allow-Credentials") != "true" ||
			!slices.Contains(r.Head.Values("Vary"), "Origin") {
			t.Errorf("%s: %d %v", slug, r.Code, r.Head)
		}
		if r := b.Do("OPTIONS", pub, nil); r.Code != 204 || r.Head.Get("Access-Control-Allow-Headers") != "Content-Type" {
			t.Errorf("preflight: %d %v", r.Code, r.Head)
		}
	}
}

func lowered(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.ToLower(strings.TrimSpace(x))
	}
	return out
}
