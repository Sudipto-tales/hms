package hospitalauth_test

import (
	"testing"
	"time"

	"hms/internal/apitest"
	pw "hms/internal/password"
)

// The hospital's Settings › Security take effect on sign-in, on every request and on support sessions.

func (w *world) setPolicy(t *testing.T, idle int, staff bool, support string) {
	t.Helper()
	admin := w.in()
	admin.Do("POST", app+"/auth/reauth", body{"password": password}).Want(t, 204, "")
	admin.Do("PUT", app+"/settings/security", body{"idleMinutes": idle, "staffSecondCheck": staff, "supportAccess": support}).Want(t, 200, "")
}

func TestReauth(t *testing.T) {
	w := ready(t)
	admin := w.in()
	save := func() apitest.Reply {
		return admin.Do("PUT", app+"/settings/security", body{"idleMinutes": 20, "staffSecondCheck": false, "supportAccess": "approval"})
	}
	save().Want(t, 403, "reauth_required")
	if r := admin.Do("POST", app+"/auth/reauth", body{"password": "wrong-password-1"}); r.Code != 422 || r.Field("password") == "" {
		t.Fatal(r.Raw)
	}
	save().Want(t, 403, "reauth_required")
	admin.Do("POST", app+"/auth/reauth", body{"password": password}).Want(t, 204, "")
	save().Want(t, 200, "")
	// Good for 5 minutes only.
	w.Ahead += 5*time.Minute + time.Second
	admin.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	save().Want(t, 403, "reauth_required")
	if w.audited("reauth.passed") != 1 || w.audited("reauth.failed") != 1 {
		t.Error("not audited")
	}
	// Wrong again and again: signed out.
	for range 10 {
		if r := admin.Do("POST", app+"/auth/reauth", body{"password": "wrong-password-1"}); r.Code == 401 {
			break
		}
	}
	admin.Do("GET", app+"/auth/me", nil).Want(t, 401, "not_signed_in")
}

func TestSupportCantReauth(t *testing.T) {
	w := ready(t)
	w.allow(w.in(), 24)
	visit := w.persona(w.As("support"), true)
	visit.Do("POST", app+"/auth/reauth", body{"password": password}).Want(t, 403, "not_in_support_session")
}

func TestIdleSignOutFollowsTheHospital(t *testing.T) {
	w := ready(t)
	w.setPolicy(t, 10, false, "approval")
	b := w.in()
	if r := b.Do("GET", app+"/auth/me", nil).Want(t, 200, ""); r.Body["idleMinutes"] != 10.0 {
		t.Fatal(r.Raw)
	}
	w.Ahead += 9 * time.Minute
	b.Do("GET", app+"/auth/me", nil).Want(t, 200, "")
	w.Ahead += 10*time.Minute + time.Second
	r := b.Do("GET", app+"/auth/me", nil).Want(t, 401, "idle_timeout")
	if msg := r.Body["error"].(map[string]any)["message"]; msg != "Signed out after 10 minutes without activity." {
		t.Error(msg)
	}
	if w.audited("settings.security_saved") != 1 {
		t.Error("not audited")
	}
}

func TestStaffSecondCheck(t *testing.T) {
	w := ready(t)
	hash, err := pw.Hash(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	staff := "desk-" + w.slug + "@sun.com"
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO users (tenant_id, name, email, status, password_hash) VALUES ($1, 'Desk', $2, 'active', $3)", w.id, staff, hash); err != nil {
		t.Fatal(err)
	}
	signIn := func() map[string]any {
		r := w.visit().Do("POST", app+"/auth/login", body{"email": staff, "password": password}).Want(t, 200, "")
		ck, _ := r.Body["check"].(map[string]any)
		return ck
	}
	if signIn() != nil {
		t.Fatal("staff asked for a second check by default")
	}
	w.setPolicy(t, 30, true, "approval")
	if signIn() == nil {
		t.Fatal("staff not asked for the second check once the hospital turned it on")
	}
}

func TestSupportNeverRefusesPersonas(t *testing.T) {
	w := ready(t)
	w.allow(w.in(), 24)
	support := w.As("support")
	w.setPolicy(t, 30, false, "never")
	w.startPersona(support, false).Want(t, 403, "support_off")
	w.setPolicy(t, 30, false, "approval")
	w.startPersona(support, false).Want(t, 201, "")
}

func TestSupportCantChangeSecurity(t *testing.T) {
	w := ready(t)
	w.allow(w.in(), 24)
	visit := w.persona(w.As("support"), true)
	visit.Do("PUT", app+"/settings/security", body{"idleMinutes": 30, "staffSecondCheck": false, "supportAccess": "approval"}).Want(t, 403, "not_in_support_session")
	if w.audited("settings.security_saved") != 0 {
		t.Error("saved")
	}
}
