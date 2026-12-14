package doctors_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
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
	t           *testing.T
	id, slug    string
	main, north string
	admin       *apitest.Browser
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return worldOn(t, apitest.New(t), "Hospital Standard")
}

func worldOn(t *testing.T, s *apitest.Server, plan string) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "d" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = $1", plan).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	for name, at := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(at); err != nil {
			t.Fatal(err)
		}
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	return w
}

// doctor adds an employee with job type doctor at branch, without a login.
func (w *world) doctor(name, branch string) string {
	w.t.Helper()
	r := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": branch, "login": body{"mode": "none"}}).Want(w.t, 201, "")
	return r.Body["id"].(string)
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

var arjun = body{"specialty": "Cardiology", "regNo": "wbmc 12345", "council": "West Bengal Medical Council", "qualification": "MBBS, MD",
	"feePaise": 80000, "followupPaise": 40000, "followupDays": 7, "room": "OPD 4"}

// monFri is Mon–Fri 10:00–14:00, 15-minute slots.
func monFri(from, to string, slot int) body {
	var s []body
	for d := range 5 {
		s = append(s, body{"weekday": d, "starts": from, "ends": to, "slotMinutes": slot})
	}
	return body{"sessions": s}
}

func today() time.Time {
	n := time.Now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// next is the first weekday wd (0 = Monday) at least 2 days ahead.
func next(wd int) time.Time {
	d := today().AddDate(0, 0, 2)
	for (int(d.Weekday())+6)%7 != wd {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func day(t time.Time) string { return t.Format(time.DateOnly) }

func slots(t *testing.T, b *apitest.Browser, doctor string, on time.Time, branch string) []map[string]any {
	t.Helper()
	q := app + "/doctors/" + doctor + "/slots?date=" + day(on)
	if branch != "" {
		q += "&branch=" + branch
	}
	var out []map[string]any
	for _, x := range b.Do("GET", q, nil).Want(t, 200, "").Body["slots"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// The client demo: Mon–Fri 10–14, 15-min slots; leave on Wednesday empties it; a holiday closes it for everyone.
func TestDoctorJourney(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Arjun Rao", w.main)
	other := w.doctor("Dr. Meera Iyer", w.main)
	w.doctor("Dr. Later", w.north)

	list := w.admin.Do("GET", app+"/doctors", nil).Want(t, 200, "")
	if n := len(list.Body["doctors"].([]any)); n != 3 {
		t.Fatalf("%d doctors: %s", n, list.Raw)
	}
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "14:00", 15)).Want(t, 409, "no_profile")
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 201, "")
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 200, "") // same again: saved once
	if w.audited("doctors.profile_saved") != 1 {
		t.Error("profile audit")
	}
	r := w.admin.Do("GET", app+"/doctors/"+id, nil).Want(t, 200, "")
	p := r.Body["doctor"].(map[string]any)["profile"].(map[string]any)
	if p["regNo"] != "WBMC12345" || p["feePaise"] != 80000.0 || p["followupDays"] != 7.0 || p["room"] != "OPD 4" || p["specialty"] != "Cardiology" {
		t.Fatal(r.Raw)
	}

	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "14:00", 15)).Want(t, 200, "")
	wed := next(2)
	if n := len(slots(t, w.admin, id, wed, "")); n != 16 {
		t.Fatalf("Wednesday: %d slots", n)
	}
	if s := slots(t, w.admin, id, wed, ""); s[0]["start"] != "10:00" || s[15]["end"] != "14:00" || s[0]["branchId"] != w.main {
		t.Fatal(s)
	}
	if n := len(slots(t, w.admin, id, next(5), "")); n != 0 {
		t.Fatalf("Saturday: %d", n)
	}

	lv := w.admin.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed), "to": day(wed), "reason": "Conference"}).Want(t, 201, "")
	if n := len(slots(t, w.admin, id, wed, "")); n != 0 {
		t.Fatalf("leave left %d slots", n)
	}
	if n := len(slots(t, w.admin, id, wed.AddDate(0, 0, 1), "")); n != 16 {
		t.Fatalf("Thursday after leave: %d", n)
	}
	w.admin.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed.AddDate(0, 0, -1)), "to": day(wed)}).Want(t, 409, "leave_overlap")
	w.admin.Do("DELETE", app+"/doctors/"+id+"/leaves/"+lv.Body["id"].(string), nil).Want(t, 204, "")
	if n := len(slots(t, w.admin, id, wed, "")); n != 16 {
		t.Fatalf("leave removed: %d", n)
	}

	// A holiday in Settings closes the branch for every doctor.
	w.admin.Do("PUT", app+"/doctors/"+other+"/profile", body{"specialty": "Pediatrics", "regNo": "WBMC-9", "feePaise": 50000, "followupPaise": 0, "followupDays": 0}).Want(t, 201, "")
	w.admin.Do("PUT", app+"/doctors/"+other+"/schedule/"+w.main, monFri("09:00", "12:00", 20)).Want(t, 200, "")
	w.admin.Do("POST", app+"/settings/hours/"+w.main+"/holidays", body{"name": "Durga Puja", "day": day(wed)}).Want(t, 201, "")
	if a, b := len(slots(t, w.admin, id, wed, "")), len(slots(t, w.admin, other, wed, "")); a != 0 || b != 0 {
		t.Fatalf("holiday left %d and %d slots", a, b)
	}

	// One-day change: Thursday at 16:00–17:00 only.
	thu := wed.AddDate(0, 0, 1)
	exc := w.admin.Do("POST", app+"/doctors/"+id+"/exceptions", body{"branchId": w.main, "day": day(thu), "kind": "hours", "starts": "16:00", "ends": "17:00", "slotMinutes": 30}).Want(t, 201, "")
	if s := slots(t, w.admin, id, thu, ""); len(s) != 2 || s[0]["start"] != "16:00" {
		t.Fatal(s)
	}
	w.admin.Do("POST", app+"/doctors/"+id+"/exceptions", body{"branchId": w.main, "day": day(thu), "kind": "off"}).Want(t, 409, "exception_exists")
	w.admin.Do("DELETE", app+"/doctors/"+id+"/exceptions/"+exc.Body["id"].(string), nil).Want(t, 204, "")
	if n := len(slots(t, w.admin, id, thu, "")); n != 16 {
		t.Fatalf("exception removed: %d", n)
	}

	// Checklist step ticks once a doctor has hours.
	done := false
	for _, x := range w.admin.Do("GET", app+"/setup", nil).Want(t, 200, "").Body["steps"].([]any) {
		if m := x.(map[string]any); m["key"] == "doctors" {
			done = m["done"].(bool)
		}
	}
	if !done {
		t.Error("checklist step not done")
	}
	for _, a := range []string{"doctors.schedule_saved", "doctors.leave_added", "doctors.leave_removed", "doctors.exception_added", "doctors.exception_removed"} {
		if w.audited(a) == 0 {
			t.Errorf("%s not audited", a)
		}
	}
}

// Done when: a doctor working at two branches gets slots per branch with no overlap.
func TestTwoBranches(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Two Places", w.main)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 201, "")
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("09:00", "13:00", 15)).Want(t, 200, "")
	clash := w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, monFri("12:30", "16:00", 20)).Want(t, 409, "overlap")
	if !strings.Contains(clash.Body["error"].(map[string]any)["message"].(string), "09:00–13:00") {
		t.Error(clash.Raw)
	}
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, monFri("13:00", "16:00", 20)).Want(t, 200, "")
	wed := next(2)
	all := slots(t, w.admin, id, wed, "")
	per := map[string]int{}
	for i, s := range all {
		per[s["branchId"].(string)]++
		if i > 0 && s["start"].(string) < all[i-1]["end"].(string) {
			t.Fatalf("overlap %v %v", all[i-1], s)
		}
	}
	if per[w.main] != 16 || per[w.north] != 9 {
		t.Fatal(per)
	}
	if n := len(slots(t, w.admin, id, wed, w.north)); n != 9 {
		t.Fatalf("north only: %d", n)
	}
	// A one-day change at North may not run into Main's hours either.
	w.admin.Do("POST", app+"/doctors/"+id+"/exceptions", body{"branchId": w.north, "day": day(wed), "kind": "hours", "starts": "11:00", "ends": "14:00", "slotMinutes": 15}).Want(t, 409, "overlap")
	// Leave covers both branches.
	w.admin.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed), "to": day(wed)}).Want(t, 201, "")
	if n := len(slots(t, w.admin, id, wed, "")); n != 0 {
		t.Fatalf("leave: %d", n)
	}
	// Clearing North's week.
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, body{"sessions": []body{}}).Want(t, 200, "")
	if n := len(slots(t, w.admin, id, wed.AddDate(0, 0, 1), w.north)); n != 0 {
		t.Fatalf("cleared: %d", n)
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Input", w.main)
	path := app + "/doctors/" + id
	for field, v := range map[string]any{"specialty": "Astrology", "regNo": "AB", "council": strings.Repeat("x", 81), "qualification": "a\u0007b",
		"feePaise": -1, "followupPaise": 10000001, "followupDays": 91, "room": strings.Repeat("r", 41)} {
		b := body{}
		for k, x := range arjun {
			b[k] = x
		}
		b[field] = v
		if r := w.admin.Do("PUT", path+"/profile", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %d %s", field, r.Code, r.Raw)
		}
	}
	w.admin.Do("PUT", path+"/profile", body{"specialty": "ENT", "regNo": "WB-1", "feePaise": 100, "followupPaise": 200, "followupDays": 5}).Want(t, 422, "invalid_input")
	w.admin.Do("PUT", path+"/profile", `{"specialty":`).Want(t, 400, "bad_json")
	w.admin.Do("PUT", path+"/profile", body{"specialty": "ENT", "extra": 1}).Want(t, 422, "invalid_input")
	w.admin.Do("PUT", path+"/profile", body{"specialty": "ENT", "regNo": strings.Repeat("A", 2<<20)}).Want(t, 413, "too_large")
	w.admin.Do("PUT", path+"/profile", body{"specialty": "ENT", "regNo": "WB-1", "feePaise": "800"}).Want(t, 422, "invalid_input")
	var n int
	_ = w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM doctor_profiles WHERE tenant_id = $1", w.id).Scan(&n)
	if n != 0 {
		t.Fatal("bad input saved")
	}

	w.admin.Do("PUT", path+"/profile", arjun).Want(t, 201, "")
	twin := w.doctor("Dr. Twin", w.main)
	w.admin.Do("PUT", app+"/doctors/"+twin+"/profile", arjun).Want(t, 409, "reg_taken")
	if r := w.admin.Do("PUT", app+"/doctors/"+uuid.NewString()+"/profile", arjun); r.Code != 404 {
		t.Error(r.Raw)
	}
	nurse := w.admin.Do("POST", app+"/staff", body{"jobType": "nurse", "name": "Nurse Joy", "phone": fmt.Sprintf("97%08d", phones.Add(1)), "branchId": w.main, "login": body{"mode": "none"}}).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+nurse+"/profile", arjun).Want(t, 404, "not_found")

	sched := path + "/schedule/" + w.main
	for _, c := range []struct {
		s     body
		field string
	}{
		{body{"weekday": 7, "starts": "10:00", "ends": "11:00", "slotMinutes": 15}, "sessions.0.weekday"},
		{body{"weekday": 0, "starts": "10", "ends": "11:00", "slotMinutes": 15}, "sessions.0.starts"},
		{body{"weekday": 0, "starts": "10:00", "ends": "24:00", "slotMinutes": 15}, "sessions.0.ends"},
		{body{"weekday": 0, "starts": "11:00", "ends": "10:00", "slotMinutes": 15}, "sessions.0.ends"},
		{body{"weekday": 0, "starts": "10:00", "ends": "10:10", "slotMinutes": 15}, "sessions.0.ends"},
		{body{"weekday": 0, "starts": "10:00", "ends": "11:00", "slotMinutes": 7}, "sessions.0.slotMinutes"},
		{body{"weekday": 0, "starts": "10:00", "ends": "11:00", "slotMinutes": 15, "maxPatients": 0}, "sessions.0.maxPatients"},
	} {
		if r := w.admin.Do("PUT", sched, body{"sessions": []body{c.s}}); r.Code != 422 || r.Field(c.field) == "" {
			t.Errorf("%v: %d %s", c.s, r.Code, r.Raw)
		}
	}
	w.admin.Do("PUT", sched, body{}).Want(t, 422, "invalid_input")
	w.admin.Do("PUT", sched, body{"sessions": []body{{"weekday": 0, "starts": "09:00", "ends": "12:00", "slotMinutes": 15}, {"weekday": 0, "starts": "11:00", "ends": "13:00", "slotMinutes": 15}}}).Want(t, 409, "overlap")
	w.admin.Do("PUT", path+"/schedule/"+uuid.NewString(), monFri("10:00", "11:00", 15)).Want(t, 404, "not_found")

	wed := next(2)
	for _, c := range []struct {
		b     body
		field string
	}{
		{body{"from": day(today().AddDate(0, 0, -1)), "to": day(wed)}, "from"},
		{body{"from": day(wed), "to": day(wed.AddDate(-0, 0, -1))}, "to"},
		{body{"from": "15-01-2027", "to": day(wed)}, "from"},
		{body{"from": day(wed), "to": day(today().AddDate(2, 0, 0))}, "to"},
		{body{"from": day(wed), "to": day(wed), "reason": strings.Repeat("r", 201)}, "reason"},
	} {
		if r := w.admin.Do("POST", path+"/leaves", c.b); r.Code != 422 || r.Field(c.field) == "" {
			t.Errorf("leave %v: %d %s", c.b, r.Code, r.Raw)
		}
	}
	for _, c := range []struct {
		b     body
		field string
	}{
		{body{"branchId": w.main, "day": day(wed), "kind": "maybe"}, "kind"},
		{body{"branchId": w.main, "day": day(wed), "kind": "off", "starts": "10:00"}, "kind"},
		{body{"branchId": w.main, "day": day(wed), "kind": "hours", "starts": "10:00", "ends": "09:00", "slotMinutes": 15}, "ends"},
		{body{"branchId": "x", "day": day(wed), "kind": "off"}, "branchId"},
		{body{"branchId": w.main, "day": day(today().AddDate(0, 0, -1)), "kind": "off"}, "day"},
	} {
		if r := w.admin.Do("POST", path+"/exceptions", c.b); r.Code != 422 || r.Field(c.field) == "" {
			t.Errorf("exception %v: %d %s", c.b, r.Code, r.Raw)
		}
	}
	w.admin.Do("POST", path+"/exceptions", body{"branchId": uuid.NewString(), "day": day(wed), "kind": "off"}).Want(t, 404, "not_found")
	if r := w.admin.Do("GET", path+"/slots?date=tomorrow", nil); r.Code != 422 || r.Field("date") == "" {
		t.Error(r.Raw)
	}
}

func TestDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Twice", w.main)
	path := app + "/doctors/" + id
	w.admin.Do("PUT", path+"/profile", arjun).Want(t, 201, "")
	wed := next(2)
	run := func(method, p string, b body) []int {
		var wg sync.WaitGroup
		codes := make([]int, 4)
		for i := range codes {
			wg.Go(func() { codes[i] = w.admin.Do(method, p, b).Code })
		}
		wg.Wait()
		slices.Sort(codes)
		return codes
	}
	if c := run("POST", path+"/leaves", body{"from": day(wed), "to": day(wed)}); !slices.Equal(c, []int{201, 409, 409, 409}) {
		t.Fatal("leave", c)
	}
	if c := run("POST", path+"/exceptions", body{"branchId": w.main, "day": day(wed), "kind": "off"}); !slices.Equal(c, []int{201, 409, 409, 409}) {
		t.Fatal("exception", c)
	}
	if c := run("PUT", path+"/schedule/"+w.main, monFri("10:00", "14:00", 15)); !slices.Equal(c, []int{200, 200, 200, 200}) {
		t.Fatal("schedule", c)
	}
	var n int
	_ = w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM doctor_schedules WHERE tenant_id = $1", w.id).Scan(&n)
	if n != 5 {
		t.Fatalf("%d sessions saved", n)
	}
}

// Every route against people with and without the right permission, and branch limits.
func TestRoles(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Main", w.main)
	northDoc := w.doctor("Dr. North", w.north)
	for _, d := range []string{id, northDoc} {
		reg := "REG-" + d[:6]
		w.admin.Do("PUT", app+"/doctors/"+d+"/profile", body{"specialty": "ENT", "regNo": reg, "feePaise": 50000, "followupPaise": 0, "followupDays": 0}).Want(t, 201, "")
	}
	wed := next(2)
	nobody := w.as("", "patient:read")
	reader := w.as(w.main, "doctor:read")
	editor := w.as(w.main, "doctor:read", "doctor:update")
	planner := w.as(w.main, "doctor:read", "schedule:manage")
	northPlanner := w.as(w.north, "doctor:read", "schedule:manage")

	for _, r := range []struct {
		method, path string
		b            body
	}{
		{"GET", "/doctors", nil}, {"GET", "/doctors/" + id, nil}, {"GET", "/doctors/" + id + "/slots?date=" + day(wed), nil},
		{"PUT", "/doctors/" + id + "/profile", arjun}, {"PUT", "/doctors/" + id + "/schedule/" + w.main, monFri("10:00", "11:00", 15)},
		{"POST", "/doctors/" + id + "/leaves", body{"from": day(wed), "to": day(wed)}},
		{"POST", "/doctors/" + id + "/exceptions", body{"branchId": w.main, "day": day(wed), "kind": "off"}},
	} {
		nobody.Do(r.method, app+r.path, r.b).Want(t, 403, "forbidden")
	}
	reader.Do("GET", app+"/doctors/"+id, nil).Want(t, 200, "")
	reader.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 403, "forbidden")
	reader.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "11:00", 15)).Want(t, 403, "forbidden")
	editor.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "ENT", "regNo": "REG-" + id[:6], "feePaise": 60000, "followupPaise": 0, "followupDays": 0}).Want(t, 200, "")
	editor.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "11:00", 15)).Want(t, 403, "forbidden")
	planner.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "11:00", 15)).Want(t, 200, "")
	planner.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 403, "forbidden")
	planner.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed), "to": day(wed)}).Want(t, 201, "")

	// Main's people don't see North's doctor, and can't set North's hours.
	ids := func(b *apitest.Browser) (out []string) {
		for _, x := range b.Do("GET", app+"/doctors", nil).Want(t, 200, "").Body["doctors"].([]any) {
			out = append(out, x.(map[string]any)["id"].(string))
		}
		return out
	}
	if got := ids(reader); !slices.Equal(got, []string{id}) {
		t.Fatalf("main reader sees %v", got)
	}
	reader.Do("GET", app+"/doctors/"+northDoc, nil).Want(t, 404, "not_found")
	planner.Do("PUT", app+"/doctors/"+northDoc+"/schedule/"+w.north, monFri("10:00", "11:00", 15)).Want(t, 404, "not_found")
	planner.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, monFri("15:00", "16:00", 15)).Want(t, 404, "not_found")

	// North's planner may give Main's doctor hours at North; then that doctor is seen from North,
	// but leave stays with the home branch.
	northPlanner.Do("GET", app+"/doctors/"+id, nil).Want(t, 404, "not_found")
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, monFri("15:00", "16:00", 15)).Want(t, 200, "")
	northPlanner.Do("GET", app+"/doctors/"+id, nil).Want(t, 200, "")
	northPlanner.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.north, monFri("15:00", "17:00", 15)).Want(t, 200, "")
	northPlanner.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed.AddDate(0, 0, 7)), "to": day(wed.AddDate(0, 0, 7))}).Want(t, 404, "not_found")
	if got := ids(northPlanner); len(got) != 2 {
		t.Fatalf("north sees %v", got)
	}

}

// Another hospital can't see or touch this one's doctors.
func TestIsolation(t *testing.T) {
	w := newWorld(t)
	id := w.doctor("Dr. Sun", w.main)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 201, "")
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "14:00", 15)).Want(t, 200, "")
	wed := next(2)
	lv := w.admin.Do("POST", app+"/doctors/"+id+"/leaves", body{"from": day(wed), "to": day(wed)}).Want(t, 201, "").Body["id"].(string)

	moon := worldOn(t, w.Server, "Hospital Standard")
	moonDoc := moon.doctor("Dr. Moon", moon.main)
	if n := len(moon.admin.Do("GET", app+"/doctors", nil).Want(t, 200, "").Body["doctors"].([]any)); n != 1 {
		t.Fatalf("moon sees %d doctors", n)
	}
	moon.admin.Do("GET", app+"/doctors/"+id, nil).Want(t, 404, "not_found")
	moon.admin.Do("GET", app+"/doctors/"+id+"/slots?date="+day(wed), nil).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/doctors/"+id+"/profile", arjun).Want(t, 404, "not_found")
	moon.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, monFri("10:00", "11:00", 15)).Want(t, 404, "not_found")
	moon.admin.Do("DELETE", app+"/doctors/"+id+"/leaves/"+lv, nil).Want(t, 404, "not_found")
	// Moon's own doctor with Sun's branch or Sun's leave id.
	moon.admin.Do("PUT", app+"/doctors/"+moonDoc+"/profile", body{"specialty": "ENT", "regNo": "WBMC12345", "feePaise": 1, "followupPaise": 0, "followupDays": 0}).Want(t, 201, "")
	moon.admin.Do("PUT", app+"/doctors/"+moonDoc+"/schedule/"+w.main, monFri("10:00", "11:00", 15)).Want(t, 404, "not_found")
	moon.admin.Do("POST", app+"/doctors/"+moonDoc+"/exceptions", body{"branchId": w.main, "day": day(wed), "kind": "off"}).Want(t, 404, "not_found")
	moon.admin.Do("DELETE", app+"/doctors/"+moonDoc+"/leaves/"+lv, nil).Want(t, 404, "not_found")
	if n := len(slots(t, w.admin, id, wed.AddDate(0, 0, 1), "")); n != 16 {
		t.Fatalf("sun's schedule changed: %d", n)
	}
	var leaves int
	_ = w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM doctor_leaves WHERE tenant_id = $1", w.id).Scan(&leaves)
	if leaves != 1 {
		t.Fatal("sun's leave changed")
	}
}
