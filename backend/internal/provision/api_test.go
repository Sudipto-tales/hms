package provision_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/provision"
)

const base = platformauth.Prefix + "/tenants"

type body = apitest.Body

var ctx = context.Background()

func newSlug() string { return "w" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20] }

func add(t *testing.T, s *apitest.Server, b *apitest.Browser, slug string) (id string) {
	t.Helper()
	return b.Do("POST", base, s.Wizard(slug)).Want(t, 201, "").Body["tenant"].(map[string]any)["id"].(string)
}

// work is the worker taking the job.
func work(s *apitest.Server, id string) error {
	b, _ := json.Marshal(map[string]string{"tenant": id})
	return s.Makes.Handle(ctx, asynq.NewTask(provision.Task, b))
}

func count(t *testing.T, s *apitest.Server, sql string, args ...any) (n int) {
	t.Helper()
	if err := s.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// complete checks that everything is there exactly once.
func complete(t *testing.T, s *apitest.Server, id, slug string) {
	t.Helper()
	for sql, want := range map[string]int{
		"SELECT count(*) FROM tenants WHERE id = $1 AND status = 'setup' AND city = 'Kolkata' AND gstin = '19ABCDE1234F1Z5' AND category = 'hospital'": 1,
		"SELECT count(*) FROM branches WHERE tenant_id = $1":    1,
		"SELECT count(*) FROM departments WHERE tenant_id = $1": 14,
		`SELECT count(*) FROM tenant_plans p JOIN plan_versions v ON v.id = p.plan_version_id JOIN plans n ON n.id = v.plan_id
			WHERE tenant_id = $1 AND n.name = 'Hospital Pro' AND cycle = 'yearly' AND trial_ends_at BETWEEN now() + interval '13 days' AND now() + interval '14 days'`: 1,
		"SELECT count(*) FROM tenant_themes WHERE tenant_id = $1 AND primary_color = '#0369a1' AND display_name = 'Star'":                              1,
		"SELECT count(*) FROM users WHERE tenant_id = $1 AND status = 'invited' AND phone = '+919830012345'":                                           1,
		"SELECT count(*) FROM user_roles u JOIN roles r ON r.id = u.role_id WHERE u.tenant_id = $1 AND r.system_key = 'admin'":                         1,
		"SELECT count(*) FROM user_invites WHERE tenant_id = $1 AND revoked_at IS NULL":                                                                1,
		"SELECT count(*) FROM provisioning_runs WHERE tenant_id = $1 AND status = 'done' AND input = '{}'":                                             1,
		"SELECT count(*) FROM platform_audit_log WHERE target_id = $1::uuid::text AND action IN ('platform.tenant.created', 'platform.tenant.opened')": 2,
	} {
		if n := count(t, s, sql, id); n != want {
			t.Errorf("%d, want %d: %.90s", n, want, sql)
		}
	}
	s.Hospital(slug).Do("GET", "/api/v1/app/tenant", nil).Want(t, 200, "")
}

func TestJourney(t *testing.T) {
	s := apitest.New(t)
	owner, viewer := s.As("owner"), s.As("viewer")
	slug := newSlug()
	w := s.Wizard(slug)
	for _, step := range []string{"basics", "plan", "modules", "theme", "admin"} {
		w["step"] = step
		owner.Do("POST", base+"/check", w).Want(t, 204, "")
	}
	id := add(t, s, owner, slug)
	if len(s.Queued) != 1 || s.Queued[0].String() != id {
		t.Fatal("queued:", s.Queued)
	}
	// Not open yet.
	s.Hospital(slug).Do("GET", "/api/v1/app/tenant", nil).Want(t, 404, "hospital_not_found")
	if r := viewer.Do("GET", base+"/"+id+"/provisioning", nil).Want(t, 200, ""); r.Body["status"] != "running" || len(r.Body["steps"].([]any)) != 5 {
		t.Fatal(r.Raw)
	}

	if err := work(s, id); err != nil {
		t.Fatal(err)
	}
	complete(t, s, id, slug)
	r := viewer.Do("GET", base+"/"+id+"/provisioning", nil).Want(t, 200, "")
	for _, x := range r.Body["steps"].([]any) {
		if x.(map[string]any)["done"] != true {
			t.Error(r.Raw)
		}
	}
	theme := s.Hospital(slug).Do("GET", "/api/v1/app/tenant", nil).Body["theme"].(map[string]any)
	if theme["primary"] != "#0369a1" || theme["displayName"] != "Star" || theme["logoUrl"] != "" {
		t.Error(theme)
	}

	// The invite works.
	mails := s.Mail.To(slug + "@star.com")
	if len(mails) != 1 {
		t.Fatal(len(mails), "emails")
	}
	_, link, _ := strings.Cut(mails[0].Text, "/invite#")
	token, _, _ := strings.Cut(link, "\n")
	s.Hospital(slug).Do("POST", "/api/v1/app/invites/open", body{"token": token}).Want(t, 200, "")

	// The page about it.
	d := viewer.Do("GET", base+"/"+id, nil).Want(t, 200, "").Body["tenant"].(map[string]any)
	if d["state"] != "West Bengal" || d["branches"] != 1.0 || d["theme"] == nil {
		t.Error(d)
	}
	m := viewer.Do("GET", base+"/"+id+"/modules", nil).Want(t, 200, "").Body["plan"].(map[string]any)
	if m["cycle"] != "yearly" || m["trialEndsAt"] == nil {
		t.Error(m)
	}
	u := viewer.Do("GET", base+"/"+id+"/users", nil).Want(t, 200, "")
	if u.Body["status"].(map[string]any)["invited"] != 1.0 || strings.Contains(u.Raw, "Anita") {
		t.Error(u.Raw)
	}
	// Two jobs for one hospital change nothing more.
	if err := work(s, id); err != nil {
		t.Fatal(err)
	}
	complete(t, s, id, slug)
	owner.Do("POST", base+"/"+id+"/provisioning/retry", body{}).Want(t, 409, "already_done")
}

// The program dies right after doing each step, before noting it. Then someone tries again.
func TestFailInTheMiddle(t *testing.T) {
	for _, at := range provision.Steps {
		t.Run(at, func(t *testing.T) {
			s := apitest.New(t)
			owner := s.As("owner")
			slug := newSlug()
			id := add(t, s, owner, slug)
			s.Makes.StopAfter(func(step string) error {
				if step == at {
					return errors.New("killed")
				}
				return nil
			})
			if err := work(s, id); err == nil {
				t.Fatal("didn't stop")
			}
			r := owner.Do("GET", base+"/"+id+"/provisioning", nil).Want(t, 200, "")
			if r.Body["status"] != "failed" || strings.Contains(r.Raw, "killed") {
				t.Error(r.Raw)
			}
			s.Makes.StopAfter(nil)
			owner.Do("POST", base+"/"+id+"/provisioning/retry", body{}).Want(t, 204, "")
			owner.Do("POST", base+"/"+id+"/provisioning/retry", body{}).Want(t, 409, "already_done")
			if len(s.Queued) != 2 {
				t.Error("queued", len(s.Queued))
			}
			if err := work(s, id); err != nil {
				t.Fatal(err)
			}
			complete(t, s, id, slug)
		})
	}
}

func TestEmailDown(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	slug := newSlug()
	id := add(t, s, owner, slug)
	s.Mail.Down = true
	if err := work(s, id); err == nil {
		t.Fatal("passed")
	}
	if r := owner.Do("GET", base+"/"+id+"/provisioning", nil); !strings.Contains(r.Raw, "email could not be sent") {
		t.Error(r.Raw)
	}
	s.Mail.Down = false
	if err := work(s, id); err != nil {
		t.Fatal(err)
	}
	complete(t, s, id, slug)
	if n := len(s.Mail.To(slug + "@star.com")); n != 1 {
		t.Error(n, "emails")
	}
}

func TestQueueDown(t *testing.T) {
	s := apitest.New(t)
	s.QueueDown = true
	owner := s.As("owner")
	slug := newSlug()
	id := add(t, s, owner, slug)
	if r := owner.Do("GET", base+"/"+id+"/provisioning", nil); r.Body["status"] != "failed" {
		t.Error(r.Raw)
	}
	s.QueueDown = false
	owner.Do("POST", base+"/"+id+"/provisioning/retry", body{}).Want(t, 204, "")
	if err := work(s, id); err != nil {
		t.Fatal(err)
	}
	complete(t, s, id, slug)
}

func TestTwoWorkersAtOnce(t *testing.T) {
	s := apitest.New(t)
	slug := newSlug()
	id := add(t, s, s.As("owner"), slug)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { _ = work(s, id) })
	}
	wg.Wait()
	complete(t, s, id, slug)
	if n := len(s.Mail.To(slug + "@star.com")); n != 1 {
		t.Error(n, "emails")
	}
}

func TestModuleChanges(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	slug := newSlug()
	w := s.Wizard(slug)
	w["modules"] = body{"tele": true, "radiology": false, "lab": true} // the plan has lab already
	id := owner.Do("POST", base, w).Want(t, 201, "").Body["tenant"].(map[string]any)["id"].(string)
	if err := work(s, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT count(*) FROM tenant_module_overrides WHERE tenant_id = $1
		AND (module_key, enabled, billed) IN (('tele', true, true), ('radiology', false, false))`, id); n != 2 {
		t.Error(n)
	}
	if n := count(t, s, "SELECT count(*) FROM tenant_module_overrides WHERE tenant_id = $1", id); n != 2 {
		t.Error(n)
	}
}

func TestBadInput(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	taken := newSlug()
	s.AddHospital(taken, "Taken")
	before := count(t, s, "SELECT count(*) FROM tenants")
	long := strings.Repeat("a", 400)
	for field, values := range map[string][]any{
		"slug":        {taken, "admin", "ab", "", nil, 5},
		"city":        {"", long, "a\nb", nil},
		"state":       {"", "Bengal", nil, 5},
		"gstin":       {"19ABC", long, 5},
		"address":     {long, "a\x00b"},
		"planId":      {"", "nope", uuid.NewString(), nil},
		"cycle":       {"", "weekly", nil},
		"trialDays":   {-1, 1, 365, "14"},
		"modules":     {body{"nope": true}, body{"core": false}, body{"khata": true}, body{"patients": false}, "x"},
		"displayName": {"", long, "a\u202eb"},
		"primary":     {"", "red", "#fff", "#FFFFFF", "#f59e0b", "#0369a1;x", nil},
		"accent":      {"", "url(x)", "#12345g"},
		"adminName":   {"", long},
		"adminEmail":  {"", "x", "a@b"},
		"adminPhone":  {"", "12345", "1830012345", "98300123456", nil},
		"status":      {"live"},
		"tenant_id":   {uuid.NewString()},
	} {
		for _, v := range values {
			w := s.Wizard(newSlug())
			w[field] = v
			if r := owner.Do("POST", base, w); r.Code != 422 || (r.Field(field) == "" && (field != "modules" || v != "x")) {
				t.Errorf("%s=%.20s: %d %s", field, fmt.Sprint(v), r.Code, r.Raw)
			}
		}
	}
	for field := range s.Wizard("x") {
		w := s.Wizard(newSlug())
		delete(w, field)
		optional := field == "gstin" || field == "address" || field == "modules" || field == "trialDays"
		if r := owner.Do("POST", base+"/check", body{"step": "basics"}); r.Code != 422 {
			t.Error("empty check:", r.Code)
		}
		if optional {
			continue
		}
		if r := owner.Do("POST", base, w); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("no %s: %d %s", field, r.Code, r.Raw)
		}
	}
	if n := count(t, s, "SELECT count(*) FROM tenants"); n != before {
		t.Error("saved", n-before)
	}
	// Each step of the wizard hears only about itself.
	r := owner.Do("POST", base+"/check", body{"step": "theme", "displayName": "X", "primary": "#f59e0b", "accent": "#000000"}).Want(t, 422, "invalid_input")
	if r.Field("primary") == "" || r.Field("name") != "" {
		t.Error(r.Raw)
	}
	if r := owner.Do("POST", base+"/check", body{"step": "slug", "slug": taken}); r.Field("slug") == "" || len(r.Body["error"].(map[string]any)["fields"].(map[string]any)) != 1 {
		t.Error(r.Raw)
	}
	owner.Do("POST", base+"/check", body{"step": "slug", "slug": newSlug()}).Want(t, 204, "")
	owner.Do("POST", base+"/check", body{"step": "nope"}).Want(t, 422, "invalid_input")
}

func TestRoles(t *testing.T) {
	s := apitest.New(t)
	id := add(t, s, s.As("owner"), newSlug())
	s.As("owner").Stale().Do("POST", base, s.Wizard(newSlug())).Want(t, 403, "reauth_required")
	for _, role := range platformauth.Roles {
		b := s.As(role)
		if r := b.Do("GET", base+"/"+id+"/provisioning", nil); r.Code != 200 { // every role reads, Developer too (G5)
			t.Error(role, r.Code)
		}
		if role == "owner" {
			continue
		}
		b.Do("POST", base, s.Wizard(newSlug())).Want(t, 403, "forbidden")
		b.Do("POST", base+"/check", body{"step": "theme"}).Want(t, 403, "forbidden")
		b.Do("POST", base+"/"+id+"/provisioning/retry", body{}).Want(t, 403, "forbidden")
	}
	owner := s.As("owner")
	for _, bad := range []string{uuid.NewString(), "nope"} {
		owner.Do("GET", base+"/"+bad+"/provisioning", nil).Want(t, 404, "not_found")
	}
	owner.Do("POST", base+"/"+uuid.NewString()+"/provisioning/retry", body{}).Want(t, 409, "already_done")
}
