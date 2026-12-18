package hr_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/apitest"
	"hms/internal/hr"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
)

type body = apitest.Body

var ctx = context.Background()

// world: Hospital Pro with Main and North. Monday 15 June 2026, 8 am. Bablu and Mita are nurses at
// Main, Neha is HR there; the admin is everywhere.
type world struct {
	*apitest.Server
	t                         *testing.T
	id, slug, main, north     string
	admin, neha, bablu, mita  *apitest.Browser
	now                       time.Time
	morning, evening, general string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return worldIn(t, apitest.New(t))
}

func worldIn(t *testing.T, s *apitest.Server) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "h" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	for name, to := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(to); err != nil {
			t.Fatal(err)
		}
	}
	w.at("2026-06-15 08:00")
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.neha = w.person("Neha", "hr", w.main, "attendance:read", "attendance:record", "attendance:approve", "leave:approve", "shift:manage")
	w.bablu = w.person("Bablu", "nurse", w.main)
	w.mita = w.person("Mita", "nurse", w.main)
	for _, x := range w.admin.Do("GET", app+"/roster", nil).Want(t, 200, "").Body["shifts"].([]any) {
		m := x.(map[string]any)
		if to := map[string]*string{"M": &w.morning, "E": &w.evening, "G": &w.general}[m["code"].(string)]; to != nil {
			*to = m["id"].(string)
		}
	}
	return w
}

// at sets the clock, in India.
func (w *world) at(when string) {
	w.t.Helper()
	now, err := time.ParseInLocation("2006-01-02 15:04", when, time.FixedZone("IST", 19800))
	if err != nil {
		w.t.Fatal(err)
	}
	w.now = now
	w.HR.Now = func() time.Time { return now }
}

func (w *world) person(name, job, branch string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	exec := func(sql string, args ...any) {
		if _, err := w.Deps.DB.Exec(ctx, sql, args...); err != nil {
			w.t.Fatal(err)
		}
	}
	exec("UPDATE users SET name = $3, job_type = $4, branch_id = $5, phone = '+919830011111' WHERE tenant_id = $1 AND id = $2", w.id, b.UserID, name, job, branch)
	role := uuid.New()
	exec("INSERT INTO roles (tenant_id, id, name) VALUES ($1, $2, $3)", w.id, role, name+role.String()[:8])
	for _, p := range perms {
		exec("INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3)", w.id, role, p)
	}
	exec("INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, branch)
	b.Branch = branch
	return b
}

func list(r apitest.Reply, key string) []map[string]any {
	out := []map[string]any{}
	for _, x := range r.Body[key].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func (w *world) punch(b *apitest.Browser, action string) apitest.Reply {
	w.t.Helper()
	return b.Do("POST", app+"/me/attendance", body{"action": action})
}

// row is someone's line in HR's register.
func (w *world) row(day string, b *apitest.Browser) map[string]any {
	w.t.Helper()
	for _, x := range list(w.admin.Do("GET", app+"/attendance?day="+day, nil).Want(w.t, 200, ""), "rows") {
		if x["userId"] == b.UserID.String() {
			return x
		}
	}
	w.t.Fatal("not in the register")
	return nil
}

func (w *world) leaveType(name string) string {
	w.t.Helper()
	for _, x := range list(w.admin.Do("GET", app+"/leave/types", nil).Want(w.t, 200, ""), "types") {
		if x["name"] == name {
			return x["id"].(string)
		}
	}
	w.t.Fatal("no leave type " + name)
	return ""
}

func (w *world) leave(kind, from, to string) body {
	return body{"key": uuid.NewString(), "typeId": w.leaveType(kind), "from": from, "to": to, "half": false, "reason": "Family function"}
}

func (w *world) balance(b *apitest.Browser, kind string) map[string]any {
	w.t.Helper()
	for _, x := range list(b.Do("GET", app+"/me/leave", nil).Want(w.t, 200, ""), "balances") {
		if x["name"] == kind {
			return x
		}
	}
	w.t.Fatal("no balance " + kind)
	return nil
}

func (w *world) plan(b *apitest.Browser, day, plan string) {
	w.t.Helper()
	w.neha.Do("PUT", app+"/roster/cell", body{"userId": b.UserID, "day": day, "plan": plan}).Want(w.t, 204, "")
}

func with(b body, kv ...any) body {
	out := body{}
	for k, v := range b {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func (w *world) lock(month string, on bool) {
	w.t.Helper()
	m, _ := time.Parse("2006-01", month)
	if err := w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
		if on {
			return hr.LockMonth(ctx, tx, m)
		}
		return hr.UnlockMonth(ctx, tx, m)
	}); err != nil {
		w.t.Fatal(err)
	}
}

// The client demo's first half: Bablu checks in on his phone, forgets once, and HR puts it right.
func TestAttendance(t *testing.T) {
	w := newWorld(t)
	w.punch(w.bablu, "out").Want(t, 409, "not_checked_in")
	w.at("2026-06-15 09:20")
	w.punch(w.bablu, "in").Want(t, 204, "")
	w.punch(w.bablu, "in").Want(t, 204, "") // a double click stays one check-in
	if r := w.row("2026-06-15", w.bablu); r["status"] != "late" || r["in"] != "09:20" || r["source"] != "app" {
		t.Fatal(r)
	}
	if r := w.row("2026-06-15", w.mita); r["status"] != "waiting" {
		t.Fatal(r)
	}
	w.at("2026-06-15 17:05")
	w.punch(w.bablu, "out").Want(t, 204, "")
	w.at("2026-06-15 17:30")
	w.punch(w.bablu, "out").Want(t, 204, "")
	w.punch(w.bablu, "in").Want(t, 409, "already_marked")
	if r := w.row("2026-06-15", w.bablu); r["out"] != "17:05" {
		t.Fatal(r)
	}

	// Next morning Mita is absent for Monday. She asks for a correction, HR approves it.
	w.at("2026-06-16 10:00")
	if r := w.row("2026-06-15", w.mita); r["status"] != "absent" {
		t.Fatal(r)
	}
	ask := body{"day": "2026-06-15", "in": "09:00", "out": "17:00", "reason": "Forgot to check in"}
	id := w.mita.Do("POST", app+"/me/corrections", ask).Want(t, 201, "").Body["id"].(string)
	w.mita.Do("POST", app+"/me/corrections", ask).Want(t, 409, "correction_waiting")
	if cs := list(w.neha.Do("GET", app+"/attendance/corrections", nil).Want(t, 200, ""), "corrections"); len(cs) != 1 || cs[0]["name"] != "Mita" || cs[0]["in"] != "09:00" {
		t.Fatal(cs)
	}
	w.mita.Do("POST", app+"/attendance/corrections/"+id+"/decide", body{"approve": true, "note": ""}).Want(t, 403, "forbidden")
	w.neha.Do("POST", app+"/attendance/corrections/"+id+"/decide", body{"approve": true, "note": ""}).Want(t, 204, "")
	w.neha.Do("POST", app+"/attendance/corrections/"+id+"/decide", body{"approve": false, "note": ""}).Want(t, 409, "already_decided")
	if r := w.row("2026-06-15", w.mita); r["status"] != "present" || r["corrected"] != true {
		t.Fatal(r)
	}
	// A rejected one changes nothing; a cancelled one can be asked again.
	id = w.bablu.Do("POST", app+"/me/corrections", body{"day": "2026-06-15", "in": "09:00", "out": "", "reason": "Was early"}).Want(t, 201, "").Body["id"].(string)
	w.mita.Do("POST", app+"/me/corrections/"+id+"/cancel", nil).Want(t, 404, "not_found")
	w.bablu.Do("POST", app+"/me/corrections/"+id+"/cancel", nil).Want(t, 204, "")
	id = w.bablu.Do("POST", app+"/me/corrections", body{"day": "2026-06-15", "in": "09:00", "out": "", "reason": "Was early"}).Want(t, 201, "").Body["id"].(string)
	w.neha.Do("POST", app+"/attendance/corrections/"+id+"/decide", body{"approve": false, "note": "Camera says 9:20"}).Want(t, 204, "")
	if r := w.row("2026-06-15", w.bablu); r["in"] != "09:20" {
		t.Fatal(r)
	}

	// The office checks in someone without a phone; doing it twice marks nobody twice.
	mark := body{"day": "2026-06-16", "in": "09:05", "people": []any{w.mita.UserID}}
	if n := w.neha.Do("POST", app+"/attendance/mark", mark).Want(t, 200, "").Body["marked"]; n != 1.0 {
		t.Fatal(n)
	}
	if n := w.neha.Do("POST", app+"/attendance/mark", mark).Want(t, 200, "").Body["marked"]; n != 0.0 {
		t.Fatal(n)
	}
	w.neha.Do("PUT", app+"/attendance/day", body{"userId": w.bablu.UserID, "day": "2026-06-15", "status": "half", "in": "", "out": "", "reason": "Left early"}).Want(t, 204, "")
	if r := w.row("2026-06-15", w.bablu); r["status"] != "half" || r["mark"] != "half" {
		t.Fatal(r)
	}
	// HR can't write its own day; the admin can.
	own := body{"userId": w.neha.UserID, "day": "2026-06-15", "status": "present", "in": "", "out": "", "reason": "I was here"}
	w.neha.Do("PUT", app+"/attendance/day", own).Want(t, 403, "own_request")
	w.admin.Do("PUT", app+"/attendance/day", own).Want(t, 204, "")

	csv := w.neha.Do("GET", app+"/attendance/export?month=2026-06", nil).Want(t, 200, "").Raw
	if !strings.Contains(csv, "Bablu") || !strings.HasPrefix(csv, "Code,Employee,1,2,") {
		t.Fatal(csv)
	}
	mine := w.mita.Do("GET", app+"/me/attendance?month=2026-06", nil).Want(t, 200, "").Body
	if ds := mine["days"].([]any); len(ds) != 30 || ds[14].(map[string]any)["status"] != "present" || mine["open"] != true {
		t.Fatal(mine)
	}
	var audits int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action LIKE 'attendance.%'", w.id).Scan(&audits); err != nil || audits < 8 {
		t.Fatal(audits, err)
	}
}

// A night shift is one day's record, from a late evening to the next morning.
func TestNightShift(t *testing.T) {
	w := newWorld(t)
	night := ""
	for _, x := range list(w.admin.Do("GET", app+"/roster", nil).Want(t, 200, ""), "shifts") {
		if x["code"] == "N" {
			night = x["id"].(string)
		}
	}
	w.plan(w.bablu, "2026-06-15", night)
	w.plan(w.mita, "2026-06-15", night)
	w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-15"}).Want(t, 200, "")
	w.at("2026-06-15 22:55")
	w.punch(w.bablu, "in").Want(t, 204, "")
	w.at("2026-06-16 00:30") // Mita is late, and it is already Tuesday
	w.punch(w.mita, "in").Want(t, 204, "")
	if r := w.row("2026-06-15", w.mita); r["status"] != "late" || r["in"] != "00:30" {
		t.Fatal(r)
	}
	w.at("2026-06-16 07:05")
	w.punch(w.bablu, "out").Want(t, 204, "")
	if r := w.row("2026-06-15", w.bablu); r["status"] != "present" || r["out"] != "07:05" {
		t.Fatal(r)
	}
	if r := w.row("2026-06-16", w.bablu); r["in"] != "" {
		t.Fatal("Tuesday got Monday's night", r)
	}
}

func TestLeave(t *testing.T) {
	w := newWorld(t)
	// Friday to Monday: the Sunday doesn't count.
	b := w.leave("Casual", "2026-06-19", "2026-06-22")
	made := w.bablu.Do("POST", app+"/me/leave", b).Want(t, 201, "").Body
	if made["days"] != 3.0 {
		t.Fatal(made)
	}
	if again := w.bablu.Do("POST", app+"/me/leave", b).Want(t, 200, "").Body; again["id"] != made["id"] {
		t.Fatal(again)
	}
	if got := w.neha.Bells(); !slices.Equal(got, []string{"leave_asked /leave"}) { // once: the resend rings nothing
		t.Fatal(got)
	}
	w.bablu.Do("POST", app+"/me/leave", w.leave("Sick", "2026-06-22", "2026-06-22")).Want(t, 409, "leave_overlap")
	if x := w.balance(w.bablu, "Casual"); x["total"] != 12.0 || x["waiting"] != 3.0 || x["left"] != 9.0 {
		t.Fatal(x)
	}
	path := app + "/leave/" + made["id"].(string)

	// Neha sees that he is on the roster and that another nurse is away.
	w.plan(w.bablu, "2026-06-20", w.morning)
	other := w.neha.Do("POST", app+"/leave", with(w.leave("Sick", "2026-06-20", "2026-06-20"), "userId", w.mita.UserID)).Want(t, 201, "").Body["id"].(string)
	w.neha.Do("POST", app+"/leave/"+other+"/decide", body{"approve": true, "note": ""}).Want(t, 200, "")
	for _, x := range list(w.neha.Do("GET", app+"/leave", nil).Want(t, 200, ""), "requests") {
		if x["id"] != made["id"] {
			continue
		}
		s, a := x["shifts"].([]any), x["away"].([]any)
		if len(s) != 1 || s[0].(map[string]any)["name"] != "Morning" || len(a) != 1 || a[0].(map[string]any)["name"] != "Mita" {
			t.Fatal(x)
		}
	}
	w.bablu.Do("POST", path+"/decide", body{"approve": true, "note": ""}).Want(t, 403, "forbidden")
	w.neha.Do("POST", path+"/decide", body{"approve": true, "note": "Enjoy"}).Want(t, 200, "")
	w.neha.Do("POST", path+"/decide", body{"approve": false, "note": ""}).Want(t, 409, "already_decided")
	if got := w.bablu.Bells(); !slices.Equal(got, []string{"leave_decided /me/leave"}) {
		t.Fatal(got)
	}
	if x := w.balance(w.bablu, "Casual"); x["taken"] != 3.0 || x["left"] != 9.0 {
		t.Fatal(x)
	}
	w.at("2026-06-19 09:00")
	if r := w.row("2026-06-19", w.bablu); r["status"] != "leave" || r["leave"] != "Casual" {
		t.Fatal(r)
	}
	w.punch(w.bablu, "in").Want(t, 409, "on_leave")
	w.bablu.Do("POST", app+"/me/leave/"+made["id"].(string)+"/cancel", nil).Want(t, 409, "leave_started")
	w.neha.Do("POST", path+"/cancel", body{"reason": "Came in after all"}).Want(t, 204, "")
	if x := w.balance(w.bablu, "Casual"); x["left"] != 12.0 {
		t.Fatal(x)
	}
	w.punch(w.bablu, "in").Want(t, 204, "")

	// Rejected, and cancelled by the person, both free the days.
	for _, end := range []func(string){
		func(id string) {
			w.neha.Do("POST", app+"/leave/"+id+"/decide", body{"approve": false, "note": "Too many away"}).Want(t, 200, "")
		},
		func(id string) { w.bablu.Do("POST", app+"/me/leave/"+id+"/cancel", nil).Want(t, 204, "") },
	} {
		end(w.bablu.Do("POST", app+"/me/leave", w.leave("Casual", "2026-07-01", "2026-07-01")).Want(t, 201, "").Body["id"].(string))
	}
	half := with(w.leave("Casual", "2026-07-01", "2026-07-01"), "half", true)
	if d := w.bablu.Do("POST", app+"/me/leave", half).Want(t, 201, "").Body["days"]; d != 0.5 {
		t.Fatal(d)
	}
}

func TestLeaveRules(t *testing.T) {
	w := newWorld(t)
	post := func(b body) apitest.Reply { return w.bablu.Do("POST", app+"/me/leave", b) }
	ok := w.leave("Casual", "2026-06-19", "2026-06-19")
	for name, x := range map[string]struct {
		b     body
		field string
	}{
		"no key":          {with(ok, "key", ""), "key"},
		"no type":         {with(ok, "typeId", uuid.Nil), "typeId"},
		"unknown type":    {with(ok, "typeId", uuid.NewString()), "typeId"},
		"bad date":        {with(ok, "from", "tomorrow"), "from"},
		"too far back":    {with(ok, "from", "2026-01-01"), "from"},
		"backwards":       {with(ok, "from", "2026-06-20"), "to"},
		"long half day":   {with(ok, "to", "2026-06-20", "half", true), "to"},
		"no reason":       {with(ok, "reason", " "), "reason"},
		"long reason":     {with(ok, "reason", strings.Repeat("x", 201)), "reason"},
		"only a Sunday":   {with(ok, "from", "2026-06-21", "to", "2026-06-21"), "from"},
		"four in a row":   {with(ok, "from", "2026-06-16", "to", "2026-06-19"), "to"},
		"too late to ask": {with(w.leave("Earned", "2026-06-18", "2026-06-18")), "from"},
		"more than left":  {w.leave("Sick", "2026-06-16", "2026-06-30"), "typeId"},
	} {
		if f := post(x.b).Want(t, 422, "invalid_input").Field(x.field); f == "" {
			t.Errorf("%s: no message on %s", name, x.field)
		}
	}
	post(with(ok, "userId", w.mita.UserID)).Want(t, 422, "invalid_input") // nobody applies for someone else here

	// Unpaid has no limit. Maternity counts every day.
	post(w.leave("Unpaid", "2026-08-03", "2026-09-05")).Want(t, 201, "")
	if d := w.mita.Do("POST", app+"/me/leave", w.leave("Maternity", "2026-07-01", "2026-12-29")).Want(t, 201, "").Body["days"]; d != 182.0 {
		t.Fatal(d)
	}

	// Two clicks at the same moment, with different keys: one request.
	var wg sync.WaitGroup
	for range 4 {
		b := w.leave("Casual", "2026-06-25", "2026-06-25")
		wg.Go(func() { post(b) })
	}
	wg.Wait()
	if x := w.balance(w.bablu, "Casual"); x["waiting"] != 1.0 {
		t.Fatal(x)
	}
}

// What is left of sick leave comes along into the next year, up to its limit; casual leave doesn't.
func TestBalances(t *testing.T) {
	w := newWorld(t)
	path := app + "/leave/balances/" + w.bablu.UserID.String()
	sick := w.leaveType("Sick")
	w.neha.Do("PUT", path, body{"typeId": sick, "days": 25, "reason": "From the old register"}).Want(t, 204, "")
	if x := w.balance(w.bablu, "Sick"); x["total"] != 37.0 || x["adjusted"] != 25.0 {
		t.Fatal(x)
	}
	for field, b := range map[string]body{"days": {"typeId": sick, "days": 1.3, "reason": "Because"}, "reason": {"typeId": sick, "days": 1, "reason": ""},
		"typeId": {"typeId": w.leaveType("Unpaid"), "days": 1, "reason": "Because"}} {
		if f := w.neha.Do("PUT", path, b).Want(t, 422, "invalid_input").Field(field); f == "" {
			t.Error("no message on", field)
		}
	}
	w.neha.Do("PUT", app+"/leave/balances/"+w.neha.UserID.String(), body{"typeId": sick, "days": 5, "reason": "For me"}).Want(t, 403, "own_request")
	w.at("2027-01-04 09:00")
	if x := w.balance(w.bablu, "Sick"); x["carried"] != 30.0 || x["total"] != 42.0 {
		t.Fatal(x)
	}
	if x := w.balance(w.bablu, "Casual"); x["carried"] != 0.0 || x["total"] != 12.0 {
		t.Fatal(x)
	}
}

func TestTypesRulesAndShifts(t *testing.T) {
	w := newWorld(t)
	typ := body{"name": "Comp off", "paid": true, "yearlyDays": 6, "carryDays": 0, "maxDays": nil, "noticeDays": 0, "everyDay": false, "note": "", "active": true}
	id := w.admin.Do("POST", app+"/leave/types", typ).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/leave/types", typ).Want(t, 409, "name_taken")
	w.admin.Do("PUT", app+"/leave/types/"+id, with(typ, "yearlyDays", 6.5)).Want(t, 204, "")
	w.admin.Do("PUT", app+"/leave/types/"+uuid.NewString(), typ).Want(t, 404, "not_found")
	w.bablu.Do("POST", app+"/me/leave", w.leave("Comp off", "2026-06-19", "2026-06-19")).Want(t, 201, "")
	w.admin.Do("PUT", app+"/leave/types/"+id, with(typ, "paid", false)).Want(t, 409, "type_used")
	for field, v := range map[string]any{"name": "", "yearlyDays": 1.2, "carryDays": -1, "maxDays": 0, "noticeDays": 91, "note": strings.Repeat("x", 121)} {
		if f := w.admin.Do("POST", app+"/leave/types", with(typ, "name", "Other", field, v)).Want(t, 422, "invalid_input").Field(field); f == "" {
			t.Error("no message on", field)
		}
	}
	w.neha.Do("POST", app+"/leave/types", with(typ, "name", "Other")).Want(t, 403, "every_branch") // HR of one branch

	rules := body{"graceMinutes": 30, "halfDayMinutes": 240, "starts": "09:00", "ends": "17:00", "weekOff": []int{0, 6}, "exemptJobs": []string{"doctor"}, "startsOn": "2026-06-01"}
	w.admin.Do("PUT", app+"/attendance/rules", rules).Want(t, 204, "")
	if got := w.neha.Do("GET", app+"/attendance/rules", nil).Want(t, 200, "").Body; got["graceMinutes"] != 30.0 || got["startsOn"] != "2026-06-01" || got["canEdit"] != false {
		t.Fatal(got)
	}
	if r := w.row("2026-06-12", w.bablu); r["status"] != "absent" {
		t.Fatal("the new first day doesn't hold", r)
	}
	for field, v := range map[string]any{"graceMinutes": 121, "halfDayMinutes": 0, "starts": "9", "ends": "09:00", "weekOff": []int{0, 0}, "exemptJobs": []string{"pilot"}, "startsOn": ""} {
		if f := w.admin.Do("PUT", app+"/attendance/rules", with(rules, field, v)).Want(t, 422, "invalid_input").Field(field); f == "" {
			t.Error("no message on", field)
		}
	}
	w.neha.Do("PUT", app+"/attendance/rules", rules).Want(t, 403, "every_branch")

	shift := body{"code": "lm", "name": "Late morning", "starts": "11:00", "ends": "19:00", "tone": "rose", "active": true}
	id = w.admin.Do("POST", app+"/shifts", shift).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/shifts", shift).Want(t, 409, "code_taken")
	w.admin.Do("PUT", app+"/shifts/"+id, with(shift, "ends", "20:00")).Want(t, 204, "")
	w.plan(w.bablu, "2026-06-16", id)
	w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-16"}).Want(t, 200, "")
	w.admin.Do("PUT", app+"/shifts/"+id, shift).Want(t, 409, "shift_used")
	w.admin.Do("PUT", app+"/shifts/"+id, with(shift, "ends", "20:00", "active", false)).Want(t, 204, "")
	w.neha.Do("PUT", app+"/roster/cell", body{"userId": w.mita.UserID, "day": "2026-06-16", "plan": id}).Want(t, 422, "invalid_input")
	for field, v := range map[string]any{"code": "LONG", "name": "", "starts": "25:00", "ends": "11:00", "tone": "pink"} {
		if f := w.admin.Do("POST", app+"/shifts", with(shift, "code", "X", field, v)).Want(t, 422, "invalid_input").Field(field); f == "" {
			t.Error("no message on", field)
		}
	}
	w.neha.Do("POST", app+"/shifts", with(shift, "code", "X")).Want(t, 403, "every_branch")
}

func TestRosterAndSwap(t *testing.T) {
	w := newWorld(t)
	w.plan(w.bablu, "2026-06-17", w.morning)
	w.plan(w.mita, "2026-06-17", w.evening)
	shifts := func(b *apitest.Browser) []map[string]any {
		return list(b.Do("GET", app+"/me/shifts", nil).Want(t, 200, ""), "days")
	}
	if len(shifts(w.bablu)) != 0 {
		t.Fatal("a plan shows before it is published")
	}
	if n := w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-15"}).Want(t, 200, "").Body["people"]; n != 2.0 {
		t.Fatal(n)
	}
	if n := w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-15"}).Want(t, 200, "").Body["people"]; n != 0.0 {
		t.Fatal("publishing again changed something", n)
	}
	if s := shifts(w.bablu); len(s) != 1 || s[0]["shift"].(map[string]any)["code"] != "M" {
		t.Fatal(s)
	}

	// Next week starts as a copy, and only fills what is empty.
	w.plan(w.mita, "2026-06-24", "off")
	if n := w.neha.Do("POST", app+"/roster/copy", body{"week": "2026-06-22"}).Want(t, 200, "").Body["filled"]; n != 1.0 {
		t.Fatal(n)
	}

	// Bablu asks Mita, she agrees, Neha approves.
	if o := list(w.bablu.Do("GET", app+"/me/swaps/options?day=2026-06-17", nil).Want(t, 200, ""), "people"); len(o) != 1 || o[0]["name"] != "Mita" || o[0]["shift"] != "Evening" {
		t.Fatal(o)
	}
	ask := body{"key": uuid.NewString(), "day": "2026-06-17", "with": w.mita.UserID, "reason": "Exam"}
	id := w.bablu.Do("POST", app+"/me/swaps", ask).Want(t, 201, "").Body["id"].(string)
	if again := w.bablu.Do("POST", app+"/me/swaps", ask).Want(t, 200, "").Body["id"]; again != id {
		t.Fatal(again)
	}
	w.bablu.Do("POST", app+"/me/swaps", with(ask, "key", uuid.NewString())).Want(t, 409, "swap_waiting")
	w.bablu.Do("POST", app+"/me/swaps", with(ask, "key", uuid.NewString(), "with", w.neha.UserID)).Want(t, 422, "invalid_input")
	decide := app + "/roster/swaps/" + id + "/decide"
	w.neha.Do("POST", decide, body{"approve": true, "note": ""}).Want(t, 409, "already_decided") // Mita hasn't agreed
	w.bablu.Do("POST", app+"/me/swaps/"+id+"/answer", body{"agree": true}).Want(t, 404, "not_found")
	w.mita.Do("POST", app+"/me/swaps/"+id+"/answer", body{"agree": true}).Want(t, 204, "")
	if s := list(w.neha.Do("GET", app+"/roster?week=2026-06-15", nil).Want(t, 200, ""), "swaps"); len(s) != 1 || s[0]["from"] != "Bablu" || s[0]["toShift"] != "Evening" {
		t.Fatal(s)
	}
	w.bablu.Do("POST", decide, body{"approve": true, "note": ""}).Want(t, 403, "forbidden")
	w.neha.Do("POST", decide, body{"approve": true, "note": ""}).Want(t, 204, "")
	if s := shifts(w.bablu); s[0]["shift"].(map[string]any)["code"] != "E" {
		t.Fatal(s)
	}

	// If the roster moved meanwhile, the swap no longer fits.
	id = w.bablu.Do("POST", app+"/me/swaps", with(ask, "key", uuid.NewString())).Want(t, 201, "").Body["id"].(string)
	w.mita.Do("POST", app+"/me/swaps/"+id+"/answer", body{"agree": true}).Want(t, 204, "")
	w.plan(w.mita, "2026-06-17", w.general)
	w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-15"}).Want(t, 200, "")
	w.neha.Do("POST", app+"/roster/swaps/"+id+"/decide", body{"approve": true, "note": ""}).Want(t, 409, "roster_changed")
	w.bablu.Do("POST", app+"/me/swaps/"+id+"/cancel", nil).Want(t, 204, "")
	id = w.bablu.Do("POST", app+"/me/swaps", with(ask, "key", uuid.NewString())).Want(t, 201, "").Body["id"].(string)
	w.mita.Do("POST", app+"/me/swaps/"+id+"/answer", body{"agree": false}).Want(t, 204, "")
	w.mita.Do("POST", app+"/me/swaps/"+id+"/answer", body{"agree": true}).Want(t, 409, "already_decided")
}

// Once a month's pay is worked out, nothing that fed it can change; what doesn't touch pay still can.
func TestLockedMonth(t *testing.T) {
	w := newWorld(t)
	w.punch(w.bablu, "in").Want(t, 204, "")
	w.at("2026-06-28 10:00")
	old := w.bablu.Do("POST", app+"/me/leave", w.leave("Unpaid", "2026-06-29", "2026-06-29")).Want(t, 201, "").Body["id"].(string)
	corr := w.bablu.Do("POST", app+"/me/corrections", body{"day": "2026-06-16", "in": "09:00", "out": "17:00", "reason": "Forgot"}).Want(t, 201, "").Body["id"].(string)
	w.lock("2026-06", true)
	w.neha.Do("POST", app+"/attendance/corrections/"+corr+"/decide", body{"approve": true, "note": ""}).Want(t, 409, "month_locked")
	w.neha.Do("POST", app+"/leave/"+old+"/decide", body{"approve": true, "note": ""}).Want(t, 409, "month_locked")
	w.mita.Do("POST", app+"/me/corrections", body{"day": "2026-06-16", "in": "09:00", "out": "", "reason": "Forgot"}).Want(t, 409, "month_locked")
	w.neha.Do("PUT", app+"/attendance/day", body{"userId": w.bablu.UserID, "day": "2026-06-16", "status": "present", "in": "", "out": "", "reason": "Was here"}).Want(t, 409, "month_locked")
	w.neha.Do("POST", app+"/attendance/mark", body{"day": "2026-06-26", "in": "09:00", "people": []any{w.mita.UserID}}).Want(t, 409, "month_locked")
	w.plan(w.bablu, "2026-06-24", w.morning)
	w.neha.Do("POST", app+"/roster/publish", body{"week": "2026-06-22"}).Want(t, 409, "month_locked")

	paid := w.mita.Do("POST", app+"/me/leave", w.leave("Casual", "2026-06-30", "2026-06-30")).Want(t, 201, "").Body["id"].(string)
	w.neha.Do("POST", app+"/leave/"+paid+"/decide", body{"approve": true, "note": ""}).Want(t, 200, "")
	w.at("2026-06-29 09:00")
	w.punch(w.mita, "in").Want(t, 204, "")
	w.lock("2026-06", false)
	w.neha.Do("POST", app+"/attendance/corrections/"+corr+"/decide", body{"approve": true, "note": ""}).Want(t, 204, "")
}

// A doctor's approved leave closes their slots; cancelling it opens them again.
func TestDoctorsLeave(t *testing.T) {
	w := newWorld(t)
	day := time.Now().AddDate(0, 0, 14)
	for day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, 1)
	}
	w.HR.Now = time.Now
	doc := w.person("Dr Roy", "doctor", w.main)
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO doctor_profiles (tenant_id, user_id, specialty, reg_no, council, fee_paise, followup_paise, followup_days) VALUES ($1, $2, 'Medicine', 'WB-1', 'WBMC', 50000, 20000, 7)", w.id, doc.UserID); err != nil {
		t.Fatal(err)
	}
	leaves := func() []any {
		return w.admin.Do("GET", app+"/doctors/"+doc.UserID.String(), nil).Want(t, 200, "").Body["leaves"].([]any)
	}
	id := doc.Do("POST", app+"/me/leave", w.leave("Casual", day.Format(time.DateOnly), day.Format(time.DateOnly))).Want(t, 201, "").Body["id"].(string)
	if got := w.neha.Do("POST", app+"/leave/"+id+"/decide", body{"approve": true, "note": ""}).Want(t, 200, "").Body["schedule"]; got != "blocked" {
		t.Fatal(got)
	}
	if l := leaves(); len(l) != 1 {
		t.Fatal(l)
	}
	w.neha.Do("POST", app+"/leave/"+id+"/cancel", body{"reason": "Trip is off"}).Want(t, 204, "")
	if l := leaves(); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	w.at("2026-06-16 12:00")
	ask := body{"day": "2026-06-15", "in": "09:00", "out": "17:00", "reason": "Forgot"}
	fix := body{"userId": w.bablu.UserID, "day": "2026-06-15", "status": "auto", "in": "09:00", "out": "", "reason": "Camera"}
	for name, x := range map[string]struct {
		who          *apitest.Browser
		method, path string
		b            body
		field        string
	}{
		"future day":     {w.bablu, "POST", "/me/corrections", with(ask, "day", "2026-06-17"), "day"},
		"old day":        {w.bablu, "POST", "/me/corrections", with(ask, "day", "2026-05-01"), "day"},
		"no time":        {w.bablu, "POST", "/me/corrections", with(ask, "in", ""), "in"},
		"bad time":       {w.bablu, "POST", "/me/corrections", with(ask, "out", "5pm"), "out"},
		"not yet":        {w.bablu, "POST", "/me/corrections", with(ask, "day", "2026-06-16", "in", "13:00", "out", ""), "in"},
		"out not yet":    {w.bablu, "POST", "/me/corrections", with(ask, "day", "2026-06-16", "out", "17:00"), "out"},
		"no reason":      {w.bablu, "POST", "/me/corrections", with(ask, "reason", ""), "reason"},
		"punch":          {w.bablu, "POST", "/me/attendance", body{"action": "toggle"}, "action"},
		"no status":      {w.neha, "PUT", "/attendance/day", with(fix, "status", "late"), "status"},
		"auto, no times": {w.neha, "PUT", "/attendance/day", with(fix, "in", ""), "in"},
		"mark nobody":    {w.neha, "POST", "/attendance/mark", body{"day": "2026-06-16", "in": "09:00", "people": []any{}}, "people"},
		"mark long ago":  {w.neha, "POST", "/attendance/mark", body{"day": "2026-06-01", "in": "09:00", "people": []any{w.mita.UserID}}, "day"},
		"plan nonsense":  {w.neha, "PUT", "/roster/cell", body{"userId": w.bablu.UserID, "day": "2026-06-17", "plan": "X"}, "plan"},
		"plan a ghost":   {w.neha, "PUT", "/roster/cell", body{"userId": w.bablu.UserID, "day": "2026-06-17", "plan": uuid.NewString()}, "plan"},
		"week":           {w.neha, "POST", "/roster/publish", body{"week": "soon"}, "week"},
		"swap yesterday": {w.bablu, "POST", "/me/swaps", body{"key": uuid.NewString(), "day": "2026-06-15", "with": w.mita.UserID, "reason": ""}, "day"},
	} {
		if f := x.who.Do(x.method, app+x.path, x.b).Want(t, 422, "invalid_input").Field(x.field); f == "" {
			t.Errorf("%s: no message on %s", name, x.field)
		}
	}
	w.neha.Do("GET", app+"/attendance?day=x", nil).Want(t, 422, "invalid_input")
	w.bablu.Do("GET", app+"/me/attendance?month=x", nil).Want(t, 422, "invalid_input")
}

func TestRolesBranchesAndHospitals(t *testing.T) {
	w := newWorld(t)
	b := body{"approve": true, "note": ""}
	leave := w.bablu.Do("POST", app+"/me/leave", w.leave("Casual", "2026-06-19", "2026-06-19")).Want(t, 201, "").Body["id"].(string)
	w.at("2026-06-16 12:00")
	corr := w.bablu.Do("POST", app+"/me/corrections", body{"day": "2026-06-15", "in": "09:00", "out": "", "reason": "Forgot"}).Want(t, 201, "").Body["id"].(string)
	fix := body{"userId": w.bablu.UserID, "day": "2026-06-15", "status": "absent", "in": "", "out": "", "reason": "Test"}
	mark := body{"day": "2026-06-16", "in": "09:00", "people": []any{w.bablu.UserID}}
	cell := body{"userId": w.bablu.UserID, "day": "2026-06-17", "plan": "off"}
	balance := body{"typeId": w.leaveType("Sick"), "days": 1, "reason": "Test"}

	// A nurse has the self-service pages and nothing else.
	for _, x := range [][2]string{{"GET", "/attendance"}, {"GET", "/attendance/export"}, {"GET", "/attendance/corrections"}, {"GET", "/attendance/rules"}, {"GET", "/leave"},
		{"GET", "/leave/balances/" + w.bablu.UserID.String()}, {"GET", "/roster"}} {
		w.mita.Do(x[0], app+x[1], nil).Want(t, 403, "forbidden")
	}
	for path, x := range map[string]body{"/attendance/mark": mark, "/leave": w.leave("Sick", "2026-06-19", "2026-06-19"), "/roster/copy": {"week": "2026-06-15"}, "/roster/publish": {"week": "2026-06-15"}} {
		w.mita.Do("POST", app+path, x).Want(t, 403, "forbidden")
	}
	w.mita.Do("PUT", app+"/attendance/day", fix).Want(t, 403, "forbidden")
	w.mita.Do("PUT", app+"/roster/cell", cell).Want(t, 403, "forbidden")
	w.mita.Do("POST", app+"/me/leave/"+leave+"/cancel", nil).Want(t, 404, "not_found")
	if r := list(w.mita.Do("GET", app+"/me/leave", nil).Want(t, 200, ""), "requests"); len(r) != 0 {
		t.Fatal("someone else's leave", r)
	}

	// HR at North, and another hospital's admin, reach nobody here.
	far := w.person("Hari", "hr", w.north, "attendance:read", "attendance:record", "attendance:approve", "leave:approve", "shift:manage")
	other := worldIn(t, w.Server)
	w.at("2026-06-16 12:00")
	for _, x := range []*apitest.Browser{far, other.admin} {
		x.Do("POST", app+"/leave/"+leave+"/decide", b).Want(t, 404, "not_found")
		x.Do("POST", app+"/attendance/corrections/"+corr+"/decide", b).Want(t, 404, "not_found")
		x.Do("PUT", app+"/attendance/day", fix).Want(t, 404, "not_found")
		x.Do("POST", app+"/attendance/mark", mark).Want(t, 404, "not_found")
		x.Do("PUT", app+"/roster/cell", cell).Want(t, 404, "not_found")
		x.Do("GET", app+"/leave/balances/"+w.bablu.UserID.String(), nil).Want(t, 404, "not_found")
		x.Do("PUT", app+"/leave/balances/"+w.bablu.UserID.String(), balance).Want(t, 404, "not_found")
		if l := list(x.Do("GET", app+"/leave", nil).Want(t, 200, ""), "requests"); len(l) != 0 {
			t.Fatal(l)
		}
		for _, row := range list(x.Do("GET", app+"/attendance", nil).Want(t, 200, ""), "rows") {
			if row["userId"] == w.bablu.UserID.String() {
				t.Fatal("another branch's nurse is in the register")
			}
		}
	}
	if r := w.row("2026-06-15", w.bablu); r["mark"] != "" {
		t.Fatal(r)
	}
}

func TestModulesOff(t *testing.T) {
	w := newWorld(t)
	set := func(key string, on bool) {
		w.As("owner").Do("PUT", console+"/tenants/"+w.id+"/modules/"+key, body{"enabled": on, "billed": false, "reason": "Test"}).Want(t, 204, "")
	}
	set("shifts", false)
	w.bablu.Do("GET", app+"/me/shifts", nil).Want(t, 403, "module_disabled")
	w.punch(w.bablu, "in").Want(t, 204, "")
	set("attendance", false)
	w.punch(w.bablu, "out").Want(t, 403, "module_disabled")
	w.bablu.Do("GET", app+"/me/leave", nil).Want(t, 403, "module_disabled")
}
