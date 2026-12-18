package payroll_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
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

var ctx = context.Background()

// world: Hospital Pro with Main and North, on the morning of 30 June 2026. Meera runs payroll for the hospital, Anil
// approves it, Neha is HR at Main only. Bablu (Main) and Mita (North) are nurses.
type world struct {
	*apitest.Server
	t                                     *testing.T
	id, slug, main, north                 string
	admin, meera, anil, neha, bablu, mita *apitest.Browser
}

func newWorld(t *testing.T) *world { t.Helper(); return worldIn(t, apitest.New(t)) }

func worldIn(t *testing.T, s *apitest.Server) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "p" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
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
	w.at("2026-06-30 08:00")
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.admin.Do("GET", app+"/attendance", nil).Want(t, 200, "") // attendance starts today: nobody is absent before
	w.meera = w.person("Meera", w.main, "", "payroll:read", "payroll:process", "payslip:publish", "leave:approve")
	w.anil = w.person("Anil", w.main, "", "payroll:read", "payroll:approve", "payroll:process")
	w.neha = w.person("Neha", w.main, w.main, "payroll:read", "payroll:process", "payroll:approve", "payslip:publish")
	w.bablu = w.person("Bablu", w.main, w.main)
	w.mita = w.person("Mita", w.north, w.north)
	return w
}

func (w *world) at(when string) {
	w.t.Helper()
	now, err := time.ParseInLocation("2006-01-02 15:04", when, time.FixedZone("IST", 19800))
	if err != nil {
		w.t.Fatal(err)
	}
	w.HR.Now = func() time.Time { return now }
	w.Pay.Now = w.HR.Now
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.Deps.DB.Exec(ctx, sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

// person works at home and holds perms at one branch, or everywhere when at is "".
func (w *world) person(name, home, at string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	w.exec("UPDATE users SET name = $3, job_type = 'nurse', branch_id = $4, phone = '+919830011111' WHERE tenant_id = $1 AND id = $2", w.id, b.UserID, name, home)
	role := uuid.New()
	w.exec("INSERT INTO roles (tenant_id, id, name) VALUES ($1, $2, $3)", w.id, role, name+role.String()[:8])
	for _, p := range perms {
		w.exec("INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3)", w.id, role, p)
	}
	var branch *string
	if at != "" {
		branch = &at
	}
	w.exec("INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, branch)
	b.Branch = home
	return b
}

func with(b body, kv ...any) body {
	out := maps.Clone(b)
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

var wage = body{"from": "2026-04", "basic": 800000, "hra": 200000, "special": 150000, "pf": true, "esi": true}

var details = body{"pan": "abcpk1234f", "uan": "100200300400", "esiNo": "3112345678", "bankName": "State Bank of India", "ifsc": "sbin0001234", "account": "30012345678",
	"lastDay": "", "openingGross": 0, "openingTds": 0}

func (w *world) pay(b *apitest.Browser, sal body) {
	w.t.Helper()
	w.meera.Do("PUT", app+"/salaries/"+b.UserID.String(), sal).Want(w.t, 204, "")
}

func (w *world) details(b *apitest.Browser, kv ...any) {
	w.t.Helper()
	w.meera.Do("PUT", app+"/salaries/"+b.UserID.String()+"/profile", with(details, kv...)).Want(w.t, 204, "")
}

func list(r apitest.Reply, key string) []map[string]any {
	out := []map[string]any{}
	for _, x := range r.Body[key].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func (w *world) month(by *apitest.Browser, month string) apitest.Reply {
	w.t.Helper()
	return by.Do("GET", app+"/payroll?month="+month, nil).Want(w.t, 200, "")
}

func find(rows []map[string]any, b *apitest.Browser) map[string]any {
	for _, x := range rows {
		if x["userId"] == b.UserID.String() {
			return x
		}
	}
	return nil
}

func (w *world) line(month string, b *apitest.Browser) map[string]any {
	w.t.Helper()
	x := find(list(w.month(w.meera, month), "lines"), b)
	if x == nil {
		w.t.Fatal("not in the pay run")
	}
	return x
}

// seen is the process button's body: what the page shows.
func (w *world) seen(month string) body {
	w.t.Helper()
	net, lines := 0.0, list(w.month(w.meera, month), "lines")
	for _, x := range lines {
		net += x["net"].(float64)
	}
	return body{"people": len(lines), "net": int64(net)}
}

func (w *world) do(by *apitest.Browser, month, step string, b any) apitest.Reply {
	w.t.Helper()
	return by.Do("POST", app+"/payroll/"+month+"/"+step, b)
}

func (w *world) attendanceOff() {
	w.t.Helper()
	w.As("owner").Do("PUT", console+"/tenants/"+w.id+"/modules/attendance", body{"enabled": false, "billed": false, "reason": "Test"}).Want(w.t, 204, "")
}

// finish takes a month all the way.
func (w *world) finish(month string) {
	w.t.Helper()
	w.do(w.meera, month, "process", w.seen(month)).Want(w.t, 204, "")
	w.do(w.anil, month, "approve", nil).Want(w.t, 204, "")
	w.do(w.meera, month, "publish", nil).Want(w.t, 204, "")
	if got := w.bablu.Bells(); len(got) == 0 || got[0] != "payslip_ready /me/payslips" {
		w.t.Fatal(got)
	}
}

func money(t *testing.T, x map[string]any, want map[string]int) {
	t.Helper()
	for k, v := range want {
		if x[k] != float64(v*100) {
			t.Errorf("%s: got %v want %d", k, x[k].(float64)/100, v)
		}
	}
}

// Attendance and leave feed the pay; it is processed, approved, published, and Bablu reads his payslip.
func TestPayRun(t *testing.T) {
	w := newWorld(t)
	w.pay(w.bablu, wage)
	w.pay(w.mita, with(wage, "basic", 4000000, "hra", 1000000, "special", 1000000, "esi", false))
	w.details(w.bablu)

	types := list(w.admin.Do("GET", app+"/leave/types", nil).Want(t, 200, ""), "types")
	var unpaid string
	for _, x := range types {
		if x["name"] == "Unpaid" {
			unpaid = x["id"].(string)
		}
	}
	w.at("2026-06-15 09:00")
	id := w.bablu.Do("POST", app+"/me/leave", body{"key": uuid.NewString(), "typeId": unpaid, "from": "2026-06-18", "to": "2026-06-19", "half": false, "reason": "Family function"}).Want(t, 201, "").Body["id"].(string)
	w.meera.Do("POST", app+"/leave/"+id+"/decide", body{"approve": true, "note": ""}).Want(t, 200, "")
	w.at("2026-06-30 08:00")

	r := w.month(w.meera, "")
	if r.Body["status"] != "draft" || r.Body["month"] != "2026-06" || fmt.Sprint(r.Body["next"]) != "[2026-06 2026-05 2026-04]" {
		t.Fatal(r.Raw)
	}
	if n := len(list(r, "skipped")); n != 4 { // the admin, Meera, Anil and Neha have no salary
		t.Fatal(n, r.Raw)
	}
	x := w.line("2026-06", w.bablu)
	money(t, x, map[string]int{"gross": 11500, "lop": 766, "earned": 10734, "pf": 896, "esi": 81, "pt": 110, "tds": 0, "net": 9647})
	if x["lopHalves"] != 4.0 || x["last4"] != "5678" || x["pan"] != "ABCPK1234F" {
		t.Fatal(x)
	}
	money(t, w.line("2026-06", w.mita), map[string]int{"gross": 60000, "pf": 1800, "esi": 0, "pt": 200, "tds": 0, "net": 58000})

	seen := w.seen("2026-06")
	w.do(w.meera, "2026-06", "process", with(seen, "net", 1)).Want(t, 409, "pay_changed")
	w.do(w.meera, "2026-06", "approve", nil).Want(t, 403, "forbidden")
	w.do(w.anil, "2026-06", "approve", nil).Want(t, 409, "run_moved")

	// Two clicks make one run.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Go(func() { codes[i] = w.do(w.meera, "2026-06", "process", seen).Code })
	}
	wg.Wait()
	if codes[0]+codes[1] != 204+409 {
		t.Fatal(codes)
	}
	w.do(w.meera, "2026-06", "publish", nil).Want(t, 409, "run_moved")
	w.meera.Do("GET", app+"/payroll/2026-06/bank", nil).Want(t, 409, "run_moved")
	if s := w.bablu.Do("GET", app+"/me/payslips", nil).Want(t, 200, ""); len(list(s, "slips")) != 0 {
		t.Fatal("a payslip showed before it was published", s.Raw)
	}
	// What the pay came from stands still.
	w.admin.Do("PUT", app+"/attendance/day", body{"userId": w.bablu.UserID, "day": "2026-06-18", "status": "present", "in": "", "out": "", "reason": "Was here"}).Want(t, 409, "month_locked")
	w.meera.Do("PUT", app+"/salaries/"+w.bablu.UserID.String(), with(wage, "from", "2026-06")).Want(t, 409, "month_paid")

	// Sent back, corrected, run again.
	w.do(w.meera, "2026-06", "back", body{"reason": "Bablu came on the 19th"}).Want(t, 204, "")
	w.meera.Do("PUT", app+"/payroll/lop", body{"month": "2026-06", "userId": w.bablu.UserID, "halves": 2, "reason": "Came on the 19th"}).Want(t, 204, "")
	if x := w.line("2026-06", w.bablu); x["lopHalves"] != 2.0 || x["countedHalves"] != 4.0 || x["reason"] != "Came on the 19th" {
		t.Fatal(x)
	}
	w.do(w.meera, "2026-06", "process", w.seen("2026-06")).Want(t, 204, "")
	w.do(w.anil, "2026-06", "approve", nil).Want(t, 204, "")
	w.do(w.anil, "2026-06", "approve", nil).Want(t, 409, "run_moved")

	file := w.meera.Do("GET", app+"/payroll/2026-06/bank", nil).Want(t, 200, "").Raw
	net := int(w.line("2026-06", w.bablu)["net"].(float64)) / 100
	if !strings.Contains(file, fmt.Sprintf("Bablu,30012345678,SBIN0001234,%d.00,", net)) || strings.Contains(file, "Mita") {
		t.Fatal(file)
	}
	w.do(w.StaleIn(w.slug, w.admin), "2026-06", "publish", nil).Want(t, 403, "reauth_required")
	w.do(w.meera, "2026-06", "publish", nil).Want(t, 204, "")

	s := list(w.bablu.Do("GET", app+"/me/payslips", nil).Want(t, 200, ""), "slips")
	if len(s) != 1 || s[0]["month"] != "2026-06" || s[0]["name"] != "Bablu" || s[0]["net"] != float64(net*100) {
		t.Fatal(s)
	}
	for _, x := range []string{"30012345678", "\"account\""} {
		for _, r := range []apitest.Reply{w.bablu.Do("GET", app+"/me/payslips", nil), w.month(w.meera, "2026-06"), w.meera.Do("GET", app+"/salaries/"+w.bablu.UserID.String(), nil)} {
			if strings.Contains(r.Raw, x) {
				t.Fatal("an account number left the server")
			}
		}
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action IN ('payroll.processed', 'payroll.sent_back', 'payroll.unpaid_days_set', 'payroll.approved', 'payroll.bank_file', 'payroll.published')", w.id).Scan(&n); err != nil || n != 7 {
		t.Fatal(n, err)
	}
}

// Done when: published payslips can't change, through the API or through SQL.
func TestPublishedIsFinal(t *testing.T) {
	w := newWorld(t)
	w.pay(w.bablu, wage)
	w.finish("2026-06")
	before := w.month(w.meera, "2026-06").Raw
	w.do(w.meera, "2026-06", "process", body{"people": 1, "net": 1}).Want(t, 409, "run_moved")
	w.do(w.anil, "2026-06", "approve", nil).Want(t, 409, "run_moved")
	w.do(w.meera, "2026-06", "publish", nil).Want(t, 409, "run_moved")
	w.do(w.admin, "2026-06", "back", body{"reason": "Please"}).Want(t, 409, "run_moved")
	w.meera.Do("PUT", app+"/payroll/lop", body{"month": "2026-06", "userId": w.bablu.UserID, "halves": 2, "reason": "Late"}).Want(t, 409, "run_moved")
	w.meera.Do("PUT", app+"/salaries/"+w.bablu.UserID.String(), with(wage, "basic", 900000)).Want(t, 409, "month_paid")

	for sql, says := range map[string]string{
		"UPDATE payslips SET net = net WHERE tenant_id = $1": "never changes",
		"DELETE FROM payslips WHERE tenant_id = $1":          "cannot change",
		"INSERT INTO payslips SELECT (jsonb_populate_record(p, jsonb_build_object('user_id', u.id))).* FROM payslips p JOIN users u ON u.tenant_id = p.tenant_id AND u.id <> p.user_id WHERE p.tenant_id = $1 LIMIT 1": "cannot change",
		"UPDATE payroll_runs SET status = 'approved' WHERE tenant_id = $1": "never changes",
		"DELETE FROM payroll_runs WHERE tenant_id = $1":                    "never changes",
	} {
		if _, err := w.Deps.DB.Exec(ctx, sql, w.id); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", sql, err)
		}
	}
	// A raise, new rates and new bank details reach the next month only.
	w.pay(w.bablu, with(wage, "from", "2026-07", "basic", 900000))
	w.details(w.bablu)
	w.exec("UPDATE users SET name = 'Bablu Das' WHERE tenant_id = $1 AND id = $2", w.id, w.bablu.UserID)
	if after := w.month(w.meera, "2026-06").Raw; after != before {
		t.Fatal(before, after)
	}
}

func TestMonthsInOrder(t *testing.T) {
	w := newWorld(t)
	w.do(w.meera, "2026-06", "process", body{"people": 0, "net": 0}).Want(t, 409, "nobody_to_pay")
	w.pay(w.bablu, wage)
	w.do(w.meera, "2026-07", "process", w.seen("2026-07")).Want(t, 409, "wrong_month")
	w.do(w.meera, "2026-03", "process", w.seen("2026-03")).Want(t, 409, "wrong_month")
	w.finish("2026-05")
	if r := w.month(w.meera, ""); r.Body["month"] != "2026-06" || fmt.Sprint(r.Body["next"]) != "[2026-06]" {
		t.Fatal(r.Raw)
	}
	if r := w.month(w.meera, "2026-04"); r.Body["status"] != "closed" {
		t.Fatal(r.Raw)
	}
	w.do(w.meera, "2026-04", "process", w.seen("2026-04")).Want(t, 409, "wrong_month")
	w.finish("2026-06")
	if r := w.month(w.meera, ""); r.Body["status"] != "published" || fmt.Sprint(r.Body["next"]) != "[]" {
		t.Fatal(r.Raw)
	}
	w.at("2026-07-01 09:00")
	if r := w.month(w.meera, ""); r.Body["month"] != "2026-07" || r.Body["status"] != "draft" {
		t.Fatal(r.Raw)
	}
}

// Someone who joins or leaves inside a month is paid for their days; tax follows what was paid before.
func TestJoinersLeaversAndTax(t *testing.T) {
	w := newWorld(t)
	w.attendanceOff()
	big := with(wage, "basic", 20000000, "hra", 0, "special", 0, "pf", false, "esi", false)
	w.pay(w.bablu, big)
	w.pay(w.mita, wage)
	w.exec("UPDATE users SET joined_on = '2026-06-16' WHERE tenant_id = $1 AND id = $2", w.id, w.mita.UserID)
	if x := w.line("2026-06", w.mita); x["lopHalves"] != 30.0 || x["earned"] != 575000.0 {
		t.Fatal(x)
	}
	if list(w.month(w.meera, "2026-05"), "lines")[0]["userId"] != w.bablu.UserID.String() {
		t.Fatal("paid before joining")
	}

	// 2 lakh a month from June: 20 lakh by March, all the year's tax over 10 months.
	first := w.line("2026-06", w.bablu)["tds"].(float64)
	w.details(w.bablu, "openingGross", 40000000, "openingTds", 4000000)
	second := w.line("2026-06", w.bablu)["tds"].(float64)
	// 24 lakh: taxable 23.25 lakh, tax 2,81,250 + 4% = 2,92,500; less 40,000 paid, over 10 months.
	if second != 2525000 || first >= second {
		t.Fatal(first, second)
	}
	w.finish("2026-06")
	w.at("2026-07-31 18:00")
	if x := w.line("2026-07", w.bablu); x["tds"] != second {
		t.Fatal("the same pay has the same tax", x["tds"])
	}

	// Left without a last working day: the page asks for it. With one, they're paid up to it.
	w.exec("UPDATE users SET employed = false WHERE tenant_id = $1 AND id = $2", w.id, w.mita.UserID)
	if x := find(list(w.month(w.meera, "2026-07"), "skipped"), w.mita); x == nil || x["why"] != "no_last_day" {
		t.Fatal(x)
	}
	w.meera.Do("PUT", app+"/salaries/"+w.mita.UserID.String()+"/profile", with(details, "lastDay", "2026-06-01")).Want(t, 422, "invalid_input")
	w.details(w.mita, "lastDay", "2026-07-10")
	if x := w.line("2026-07", w.mita); x["lopHalves"] != 42.0 {
		t.Fatal(x)
	}
	w.finish("2026-07")
	w.at("2026-08-31 18:00")
	r := w.month(w.meera, "2026-08")
	if find(list(r, "lines"), w.mita) != nil || find(list(r, "skipped"), w.mita) != nil {
		t.Fatal("paid after leaving")
	}
}

func TestOverrides(t *testing.T) {
	w := newWorld(t)
	w.pay(w.bablu, wage)
	w.at("2026-07-31 18:00") // absent all July, and on 30 June
	if x := w.line("2026-07", w.bablu); x["absentHalves"].(float64) < 40 {
		t.Fatal(x)
	}
	b := body{"month": "2026-07", "userId": w.bablu.UserID, "halves": 0, "reason": "Worked at the camp"}
	w.meera.Do("PUT", app+"/payroll/lop", b).Want(t, 204, "")
	w.meera.Do("PUT", app+"/payroll/lop", b).Want(t, 204, "")
	if x := w.line("2026-07", w.bablu); x["lop"] != 0.0 {
		t.Fatal(x)
	}
	w.meera.Do("PUT", app+"/payroll/lop", with(b, "halves", nil, "reason", "")).Want(t, 204, "")
	if x := w.line("2026-07", w.bablu); x["lop"] == 0.0 || x["reason"] != "" {
		t.Fatal(x)
	}
	for field, x := range map[string]body{"halves": with(b, "halves", 63), "reason": with(b, "reason", " "), "month": with(b, "month", "July")} {
		if w.meera.Do("PUT", app+"/payroll/lop", x).Want(t, 422, "invalid_input").Field(field) == "" {
			t.Error(field)
		}
	}
	w.meera.Do("PUT", app+"/payroll/lop", with(b, "halves", -1)).Want(t, 422, "invalid_input")
	w.meera.Do("PUT", app+"/payroll/lop", with(b, "month", "2026-09")).Want(t, 409, "run_moved")
	w.meera.Do("PUT", app+"/payroll/lop", with(b, "userId", w.meera.UserID)).Want(t, 403, "own_pay")
	// Attendance off: only HR's own count cuts pay.
	w.attendanceOff()
	if x := w.line("2026-07", w.bablu); x["lopHalves"] != 0.0 || x["absentHalves"] != 0.0 {
		t.Fatal(x)
	}
}

func TestSalaries(t *testing.T) {
	w := newWorld(t)
	path := app + "/salaries/" + w.bablu.UserID.String()
	w.pay(w.bablu, wage)
	w.pay(w.bablu, with(wage, "basic", 850000)) // the same month again corrects it
	w.pay(w.bablu, with(wage, "from", "2026-08", "basic", 900000))
	r := w.meera.Do("GET", path, nil).Want(t, 200, "")
	if h := list(r, "history"); len(h) != 2 || h[0]["from"] != "2026-08" || h[1]["basic"] != 850000.0 {
		t.Fatal(r.Raw)
	}
	if x := find(list(w.meera.Do("GET", app+"/salaries", nil).Want(t, 200, ""), "people"), w.bablu); x["salary"].(map[string]any)["basic"] != 850000.0 || x["hasPan"] != false {
		t.Fatal(x)
	}
	for field, x := range map[string]body{"from": with(wage, "from", "2024-01"), "basic": with(wage, "basic", 0), "hra": with(wage, "hra", -100), "special": with(wage, "special", 150)} {
		if w.meera.Do("PUT", path, x).Want(t, 422, "invalid_input").Field(field) == "" {
			t.Error(field)
		}
	}
	w.meera.Do("PUT", path, with(wage, "basic", 80.5)).Want(t, 422, "invalid_input")
	w.meera.Do("PUT", path, with(wage, "bonus", 1)).Want(t, 422, "invalid_input")
	w.meera.Do("PUT", app+"/salaries/"+w.meera.UserID.String(), wage).Want(t, 403, "own_pay")
	w.meera.Do("PUT", app+"/salaries/nobody", wage).Want(t, 404, "not_found")
	w.StaleIn(w.slug, w.admin).Do("PUT", path, wage).Want(t, 403, "reauth_required")

	w.meera.Do("PUT", path+"/profile", with(details, "account", "")).Want(t, 422, "invalid_input")
	w.details(w.bablu)
	w.details(w.bablu, "account", "", "ifsc", "SBIN0009999") // keeps the number
	p := w.meera.Do("GET", path, nil).Want(t, 200, "").Body["profile"].(map[string]any)
	if p["last4"] != "5678" || p["ifsc"] != "SBIN0009999" || p["pan"] != "ABCPK1234F" {
		t.Fatal(p)
	}
	var sealed []byte
	if err := w.Deps.DB.QueryRow(ctx, "SELECT account FROM pay_profiles WHERE tenant_id = $1 AND user_id = $2", w.id, w.bablu.UserID).Scan(&sealed); err != nil || strings.Contains(string(sealed), "30012345678") {
		t.Fatal("the account number is stored in the clear", err)
	}
	for field, x := range map[string]body{"pan": with(details, "pan", "ABC"), "uan": with(details, "uan", "12"), "esiNo": with(details, "esiNo", "x"), "account": with(details, "account", "12ab"),
		"ifsc": with(details, "ifsc", "SBI"), "bankName": with(details, "bankName", ""), "lastDay": with(details, "lastDay", "2029-01-01"), "openingGross": with(details, "openingGross", -1),
		"openingTds": with(details, "openingTds", 100)} {
		if w.meera.Do("PUT", path+"/profile", x).Want(t, 422, "invalid_input").Field(field) == "" {
			t.Error(field)
		}
	}
	w.details(w.bablu, "account", "", "ifsc", "", "bankName", "")
	if p := w.meera.Do("GET", path, nil).Want(t, 200, "").Body["profile"].(map[string]any); p["last4"] != "" {
		t.Fatal(p)
	}
	w.finish("2026-06")
	w.meera.Do("GET", app+"/payroll/2026-06/bank", nil).Want(t, 409, "no_bank_accounts")
}

func TestSettings(t *testing.T) {
	w := newWorld(t)
	w.pay(w.bablu, wage)
	r := w.meera.Do("GET", app+"/payroll/settings", nil).Want(t, 200, "")
	if r.Body["reviewedBy"] != "" || r.Body["canEdit"] != true {
		t.Fatal(r.Raw)
	}
	rates := func() body {
		var out struct{ Rates body }
		if err := json.Unmarshal([]byte(r.Raw), &out); err != nil {
			t.Fatal(err)
		}
		return out.Rates
	}
	save := func(x body, by, on string) apitest.Reply {
		return w.meera.Do("PUT", app+"/payroll/settings", body{"rates": x, "reviewedBy": by, "reviewedOn": on})
	}
	save(with(rates(), "ptOn", false, "pfEmployee", 1000), "R. Sen, CA", "2026-06-29").Want(t, 204, "")
	money(t, w.line("2026-06", w.bablu), map[string]int{"pf": 800, "pt": 0})
	if x := w.month(w.meera, "2026-06"); x.Body["reviewedBy"] != "R. Sen, CA" {
		t.Fatal(x.Raw)
	}
	row := func(up, n int) body { return body{"upTo": up, "amount": n} }
	for name, x := range map[string]struct {
		rates  body
		by, on string
		field  string
	}{
		"rate":         {with(rates(), "pfEmployee", 10001), "", "", "pfEmployee"},
		"cap":          {with(rates(), "esiCap", -1), "", "", "esiCap"},
		"no rows":      {with(rates(), "pt", []any{}), "", "", "pt"},
		"falling":      {with(rates(), "pt", []any{row(2000000, 0), row(1000000, 100), row(0, 200)}), "", "", "pt"},
		"no last":      {with(rates(), "pt", []any{row(2000000, 0)}), "", "", "pt"},
		"too much tax": {with(rates(), "tds", []any{body{"upTo": 0, "rate": 10001}}), "", "", "tds"},
		"who":          {rates(), "", "2026-06-29", "reviewedBy"},
		"when":         {rates(), "R. Sen", "", "reviewedOn"},
		"tomorrow":     {rates(), "R. Sen", "2026-07-01", "reviewedOn"},
	} {
		if save(x.rates, x.by, x.on).Want(t, 422, "invalid_input").Field(x.field) == "" {
			t.Error(name)
		}
	}
}

// Done when: self-service shows only the employee's own data. Others: by permission, branch and hospital.
func TestRolesBranchesAndHospitals(t *testing.T) {
	w := newWorld(t)
	w.pay(w.bablu, wage)
	w.pay(w.mita, wage)
	bablu, mita := w.bablu.UserID.String(), w.mita.UserID.String()
	for _, x := range [][2]string{{"GET", "/payroll"}, {"PUT", "/payroll/lop"}, {"POST", "/payroll/2026-06/process"}, {"POST", "/payroll/2026-06/approve"}, {"POST", "/payroll/2026-06/publish"},
		{"POST", "/payroll/2026-06/back"}, {"GET", "/payroll/2026-06/bank"}, {"GET", "/payroll/settings"}, {"PUT", "/payroll/settings"}, {"GET", "/salaries"}, {"GET", "/salaries/" + bablu},
		{"PUT", "/salaries/" + bablu}, {"PUT", "/salaries/" + bablu + "/profile"}} {
		w.bablu.Do(x[0], app+x[1], body{}).Want(t, 403, "forbidden")
	}

	// HR at Main sees Main's people only, and can't run the hospital's payroll.
	r := w.month(w.neha, "2026-06")
	if l := list(r, "lines"); len(l) != 1 || l[0]["userId"] != bablu || fmt.Sprint(r.Body["everywhere"]) != "[]" {
		t.Fatal(r.Raw)
	}
	if find(list(w.neha.Do("GET", app+"/salaries", nil).Want(t, 200, ""), "people"), w.mita) != nil {
		t.Fatal("North's nurse is in Main's list")
	}
	w.neha.Do("GET", app+"/salaries/"+mita, nil).Want(t, 404, "not_found")
	w.neha.Do("PUT", app+"/salaries/"+mita, wage).Want(t, 404, "not_found")
	w.neha.Do("PUT", app+"/salaries/"+mita+"/profile", details).Want(t, 404, "not_found")
	w.neha.Do("PUT", app+"/payroll/lop", body{"month": "2026-06", "userId": mita, "halves": 2, "reason": "Test"}).Want(t, 404, "not_found")
	w.neha.Do("PUT", app+"/salaries/"+bablu, wage).Want(t, 204, "")
	var set struct{ Rates body }
	if err := json.Unmarshal([]byte(w.neha.Do("GET", app+"/payroll/settings", nil).Want(t, 200, "").Raw), &set); err != nil {
		t.Fatal(err)
	}
	w.neha.Do("PUT", app+"/payroll/settings", body{"rates": set.Rates, "reviewedBy": "", "reviewedOn": ""}).Want(t, 403, "every_branch")
	w.do(w.neha, "2026-06", "process", body{"people": 1, "net": 1}).Want(t, 403, "every_branch")
	w.do(w.neha, "2026-06", "back", body{"reason": "Test"}).Want(t, 403, "every_branch")
	w.do(w.neha, "2026-06", "approve", nil).Want(t, 403, "every_branch")
	w.do(w.neha, "2026-06", "publish", nil).Want(t, 403, "every_branch")
	w.neha.Do("GET", app+"/payroll/2026-06/bank", nil).Want(t, 403, "every_branch")

	// Whoever processed it doesn't approve it, except an admin.
	w.do(w.anil, "2026-06", "process", w.seen("2026-06")).Want(t, 204, "")
	w.do(w.anil, "2026-06", "approve", nil).Want(t, 403, "same_person")
	w.do(w.meera, "2026-06", "back", body{"reason": "Again"}).Want(t, 204, "")
	w.do(w.admin, "2026-06", "process", w.seen("2026-06")).Want(t, 204, "")
	w.do(w.admin, "2026-06", "approve", nil).Want(t, 204, "")
	w.do(w.meera, "2026-06", "publish", nil).Want(t, 204, "")

	for who, name := range map[*apitest.Browser]string{w.bablu: "Bablu", w.mita: "Mita"} {
		if s := list(who.Do("GET", app+"/me/payslips?user="+bablu, nil).Want(t, 200, ""), "slips"); len(s) != 1 || s[0]["name"] != name {
			t.Fatal(s)
		}
	}
	if s := list(w.neha.Do("GET", app+"/me/payslips", nil).Want(t, 200, ""), "slips"); len(s) != 0 {
		t.Fatal(s)
	}

	other := worldIn(t, w.Server)
	if r := other.month(other.admin, "2026-06"); len(list(r, "lines")) != 0 || r.Body["status"] != "draft" {
		t.Fatal(r.Raw)
	}
	other.admin.Do("GET", app+"/salaries/"+bablu, nil).Want(t, 404, "not_found")
	other.admin.Do("PUT", app+"/salaries/"+bablu, wage).Want(t, 404, "not_found")
	other.admin.Do("GET", app+"/payroll/2026-06/bank", nil).Want(t, 409, "run_moved")

	w.As("owner").Do("PUT", console+"/tenants/"+w.id+"/modules/payroll", body{"enabled": false, "billed": false, "reason": "Test"}).Want(t, 204, "")
	w.bablu.Do("GET", app+"/me/payslips", nil).Want(t, 403, "module_disabled")
}
