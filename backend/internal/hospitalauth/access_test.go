package hospitalauth_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"hms/internal/apitest"
	"hms/internal/platformauth"
)

const (
	newPassword = "green-Teapot-77-river"
	resets      = platformauth.Prefix + "/access/resets"
	personas    = platformauth.Prefix + "/access/personas"
)

// request asks for a reset from a new browser, which then holds the reset cookie.
func (w *world) request() *apitest.Browser {
	w.t.Helper()
	b := w.visit()
	if r := b.Do("POST", app+"/auth/reset/request", body{"login": w.email, "as": "admin"}).Want(w.t, 200, ""); r.Body["state"] != "pending" {
		w.t.Fatal(r.Raw)
	}
	return b
}

func status(t *testing.T, b *apitest.Browser) map[string]any {
	t.Helper()
	return b.Do("POST", app+"/auth/reset/status", body{}).Want(t, 200, "").Body
}

// requestID finds the hospital's newest request in the console's list.
func (w *world) requestID(console *apitest.Browser) (id, state string) {
	w.t.Helper()
	for _, r := range console.Do("GET", resets, nil).Want(w.t, 200, "").Body["requests"].([]any) {
		m := r.(map[string]any)
		if m["tenantId"] == w.id {
			return m["id"].(string), m["status"].(string)
		}
	}
	w.t.Fatal("no request")
	return "", ""
}

func (w *world) approve(console *apitest.Browser) apitest.Reply {
	w.t.Helper()
	id, _ := w.requestID(console)
	return console.Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{"confirmed": true})
}

func console0(id string) string { return console + id }

func (w *world) resetCode() string { return digits.FindString(w.lastMail("password reset code")) }

func TestResetJourney(t *testing.T) {
	w := ready(t)
	old := w.in()
	support := w.As("support")
	desk := w.request()
	if s := status(t, desk); s["state"] != "pending" || s["sentTo"] != nil {
		t.Fatal(s)
	}
	if w.audited("reset.requested") != 1 {
		t.Fatal("not audited")
	}
	id, state := w.requestID(support)
	if state != "pending" {
		t.Fatal(state)
	}
	// Refusals on the console's side.
	support.Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{}).Want(t, 422, "invalid_input")
	w.As("support").Stale().Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{"confirmed": true}).Want(t, 403, "reauth_required")
	w.As("finance").Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{"confirmed": true}).Want(t, 403, "forbidden")
	w.As("viewer").Do("GET", resets, nil).Want(t, 403, "forbidden")
	other := addHospital(t, w.Server, w.owner)
	support.Do("POST", console0(other.id)+"/resets/"+id+"/approve", body{"confirmed": true}).Want(t, 404, "not_found")
	// Nothing to do before approval.
	desk.Do("POST", app+"/auth/reset/send", body{}).Want(t, 409, "reset_wrong_step")

	support.Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{"confirmed": true}).Want(t, 204, "")
	support.Do("POST", console0(w.id)+"/resets/"+id+"/approve", body{"confirmed": true}).Want(t, 409, "already_decided")
	w.lastMail("reset is approved")
	s := status(t, desk)
	if s["state"] != "approved" || s["seconds"].(float64) < 290 || !strings.Contains(s["sentTo"].(string), "•••") {
		t.Fatal(s)
	}

	// The approval is no use in any other browser.
	thief := w.visit()
	thief.Do("POST", app+"/auth/reset/send", body{}).Want(t, 410, "reset_gone")
	if st := status(t, thief); st["state"] != "none" {
		t.Fatal(st)
	}
	thief.Jar[resetCookieName(w)] = &http.Cookie{Name: resetCookieName(w), Value: "made-up"}
	thief.Do("POST", app+"/auth/reset/send", body{}).Want(t, 410, "reset_gone")

	if r := desk.Do("POST", app+"/auth/reset/send", body{}).Want(t, 200, ""); r.Body["wait"].(float64) != 30 {
		t.Fatal(r.Raw)
	}
	code := w.resetCode()
	if r := desk.Do("POST", app+"/auth/reset/send", body{}).Want(t, 200, ""); r.Body["wait"].(float64) < 1 || w.mails("password reset code") != 1 {
		t.Fatal("sent again at once", r.Raw)
	}
	desk.Do("POST", app+"/auth/reset/password", body{"password": newPassword}).Want(t, 409, "reset_wrong_step")
	desk.Do("POST", app+"/auth/reset/code", body{"code": "12"}).Want(t, 422, "invalid_input")
	desk.Do("POST", app+"/auth/reset/code", body{"code": wrongCode(code)}).Want(t, 401, "bad_code")
	thief.Do("POST", app+"/auth/reset/code", body{"code": code}).Want(t, 410, "reset_gone")
	desk.Do("POST", app+"/auth/reset/code", body{"code": code}).Want(t, 204, "")

	if r := desk.Do("POST", app+"/auth/reset/password", body{"password": "password"}).Want(t, 422, "invalid_input"); r.Field("password") == "" {
		t.Fatal(r.Raw)
	}
	desk.Do("POST", app+"/auth/reset/password", body{"password": password}).Want(t, 422, "invalid_input")
	if r := desk.Do("POST", app+"/auth/reset/password", body{"password": newPassword}).Want(t, 200, ""); r.Body["sum"] == "" {
		t.Fatal(r.Raw)
	}
	wrong := desk.Do("POST", app+"/auth/reset/password", body{"password": newPassword, "answer": "999"}).Want(t, 200, "")
	if wrong.Body["done"] != false || wrong.Body["sum"] == "" {
		t.Fatal(wrong.Raw)
	}
	sum := wrong.Body["sum"].(string)
	if r := desk.Do("POST", app+"/auth/reset/password", body{"password": newPassword, "answer": solve(t, sum)}).Want(t, 200, ""); r.Body["done"] != true {
		t.Fatal(r.Raw)
	}
	// Used up: the same browser can't do it twice.
	desk.Do("POST", app+"/auth/reset/password", body{"password": newPassword, "answer": "1"}).Want(t, 410, "reset_gone")

	old.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	w.login(w.visit(), password).Want(t, 401, "bad_credentials")
	// Every device was forgotten too, so the new password still needs the second check.
	b := w.visit()
	ck, _ := w.login(b, newPassword).Want(t, 200, "").Body["check"].(map[string]any)
	if ck == nil {
		t.Fatal("no second check")
	}
	w.question(b, ck["ticket"].(string), "new delhi").Want(t, 200, "")
	w.lastMail("password was changed")
	for _, a := range []string{"reset.approved", "reset.window_opened", "otp.sent", "otp.failed", "otp.verified", "captcha.passed", "password.changed", "sessions.invalidated"} {
		if w.audited(a) != 1 {
			t.Errorf("%s audited %d times", a, w.audited(a))
		}
	}
	if _, state := w.requestID(support); state != "done" {
		t.Fatal(state)
	}
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action = 'platform.reset.approved' AND target_id = $1", w.id).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func resetCookieName(w *world) string { return "hms_tr_" + strings.ReplaceAll(w.id, "-", "") }

func TestResetRejected(t *testing.T) {
	w := ready(t)
	support := w.As("support")
	desk := w.request()
	id, _ := w.requestID(support)
	support.Do("POST", console0(w.id)+"/resets/"+id+"/reject", body{"reason": "x"}).Want(t, 422, "invalid_input")
	support.Do("POST", console0(w.id)+"/resets/"+id+"/reject", body{}).Want(t, 422, "invalid_input")
	support.Do("POST", console0(w.id)+"/resets/"+id+"/reject", body{"reason": "Owner says they didn't ask"}).Want(t, 204, "")
	if s := status(t, desk); s["state"] != "rejected" || s["reason"] != "Owner says they didn't ask" {
		t.Fatal(s)
	}
	desk.Do("POST", app+"/auth/reset/send", body{}).Want(t, 409, "reset_wrong_step")
	w.lastMail("was not approved")
	if w.audited("reset.rejected") != 1 {
		t.Fatal("not audited")
	}
}

// The backoff counts the typed email, known or not, so its answers tell nothing.
func TestResetBackoff(t *testing.T) {
	w := ready(t)
	// From the next noon IST: the count starts again each Indian day, and the steps below take 17 minutes.
	ist := time.FixedZone("IST", 19800)
	y, m, d := time.Now().In(ist).Date()
	noon := time.Until(time.Date(y, m, d+1, 12, 0, 0, 0, ist))
	for _, email := range []string{w.email, "nobody-" + w.slug + "@sun.com"} {
		ask := func() apitest.Reply {
			return w.visit().Do("POST", app+"/auth/reset/request", body{"login": email, "as": "admin"})
		}
		w.Ahead = noon
		ask().Want(t, 200, "")
		if r := ask().Want(t, 429, "try_later"); !strings.Contains(r.Raw, "5 min") {
			t.Fatal(r.Raw)
		}
		w.Ahead = noon + 6*time.Minute
		ask().Want(t, 200, "")
		if r := ask().Want(t, 429, "try_later"); !strings.Contains(r.Raw, "10 min") {
			t.Fatal(r.Raw)
		}
		w.Ahead = noon + 17*time.Minute
		ask().Want(t, 200, "")
		if r := ask().Want(t, 429, "try_later"); !strings.Contains(r.Raw, "20 min") {
			t.Fatal(r.Raw)
		}
		w.Ahead = noon + 25*time.Hour // a new day starts again at 5 minutes
		ask().Want(t, 200, "")
		if r := ask().Want(t, 429, "try_later"); !strings.Contains(r.Raw, "5 min") {
			t.Fatal(r.Raw)
		}
	}
	if w.audited("reset.rate_limited") != 4 || w.audited("reset.requested") != 4 {
		t.Fatal(w.audited("reset.rate_limited"), w.audited("reset.requested"))
	}
	// An unknown email waits like a real one.
	b := w.visit()
	b.Do("POST", app+"/auth/reset/request", body{"login": "x-" + w.slug + "@sun.com", "as": "admin"}).Want(t, 200, "")
	if s := status(t, b); s["state"] != "pending" {
		t.Fatal(s)
	}
}

// Each step ends when the 5 minutes do.
func TestResetExpiresAtEveryStep(t *testing.T) {
	steps := []struct {
		name string
		to   func(w *world, b *apitest.Browser)
		next func(b *apitest.Browser) apitest.Reply
	}{
		{"approved", func(*world, *apitest.Browser) {}, func(b *apitest.Browser) apitest.Reply {
			return b.Do("POST", app+"/auth/reset/send", body{})
		}},
		{"code sent", func(_ *world, b *apitest.Browser) { b.Do("POST", app+"/auth/reset/send", body{}).Want(t, 200, "") }, func(b *apitest.Browser) apitest.Reply {
			return b.Do("POST", app+"/auth/reset/code", body{"code": "123456"})
		}},
		{"code right", func(w *world, b *apitest.Browser) {
			b.Do("POST", app+"/auth/reset/send", body{}).Want(t, 200, "")
			b.Do("POST", app+"/auth/reset/code", body{"code": w.resetCode()}).Want(t, 204, "")
		}, func(b *apitest.Browser) apitest.Reply {
			return b.Do("POST", app+"/auth/reset/password", body{"password": newPassword})
		}},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			w := ready(t)
			desk := w.request()
			w.approve(w.As("owner")).Want(t, 204, "")
			step.to(w, desk)
			w.Ahead = resetWindowForTest + time.Second
			step.next(desk).Want(t, 410, "reset_expired")
			if s := status(t, desk); s["state"] != "expired" {
				t.Fatal(s)
			}
			if w.audited("reset.expired") != 1 {
				t.Fatal("not audited")
			}
		})
	}
	t.Run("never approved", func(t *testing.T) {
		w := ready(t)
		desk := w.request()
		w.Ahead = 24*time.Hour + time.Second
		owner := w.As("owner")
		if _, state := w.requestID(owner); state != "expired" {
			t.Fatal(state)
		}
		w.approve(owner).Want(t, 409, "already_decided")
		if s := status(t, desk); s["state"] != "expired" {
			t.Fatal(s)
		}
	})
}

const resetWindowForTest = 5 * time.Minute

func TestResetCodeTries(t *testing.T) {
	w := ready(t)
	desk := w.request()
	w.approve(w.As("support")).Want(t, 204, "")
	desk.Do("POST", app+"/auth/reset/send", body{}).Want(t, 200, "")
	code := w.resetCode()
	for range 4 {
		desk.Do("POST", app+"/auth/reset/code", body{"code": wrongCode(code)}).Want(t, 401, "bad_code")
	}
	desk.Do("POST", app+"/auth/reset/code", body{"code": wrongCode(code)}).Want(t, 410, "reset_failed")
	desk.Do("POST", app+"/auth/reset/code", body{"code": code}).Want(t, 409, "reset_wrong_step")
	if s := status(t, desk); s["state"] != "failed" {
		t.Fatal(s)
	}
}

// A new request replaces the one before, and works only in its own browser.
func TestResetReplaced(t *testing.T) {
	w := ready(t)
	first := w.request()
	w.Ahead = 6 * time.Minute
	second := w.request()
	if s := status(t, first); s["state"] != "replaced" {
		t.Fatal(s)
	}
	w.approve(w.As("support")).Want(t, 204, "")
	if s := status(t, second); s["state"] != "approved" {
		t.Fatal(s)
	}
	first.Do("POST", app+"/auth/reset/send", body{}).Want(t, 409, "reset_wrong_step")
}

// Staff and invited people get the same answer, and nothing reaches the console.
func TestResetOnlyForActiveAdmins(t *testing.T) {
	w := newHospital(t)
	w.invite()
	w.visit().Do("POST", app+"/auth/reset/request", body{"login": w.email, "as": "admin"}).Want(t, 200, "")
	staff := w.Staff(w.slug)
	var email string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT email FROM users WHERE id = $1", staff.UserID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	w.visit().Do("POST", app+"/auth/reset/request", body{"login": email, "as": "admin"}).Want(t, 200, "")
	w.visit().Do("POST", app+"/auth/reset/request", body{"login": "not an email", "as": "admin"}).Want(t, 422, "invalid_input")
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM access_requests WHERE tenant_id = $1", w.id).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

// Persona access.

func (w *world) allow(b *apitest.Browser, hours int) {
	w.t.Helper()
	if r := b.Do("PUT", app+"/account/support-access", body{"allow": true, "hours": hours}).Want(w.t, 200, ""); r.Body["allowed"] != true {
		w.t.Fatal(r.Raw)
	}
}

func (w *world) startPersona(console *apitest.Browser, write bool) apitest.Reply {
	w.t.Helper()
	return console.Do("POST", console0(w.id)+"/personas", body{"userId": w.user, "reason": "Ticket 42: bills look wrong", "write": write})
}

func codeOf(t *testing.T, r apitest.Reply) string {
	t.Helper()
	_, code, ok := strings.Cut(r.Body["url"].(string), "/persona#")
	if !ok {
		t.Fatal(r.Raw)
	}
	return code
}

// persona opens the support session in a new browser.
func (w *world) persona(console *apitest.Browser, write bool) *apitest.Browser {
	w.t.Helper()
	b := w.visit()
	r := b.Do("POST", app+"/persona/redeem", body{"code": codeOf(w.t, w.startPersona(console, write).Want(w.t, 201, ""))}).Want(w.t, 200, "")
	p, _ := r.Body["me"].(map[string]any)["persona"].(map[string]any)
	if p == nil || !strings.HasPrefix(p["by"].(string), "Test ") || p["write"] != write {
		w.t.Fatal(r.Raw)
	}
	return b
}

func TestPersonaJourney(t *testing.T) {
	w := ready(t)
	admin := w.in()
	support := w.As("support")
	w.startPersona(support, false).Want(t, 403, "no_consent")

	// Asking for consent: once an hour.
	support.Do("POST", console0(w.id)+"/admins/"+w.user+"/ask-consent", body{}).Want(t, 204, "")
	support.Do("POST", console0(w.id)+"/admins/"+w.user+"/ask-consent", body{}).Want(t, 429, "too_soon")
	w.lastMail("asks for access")

	if r := admin.Do("GET", app+"/account/support-access", nil).Want(t, 200, ""); r.Body["allowed"] != false {
		t.Fatal(r.Raw)
	}
	admin.Do("PUT", app+"/account/support-access", body{"allow": true, "hours": 5}).Want(t, 422, "invalid_input")
	w.allow(admin, 24)
	admins := support.Do("GET", w.admins(), nil).Want(t, 200, "").Body["admins"].([]any)
	if a := admins[0].(map[string]any); a["support"] != true || a["supportUntil"] == nil {
		t.Fatal(a)
	}

	// Refusals.
	w.As("support").Stale().Do("POST", console0(w.id)+"/personas", body{"userId": w.user, "reason": "Ticket 42", "write": false}).Want(t, 403, "reauth_required")
	w.As("finance").Do("POST", console0(w.id)+"/personas", body{"userId": w.user, "reason": "Ticket 42", "write": false}).Want(t, 403, "forbidden")
	w.As("viewer").Do("GET", personas, nil).Want(t, 403, "forbidden")
	support.Do("POST", console0(w.id)+"/personas", body{"userId": w.user, "reason": ""}).Want(t, 422, "invalid_input")
	other := addHospital(t, w.Server, w.owner)
	support.Do("POST", console0(other.id)+"/personas", body{"userId": w.user, "reason": "Ticket 42"}).Want(t, 404, "not_found")

	p := w.persona(support, false)
	if me := p.Do("GET", app+"/auth/me", nil).Want(t, 200, "").Body; me["persona"] == nil || me["user"].(map[string]any)["id"] != w.user {
		t.Fatal(me)
	}
	// The admin's own session lives on.
	if me := admin.Do("GET", app+"/auth/me", nil).Want(t, 200, "").Body; me["persona"] != nil {
		t.Fatal(me)
	}
	p.Do("GET", app+"/account/support-access", nil).Want(t, 200, "")
	p.Do("PUT", app+"/account/support-access", body{"allow": true, "hours": 0}).Want(t, 403, "not_in_support_session")
	p.Do("POST", app+"/auth/terms", body{"version": "x"}).Want(t, 403, "not_in_support_session")

	// Read-only: every write is refused before anything else looks at it.
	for _, r := range w.Routes {
		path, ok := strings.CutPrefix(r.Path, app)
		if !ok || r.Rule.Public || r.Method == "GET" || r.Rule.ReadOnlyOK {
			continue
		}
		got := p.Do(r.Method, r.Path, body{})
		if got.Code != 403 || (got.ErrCode() != "read_only" && got.ErrCode() != "not_in_support_session") {
			t.Errorf("%s %s: %s", r.Method, path, got.Raw)
		}
	}

	// The support cookie is worthless on the console and at another hospital.
	stolen := w.From(apitest.Console)
	for _, c := range p.Jar {
		stolen.Cookie = &http.Cookie{Name: "hms_ps", Value: c.Value}
	}
	stolen.Do("GET", platformauth.Prefix+"/auth/me", nil).Want(t, 401, "not_signed_in")
	elsewhere := other.visit()
	for _, c := range p.Jar {
		elsewhere.Cookie = &http.Cookie{Name: strings.Replace(c.Name, strings.ReplaceAll(w.id, "-", ""), strings.ReplaceAll(other.id, "-", ""), 1), Value: c.Value}
	}
	elsewhere.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")

	// The console sees it; the hospital sees it in its own list and log.
	if list := support.Do("GET", personas, nil).Want(t, 200, "").Body["sessions"].([]any); !hasSession(list, w.id, "active") {
		t.Fatal(list)
	}
	if visits := admin.Do("GET", app+"/account/support-access", nil).Want(t, 200, "").Body["sessions"].([]any); len(visits) != 1 {
		t.Fatal(visits)
	}
	if w.audited("support_session.started") != 1 {
		t.Fatal("not in the hospital's log")
	}

	// Exit.
	p.Do("POST", app+"/auth/logout", body{}).Want(t, 204, "")
	p.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	admin.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	var by string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT details->>'supportBy' FROM tenant_audit_log WHERE tenant_id = $1 AND action = 'support_session.ended'", w.id).Scan(&by); err != nil || by != "Test support" {
		t.Fatal(by, err)
	}
	for _, a := range []string{"platform.persona.started", "platform.persona.opened", "platform.persona.ended"} {
		var n int
		if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action = $1 AND target_id = $2", a, w.id).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d %v", a, n, err)
		}
	}
}

func hasSession(list []any, tenant, status string) bool {
	for _, s := range list {
		m := s.(map[string]any)
		if m["tenantId"] == tenant && m["status"] == status {
			return true
		}
	}
	return false
}

func TestPersonaCode(t *testing.T) {
	w := ready(t)
	w.allow(w.in(), 0)
	support := w.As("support")
	code := codeOf(t, w.startPersona(support, false).Want(t, 201, ""))
	w.visit().Do("POST", app+"/persona/redeem", body{"code": code}).Want(t, 200, "")
	w.visit().Do("POST", app+"/persona/redeem", body{"code": code}).Want(t, 410, "persona_code_invalid")

	late := codeOf(t, w.startPersona(support, false).Want(t, 201, ""))
	w.Ahead = 61 * time.Second
	w.visit().Do("POST", app+"/persona/redeem", body{"code": late}).Want(t, 410, "persona_code_invalid")
	w.visit().Do("POST", app+"/persona/redeem", body{"code": "made-up"}).Want(t, 410, "persona_code_invalid")

	// A code from one hospital opens nothing at another.
	other := addHospital(t, w.Server, w.owner)
	w.Ahead = 0
	stray := codeOf(t, w.startPersona(support, false).Want(t, 201, ""))
	other.visit().Do("POST", app+"/persona/redeem", body{"code": stray}).Want(t, 410, "persona_code_invalid")
}

func TestPersonaEnds(t *testing.T) {
	t.Run("after 30 minutes", func(t *testing.T) {
		w := ready(t)
		w.allow(w.in(), 0)
		p := w.persona(w.As("support"), false)
		w.Ahead = 30*time.Minute + time.Second
		p.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	})
	t.Run("from the console", func(t *testing.T) {
		w := ready(t)
		w.allow(w.in(), 0)
		support := w.As("support")
		p := w.persona(support, false)
		var id string
		for _, s := range support.Do("GET", personas, nil).Want(t, 200, "").Body["sessions"].([]any) {
			if m := s.(map[string]any); m["tenantId"] == w.id {
				id = m["id"].(string)
			}
		}
		w.As("viewer").Do("POST", console0(w.id)+"/personas/"+id+"/end", body{}).Want(t, 403, "forbidden")
		support.Do("POST", console0(w.id)+"/personas/"+id+"/end", body{}).Want(t, 204, "")
		support.Do("POST", console0(w.id)+"/personas/"+id+"/end", body{}).Want(t, 404, "not_found")
		p.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	})
	t.Run("consent turned off", func(t *testing.T) {
		w := ready(t)
		admin := w.in()
		w.allow(admin, 0)
		p := w.persona(w.As("support"), false)
		admin.Do("PUT", app+"/account/support-access", body{"allow": false}).Want(t, 200, "")
		p.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
		w.startPersona(w.As("support"), false).Want(t, 403, "no_consent")
	})
	t.Run("consent ran out", func(t *testing.T) {
		w := ready(t)
		w.allow(w.in(), 24)
		w.Ahead = 25 * time.Hour
		w.startPersona(w.As("support"), false).Want(t, 403, "no_consent")
	})
	t.Run("a second session replaces the first", func(t *testing.T) {
		w := ready(t)
		w.allow(w.in(), 0)
		first := w.persona(w.As("support"), false)
		w.persona(w.As("owner"), false)
		first.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
	})
}

// With "allow changes" writes go through, and the hospital's log marks them as the HMS team's.
func TestPersonaWrite(t *testing.T) {
	w := ready(t)
	w.allow(w.in(), 0)
	p := w.persona(w.As("support"), true)
	if r := p.Do("DELETE", app+"/subscription/plan-change", nil); r.ErrCode() == "read_only" {
		t.Fatal(r.Raw)
	}
	p.Do("PUT", app+"/account/support-access", body{"allow": false}).Want(t, 403, "not_in_support_session")
	p.Do("POST", app+"/auth/device/forget", body{}).Want(t, 403, "not_in_support_session")
}

func TestDoubleSubmits(t *testing.T) {
	w := ready(t)
	admin := w.in()
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Go(func() {
			codes[i] = w.visit().Do("POST", app+"/auth/reset/request", body{"login": w.email, "as": "admin"}).Code
		})
	}
	wg.Wait()
	var n, live int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*), count(*) FILTER (WHERE status = 'pending') FROM access_requests WHERE tenant_id = $1", w.id).Scan(&n, &live); err != nil || n != 1 || live != 1 {
		t.Fatal(codes, n, live, err)
	}
	for i := range codes {
		wg.Go(func() {
			codes[i] = admin.Do("PUT", app+"/account/support-access", body{"allow": true, "hours": 24}).Code
		})
	}
	wg.Wait()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM persona_consents WHERE tenant_id = $1 AND revoked_at IS NULL", w.id).Scan(&n); err != nil || n != 1 {
		t.Fatal(codes, n, err)
	}
	for _, c := range codes {
		if c != 200 {
			t.Fatal(codes)
		}
	}
}

func TestHospitalAuditLog(t *testing.T) {
	w := ready(t)
	admin := w.in()
	w.allow(admin, 24) // written to the log as consent.changed or similar
	p := w.persona(w.As("support"), false)
	p.Do("GET", app+"/audit", nil).Want(t, 200, "") // a support session may read it
	p.Do("GET", app+"/audit.csv", nil).Want(t, 403, "not_in_support_session")

	r := admin.Do("GET", app+"/audit", nil).Want(t, 200, "").Body
	rows := r["rows"].([]any)
	if len(rows) == 0 || r["next"] != "" {
		t.Fatal(r)
	}
	var support map[string]any
	for _, row := range rows {
		m := row.(map[string]any)
		if m["action"] == "support_session.started" {
			support = m
		}
		if m["by"] == "Test support" {
			t.Fatal("a platform member's name never reaches the hospital's list:", m)
		}
	}
	if support == nil {
		t.Fatal("the support session isn't in the hospital's log:", rows)
	}
	if d := support["details"].(map[string]any); !strings.HasPrefix(fmt.Sprint(d["by"], d["supportBy"]), "Test") {
		t.Fatal("who from HMS opened it is in the details:", d)
	}
	if people := r["people"].([]any); len(people) == 0 {
		t.Fatal(r)
	}
	mine := admin.Do("GET", app+"/audit?user="+w.user, nil).Want(t, 200, "").Body["rows"].([]any)
	for _, row := range mine {
		if row.(map[string]any)["userId"] != w.user {
			t.Fatal(row)
		}
	}
	admin.Do("GET", app+"/audit?to=2020-01-01&from=2021-01-01", nil).Want(t, 422, "invalid_input")
	staff := w.Staff(w.slug)
	staff.Do("GET", app+"/audit", nil).Want(t, 403, "forbidden")
	staff.Do("GET", app+"/audit.csv", nil).Want(t, 403, "forbidden")

	// Another hospital's log stays its own.
	other := ready(t)
	for _, row := range other.in().Do("GET", app+"/audit", nil).Want(t, 200, "").Body["rows"].([]any) {
		if row.(map[string]any)["action"] == "support_session.started" {
			t.Fatal("saw another hospital's row")
		}
	}

	csv := admin.Do("GET", app+"/audit.csv", nil)
	if csv.Code != 200 || !strings.Contains(csv.Raw, "support_session.started") || !strings.HasPrefix(csv.Raw, "Time (IST)") {
		t.Fatal(csv.Code, csv.Raw)
	}
	if n := admin.Do("GET", app+"/audit?action=audit.exported", nil).Want(t, 200, "").Body["rows"].([]any); len(n) != 1 {
		t.Fatal("the export is logged:", n)
	}
}
