package hospitalauth_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/hospitalauth"
	"hms/internal/notify"
)

// crew is a hospital on Hospital Standard with two branches, its admin working at Main.
type crew struct {
	*apitest.Server
	t           *testing.T
	id, slug    string
	main, north string
	admin       *apitest.Browser
	roles       map[string]string // system key or name → id
}

func newCrew(t *testing.T) *crew {
	t.Helper()
	s := apitest.New(t)
	return crewIn(t, s)
}

func crewIn(t *testing.T, s *apitest.Server) *crew { return crewOn(t, s, "Hospital Standard") }

func crewOn(t *testing.T, s *apitest.Server, planName string) *crew {
	t.Helper()
	c := &crew{Server: s, t: t, slug: newSlug()}
	c.id = s.AddHospital(c.slug, "Sun Hospital")
	var plan string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = $1", planName).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+c.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	for name, at := range map[string]*string{"Main": &c.main, "North": &c.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", c.id, name, name == "Main").Scan(at); err != nil {
			t.Fatal(err)
		}
	}
	c.admin = s.Admin(c.slug)
	c.admin.Branch = c.main
	c.loadRoles()
	return c
}

func (c *crew) loadRoles() {
	c.roles = map[string]string{}
	r := c.admin.Do("GET", app+"/roles", nil).Want(c.t, 200, "")
	for _, x := range r.Body["roles"].([]any) {
		m := x.(map[string]any)
		key, _ := m["systemKey"].(string)
		if key == "" {
			key = m["name"].(string)
		}
		c.roles[key] = m["id"].(string)
	}
}

var phones atomic.Int64

// mobile gives each test person their own number.
func mobile() string { return fmt.Sprintf("98%08d", phones.Add(1)) }

func (c *crew) person(extra body) body {
	b := body{"jobType": "receptionist", "name": "Riya " + strings.ToUpper(newSlug()[1:7]), "phone": mobile(), "branchId": c.main,
		"login": body{"mode": "none"}}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// details is a person's fields without the login choice, as an edit sends them.
func (c *crew) details(extra body) body {
	b := c.person(extra)
	delete(b, "login")
	return b
}

const ownPassword = "violet-Harbour-77-tide"

// hire adds someone with a printed slip, gives them role at branch ("" = every branch), and signs them in for real.
func (c *crew) hire(role, branch string) (*apitest.Browser, string) {
	c.t.Helper()
	user := "u" + strings.ToLower(newSlug()[1:12])
	r := c.admin.Do("POST", app+"/staff", c.person(body{"login": body{"mode": "slip", "username": user}})).Want(c.t, 201, "")
	id := r.Body["id"].(string)
	slip := r.Body["login"].(map[string]any)["password"].(string)
	if role != "" {
		c.admin.Do("PUT", app+"/staff/"+id+"/roles", body{"roles": []body{{"roleId": c.roles[role], "branchId": branch}}}).Want(c.t, 204, "")
	}
	b := c.Hospital(c.slug)
	b.Agent = chrome
	me := b.Do("POST", app+"/auth/login", body{"login": user, "password": slip}).Want(c.t, 200, "")
	if me.Body["me"].(map[string]any)["user"].(map[string]any)["mustChangePassword"] != true {
		c.t.Fatal(me.Raw)
	}
	again := b.Do("POST", app+"/auth/password", body{"password": ownPassword, "question": "birth_city", "answer": "Kolkata"}).Want(c.t, 200, "")
	if again.Body["signInAgain"] == true { // an admin: now the second check
		r := b.Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(c.t, 200, "")
		ticket := r.Body["check"].(map[string]any)["ticket"].(string)
		b.Do("POST", app+"/auth/check/question", body{"ticket": ticket, "answer": "kolkata"}).Want(c.t, 200, "")
	}
	b.Branch = branch
	if branch == "" {
		b.Branch = c.main
	}
	return b, id
}

func perms(r apitest.Reply) []string {
	var out []string
	for _, p := range r.Body["perms"].([]any) {
		out = append(out, p.(string))
	}
	return out
}

func (c *crew) audited(action string) (n int) {
	c.t.Helper()
	if err := c.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", c.id, action).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func TestStaffJourney(t *testing.T) {
	c := newCrew(t)
	opts := c.admin.Do("GET", app+"/staff/options", nil).Want(t, 200, "")
	if len(opts.Body["branches"].([]any)) != 2 || opts.Body["jobTypes"].(map[string]any)["nurse"] != "nurse" {
		t.Fatal(opts.Raw)
	}

	// A receptionist with a printed slip signs in by username.
	r := c.admin.Do("POST", app+"/staff", c.person(body{"name": "Priya Das", "email": "", "gender": "female", "joinedOn": "2026-04-01",
		"roleId": c.roles["receptionist"], "login": body{"mode": "slip", "username": "Priya.Das"}})).Want(t, 201, "")
	id, slip := r.Body["id"].(string), r.Body["login"].(map[string]any)["password"].(string)
	if r.Body["code"] != "EMP-0002" || len(slip) != 14 || r.Body["login"].(map[string]any)["username"] != "priya.das" {
		t.Fatal(r.Raw) // the admin is EMP-0001
	}
	one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "")
	if one.Body["name"] != "Priya Das" || one.Body["login"] != "active" || one.Body["temporary"] != true || one.Body["joinedOn"] != "2026-04-01" ||
		one.Body["roles"].([]any)[0].(map[string]any)["branchId"] != c.main {
		t.Fatal(one.Raw)
	}
	priya := c.Hospital(c.slug)
	priya.Agent = chrome
	priya.Do("POST", app+"/auth/login", body{"login": "priya.das", "password": "wrong-password-here"}).Want(t, 401, "bad_credentials")
	priya.Do("POST", app+"/auth/login", body{"login": "PRIYA.DAS", "password": slip}).Want(t, 200, "")
	// Nothing opens until she sets her own password; the slip's can't be reused.
	priya.Branch = c.main
	priya.Do("GET", app+"/staff", nil).Want(t, 403, "password_change_required")
	priya.Do("POST", app+"/auth/password", body{"password": slip, "question": "birth_city", "answer": "Kolkata"}).Want(t, 422, "invalid_input")
	if r := priya.Do("POST", app+"/auth/password", body{"password": ownPassword, "question": "birth_city", "answer": "Kolkata"}).Want(t, 200, ""); r.Body["signInAgain"] != false {
		t.Fatal(r.Raw)
	}
	priya.Do("POST", app+"/auth/password", body{"password": ownPassword, "question": "birth_city", "answer": "Kolkata"}).Want(t, 409, "not_temporary")
	me := priya.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	if got := perms(me); !slices.Contains(got, "patient:read") || slices.Contains(got, "staff:read") || me.Body["branch"] != c.main {
		t.Fatal(me.Raw)
	}
	// Her role limits what she can do.
	priya.Do("GET", app+"/staff", nil).Want(t, 403, "forbidden")
	priya.Do("GET", app+"/settings/profile", nil).Want(t, 403, "forbidden")
	priya.Do("GET", app+"/roles", nil).Want(t, 403, "forbidden")

	// A nurse with an email gets a link instead, and signs in by email.
	r = c.admin.Do("POST", app+"/staff", c.person(body{"jobType": "nurse", "name": "Asha Roy", "email": "asha@sun.com",
		"roleId": c.roles["nurse"], "login": body{"mode": "link"}})).Want(t, 201, "")
	if r.Body["login"].(map[string]any)["emailed"] != "asha@sun.com" || r.Body["login"].(map[string]any)["password"] != nil {
		t.Fatal(r.Raw)
	}
	mail := c.Mail.To("asha@sun.com")
	_, token, ok := strings.Cut(mail[len(mail)-1].Text, "/invite#")
	if !ok {
		t.Fatal(mail)
	}
	asha := c.Hospital(c.slug)
	asha.Do("POST", app+"/invites/accept", body{"token": strings.Fields(token)[0], "password": ownPassword, "question": "birth_city", "answer": "Kolkata"}).Want(t, 204, "")
	me = asha.Do("POST", app+"/auth/login", body{"login": "asha@sun.com", "password": ownPassword}).Want(t, 200, "")
	if me.Body["me"].(map[string]any)["user"].(map[string]any)["mustChangePassword"] != false {
		t.Fatal(me.Raw)
	}

	// Someone without a login can't sign in, and doesn't count as a user.
	r = c.admin.Do("POST", app+"/staff", c.person(body{"jobType": "support", "name": "Bablu Mondal"})).Want(t, 201, "")
	list := c.admin.Do("GET", app+"/staff", nil).Want(t, 200, "")
	if n := len(list.Body["staff"].([]any)); n != 4 {
		t.Fatalf("%d staff: %s", n, list.Raw)
	}

	// Edit, then read back.
	c.admin.Do("PUT", app+"/staff/"+r.Body["id"].(string), c.details(body{"jobType": "support", "name": "Bablu Mondal", "phone": "9830011111",
		"branchId": c.north})).Want(t, 200, "")
	one = c.admin.Do("GET", app+"/staff/"+r.Body["id"].(string), nil).Want(t, 200, "")
	if one.Body["phone"] != "+919830011111" || one.Body["branchId"] != c.north || one.Body["login"] != "none" {
		t.Fatal(one.Raw)
	}
}

func TestStaffInput(t *testing.T) {
	c := newCrew(t)
	add := func(extra body) apitest.Reply { return c.admin.Do("POST", app+"/staff", c.person(extra)) }
	cases := []struct {
		extra body
		field string
	}{
		{body{"name": ""}, "name"},
		{body{"name": strings.Repeat("x", 101)}, "name"},
		{body{"name": "Riya\x00"}, "name"},
		{body{"phone": ""}, "phone"},
		{body{"phone": "12345"}, "phone"},
		{body{"email": "not-an-email"}, "email"},
		{body{"jobType": "pilot"}, "jobType"},
		{body{"gender": "x"}, "gender"},
		{body{"joinedOn": "2026-02-30"}, "joinedOn"},
		{body{"joinedOn": "1900-01-01"}, "joinedOn"},
		{body{"branchId": ""}, "branchId"},
		{body{"branchId": "nope"}, "branchId"},
		{body{"branchId": uuid.NewString()}, "branchId"},
		{body{"departmentId": uuid.NewString()}, "departmentId"},
		{body{"roleId": uuid.NewString()}, "roleId"},
		{body{"login": body{"mode": "fax"}}, "login.mode"},
		{body{"login": body{"mode": "slip"}}, "login.username"},
		{body{"login": body{"mode": "slip", "username": "a@b"}}, "login.username"},
		{body{"login": body{"mode": "slip", "username": "ab"}}, "login.username"},
		{body{"login": body{"mode": "link"}}, "login.mode"}, // no email
	}
	for _, k := range cases {
		if r := add(k.extra); r.Code != 422 || r.Field(k.field) == "" {
			t.Errorf("%v: %d %s", k.extra, r.Code, r.Raw)
		}
	}
	add(body{"admin": true}).Want(t, 422, "invalid_input")
	add(body{"name": 5}).Want(t, 422, "invalid_input")
	c.admin.Do("POST", app+"/staff", "nope").Want(t, 400, "bad_json")
	c.admin.Do("POST", app+"/staff", `{"name":"`+strings.Repeat("x", 70000)+`"}`).Want(t, 413, "too_large")

	// Taken email and username; the hint is free.
	add(body{"email": "same@sun.com"}).Want(t, 201, "")
	if r := add(body{"email": "SAME@sun.com"}); r.Field("email") == "" {
		t.Fatal(r.Raw)
	}
	add(body{"login": body{"mode": "slip", "username": "riya"}}).Want(t, 201, "")
	add(body{"login": body{"mode": "slip", "username": "riya2"}}).Want(t, 201, "")
	if r := add(body{"login": body{"mode": "slip", "username": "riya"}}); !strings.Contains(r.Field("login.username"), "riya3") {
		t.Fatal(r.Raw)
	}
	var n int
	if err := c.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM users WHERE tenant_id = $1", c.id).Scan(&n); err != nil || n != 4 {
		t.Fatalf("%d users, %v", n, err) // the admin and three; nothing from the refusals
	}
}

func TestStaffDoubleSubmit(t *testing.T) {
	c := newCrew(t)
	same := c.person(body{"name": "Riya Kapoor"})
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Go(func() { codes[i] = c.admin.Do("POST", app+"/staff", same).Code })
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{201, 409, 409, 409}) {
		t.Fatal(codes)
	}
	c.admin.Do("POST", app+"/staff", same).Want(t, 409, "staff_exists")
	// Two roles with the same name at once: one.
	codes = codes[:2]
	for i := range codes {
		wg.Go(func() { codes[i] = c.admin.Do("POST", app+"/roles", body{"name": "Reception Lead"}).Code })
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{201, 409}) {
		t.Fatal(codes)
	}
}

func TestBranchScoping(t *testing.T) {
	c := newCrew(t)
	lead, _ := c.hire("hr_manager", c.main)
	if got := perms(lead.Do("GET", app+"/auth/me", nil).Want(t, 200, "")); !slices.Contains(got, "staff:read") {
		t.Fatal(got)
	}
	r := lead.Do("POST", app+"/staff", c.person(body{"name": "At Main"})).Want(t, 201, "")
	atMain := r.Body["id"].(string)
	north := c.admin.Do("POST", app+"/staff", c.person(body{"name": "At North", "branchId": c.north})).Want(t, 201, "")
	atNorth := north.Body["id"].(string)

	// Main's role gives nothing at North.
	lead.Branch = c.north
	lead.Do("GET", app+"/staff", nil).Want(t, 403, "branch_forbidden")
	lead.Branch = c.main
	if r := lead.Do("POST", app+"/staff", c.person(body{"branchId": c.north})); r.Field("branchId") == "" {
		t.Fatal(r.Raw)
	}
	lead.Do("GET", app+"/staff/"+atNorth, nil).Want(t, 404, "not_found")
	lead.Do("PUT", app+"/staff/"+atNorth, c.details(body{"name": "At North"})).Want(t, 404, "not_found")
	lead.Do("GET", app+"/staff/"+atMain, nil).Want(t, 200, "")
	if r := lead.Do("PUT", app+"/staff/"+atMain, c.details(body{"name": "At Main", "branchId": c.north})); r.Field("branchId") == "" {
		t.Fatal(r.Raw) // can't move someone out of their reach either
	}
	list := lead.Do("GET", app+"/staff", nil).Want(t, 200, "")
	for _, s := range list.Body["staff"].([]any) {
		if s.(map[string]any)["branchId"] != c.main {
			t.Fatal(list.Raw)
		}
	}
	// A branch that isn't the hospital's, or isn't a branch.
	lead.Branch = "nope"
	lead.Do("GET", app+"/auth/me", nil).Want(t, 403, "branch_forbidden")
	other := crewIn(t, c.Server)
	lead.Branch = other.main
	lead.Do("GET", app+"/auth/me", nil).Want(t, 403, "branch_forbidden")
	c.admin.Branch = other.main
	c.admin.Do("GET", app+"/auth/me", nil).Want(t, 403, "branch_forbidden")
	c.admin.Branch = c.north
	c.admin.Do("GET", app+"/staff", nil).Want(t, 200, "") // an admin works at every branch
	// No branch chosen: only what holds everywhere counts.
	lead.Branch = ""
	lead.Do("GET", app+"/staff", nil).Want(t, 403, "forbidden")
	me := lead.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	if bs := me.Body["branches"].([]any); len(bs) != 1 || bs[0].(map[string]any)["id"] != c.main {
		t.Fatal(me.Raw)
	}
}

func TestNoSelfPromotion(t *testing.T) {
	c := newCrew(t)
	// HR may add people but not hand out roles.
	hr, hrID := c.hire("hr_manager", "")
	r := hr.Do("POST", app+"/staff", c.person(body{"roleId": c.roles["receptionist"]}))
	r.Want(t, 403, "forbidden")
	victim := hr.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "").Body["id"].(string)
	hr.Do("PUT", app+"/staff/"+victim+"/roles", body{"roles": []body{}}).Want(t, 403, "forbidden")
	hr.Do("POST", app+"/staff/"+victim+"/login", body{"login": body{"mode": "slip", "username": "victim"}}).Want(t, 403, "forbidden")

	// A "Staff Lead" may assign roles, but only ones within what they hold.
	lead := c.admin.Do("POST", app+"/roles", body{"name": "Staff Lead", "from": c.roles["hr_manager"]}).Want(t, 201, "").Body["id"].(string)
	c.loadRoles()
	all := append(c.permsOf("hr_manager"), "role:assign", "role:manage", "credential:issue")
	c.admin.Do("PUT", app+"/roles/"+lead, body{"name": "Staff Lead", "perms": all}).Want(t, 204, "")
	boss, bossID := c.hire("Staff Lead", "")
	boss.Do("PUT", app+"/staff/"+victim+"/roles", body{"roles": []body{{"roleId": c.roles["receptionist"]}}}).Want(t, 403, "beyond_own")
	boss.Do("PUT", app+"/staff/"+victim+"/roles", body{"roles": []body{{"roleId": c.roles["employee"]}}}).Want(t, 204, "")
	boss.Do("PUT", app+"/staff/"+victim+"/roles", body{"roles": []body{{"roleId": c.roles["admin"]}}}).Want(t, 403, "admin_only")
	boss.Do("PUT", app+"/staff/"+victim+"/roles", body{"roles": []body{{"roleId": c.roles["hr_manager"]}}}).Want(t, 204, "")
	// Their own roles, never.
	boss.Do("PUT", app+"/staff/"+bossID+"/roles", body{"roles": []body{{"roleId": c.roles["branch_manager"]}}}).Want(t, 403, "own_access")
	boss.Do("POST", app+"/staff/"+bossID+"/login", body{"login": body{"mode": "slip"}}).Want(t, 403, "own_access")
	// Nor put into a role what they lack.
	boss.Do("PUT", app+"/roles/"+lead, body{"name": "Staff Lead", "perms": append(all, "settings:manage")}).Want(t, 403, "beyond_own")
	boss.Do("POST", app+"/roles", body{"name": "Copy of Admin", "from": c.roles["admin"]}).Want(t, 403, "beyond_own")
	// An admin's account is the admins' alone.
	var adminID string
	if err := c.Deps.DB.QueryRow(ctx, "SELECT id::text FROM users WHERE tenant_id = $1 AND code = 'EMP-0001'", c.id).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	boss.Do("PUT", app+"/staff/"+adminID, c.details(nil)).Want(t, 403, "admin_only")
	boss.Do("POST", app+"/staff/"+adminID+"/login/disable", nil).Want(t, 403, "admin_only")
	boss.Do("POST", app+"/staff/"+adminID+"/deactivate", nil).Want(t, 403, "forbidden") // no staff:deactivate at all
	boss.Do("PUT", app+"/staff/"+adminID+"/roles", body{"roles": []body{}}).Want(t, 403, "admin_only")

	// The last admin stays: an admin can't remove themselves, and only another admin can remove them.
	for _, try := range []func() apitest.Reply{
		func() apitest.Reply { return c.admin.Do("POST", app+"/staff/"+adminID+"/deactivate", nil) },
		func() apitest.Reply { return c.admin.Do("POST", app+"/staff/"+adminID+"/login/disable", nil) },
		func() apitest.Reply {
			return c.admin.Do("PUT", app+"/staff/"+adminID+"/roles", body{"roles": []body{}})
		},
	} {
		try().Want(t, 403, "own_access")
	}
	second, _ := c.hire("admin", "")
	second.Do("POST", app+"/auth/terms", body{"version": hospitalauth.TermsVersion}).Want(t, 204, "")
	second.Do("PUT", app+"/staff/"+adminID+"/roles", body{"roles": []body{}}).Want(t, 204, "")
	c.admin.Do("GET", app+"/staff", nil).Want(t, 403, "branch_forbidden") // no longer an admin, at once: no role anywhere
	second.Do("POST", app+"/staff/"+adminID+"/deactivate", nil).Want(t, 204, "")
	c.admin.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	_ = hrID
}

func (c *crew) idOf(b *apitest.Browser) string {
	c.t.Helper()
	return b.Do("GET", app+"/auth/me", nil).Want(c.t, 200, "").Body["user"].(map[string]any)["id"].(string)
}

func (c *crew) permsOf(key string) (out []string) {
	r := c.admin.Do("GET", app+"/roles", nil).Want(c.t, 200, "")
	for _, x := range r.Body["roles"].([]any) {
		m := x.(map[string]any)
		if m["systemKey"] == key || m["name"] == key {
			for _, p := range m["perms"].([]any) {
				out = append(out, p.(string))
			}
		}
	}
	return out
}

func TestRoles(t *testing.T) {
	c := newCrew(t)
	r := c.admin.Do("GET", app+"/roles", nil).Want(t, 200, "")
	if len(r.Body["roles"].([]any)) != 1+len(hospitalauth.SystemRoles) || len(r.Body["catalogue"].([]any)) != len(hospitalauth.Catalogue) {
		t.Fatal(r.Raw)
	}
	// New, cloned, edited, read back.
	lead := c.admin.Do("POST", app+"/roles", body{"name": "Reception Lead", "description": "Front desk lead", "from": c.roles["receptionist"]}).Want(t, 201, "").Body["id"].(string)
	c.loadRoles()
	// A clone leaves out permissions of modules the hospital doesn't have (Radiology isn't in this plan).
	want := slices.DeleteFunc(c.permsOf("receptionist"), func(k string) bool { return strings.HasPrefix(k, "rad:") })
	if got := c.permsOf("Reception Lead"); len(want) == len(c.permsOf("receptionist")) || !slices.Equal(got, want) {
		t.Fatal(got)
	}
	c.admin.Do("PUT", app+"/roles/"+lead, body{"name": "Reception Lead", "description": "", "perms": []string{"doctor:create", "appointment:create"}}).Want(t, 204, "")
	if got := c.permsOf("Reception Lead"); !slices.Equal(got, []string{"appointment:create", "doctor:create"}) {
		t.Fatal(got)
	}
	// System roles may change, the admin's can't; names stay apart.
	c.admin.Do("PUT", app+"/roles/"+c.roles["nurse"], body{"name": "Nurse", "perms": []string{"patient:read"}}).Want(t, 204, "")
	c.admin.Do("PUT", app+"/roles/"+c.roles["admin"], body{"name": "Admin", "perms": []string{}}).Want(t, 409, "role_locked")
	c.admin.Do("POST", app+"/roles", body{"name": "reception lead"}).Want(t, 409, "role_exists")
	c.admin.Do("PUT", app+"/roles/"+lead, body{"name": "Nurse", "perms": []string{}}).Want(t, 409, "role_exists")
	// Bad input.
	for _, b := range []body{{"name": "ab"}, {"name": strings.Repeat("x", 61)}, {"name": "Ok name", "from": "x"}, {"name": "Ok name", "extra": 1}} {
		if r := c.admin.Do("POST", app+"/roles", b); r.Code != 422 {
			t.Errorf("%v: %s", b, r.Raw)
		}
	}
	for _, b := range []body{{"name": "Reception Lead"}, {"name": "Reception Lead", "perms": []string{"fly:plane"}}} {
		c.admin.Do("PUT", app+"/roles/"+lead, b).Want(t, 422, "invalid_input")
	}
	c.admin.Do("PUT", app+"/roles/"+uuid.NewString(), body{"name": "Ghost", "perms": []string{}}).Want(t, 404, "not_found")
	// A module the hospital lacks can't be granted.
	c.As("owner").Do("PUT", console+c.id+"/modules/payroll", body{"enabled": false, "billed": false, "reason": "Not needed here"}).Want(t, 204, "")
	c.admin.Do("PUT", app+"/roles/"+lead, body{"name": "Reception Lead", "perms": []string{"payroll:process"}}).Want(t, 409, "module_off")
	// Delete: only the hospital's own, and only when nobody holds it.
	c.admin.Do("DELETE", app+"/roles/"+c.roles["nurse"], nil).Want(t, 409, "system_role")
	_, holder := c.hire("Reception Lead", c.main)
	c.admin.Do("DELETE", app+"/roles/"+lead, nil).Want(t, 409, "role_in_use")
	c.admin.Do("PUT", app+"/staff/"+holder+"/roles", body{"roles": []body{}}).Want(t, 204, "")
	c.admin.Do("DELETE", app+"/roles/"+lead, nil).Want(t, 204, "")
	c.admin.Do("DELETE", app+"/roles/"+lead, nil).Want(t, 404, "not_found")
	for action, n := range map[string]int{"role.created": 1, "role.updated": 2, "role.deleted": 1, "role.assigned": 1, "role.removed": 1} {
		if got := c.audited(action); got != n {
			t.Errorf("%s: %d audit rows, want %d", action, got, n)
		}
	}
}

func TestLogins(t *testing.T) {
	c := newCrew(t)
	b, id := c.hire("receptionist", c.main)
	// Disabled: signed out at once, can't sign in.
	c.admin.Do("POST", app+"/staff/"+id+"/login/disable", nil).Want(t, 204, "")
	b.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	user := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "").Body["username"].(string)
	b.Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(t, 401, "bad_credentials")
	c.admin.Do("POST", app+"/staff/"+id+"/login/enable", nil).Want(t, 204, "")
	b.Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(t, 200, "")
	// Signed out everywhere.
	c.admin.Do("POST", app+"/staff/"+id+"/signout", nil).Want(t, 204, "")
	b.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	// A new slip: the old password stops working.
	slip := c.admin.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "slip"}}).Want(t, 200, "").Body["login"].(map[string]any)["password"].(string)
	b.Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(t, 401, "bad_credentials")
	b.Do("POST", app+"/auth/login", body{"login": user, "password": slip}).Want(t, 200, "")
	// A link needs an email.
	c.admin.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "link"}}).Want(t, 422, "invalid_input")
	c.admin.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "none"}}).Want(t, 422, "invalid_input")
	// Deactivated: the login goes too, and stays off when they come back.
	c.admin.Do("POST", app+"/staff/"+id+"/deactivate", nil).Want(t, 204, "")
	b.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	c.admin.Do("POST", app+"/staff/"+id+"/login/enable", nil).Want(t, 409, "not_employed")
	c.admin.Do("POST", app+"/staff/"+id+"/reactivate", nil).Want(t, 204, "")
	one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "")
	if one.Body["employed"] != true || one.Body["login"] != "disabled" {
		t.Fatal(one.Raw)
	}
	// No login yet: nothing to switch.
	none := c.admin.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "").Body["id"].(string)
	c.admin.Do("POST", app+"/staff/"+none+"/login/disable", nil).Want(t, 409, "no_login")
	for action, n := range map[string]int{"login.created": 1, "login.reissued": 1, "login.disabled": 1, "login.enabled": 1,
		"session.ended_everywhere": 1, "staff.deactivated": 1, "staff.reactivated": 1, "staff.created": 2, "password.set": 1} {
		if got := c.audited(action); got != n {
			t.Errorf("%s: %d audit rows, want %d", action, got, n)
		}
	}
}

func TestStaffIsolation(t *testing.T) {
	c := newCrew(t)
	other := crewIn(t, c.Server)
	id := c.admin.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "").Body["id"].(string)
	lead := c.admin.Do("POST", app+"/roles", body{"name": "Lead"}).Want(t, 201, "").Body["id"].(string)
	o := other.admin
	o.Do("GET", app+"/staff/"+id, nil).Want(t, 404, "not_found")
	o.Do("PUT", app+"/staff/"+id, other.details(nil)).Want(t, 404, "not_found")
	o.Do("POST", app+"/staff/"+id+"/deactivate", nil).Want(t, 404, "not_found")
	o.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "slip", "username": "stolen"}}).Want(t, 404, "not_found")
	o.Do("PUT", app+"/staff/"+id+"/roles", body{"roles": []body{}}).Want(t, 404, "not_found")
	o.Do("PUT", app+"/roles/"+lead, body{"name": "Mine", "perms": []string{}}).Want(t, 404, "not_found")
	o.Do("DELETE", app+"/roles/"+lead, nil).Want(t, 404, "not_found")
	// Nor can one hospital's role, branch or department be used in the other.
	theirs := o.Do("POST", app+"/staff", other.person(nil)).Want(t, 201, "").Body["id"].(string)
	o.Do("PUT", app+"/staff/"+theirs+"/roles", body{"roles": []body{{"roleId": lead}}}).Want(t, 422, "invalid_input")
	o.Do("PUT", app+"/staff/"+theirs+"/roles", body{"roles": []body{{"roleId": other.roles["nurse"], "branchId": c.main}}}).Want(t, 422, "invalid_input")
	if r := o.Do("POST", app+"/staff", other.person(body{"branchId": c.main})); r.Field("branchId") == "" {
		t.Fatal(r.Raw)
	}
	if n := len(o.Do("GET", app+"/staff", nil).Want(t, 200, "").Body["staff"].([]any)); n != 2 {
		t.Fatal(n) // their admin and theirs
	}
	if one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, ""); one.Body["login"] != "none" || one.Body["employed"] != true {
		t.Fatal(one.Raw)
	}
}

// TestEveryRoleEveryRoute: each system role against each permission route — allowed ones get past the
// permission check, all others get 403.
func TestEveryRoleEveryRoute(t *testing.T) {
	c := newCrew(t)
	for _, role := range hospitalauth.SystemRoles {
		b, _ := c.hire(role.Key, "")
		have := c.permsOf(role.Key)
		for _, r := range c.Routes {
			if !strings.HasPrefix(r.Path, app) || r.Rule.Perm == "" {
				continue
			}
			path := strings.TrimPrefix(r.Path, app)
			for _, p := range []string{"{id}", "{branch}", "{invoice}", "{payment}", "{kind}", "{key}", "{account}", "{approval}"} {
				path = strings.ReplaceAll(path, p, uuid.NewString())
			}
			got := b.Do(r.Method, app+path, body{}).ErrCode()
			if allowed := slices.Contains(have, r.Rule.Perm); allowed == (got == "forbidden") {
				t.Errorf("%s %s %s (%s): got %q", role.Key, r.Method, r.Path, r.Rule.Perm, got)
			}
		}
	}
}

type sent struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (s *sent) Send(_ context.Context, _ uuid.UUID, m notify.Message) (uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, m)
	return uuid.New(), nil
}

// askReset starts a staff-path reset from a new browser and sends the code.
func (c *crew) askReset(login string) *apitest.Browser {
	c.t.Helper()
	b := c.Hospital(c.slug)
	b.Agent = chrome
	if r := b.Do("POST", app+"/auth/reset/request", body{"login": login, "as": "staff"}).Want(c.t, 200, ""); r.Body["state"] != "approved" {
		c.t.Fatal(r.Raw)
	}
	st := b.Do("POST", app+"/auth/reset/status", body{}).Want(c.t, 200, "").Body
	if st["state"] != "approved" || st["sentTo"] != nil || st["seconds"].(float64) < 290 {
		c.t.Fatal(st)
	}
	if r := b.Do("POST", app+"/auth/reset/send", body{}).Want(c.t, 200, ""); r.Body["wait"].(float64) != 30 {
		c.t.Fatal(r.Raw)
	}
	return b
}

// codeIn finds the code after "is": a random test name can be six digits too.
var codeAfterIs = regexp.MustCompile(` is (\d{6})\. `)

func codeIn(text string) string {
	if c := codeAfterIs.FindStringSubmatch(text); c != nil {
		return c[1]
	}
	return ""
}

func TestStaffResetsOwnPassword(t *testing.T) {
	c := newCrew(t)
	_, id := c.hire("nurse", c.main)
	if _, err := c.Deps.DB.Exec(ctx, "UPDATE users SET email = 'asha@sun.com' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	user := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "").Body["username"].(string)
	// No hospital channel: HMS's own email carries the code.
	b := c.askReset(user)
	mail := c.Mail.To("asha@sun.com")
	code := codeIn(mail[len(mail)-1].Text)
	b.Do("POST", app+"/auth/reset/code", body{"code": wrongCode(code)}).Want(t, 401, "bad_code")
	b.Do("POST", app+"/auth/reset/code", body{"code": code}).Want(t, 204, "")
	r := b.Do("POST", app+"/auth/reset/password", body{"password": newPassword}).Want(t, 200, "")
	b.Do("POST", app+"/auth/reset/password", body{"password": newPassword, "answer": solve(t, r.Body["sum"].(string))}).Want(t, 200, "")
	c.Hospital(c.slug).Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(t, 401, "bad_credentials")
	c.Hospital(c.slug).Do("POST", app+"/auth/login", body{"login": user, "password": newPassword}).Want(t, 200, "")
	for action, n := range map[string]int{"reset.self_started": 1, "otp.sent": 1, "otp.verified": 1, "password.changed": 1} {
		if got := c.audited(action); got != n {
			t.Errorf("%s: %d audit rows, want %d", action, got, n)
		}
	}

	// With the hospital's OTP channel, the code goes there, to phone and email.
	fake := &sent{}
	c.People.Messages = fake
	defer func() { c.People.Messages = c.Notify }()
	c.askReset("asha@sun.com")
	if len(fake.msgs) != 1 || fake.msgs[0].Purpose != "otp" || fake.msgs[0].Template != hospitalauth.ResetTemplate || fake.msgs[0].Phone == "" || len(fake.msgs[0].Data["code"]) != 6 {
		t.Fatal(fake.msgs)
	}
}

// On the staff path an admin, an unknown name and a real nurse look the same, all the way to the code.
func TestStaffResetRevealsNobody(t *testing.T) {
	c := newCrew(t)
	_, id := c.hire("nurse", c.main)
	nurse := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "").Body["username"].(string)
	var adminEmail string
	if err := c.Deps.DB.QueryRow(ctx, "SELECT email FROM users WHERE tenant_id = $1 AND code = 'EMP-0001'", c.id).Scan(&adminEmail); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{nurse, "nobody.here", adminEmail} {
		b := c.askReset(login) // the same answers, checked inside
		st := b.Do("POST", app+"/auth/reset/status", body{}).Want(t, 200, "").Body
		if st["state"] != "otp_sent" || st["sentTo"] != nil {
			t.Fatal(login, st)
		}
		if login == nurse {
			continue
		}
		for range 4 {
			b.Do("POST", app+"/auth/reset/code", body{"code": "123456"}).Want(t, 401, "bad_code")
		}
		b.Do("POST", app+"/auth/reset/code", body{"code": "123456"}).Want(t, 410, "reset_failed")
		if st := b.Do("POST", app+"/auth/reset/status", body{}).Want(t, 200, "").Body; st["state"] != "failed" {
			t.Fatal(st)
		}
	}
	// The window runs out the same way.
	b := c.askReset("nobody.else")
	c.Ahead += 6 * time.Minute
	if st := b.Do("POST", app+"/auth/reset/status", body{}).Want(t, 200, "").Body; st["state"] != "expired" {
		t.Fatal(st)
	}
	b.Do("POST", app+"/auth/reset/code", body{"code": "123456"}).Want(t, 410, "reset_expired")
	// And a staff member on the admin path waits for HMS support like anyone unknown; nothing reaches the console.
	a := c.Hospital(c.slug)
	if r := a.Do("POST", app+"/auth/reset/request", body{"login": nurse, "as": "admin"}).Want(t, 200, ""); r.Body["state"] != "pending" {
		t.Fatal(r.Raw)
	}
	if n := c.audited("reset.requested"); n != 0 {
		t.Fatal(n)
	}
	a.Do("POST", app+"/auth/reset/request", body{"login": nurse}).Want(t, 422, "invalid_input")
	a.Do("POST", app+"/auth/reset/request", body{"login": "x y", "as": "staff"}).Want(t, 422, "invalid_input")
}

func TestPasswordExpires(t *testing.T) {
	c := newCrew(t)
	_, id := c.hire("nurse", c.main)
	user := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "").Body["username"].(string)
	old := func(days int) {
		if _, err := c.Deps.DB.Exec(ctx, "UPDATE users SET password_changed_at = now() - make_interval(days => $2) WHERE id = $1", id, days); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func() (*apitest.Browser, map[string]any) {
		b := c.Hospital(c.slug)
		r := b.Do("POST", app+"/auth/login", body{"login": user, "password": ownPassword}).Want(t, 200, "")
		return b, r.Body["me"].(map[string]any)["user"].(map[string]any)
	}
	old(89)
	if _, u := signIn(); u["mustChangePassword"] != false {
		t.Fatal(u)
	}
	old(91) // the default is 90 days
	b, u := signIn()
	if u["mustChangePassword"] != true || u["passwordExpired"] != true {
		t.Fatal(u)
	}
	b.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	b.Branch = c.main
	b.Do("GET", app+"/staff", nil).Want(t, 403, "password_change_required")
	b.Do("POST", app+"/auth/password", body{"password": ownPassword}).Want(t, 422, "invalid_input") // the same one again
	if r := b.Do("POST", app+"/auth/password", body{"password": newPassword}).Want(t, 200, ""); r.Body["signInAgain"] != false {
		t.Fatal(r.Raw) // their question stays, and they already passed any check
	}
	if u := b.Do("GET", app+"/auth/me", nil).Want(t, 200, "").Body["user"].(map[string]any); u["mustChangePassword"] != false {
		t.Fatal(u)
	}
	// A hospital may switch expiry off.
	sec := body{"idleMinutes": 30, "staffSecondCheck": false, "supportAccess": "approval", "passwordDays": 0}
	c.admin.Do("PUT", app+"/settings/security", sec).Want(t, 200, "")
	if _, err := c.Deps.DB.Exec(ctx, "UPDATE users SET password_changed_at = now() - interval '400 days' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	b = c.Hospital(c.slug)
	if r := b.Do("POST", app+"/auth/login", body{"login": user, "password": newPassword}).Want(t, 200, ""); r.Body["me"].(map[string]any)["user"].(map[string]any)["mustChangePassword"] != false {
		t.Fatal(r.Raw)
	}
	sec["passwordDays"] = 7
	c.admin.Do("PUT", app+"/settings/security", sec).Want(t, 422, "invalid_input")
}

func TestAdminAllowsSupportForStaff(t *testing.T) {
	c := newCrew(t)
	nurse, id := c.hire("nurse", c.main)
	path := app + "/staff/" + id + "/support-access"
	c.admin.Do("PUT", path, body{"allow": true, "hours": 0}).Want(t, 422, "invalid_input") // always time-limited
	c.admin.Do("PUT", path, body{"allow": true, "hours": 24}).Want(t, 204, "")
	one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "")
	if one.Body["support"] != true || one.Body["supportUntil"] == nil {
		t.Fatal(one.Raw)
	}
	if r := nurse.Do("GET", app+"/account/support-access", nil).Want(t, 200, ""); r.Body["allowed"] != true {
		t.Fatal(r.Raw) // the nurse sees it on their own page, and may turn it off there
	}
	c.admin.Do("PUT", path, body{"allow": false}).Want(t, 204, "")
	if one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, ""); one.Body["support"] != false {
		t.Fatal(one.Raw)
	}
	// Not for admins (their own choice), not by non-admins, not from another hospital.
	second, secondID := c.hire("admin", "")
	_ = second
	c.admin.Do("PUT", app+"/staff/"+secondID+"/support-access", body{"allow": true, "hours": 24}).Want(t, 403, "own_choice")
	lead := c.admin.Do("POST", app+"/roles", body{"name": "Login Desk"}).Want(t, 201, "").Body["id"].(string)
	c.admin.Do("PUT", app+"/roles/"+lead, body{"name": "Login Desk", "perms": []string{"credential:issue", "staff:read"}}).Want(t, 204, "")
	c.loadRoles()
	desk, _ := c.hire("Login Desk", "")
	desk.Do("PUT", path, body{"allow": true, "hours": 24}).Want(t, 403, "admin_only")
	other := crewIn(t, c.Server)
	other.admin.Do("PUT", path, body{"allow": true, "hours": 24}).Want(t, 404, "not_found")
	if n := c.audited("support_access.allowed"); n != 1 {
		t.Fatal(n)
	}
}

func TestLoginAndRoleRequests(t *testing.T) {
	c := newCrew(t)
	var adminEmail string
	if err := c.Deps.DB.QueryRow(ctx, "SELECT email FROM users WHERE tenant_id = $1 AND code = 'EMP-0001'", c.id).Scan(&adminEmail); err != nil {
		t.Fatal(err)
	}
	hr, _ := c.hire("hr_manager", "")
	hr.Do("POST", app+"/staff", c.person(body{"requestLogin": true, "login": body{"mode": "slip", "username": "both"}})).Want(t, 422, "invalid_input")
	id := hr.Do("POST", app+"/staff", c.person(body{"name": "Riya Kapoor", "requestLogin": true})).Want(t, 201, "").Body["id"].(string)
	one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "")
	if one.Body["loginRequested"] != true || one.Body["rolePending"] != true || one.Body["login"] != "none" {
		t.Fatal(one.Raw)
	}
	told := func() (out []string) {
		for _, m := range c.Mail.To(adminEmail) {
			if strings.HasPrefix(m.Subject, "Waiting for you") {
				out = append(out, m.Text)
			}
		}
		return out
	}
	waitMail := func(n int) {
		for range 100 {
			if len(told()) >= n {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("admin wasn't told (%d mails)", len(told()))
	}
	waitMail(1)
	if m := told(); !strings.Contains(m[0], "a role and a login") {
		t.Fatalf("%q", m[0])
	}
	hr.Do("POST", app+"/staff/"+id+"/login/request", nil).Want(t, 409, "has_login") // asked already
	// The admin gives both; the requests clear.
	c.admin.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "slip", "username": "riya.k"}}).Want(t, 200, "")
	c.admin.Do("PUT", app+"/staff/"+id+"/roles", body{"roles": []body{{"roleId": c.roles["nurse"], "branchId": c.main}}}).Want(t, 204, "")
	if one := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, ""); one.Body["loginRequested"] != false || one.Body["rolePending"] != false {
		t.Fatal(one.Raw)
	}
	// Asking later, for someone already listed.
	later := c.admin.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "").Body["id"].(string)
	hr.Do("POST", app+"/staff/"+later+"/login/request", nil).Want(t, 204, "")
	waitMail(2)
	if n := c.audited("login.requested"); n != 2 {
		t.Fatal(n)
	}
	// Someone who can't edit staff can't ask.
	nurse, _ := c.hire("nurse", "")
	nurse.Do("POST", app+"/staff/"+later+"/login/request", nil).Want(t, 403, "forbidden")
}

func TestUserLimitCountsLogins(t *testing.T) {
	s := apitest.New(t)
	// A plan of its own with room for one login: the admin's.
	name := "Tiny " + newSlug()
	_, err := s.Deps.DB.Exec(ctx, `WITH p AS (INSERT INTO plans (category, name, popular, sort) VALUES ('hospital', $1, false, 99) RETURNING id)
		INSERT INTO plan_versions (plan_id, version, price_month_paise, price_year_paise, max_branches, max_users, storage_gb, modules, published_at)
		SELECT p.id, 1, 100000, 1000000, 2, 1, 1, v.modules, now() FROM p, plan_versions v JOIN plans s ON s.id = v.plan_id WHERE s.name = 'Hospital Standard'`, name)
	if err != nil {
		t.Fatal(err)
	}
	c := crewOn(t, s, name)
	c.admin.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "") // no login: no seat taken
	id := c.admin.Do("POST", app+"/staff", c.person(nil)).Want(t, 201, "").Body["id"].(string)
	c.admin.Do("POST", app+"/staff/"+id+"/login", body{"login": body{"mode": "slip", "username": "one.more"}}).Want(t, 402, "limit_reached")
	c.admin.Do("POST", app+"/staff", c.person(body{"login": body{"mode": "slip", "username": "two.more"}})).Want(t, 402, "limit_reached")
}

func TestChangeOwnPassword(t *testing.T) {
	c := newCrew(t)
	b, id := c.hire("nurse", c.main)
	user := c.admin.Do("GET", app+"/staff/"+id, nil).Want(t, 200, "").Body["username"].(string)
	acct := b.Do("GET", app+"/account/me", nil).Want(t, 200, "")
	if acct.Body["passwordAgeDays"] != 0.0 || acct.Body["question"] != true || acct.Body["admin"] != false {
		t.Fatal(acct.Raw)
	}
	b.Do("POST", app+"/auth/password/change", body{"password": newPassword}).Want(t, 403, "reauth_required")
	b.Do("POST", app+"/auth/reauth", body{"password": ownPassword}).Want(t, 204, "")
	b.Do("POST", app+"/auth/password/change", body{"password": ownPassword}).Want(t, 422, "invalid_input")
	b.Do("POST", app+"/auth/password/change", body{"password": "short"}).Want(t, 422, "invalid_input")
	b.Do("POST", app+"/auth/password/change", body{"password": newPassword}).Want(t, 204, "")
	c.Hospital(c.slug).Do("POST", app+"/auth/login", body{"login": user, "password": newPassword}).Want(t, 200, "")
	if n := c.audited("password.changed"); n != 1 {
		t.Fatal(n)
	}
}

func TestOwnershipTransfer(t *testing.T) {
	c := newCrew(t)
	ownerID := c.idOf(c.admin)
	if _, err := c.Deps.DB.Exec(ctx, "UPDATE users SET owner = true WHERE id = $1", ownerID); err != nil {
		t.Fatal(err)
	}
	var ownerEmail string
	if err := c.Deps.DB.QueryRow(ctx, "SELECT email FROM users WHERE id = $1", ownerID).Scan(&ownerEmail); err != nil {
		t.Fatal(err)
	}
	second, secondID := c.hire("admin", "")
	second.Do("POST", app+"/auth/terms", body{"version": hospitalauth.TermsVersion}).Want(t, 204, "")
	if _, err := c.Deps.DB.Exec(ctx, "UPDATE users SET email = 'ravi@sun.com' WHERE id = $1", secondID); err != nil {
		t.Fatal(err)
	}
	nurse, nurseID := c.hire("nurse", c.main)
	if acct := c.admin.Do("GET", app+"/account/me", nil).Want(t, 200, ""); acct.Body["owner"] != true || acct.Body["ownerName"] == "" {
		t.Fatal(acct.Raw)
	}
	// The owner can't be shut out by another admin.
	second.Do("POST", app+"/staff/"+ownerID+"/deactivate", nil).Want(t, 409, "owner")
	second.Do("POST", app+"/staff/"+ownerID+"/login/disable", nil).Want(t, 409, "owner")
	second.Do("POST", app+"/staff/"+ownerID+"/login", body{"login": body{"mode": "slip", "username": "taken.over"}}).Want(t, 409, "owner")
	second.Do("PUT", app+"/staff/"+ownerID+"/roles", body{"roles": []body{}}).Want(t, 409, "owner")
	// Only the owner starts it, after the password again, only to another active admin.
	second.Do("POST", app+"/account/owner/transfer", body{"to": ownerID}).Want(t, 403, "reauth_required")
	second.Do("POST", app+"/auth/reauth", body{"password": ownPassword}).Want(t, 204, "")
	second.Do("POST", app+"/account/owner/transfer", body{"to": ownerID}).Want(t, 403, "not_owner")
	c.admin.Do("POST", app+"/account/owner/transfer", body{"to": nurseID}).Want(t, 409, "not_admin")
	c.admin.Do("POST", app+"/account/owner/transfer", body{"to": ownerID}).Want(t, 422, "invalid_input")
	c.admin.Do("POST", app+"/account/owner/transfer", body{"to": "x"}).Want(t, 422, "invalid_input")
	_ = nurse
	r := c.admin.Do("POST", app+"/account/owner/transfer", body{"to": secondID}).Want(t, 200, "")
	if r.Body["to"] == nil {
		t.Fatal(r.Raw)
	}
	codeFor := func(email string) string {
		m := c.Mail.To(email)
		return codeIn(m[len(m)-1].Text)
	}
	mine, theirs := codeFor(ownerEmail), codeFor("ravi@sun.com")
	if mine == "" || theirs == "" {
		t.Fatal("codes not sent")
	}
	confirm := app + "/account/owner/transfer/confirm"
	// Both codes, each in its place: swapped or one alone does nothing.
	c.admin.Do("POST", confirm, body{"mine": theirs, "theirs": mine}).Want(t, 401, "bad_code")
	c.admin.Do("POST", confirm, body{"mine": mine, "theirs": wrongCode(theirs)}).Want(t, 401, "bad_code")
	c.admin.Do("POST", confirm, body{"mine": "12", "theirs": theirs}).Want(t, 422, "invalid_input")
	second.Do("POST", confirm, body{"mine": mine, "theirs": theirs}).Want(t, 403, "not_owner")
	if got := c.admin.Do("POST", confirm, body{"mine": mine, "theirs": theirs}).Want(t, 200, ""); got.Body["owner"] == nil {
		t.Fatal(got.Raw)
	}
	if a := second.Do("GET", app+"/account/me", nil).Want(t, 200, ""); a.Body["owner"] != true {
		t.Fatal(a.Raw)
	}
	c.admin.Do("POST", confirm, body{"mine": mine, "theirs": theirs}).Want(t, 403, "not_owner") // used up, and no longer theirs
	// The old owner is an ordinary admin now; the new one is protected.
	c.admin.Do("POST", app+"/staff/"+secondID+"/deactivate", nil).Want(t, 409, "owner")
	if n := c.audited("owner.transferred"); n != 1 {
		t.Fatal(n)
	}
	// Five wrong tries end a transfer.
	second.Do("POST", app+"/account/owner/transfer", body{"to": ownerID}).Want(t, 200, "")
	for range 4 {
		second.Do("POST", confirm, body{"mine": "000000", "theirs": "000000"}).Want(t, 401, "bad_code")
	}
	second.Do("POST", confirm, body{"mine": "000000", "theirs": "000000"}).Want(t, 410, "transfer_failed")
	second.Do("POST", confirm, body{"mine": "000000", "theirs": "000000"}).Want(t, 410, "transfer_gone")
	// And the window closes after 10 minutes.
	second.Do("POST", app+"/account/owner/transfer", body{"to": ownerID}).Want(t, 200, "")
	c.Ahead += 11 * time.Minute
	second.Do("POST", app+"/auth/reauth", body{"password": ownPassword}).Want(t, 204, "")
	second.Do("POST", confirm, body{"mine": "000000", "theirs": "000000"}).Want(t, 410, "transfer_gone")
}

func TestFirstAdminOwnsTheHospital(t *testing.T) {
	w := ready(t)
	var owner bool
	if err := w.Deps.DB.QueryRow(ctx, "SELECT owner FROM users WHERE id = $1", w.user).Scan(&owner); err != nil || !owner {
		t.Fatal(owner, err)
	}
	// A second admin doesn't take it.
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO users (tenant_id, name, email, status) VALUES ($1, 'Ravi', 'ravi@sun.com', 'invited')", w.id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE users SET owner = true WHERE tenant_id = $1 AND email = 'ravi@sun.com'", w.id); err == nil {
		t.Fatal("two owners allowed") // the database refuses a second one
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM users WHERE tenant_id = $1 AND owner", w.id).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
