package hospitalauth_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/hospitalauth"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/testenv"
)

const (
	app      = tenant.Prefix
	console  = platformauth.Prefix + "/tenants/"
	password = "blue-Kettle-42-moon"
	chrome   = "Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/140.0 Safari/537.36"
)

type body = apitest.Body

var ctx = context.Background()

// world is one hospital, with its admin Neha.
type world struct {
	*apitest.Server
	t        *testing.T
	owner    *apitest.Browser
	id, slug string
	email    string
	user     string
}

func newSlug() string { return "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20] }

func newHospital(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	return addHospital(t, s, s.As("owner"))
}

func addHospital(t *testing.T, s *apitest.Server, owner *apitest.Browser) *world {
	t.Helper()
	w := &world{Server: s, t: t, owner: owner, slug: newSlug()}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	w.email = w.slug + "@sun.com"
	return w
}

func (w *world) admins() string { return console + w.id + "/admins" }

func (w *world) invite() string {
	w.t.Helper()
	r := w.owner.Do("POST", w.admins(), body{"name": "Neha Gupta", "email": w.email}).Want(w.t, 201, "")
	w.user = r.Body["admin"].(map[string]any)["id"].(string)
	if r.Body["emailSent"] != true {
		w.t.Fatal(r.Raw)
	}
	return w.token()
}

func (w *world) lastMail(subject string) string {
	w.t.Helper()
	for range 100 { // alerts go out in the background
		all := w.Mail.To(w.email)
		for i := len(all) - 1; i >= 0; i-- {
			if strings.Contains(all[i].Subject, subject) {
				return all[i].Text
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.t.Fatalf("no email %q", subject)
	return ""
}

func (w *world) mails(subject string) (n int) {
	for _, m := range w.Mail.To(w.email) {
		if strings.Contains(m.Subject, subject) {
			n++
		}
	}
	return n
}

func (w *world) token() string {
	w.t.Helper()
	text := w.lastMail("Set up your")
	_, token, ok := strings.Cut(text, "http://"+w.slug+".localhost:5173/invite#")
	if !ok {
		w.t.Fatal(text)
	}
	return strings.Fields(token)[0]
}

func accept(token string) body {
	return body{"token": token, "password": password, "question": "birth_city", "answer": "New Delhi"}
}

// ready is a hospital whose admin has set up the account.
func ready(t *testing.T) *world {
	t.Helper()
	w := newHospital(t)
	w.visit().Do("POST", app+"/invites/accept", accept(w.invite())).Want(t, 204, "")
	return w
}

func (w *world) visit() *apitest.Browser {
	b := w.Hospital(w.slug)
	b.Agent = chrome
	return b
}

func (w *world) login(b *apitest.Browser, pw string) apitest.Reply {
	w.t.Helper()
	return b.Do("POST", app+"/auth/login", body{"login": w.email, "password": pw})
}

// ticket signs in with the password, on a new device.
func (w *world) ticket(b *apitest.Browser) string {
	w.t.Helper()
	r := w.login(b, password).Want(w.t, 200, "")
	ck, _ := r.Body["check"].(map[string]any)
	if ck == nil || len(b.Jar) != 0 {
		w.t.Fatalf("no second check: %s %v", r.Raw, b.Jar)
	}
	return ck["ticket"].(string)
}

func (w *world) question(b *apitest.Browser, ticket, answer string) apitest.Reply {
	return b.Do("POST", app+"/auth/check/question", body{"ticket": ticket, "answer": answer})
}

// in is a browser of the admin's, signed in with the terms accepted.
func (w *world) in() *apitest.Browser {
	w.t.Helper()
	b := w.visit()
	w.question(b, w.ticket(b), "new delhi").Want(w.t, 200, "")
	b.Do("POST", app+"/auth/terms", body{"version": hospitalauth.TermsVersion}).Want(w.t, 204, "")
	return b
}

var digits = regexp.MustCompile(`\b\d{6}\b`)

func (w *world) code() string { return digits.FindString(w.lastMail("sign-in code")) }

func wrongCode(right string) string {
	if right[0] == '1' {
		return "2" + right[1:]
	}
	return "1" + right[1:]
}

func solve(t *testing.T, sum string) string {
	t.Helper()
	var a, b int
	var op string
	if _, err := fmt.Sscanf(sum, "%d %s %d", &a, &op, &b); err != nil {
		t.Fatal(sum, err)
	}
	return fmt.Sprint(map[string]int{"+": a + b, "−": a - b, "×": a * b}[op])
}

func (w *world) audited(action string) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.Deps.DB.Exec(ctx, sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

// The step's journey: invited, set up, second check by phone, terms, trusted device, forgotten device.
func TestJourney(t *testing.T) {
	w := newHospital(t)
	token := w.invite()
	desk := w.visit()
	if r := desk.Do("POST", app+"/invites/open", body{"token": token}).Want(t, 200, ""); r.Body["name"] != "Neha Gupta" || r.Body["email"] != w.email {
		t.Fatal(r.Raw)
	}
	desk.Do("POST", app+"/invites/accept", accept(token)).Want(t, 204, "")

	r := w.login(desk, password).Want(t, 200, "")
	ck := r.Body["check"].(map[string]any)
	if ck["name"] != "Neha Gupta" || ck["question"] != "birth_city" || strings.Contains(r.Raw, w.slug) {
		t.Fatal(r.Raw)
	}
	ticket := body{"ticket": ck["ticket"]}
	qr := desk.Do("POST", app+"/auth/check/qr", ticket).Want(t, 200, "")
	base, phoneToken, _ := strings.Cut(qr.Body["url"].(string), "#")
	if base != "http://"+w.slug+".localhost:5173/verify" || !strings.HasPrefix(qr.Body["image"].(string), "data:image/png;base64,") {
		t.Fatal(qr.Raw)
	}
	state := func(want string) {
		t.Helper()
		if r := desk.Do("POST", app+"/auth/check/status", ticket).Want(t, 200, ""); r.Body["state"] != want {
			t.Fatalf("state %s, want %s", r.Raw, want)
		}
	}
	state("waiting")

	phone := w.visit()
	open := phone.Do("POST", app+"/verify/open", body{"token": phoneToken}).Want(t, 200, "")
	if open.Body["name"] != "Neha Gupta" || open.Body["device"] != "Chrome on Windows" || open.Body["ip"] != "192.0.2.1" {
		t.Fatal(open.Raw)
	}
	phone.Do("POST", app+"/verify/open", body{"token": phoneToken}).Want(t, 200, "") // the page reloads
	if n := w.mails("sign-in code"); n != 1 {
		t.Fatalf("%d codes sent", n)
	}
	state("scanned")
	phone.Do("POST", app+"/verify/code", body{"token": phoneToken, "code": wrongCode(w.code())}).Want(t, 401, "bad_code")
	phone.Do("POST", app+"/verify/code", body{"token": phoneToken, "code": w.code()}).Want(t, 204, "")
	if len(phone.Jar) != 0 {
		t.Fatal("the phone got signed in")
	}
	phone.Do("POST", app+"/verify/code", body{"token": phoneToken, "code": w.code()}).Want(t, 410, "link_expired")
	in := desk.Do("POST", app+"/auth/check/status", ticket).Want(t, 200, "")
	who := in.Body["me"].(map[string]any)
	if who["terms"] != hospitalauth.TermsVersion || who["trustedUntil"] == nil {
		t.Fatal(in.Raw)
	}
	for _, c := range in.Head.Values("Set-Cookie") {
		for _, want := range []string{"HttpOnly", "Secure", "SameSite=Strict", "Path=" + app} {
			if !strings.Contains(c, want) {
				t.Errorf("cookie %s lacks %s", c, want)
			}
		}
	}
	desk.Do("POST", app+"/auth/check/status", ticket).Want(t, 401, "ticket_expired") // once only
	w.lastMail("New device")

	desk.Do("POST", app+"/auth/terms", body{"version": "old"}).Want(t, 409, "terms_changed")
	for range 2 {
		desk.Do("POST", app+"/auth/terms", body{"version": hospitalauth.TermsVersion}).Want(t, 204, "")
	}
	if n := w.audited("terms.accepted"); n != 1 {
		t.Errorf("%d acceptances", n)
	}
	me := desk.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	if user := me.Body["user"].(map[string]any); user["name"] != "Neha Gupta" || user["admin"] != true || me.Body["terms"] != "" {
		t.Fatal(me.Raw)
	}

	desk.Do("POST", app+"/auth/logout", nil).Want(t, 204, "")
	desk.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	if r := w.login(desk, password).Want(t, 200, ""); r.Body["me"] == nil {
		t.Fatal("a trusted device was checked again:", r.Raw)
	}
	desk.Do("POST", app+"/auth/device/forget", nil).Want(t, 204, "")
	desk.Do("POST", app+"/auth/logout", nil).Want(t, 204, "")
	if r := w.login(desk, password).Want(t, 200, ""); r.Body["check"] == nil {
		t.Fatal("a forgotten device was trusted:", r.Raw)
	}
	for _, a := range []string{"admin_invited", "account.activated", "login.phone_approved", "login.code_failed", "login.success", "logout", "device.forgotten"} {
		if w.audited(a) == 0 {
			t.Errorf("%s isn't in the audit log", a)
		}
	}
}

func TestByEmail(t *testing.T) {
	w := ready(t)
	b := w.visit()
	ticket := w.ticket(b)
	send := func() float64 {
		return b.Do("POST", app+"/auth/check/email", body{"ticket": ticket}).Want(t, 200, "").Body["wait"].(float64)
	}
	if wait := send(); wait != 30 {
		t.Fatal("wait", wait)
	}
	first := w.code()
	if wait := send(); wait < 1 || w.mails("sign-in code") != 1 {
		t.Fatal("sent again too soon")
	}
	w.Ahead += 31 * time.Second
	send()
	second := w.code()
	verify := func(code string) apitest.Reply {
		return b.Do("POST", app+"/auth/check/code", body{"ticket": ticket, "code": code})
	}
	b.Do("POST", app+"/auth/check/sum", body{"ticket": ticket, "answer": ""}).Want(t, 401, "ticket_expired") // the code comes first
	if first != second {
		verify(first).Want(t, 401, "bad_code")
	}
	sum := verify(second).Want(t, 200, "").Body["sum"].(string)
	if sum == "" || len(b.Jar) != 0 {
		t.Fatal("signed in without the sum")
	}
	trySum := func(answer string) apitest.Reply {
		return b.Do("POST", app+"/auth/check/sum", body{"ticket": ticket, "answer": answer}).Want(t, 200, "")
	}
	sum = trySum("999").Body["sum"].(string)
	sum2 := trySum("").Body["sum"].(string)
	if sum == "" || sum2 == "" {
		t.Fatal("no new sum")
	}
	if r := trySum(solve(t, sum2)); r.Body["me"] == nil || len(b.Jar) != 2 {
		t.Fatal(r.Raw)
	}
}

func TestCodeExpires(t *testing.T) {
	w := ready(t)
	b := w.visit()
	ticket := w.ticket(b)
	b.Do("POST", app+"/auth/check/email", body{"ticket": ticket}).Want(t, 200, "")
	w.Ahead += 5*time.Minute + time.Second
	b.Do("POST", app+"/auth/check/code", body{"ticket": ticket, "code": w.code()}).Want(t, 401, "bad_code")
}

func TestMailDown(t *testing.T) {
	w := ready(t)
	b := w.visit()
	ticket := w.ticket(b)
	w.Mail.Down = true
	b.Do("POST", app+"/auth/check/email", body{"ticket": ticket}).Want(t, 503, "email_failed")
	w.Mail.Down = false
	b.Do("POST", app+"/auth/check/email", body{"ticket": ticket}).Want(t, 200, "") // at once
	w.code()
}

func TestByQuestion(t *testing.T) {
	w := ready(t)
	b := w.visit()
	ticket := w.ticket(b)
	w.question(b, ticket, "Mumbai").Want(t, 401, "bad_answer")
	w.question(b, ticket, "  NEW   delhi ").Want(t, 200, "")
	w.question(w.visit(), ticket, "new delhi").Want(t, 401, "ticket_expired")
}

func (w *world) qr(b *apitest.Browser, ticket string) string {
	w.t.Helper()
	r := b.Do("POST", app+"/auth/check/qr", body{"ticket": ticket}).Want(w.t, 200, "")
	_, token, _ := strings.Cut(r.Body["url"].(string), "#")
	return token
}

func TestNotMe(t *testing.T) {
	w := ready(t)
	b, phone := w.visit(), w.visit()
	ticket := w.ticket(b)
	token := w.qr(b, ticket)
	phone.Do("POST", app+"/verify/open", body{"token": token}).Want(t, 200, "")
	phone.Do("POST", app+"/verify/deny", body{"token": token}).Want(t, 204, "")
	phone.Do("POST", app+"/verify/code", body{"token": token, "code": w.code()}).Want(t, 410, "link_expired")
	w.question(b, ticket, "new delhi").Want(t, 403, "sign_in_denied") // no other way in either
	b.Do("POST", app+"/auth/check/qr", body{"ticket": ticket}).Want(t, 403, "sign_in_denied")
	b.Do("POST", app+"/auth/check/status", body{"ticket": ticket}).Want(t, 403, "sign_in_denied")
	w.question(b, ticket, "new delhi").Want(t, 401, "ticket_expired")
	if text := w.lastMail("was blocked"); !strings.Contains(text, "Chrome on Windows") || w.audited("login.denied") != 1 {
		t.Error(text)
	}
}

func TestPhoneLinkExpiresAndIsReplaced(t *testing.T) {
	w := ready(t)
	b, phone := w.visit(), w.visit()
	ticket := w.ticket(b)
	old := w.qr(b, ticket)
	token := w.qr(b, ticket)
	phone.Do("POST", app+"/verify/open", body{"token": old}).Want(t, 410, "link_expired")
	phone.Do("POST", app+"/verify/code", body{"token": token, "code": "123456"}).Want(t, 401, "bad_code") // not opened yet
	w.Ahead += 2*time.Minute + time.Second
	phone.Do("POST", app+"/verify/open", body{"token": token}).Want(t, 410, "link_expired")
	if r := b.Do("POST", app+"/auth/check/status", body{"ticket": ticket}).Want(t, 200, ""); r.Body["state"] != "expired" {
		t.Error(r.Raw)
	}
	phone.Do("POST", app+"/verify/open", body{"token": w.qr(b, ticket)}).Want(t, 200, "")
	// A ticket belongs to one hospital.
	other := addHospital(t, w.Server, w.owner)
	other.visit().Do("POST", app+"/auth/check/status", body{"ticket": ticket}).Want(t, 401, "ticket_expired")
	other.visit().Do("POST", app+"/verify/open", body{"token": w.qr(b, ticket)}).Want(t, 410, "link_expired")
}

func TestLock(t *testing.T) {
	w := ready(t)
	trusted := w.in()
	for range 5 {
		w.login(w.visit(), "wrong-password-1").Want(t, 401, "bad_credentials")
	}
	w.login(w.visit(), password).Want(t, 401, "bad_credentials")
	trusted.Do("GET", app+"/auth/me", nil).Want(t, 200, "") // a stranger can't sign her out
	w.lastMail("locked")
	w.Ahead += 15*time.Minute + time.Second
	w.login(w.visit(), password).Want(t, 200, "")
}

// A new ticket doesn't bring five new guesses.
func TestGuessingTheCheckLocks(t *testing.T) {
	w := ready(t)
	b := w.visit()
	for range 2 {
		ticket := w.ticket(b)
		for range 2 {
			w.question(b, ticket, "Mumbai").Want(t, 401, "bad_answer")
		}
	}
	ticket := w.ticket(b)
	w.question(b, ticket, "Mumbai").Want(t, 401, "ticket_expired")
	w.question(b, ticket, "new delhi").Want(t, 401, "ticket_expired")
	w.login(b, password).Want(t, 401, "bad_credentials")
}

func TestParallelGuesses(t *testing.T) {
	w := ready(t)
	b := w.visit()
	ticket := w.ticket(b)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() { w.question(w.visit(), ticket, fmt.Sprint("guess ", i)) })
	}
	wg.Wait()
	w.login(w.visit(), password).Want(t, 401, "bad_credentials")
}

func TestUnknownAndWrongLookTheSame(t *testing.T) {
	w := ready(t)
	b := w.visit()
	wrong := w.login(b, "wrong-password-1").Want(t, 401, "bad_credentials")
	unknown := b.Do("POST", app+"/auth/login", body{"login": "nobody@sun.com", "password": password})
	if wrong.Raw != unknown.Raw {
		t.Errorf("%s\n%s", wrong.Raw, unknown.Raw)
	}
}

func TestSessions(t *testing.T) {
	w := ready(t)
	first := w.in()
	second := w.in()
	first.Do("GET", app+"/auth/me", nil).Want(t, 401, "signed_in_elsewhere")
	second.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	w.Ahead += hospitalauth.IdleTimeout + time.Second
	second.Do("GET", app+"/auth/me", nil).Want(t, 401, "idle_timeout")
	if r := w.login(second, password).Want(t, 200, ""); r.Body["me"] == nil {
		t.Fatal("not trusted:", r.Raw)
	}
	for range 24 {
		w.Ahead += 29 * time.Minute
		second.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	}
	w.Ahead += 25 * time.Minute // 12 hours and 1 minute
	second.Do("GET", app+"/auth/me", nil).Want(t, 401, "session_expired")
	w.Ahead += 30 * 24 * time.Hour
	if r := w.login(second, password).Want(t, 200, ""); r.Body["check"] == nil {
		t.Error("trusted for longer than 30 days")
	}
}

func TestDisabledTakesEffectAtOnce(t *testing.T) {
	w := ready(t)
	b := w.in()
	w.exec("UPDATE users SET status = 'disabled' WHERE id = $1", w.user)
	b.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	w.login(b, password).Want(t, 401, "bad_credentials")
}

func TestHospitalSwitchedOff(t *testing.T) {
	w := ready(t)
	b, c := w.in(), w.visit()
	ticket := w.ticket(c)
	status := func(s, reason, confirm string) {
		t.Helper()
		w.owner.Do("POST", console+w.id+"/status", body{"status": s, "reason": reason, "note": "", "confirm": confirm}).Want(t, 200, "")
	}
	status("inactive", "non_payment", w.slug)
	b.Do("GET", app+"/auth/me", nil).Want(t, 423, "hospital_suspended")
	status("active", "payment_received", "")
	b.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	w.question(c, ticket, "new delhi").Want(t, 401, "ticket_expired")
}

func TestOneHospitalsSessionIsWorthlessAtAnother(t *testing.T) {
	w := ready(t)
	b := w.in()
	other := addHospital(t, w.Server, w.owner)
	var sid string
	for name, c := range b.Jar {
		if strings.HasPrefix(name, "hms_ts_") {
			sid = c.Value
		}
	}
	thief := other.visit()
	thief.Cookie = &http.Cookie{Name: "hms_ts_" + strings.ReplaceAll(other.id, "-", ""), Value: sid}
	thief.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	// The same person's password doesn't open the other hospital.
	w.login(other.visit(), password).Want(t, 401, "bad_credentials")
	// Nor does an invite.
	token := other.invite()
	w.visit().Do("POST", app+"/invites/open", body{"token": token}).Want(t, 410, "invite_invalid")
	w.visit().Do("POST", app+"/invites/accept", accept(token)).Want(t, 410, "invite_invalid")
	// The console can't reach an admin through another hospital's address.
	w.owner.Do("PATCH", console+other.id+"/admins/"+w.user, body{"name": "X", "email": "x@x.com"}).Want(t, 404, "not_found")
	if r := w.owner.Do("GET", other.admins(), nil).Want(t, 200, ""); strings.Contains(r.Raw, w.user) {
		t.Error(r.Raw)
	}
}

func TestModulesInMe(t *testing.T) {
	w := ready(t)
	b := w.in()
	read := func() map[string]any {
		t.Helper()
		return b.Do("GET", app+"/auth/me", nil).Want(t, 200, "").Body["modules"].(map[string]any)
	}
	if m := read(); m["core"] != "on" || m["radiology"] != nil || m["lab"] != nil {
		t.Fatal("no plan:", m)
	}
	// Needs the plans that step 05 seeds.
	var plan string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT id FROM plans WHERE name = 'Hospital Standard'").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	w.owner.Do("POST", console+w.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	m := read()
	for _, c := range modules.Catalogue {
		if c.Key == "radiology" && m["radiology"] != nil {
			t.Error("radiology is on")
		}
	}
	if len(m) < 3 {
		t.Error(m)
	}
}

func TestBadInput(t *testing.T) {
	w := ready(t)
	b := w.visit()
	long := strings.Repeat("x", 300)
	for _, c := range []struct {
		path  string
		send  any
		code  int
		err   string
		field string
	}{
		{"/auth/login", body{}, 422, "invalid_input", "login"},
		{"/auth/login", body{"login": "x", "password": "y"}, 422, "invalid_input", "login"},
		{"/auth/login", body{"login": w.email, "password": ""}, 422, "invalid_input", "password"},
		{"/auth/login", body{"login": w.email, "password": long}, 422, "invalid_input", "password"},
		{"/auth/login", body{"login": w.email, "password": "y", "admin": true}, 422, "invalid_input", "admin"},
		{"/auth/login", body{"login": 5, "password": "y"}, 422, "invalid_input", "login"},
		{"/auth/login", "nope", 400, "bad_json", ""},
		{"/auth/login", `{"login":"` + strings.Repeat("x", 70000) + `"}`, 413, "too_large", ""},
		{"/auth/check/qr", body{"ticket": ""}, 422, "invalid_input", "ticket"},
		{"/auth/check/qr", body{"ticket": "unknown"}, 401, "ticket_expired", ""},
		{"/auth/check/status", body{"ticket": long}, 422, "invalid_input", "ticket"},
		{"/auth/check/question", body{"ticket": "x", "answer": " "}, 422, "invalid_input", "answer"},
		{"/auth/check/question", body{"ticket": "x", "answer": "a\nb"}, 422, "invalid_input", "answer"},
		{"/auth/check/email", body{"ticket": "unknown"}, 401, "ticket_expired", ""},
		{"/auth/check/code", body{"ticket": "x", "code": "12345"}, 422, "invalid_input", "code"},
		{"/auth/check/code", body{"ticket": "x", "code": "12345a"}, 422, "invalid_input", "code"},
		{"/auth/check/sum", body{"ticket": "x", "answer": "1234567"}, 422, "invalid_input", "answer"},
		{"/verify/open", body{"token": ""}, 422, "invalid_input", "token"},
		{"/verify/open", body{"token": "unknown"}, 410, "link_expired", ""},
		{"/verify/resend", body{"token": "unknown"}, 410, "link_expired", ""},
		{"/verify/code", body{"token": "unknown", "code": "1"}, 422, "invalid_input", "code"},
		{"/verify/deny", body{"token": "unknown"}, 410, "link_expired", ""},
		{"/invites/open", body{"token": "unknown"}, 410, "invite_invalid", ""},
		{"/invites/accept", body{"token": "x", "password": password, "question": "pet", "answer": "Rex"}, 422, "invalid_input", "question"},
		{"/invites/accept", body{"token": "x", "password": password, "question": "birth_city", "answer": "ab"}, 422, "invalid_input", "answer"},
	} {
		r := b.Do("POST", app+c.path, c.send).Want(t, c.code, c.err)
		if c.field != "" && r.Field(c.field) == "" {
			t.Errorf("%s %v: no message for %s: %s", c.path, c.send, c.field, r.Raw)
		}
		if strings.Contains(r.Raw, "xxxx") {
			t.Errorf("%s echoes the value", c.path)
		}
	}
}

func TestInvite(t *testing.T) {
	w := newHospital(t)
	old := w.invite()
	b := w.visit()
	for pw, field := range map[string]string{"short": "password", "nehagupta-is-great": "", "aaaaaaaaaaaaaaaa": "password", w.email + "-12": "password"} {
		if field == "" {
			continue
		}
		bad := accept(old)
		bad["password"] = pw
		if r := b.Do("POST", app+"/invites/accept", bad).Want(t, 422, "invalid_input"); r.Field(field) == "" {
			t.Error(pw, r.Raw)
		}
	}
	bad := accept(old)
	bad["answer"] = "Kettle"
	if r := b.Do("POST", app+"/invites/accept", bad).Want(t, 422, "invalid_input"); r.Field("answer") == "" {
		t.Error(r.Raw)
	}
	w.login(b, password).Want(t, 401, "bad_credentials") // not set up yet

	w.owner.Do("POST", w.admins()+"/"+w.user+"/invite", body{}).Want(t, 200, "")
	b.Do("POST", app+"/invites/accept", accept(old)).Want(t, 410, "invite_invalid")
	token := w.token()
	w.Ahead += 24*time.Hour + time.Second
	b.Do("POST", app+"/invites/open", body{"token": token}).Want(t, 410, "invite_invalid")
	w.Ahead = 0

	codes := make(chan int, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { codes <- w.visit().Do("POST", app+"/invites/accept", accept(token)).Code })
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == 204 {
			ok++
		} else if c != 410 {
			t.Error("got", c)
		}
	}
	if ok != 1 {
		t.Errorf("accepted %d times", ok)
	}
	w.owner.Do("POST", w.admins()+"/"+w.user+"/invite", body{}).Want(t, 409, "already_active")
	w.owner.Do("PATCH", w.admins()+"/"+w.user, body{"name": "X", "email": "thief@x.com"}).Want(t, 409, "already_active")
}

func TestAdminsFromTheConsole(t *testing.T) {
	w := newHospital(t)
	w.invite()
	list := func() []any { return w.owner.Do("GET", w.admins(), nil).Want(t, 200, "").Body["admins"].([]any) }
	got := list()[0].(map[string]any)
	if len(list()) != 1 || got["name"] != "Neha Gupta" || got["email"] != w.email || got["status"] != "invited" {
		t.Fatal(got)
	}

	// Correcting a mistyped email kills the link sent to the wrong person.
	wrongPerson := w.token()
	old := w.email
	w.email = "right" + w.email
	w.owner.Do("PATCH", w.admins()+"/"+w.user, body{"name": "Neha G", "email": w.email}).Want(t, 200, "")
	w.visit().Do("POST", app+"/invites/open", body{"token": wrongPerson}).Want(t, 410, "invite_invalid")
	w.visit().Do("POST", app+"/invites/accept", accept(w.token())).Want(t, 204, "")
	if got := list()[0].(map[string]any); got["name"] != "Neha G" || got["status"] != "active" {
		t.Error(got)
	}

	// A second admin takes up one of the plan's logins.
	w.owner.Do("POST", w.admins(), body{"name": "Two", "email": old}).Want(t, 402, "no_plan")
	var plan string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT id FROM plans WHERE name = 'Hospital Standard'").Scan(&plan); err != nil {
		t.Fatal(err)
	}
	w.owner.Do("POST", console+w.id+"/plan", body{"planId": plan}).Want(t, 204, "")
	if r := w.owner.Do("POST", w.admins(), body{"name": "Two", "email": strings.ToUpper(w.email)}).Want(t, 422, "invalid_input"); r.Field("email") == "" {
		t.Error(r.Raw)
	}
	w.owner.Do("POST", w.admins(), body{"name": "Two", "email": old}).Want(t, 201, "")
	second := list()[1].(map[string]any)["id"].(string)
	if r := w.owner.Do("PATCH", w.admins()+"/"+second, body{"name": "Two", "email": w.email}).Want(t, 422, "invalid_input"); r.Field("email") == "" {
		t.Error(r.Raw)
	}

	for _, c := range []struct {
		send  any
		field string
	}{{body{}, "name"}, {body{"name": "X", "email": "nope"}, "email"}, {body{"name": strings.Repeat("x", 101), "email": "a@b.com"}, "name"},
		{body{"name": "a\u202eb", "email": "a@b.com"}, "name"}, {body{"name": "X", "email": "a@b.com", "role": "owner"}, "role"}} {
		for _, m := range [][2]string{{"POST", w.admins()}, {"PATCH", w.admins() + "/" + second}} {
			if r := w.owner.Do(m[0], m[1], c.send).Want(t, 422, "invalid_input"); r.Field(c.field) == "" {
				t.Error(m, c.send, r.Raw)
			}
		}
	}
	if n := len(list()); n != 2 {
		t.Errorf("%d admins", n)
	}
	for _, path := range []string{console + uuid.NewString() + "/admins", console + "x/admins"} {
		w.owner.Do("POST", path, body{"name": "X", "email": "a@b.com"}).Want(t, 404, "not_found")
	}
	for _, id := range []string{uuid.NewString(), "x"} {
		w.owner.Do("POST", w.admins()+"/"+id+"/invite", body{}).Want(t, 404, "not_found")
	}

	for _, role := range platformauth.Roles {
		b := w.As(role)
		if r := b.Do("GET", w.admins(), nil); (r.Code == 200) != platformauth.Can(role, platformauth.PermView) {
			t.Errorf("%s lists admins: %d", role, r.Code)
		}
		if r := b.Do("POST", w.admins(), body{}); (r.Code == 403) == platformauth.Can(role, platformauth.PermTenant) {
			t.Errorf("%s adds admins: %d", role, r.Code)
		}
	}
	w.owner.Stale().Do("POST", w.admins(), body{"name": "X", "email": "a@b.com"}).Want(t, 403, "reauth_required")
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action LIKE 'platform.tenant.admin_%' AND target_id = $1", w.id).Scan(&n); err != nil || n != 3 {
		t.Errorf("%d rows in the platform's log, %v", n, err)
	}
}

func TestDoubleSubmitAddsOneAdmin(t *testing.T) {
	w := newHospital(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { w.owner.Do("POST", w.admins(), body{"name": "Neha", "email": w.email}) })
	}
	wg.Wait()
	if got := w.owner.Do("GET", w.admins(), nil).Body["admins"].([]any); len(got) != 1 {
		t.Error(got)
	}
}

func TestEveryRouteIsGuarded(t *testing.T) {
	w := ready(t)
	public := map[string]bool{"/tenant": true, "/auth/login": true, "/auth/check/qr": true, "/auth/check/status": true, "/auth/check/question": true,
		"/auth/check/email": true, "/auth/check/code": true, "/auth/check/sum": true, "/verify/open": true, "/verify/resend": true,
		"/verify/code": true, "/verify/deny": true, "/invites/open": true, "/invites/accept": true,
		"/auth/reset/request": true, "/auth/reset/status": true, "/auth/reset/send": true, "/auth/reset/code": true, "/auth/reset/password": true,
		"/persona/redeem": true, "/display/{token}": true, "/display/{token}/stream": true, // the waiting-room TV
		"/lab/report": true, "/radiology/report": true} // patients' report links: the sealed token is the key
	early := map[string]bool{"/auth/me": true, "/auth/logout": true, "/auth/terms": true, "/auth/device/forget": true, "/auth/password": true}
	newcomer := w.visit()
	w.question(newcomer, w.ticket(newcomer), "new delhi").Want(t, 200, "")
	for _, r := range w.Routes {
		path, ok := strings.CutPrefix(r.Path, app)
		if !ok {
			continue
		}
		if r.Rule.Perm != "" && !hospitalauth.Known(r.Rule.Perm) {
			t.Errorf("%s: permission %q isn't in the catalogue", path, r.Rule.Perm)
		}
		if r.Rule.Public != public[path] || r.Rule.BeforeTerms != early[path] {
			t.Errorf("%s: public %v, before the terms %v", path, r.Rule.Public, r.Rule.BeforeTerms)
		}
		if r.Rule.Public {
			continue
		}
		w.visit().Do(r.Method, r.Path, body{}).Want(t, 401, "not_signed_in")
		if !r.Rule.BeforeTerms {
			newcomer.Do(r.Method, r.Path, body{}).Want(t, 403, "terms_required")
		}
	}
	// apitest's shortcut, which later steps use.
	w.Admin(w.slug).Do("GET", app+"/auth/me", nil).Want(t, 200, "")
}

func TestNoSecretInPlainText(t *testing.T) {
	w := newHospital(t)
	token := w.invite()
	w.visit().Do("POST", app+"/invites/accept", accept(token)).Want(t, 204, "")
	b := w.in()
	owner := testenv.Owner(t)
	for _, table := range []string{"users", "user_invites", "trusted_devices", "tenant_audit_log"} {
		rows, err := owner.Query(ctx, "SELECT to_jsonb(x) FROM "+table+" x WHERE tenant_id = $1", w.id)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var raw json.RawMessage
			if err := rows.Scan(&raw); err != nil {
				t.Fatal(err)
			}
			secrets := []string{token, password, "New Delhi", "new delhi"}
			for _, c := range b.Jar {
				secrets = append(secrets, c.Value)
			}
			for _, secret := range secrets {
				if strings.Contains(string(raw), secret) {
					t.Errorf("%s holds a secret: %s", table, raw)
				}
			}
		}
		rows.Close()
	}
}
