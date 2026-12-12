package platformauth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/dashboard"
	"hms/internal/hospitalauth"
	"hms/internal/httpapi"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/provision"
	"hms/internal/subscription"
	"hms/internal/tenant"
	"hms/internal/testenv"
	"hms/internal/usage"
)

const (
	console  = "http://admin.localhost:5173"
	password = "blue-Kettle-42-moon"
)

type outbox struct {
	mu   sync.Mutex
	all  []mailer.Message
	down bool
}

func (o *outbox) Send(_ context.Context, m mailer.Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down {
		return fmt.Errorf("mail server down")
	}
	o.all = append(o.all, m)
	return nil
}

func (o *outbox) count(to, subject string) (n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, m := range o.all {
		if m.To == to && strings.Contains(m.Subject, subject) {
			n++
		}
	}
	return n
}

type server struct {
	t      *testing.T
	deps   *platform.Deps
	auth   *platformauth.Service
	mux    chi.Router
	routes []access.Route
	mail   *outbox
	now    time.Time
}

func newServer(t *testing.T) *server {
	t.Helper()
	cfg, deps := testenv.Open(t)
	if _, err := testenv.Owner(t).Exec(context.Background(), "TRUNCATE platform_users CASCADE"); err != nil {
		t.Fatal(err)
	}
	box, err := crypto.New(cfg.MasterKeys)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, deps: deps, mail: &outbox{}, now: time.Now()}
	s.auth = platformauth.New(deps.DB, deps.Redis, box, s.mail, cfg.ConsoleURL, true, func() time.Time { return s.now })
	tenants, err := tenant.Open(cfg, deps, testenv.Files(t, cfg, deps))
	if err != nil {
		t.Fatal(err)
	}
	mods := modules.Open(deps, tenants)
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: s.mail, Tenants: tenants, Modules: mods, Now: time.Now}
	s.mux, s.routes = httpapi.NewRouter(cfg, deps, s.auth, tenants, mods, people, &provision.Service{}, &notify.Service{}, &subscription.Service{}, &usage.Service{}, &dashboard.Service{})
	return s
}

// Distinct addresses per run, so rate limits from one test don't reach another.
var lastIP atomic.Uint32

func init() { lastIP.Store(uint32(time.Now().UnixNano() & 0xffffff)) }

type browser struct {
	s      *server
	ip     string
	agent  string
	cookie *http.Cookie
	origin string
}

func (s *server) browser() *browser {
	n := lastIP.Add(1)
	return &browser{s: s, ip: fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255), agent: "Firefox", origin: console}
}

type reply struct {
	code int
	head http.Header
	raw  string
	body map[string]any
}

func (b *browser) do(method, path string, body any) reply {
	b.s.t.Helper()
	var buf bytes.Buffer
	if raw, ok := body.(string); ok {
		buf.WriteString(raw)
	} else if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			b.s.t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, platformauth.Prefix+path, &buf)
	r.RemoteAddr = b.ip + ":1234"
	r.Header.Set("User-Agent", b.agent)
	r.Header.Set("Content-Type", "application/json")
	if b.origin != "" {
		r.Header.Set("Origin", b.origin)
	}
	if b.cookie != nil {
		r.AddCookie(b.cookie)
	}
	w := httptest.NewRecorder()
	b.s.mux.ServeHTTP(w, r)
	out := reply{code: w.Code, head: w.Header(), raw: w.Body.String()}
	if strings.HasPrefix(out.raw, "{") {
		if err := json.Unmarshal(w.Body.Bytes(), &out.body); err != nil {
			b.s.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return out
}

func (b *browser) post(path string, body any) reply { b.s.t.Helper(); return b.do("POST", path, body) }

func (r reply) err() map[string]any { e, _ := r.body["error"].(map[string]any); return e }

func (r reply) field(name string) string {
	f, _ := r.err()["fields"].(map[string]any)
	v, _ := f[name].(string)
	return v
}

// want checks the status and, for failures, the error code.
func (r reply) want(t *testing.T, code int, errCode string) reply {
	t.Helper()
	got, _ := r.err()["code"].(string)
	if r.code != code || got != errCode {
		t.Fatalf("got %d %s, want %d %s", r.code, r.raw, code, errCode)
	}
	return r
}

func (b *browser) keep(r reply) reply {
	for _, c := range (&http.Response{Header: r.head}).Cookies() {
		b.cookie = &http.Cookie{Name: c.Name, Value: c.Value}
	}
	return r
}

type person struct {
	id, email, secret string
	recovery          []string
}

type body = map[string]any

// code moves the clock on first: each code works only once.
func (s *server) code(p *person) string {
	s.t.Helper()
	s.now = s.now.Add(30 * time.Second)
	c, err := totp.GenerateCode(p.secret, s.now)
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

func (s *server) wrongCode(p *person) string {
	if c := s.code(p); c != "000000" {
		return "000000"
	}
	return "000001"
}

// setUp walks through the invite link and leaves b signed in.
func (b *browser) setUp(link string, p *person) reply {
	t := b.s.t
	t.Helper()
	_, token, _ := strings.Cut(link, "#")
	ticket := b.post("/invites/accept", body{"token": token, "password": password}).want(t, 200, "").body["ticket"]
	p.secret = b.post("/mfa/setup", body{"ticket": ticket}).want(t, 200, "").body["secret"].(string)
	r := b.keep(b.post("/mfa/confirm", body{"ticket": ticket, "code": b.s.code(p)}).want(t, 200, ""))
	p.recovery = nil
	for _, c := range r.body["recoveryCodes"].([]any) {
		p.recovery = append(p.recovery, c.(string))
	}
	p.id = r.body["user"].(map[string]any)["id"].(string)
	return r
}

func (s *server) owner() (*browser, *person) {
	s.t.Helper()
	p := &person{email: "owner." + uuid.NewString()[:8] + "@hms.com"}
	link, sent, err := s.auth.CreateOwner(context.Background(), "Asha Owner", p.email)
	if err != nil || !sent {
		s.t.Fatal(err)
	}
	b := s.browser()
	b.setUp(link, p)
	return b, p
}

func (b *browser) password(p *person, pw string) reply {
	b.s.t.Helper()
	return b.post("/auth/login", body{"email": p.email, "password": pw})
}

func (b *browser) signIn(p *person) reply {
	t := b.s.t
	t.Helper()
	ticket := b.password(p, password).want(t, 200, "").body["ticket"]
	return b.keep(b.post("/auth/mfa", body{"ticket": ticket, "code": b.s.code(p)}).want(t, 200, ""))
}

func (b *browser) reauth(p *person) {
	b.s.t.Helper()
	b.post("/auth/reauth", body{"password": password, "code": b.s.code(p)}).want(b.s.t, 204, "")
}

var linkIn = func(m mailer.Message) string {
	_, rest, _ := strings.Cut(m.Text, console)
	link, _, _ := strings.Cut(rest, "\n")
	return console + link
}

// member invites someone and sets them up, through the API only.
func (s *server) member(owner *browser, op *person, role string) (*browser, *person) {
	s.t.Helper()
	p := &person{email: role + "." + uuid.NewString()[:8] + "@hms.com"}
	owner.reauth(op)
	owner.post("/team", body{"name": "Team " + role, "email": p.email, "role": role}).want(s.t, 201, "")
	b := s.browser()
	b.setUp(linkIn(s.mail.all[len(s.mail.all)-1]), p)
	return b, p
}

func (s *server) audited(user, action string) int {
	s.t.Helper()
	var n int
	if err := s.deps.DB.QueryRow(context.Background(),
		"SELECT count(*) FROM platform_audit_log WHERE user_id::text = $1 AND action = $2", user, action).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *server) wantAudit(p *person, actions ...string) {
	s.t.Helper()
	for _, a := range actions {
		if s.audited(p.id, a) == 0 {
			s.t.Errorf("no audit row %s", a)
		}
	}
}

func (s *server) wantMail(to, subject string) {
	s.t.Helper()
	for range 100 { // sent in the background
		if s.mail.count(to, subject) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Errorf("no email %q to %s", subject, to)
}

func TestJourney(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	if len(op.recovery) != 10 {
		t.Fatal(op.recovery)
	}

	me := owner.do("GET", "/auth/me", nil).want(t, 200, "")
	u := me.body["user"].(map[string]any)
	if u["role"] != "owner" || u["email"] != op.email || !slices.Contains(me.body["permissions"].([]any), any("team:manage")) {
		t.Fatal(me.raw)
	}

	owner.post("/auth/logout", nil).want(t, 204, "")
	owner.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
	owner.signIn(op)
	owner.do("GET", "/auth/me", nil).want(t, 200, "")

	finance, fp := s.member(owner, op, "finance")
	if got := finance.do("GET", "/auth/me", nil).want(t, 200, "").body["user"].(map[string]any)["role"]; got != "finance" {
		t.Fatal(got)
	}
	team := owner.do("GET", "/team", nil).want(t, 200, "")
	if n := len(team.body["members"].([]any)); n != 2 || !strings.Contains(team.raw, fp.email) {
		t.Fatal(team.raw)
	}

	other := s.browser()
	other.signIn(op)
	owner.do("GET", "/auth/me", nil).want(t, 401, "signed_in_elsewhere")
	other.do("GET", "/auth/me", nil).want(t, 200, "")
	s.wantMail(op.email, "New sign-in")

	s.wantAudit(op, "platform.owner.created", "platform.invite.password_set", "platform.account.activated",
		"platform.login.success", "platform.logout", "platform.reauth", "platform.team.invited", "platform.session.evicted")
	err := pgx.BeginTxFunc(context.Background(), s.deps.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead},
		func(tx pgx.Tx) error { return audit.Verify(context.Background(), tx) })
	if err != nil {
		t.Fatal(err)
	}
}

func TestNoAlertFromAKnownPlace(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	owner.signIn(op)
	time.Sleep(50 * time.Millisecond)
	if s.mail.count(op.email, "New sign-in") != 0 {
		t.Fatal("alert for the browser used at setup")
	}
}

// Every field of every form.
func TestBadInput(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	owner.reauth(op)
	good := map[string]body{
		"/auth/login":     {"email": "a@b.in", "password": "x"},
		"/auth/mfa":       {"ticket": "t", "code": "123456"},
		"/auth/reauth":    {"password": "x", "code": "123456"},
		"/invites/accept": {"token": "t", "password": "x"},
		"/mfa/setup":      {"ticket": "t"},
		"/mfa/confirm":    {"ticket": "t", "code": "123456"},
		"/team":           {"name": "Ravi", "email": "ravi@hms.com", "role": "viewer"},
	}
	bad := map[string][]any{
		"email":    {"", "   ", "nope", "a@b", "a@b.in\nBcc: c@d.in", "Ravi <a@b.in>", strings.Repeat("a", 300) + "@b.in", "a\x00@b.in"},
		"password": {"", strings.Repeat("x", 129)},
		"ticket":   {"", strings.Repeat("x", 101)},
		"token":    {"", strings.Repeat("x", 101)},
		"code":     {"", "12345", "1234567", "abcdef", "12345'", "' OR 1=1"},
		"name":     {"", "  ", strings.Repeat("a", 101), "a\nb", "a\x00b", "a\u202eb"},
		"role":     {"", "admin", "Owner", "owner,viewer"},
	}
	countUsers := func() (n int) {
		if err := s.deps.DB.QueryRow(context.Background(), "SELECT count(*) FROM platform_users").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := countUsers()
	for path, fields := range good {
		for field := range fields {
			values := append([]any{nil, 5, true, []string{"x"}, body{"x": 1}}, bad[field]...)
			for _, v := range values {
				b := body{}
				for k, x := range fields {
					b[k] = x
				}
				b[field] = v
				r := owner.post(path, b)
				if r.code != 422 || r.field(field) == "" {
					t.Errorf("%s %s=%.30q: %d %s", path, field, fmt.Sprint(v), r.code, r.raw)
				}
				if s, ok := v.(string); ok && len(s) > 20 && strings.Contains(r.raw, s) {
					t.Errorf("%s %s: value echoed back", path, field)
				}
			}
			missing := body{}
			for k, x := range fields {
				if k != field {
					missing[k] = x
				}
			}
			if r := owner.post(path, missing); r.code != 422 || r.field(field) == "" {
				t.Errorf("%s without %s: %d %s", path, field, r.code, r.raw)
			}
		}
		extra := body{"status": "active"}
		for k, x := range fields {
			extra[k] = x
		}
		if r := owner.post(path, extra); r.code != 422 || r.field("status") == "" {
			t.Errorf("%s unknown field: %d %s", path, r.code, r.raw)
		}
		for raw, code := range map[string]int{"": 400, "{": 400, "[]": 400, `"x"`: 400,
			`{"x":"` + strings.Repeat("a", 70000) + `"}`: 413} {
			if r := owner.post(path, raw); r.code != code {
				t.Errorf("%s body %.10q: %d %s", path, raw, r.code, r.raw)
			}
		}
	}
	if countUsers() != before {
		t.Error("bad input created a user")
	}
}

func TestEveryRouteIsDeclaredAndGuarded(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	var declared []string
	for _, r := range s.routes {
		declared = append(declared, r.Method+" "+r.Path)
	}
	err := chi.Walk(s.mux, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if key := method + " " + route; route != "/api/healthz" && !slices.Contains(declared, key) {
			t.Errorf("%s doesn't declare its permission", key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	public := []string{"/auth/login", "/auth/mfa", "/invites/accept", "/mfa/setup", "/mfa/confirm"}
	as := map[string]*browser{"owner": owner}
	for _, role := range platformauth.Roles[1:] {
		as[role], _ = s.member(owner, op, role)
	}
	for _, r := range s.routes {
		if strings.HasPrefix(r.Path, tenant.Prefix) {
			continue // hospital routes: internal/tenant
		}
		path := strings.ReplaceAll(strings.TrimPrefix(r.Path, platformauth.Prefix), "{id}", uuid.NewString())
		if r.Rule.Public != slices.Contains(public, path) {
			t.Errorf("%s public: %v", path, r.Rule.Public)
		}
		if r.Rule.Public || path == "/auth/logout" {
			continue
		}
		s.browser().do(r.Method, path, body{}).want(t, 401, "not_signed_in")
		for role, b := range as {
			refused := b.do(r.Method, path, body{}).err()["code"] == "forbidden"
			if allowed := r.Rule.Perm == "" || platformauth.Can(role, r.Rule.Perm); refused == allowed {
				t.Errorf("%s %s as %s: refused=%v", r.Method, path, role, refused)
			}
		}
	}
}

func TestChangedRoleAndDisabledAccountTakeEffectAtOnce(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	b, p := s.member(owner, op, "owner")
	set := func(column, value string) {
		if _, err := s.deps.DB.Exec(context.Background(),
			"UPDATE platform_users SET "+column+" = $1 WHERE id = $2", value, p.id); err != nil {
			t.Fatal(err)
		}
	}
	b.do("GET", "/team", nil).want(t, 200, "")
	set("role", "viewer")
	b.do("GET", "/team", nil).want(t, 403, "forbidden")
	set("status", "disabled")
	b.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
	b.password(p, password).want(t, 401, "bad_credentials")
}

func TestLock(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	lockTime := 15 * time.Minute
	for round := range 2 {
		for range 5 {
			s.browser().password(p, "wrong").want(t, 401, "bad_credentials")
		}
		// Right password, locked account: same answer, so the lock reveals nothing.
		s.browser().password(p, password).want(t, 401, "bad_credentials")
		s.now = s.now.Add(lockTime - time.Second)
		s.browser().password(p, password).want(t, 401, "bad_credentials")
		s.now = s.now.Add(2 * time.Second)
		if round == 0 {
			lockTime *= 2
		}
	}
	s.browser().signIn(p)
	s.wantAudit(p, "platform.login.failed", "platform.account.locked")
	s.wantMail(p.email, "locked")

	// Success starts the count again.
	for range 4 {
		s.browser().password(p, "wrong").want(t, 401, "bad_credentials")
	}
	s.browser().signIn(p)
	s.browser().password(p, "wrong").want(t, 401, "bad_credentials")
	s.browser().password(p, password).want(t, 200, "")
}

func TestUnknownAndWrongLookTheSame(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	unknown := s.browser().post("/auth/login", body{"email": "nobody@hms.com", "password": password}).want(t, 401, "bad_credentials")
	wrong := s.browser().password(p, "wrong")
	if unknown.raw != wrong.raw {
		t.Fatal(unknown.raw, wrong.raw)
	}
	s.browser().post("/auth/login", body{"email": " " + strings.ToUpper(p.email), "password": password}).want(t, 200, "")
}

func TestRateLimitPerIP(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	b := s.browser()
	for i := range 10 {
		b.post("/auth/login", body{"email": fmt.Sprintf("x%d@hms.com", i), "password": "x"}).want(t, 401, "bad_credentials")
	}
	b.password(p, password).want(t, 429, "too_many_tries")
	s.browser().password(p, password).want(t, 200, "")
}

func TestWrongCodes(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	b := s.browser()
	ticket := b.password(p, password).want(t, 200, "").body["ticket"]
	for range 4 {
		b.post("/auth/mfa", body{"ticket": ticket, "code": s.wrongCode(p)}).want(t, 401, "bad_code")
	}
	b.post("/auth/mfa", body{"ticket": ticket, "code": s.wrongCode(p)}).want(t, 401, "ticket_expired")
	b.post("/auth/mfa", body{"ticket": ticket, "code": s.code(p)}).want(t, 401, "ticket_expired")
	// Wrong codes lock the account too: otherwise whoever has the password could guess for ever.
	b.password(p, password).want(t, 401, "bad_credentials")
	s.wantAudit(p, "platform.mfa.failed", "platform.account.locked")
	if b.cookie != nil {
		t.Fatal("got a session")
	}
}

func TestCodeAndTicketWorkOnce(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	b := s.browser()
	t1 := b.password(p, password).body["ticket"]
	t2 := b.password(p, password).body["ticket"]
	code := s.code(p)
	b.post("/auth/mfa", body{"ticket": t1, "code": code}).want(t, 200, "")
	b.post("/auth/mfa", body{"ticket": t2, "code": code}).want(t, 401, "bad_code")
	b.post("/auth/mfa", body{"ticket": t1, "code": s.code(p)}).want(t, 401, "ticket_expired")
	b.post("/auth/mfa", body{"ticket": "made-up", "code": s.code(p)}).want(t, 401, "ticket_expired")
	// A sign-in ticket can't be used to enrol a new phone.
	b.post("/mfa/setup", body{"ticket": t2}).want(t, 401, "ticket_expired")
	b.post("/mfa/confirm", body{"ticket": t2, "code": s.code(p)}).want(t, 401, "ticket_expired")
}

func TestRecoveryCode(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	b := s.browser()
	use := func(code string) reply {
		return b.post("/auth/mfa", body{"ticket": b.password(p, password).body["ticket"], "code": code})
	}
	if r := use(strings.ToLower(p.recovery[0])).want(t, 200, ""); r.body["recoveryCodesLeft"] != 9.0 {
		t.Fatal(r.raw)
	}
	use(p.recovery[0]).want(t, 401, "bad_code")
	use("AAAA-AAAA-AAAA-AAAA").want(t, 401, "bad_code")
	s.wantAudit(p, "platform.recovery_code.used")
	s.wantMail(p.email, "recovery code")
}

func TestTimeouts(t *testing.T) {
	s := newServer(t)
	b, p := s.owner()
	for range 47 {
		s.now = s.now.Add(15 * time.Minute)
		b.do("GET", "/auth/me", nil).want(t, 200, "")
	}
	s.now = s.now.Add(15*time.Minute - time.Second)
	b.do("GET", "/auth/me", nil).want(t, 200, "")
	s.now = s.now.Add(2 * time.Second)
	b.do("GET", "/auth/me", nil).want(t, 401, "session_expired")

	b.signIn(p)
	s.now = s.now.Add(15*time.Minute + time.Second)
	b.do("GET", "/auth/me", nil).want(t, 401, "idle_timeout")
	s.wantAudit(p, "platform.session.idle_timeout")
}

func TestReauth(t *testing.T) {
	s := newServer(t)
	b, p := s.owner()
	invite := body{"name": "Ravi", "email": uuid.NewString()[:8] + "@hms.com", "role": "viewer"}
	b.post("/team", invite).want(t, 403, "reauth_required")
	b.post("/auth/reauth", body{"password": "wrong", "code": s.code(p)}).want(t, 403, "bad_credentials")
	b.post("/auth/reauth", body{"password": password, "code": s.wrongCode(p)}).want(t, 403, "bad_credentials")
	b.post("/team", invite).want(t, 403, "reauth_required")
	b.reauth(p)
	b.post("/team", invite).want(t, 201, "")
	s.now = s.now.Add(5*time.Minute + time.Second)
	invite["email"] = "later" + invite["email"].(string)
	b.post("/team", invite).want(t, 403, "reauth_required")

	for range 4 {
		b.post("/auth/reauth", body{"password": "wrong", "code": "123456"}).want(t, 403, "bad_credentials")
	}
	b.post("/auth/reauth", body{"password": "wrong", "code": "123456"}).want(t, 403, "account_locked")
	b.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
}

func TestStrangersFailuresDontEndASession(t *testing.T) {
	s := newServer(t)
	b, p := s.owner()
	for range 5 {
		s.browser().password(p, "wrong")
	}
	b.do("GET", "/auth/me", nil).want(t, 200, "")
	b.post("/auth/reauth", body{"password": password, "code": s.code(p)}).want(t, 403, "account_locked")
}

func TestInvite(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	owner.reauth(op)
	email := uuid.NewString()[:8] + "@hms.com"
	add := func(e string) reply {
		return owner.post("/team", body{"name": " Ravi Kumar ", "email": e, "role": "viewer"})
	}
	r := add(email).want(t, 201, "")
	m := r.body["member"].(map[string]any)
	if m["name"] != "Ravi Kumar" || m["status"] != "invited" || r.body["emailSent"] != true {
		t.Fatal(r.raw)
	}
	if add(strings.ToUpper(email)).want(t, 422, "invalid_input").field("email") == "" {
		t.Fatal("duplicate not marked on the email field")
	}
	last := func() string { return linkIn(s.mail.all[len(s.mail.all)-1]) }
	accept := func(link, pw string) reply {
		_, token, _ := strings.Cut(link, "#")
		return s.browser().post("/invites/accept", body{"token": token, "password": pw})
	}
	first := last()
	for _, weak := range []string{"short", "password1234", "ravi kumar 1234", "aaaaaaaaaaaaaa"} {
		if accept(first, weak).want(t, 422, "invalid_input").field("password") == "" {
			t.Fatal(weak)
		}
	}
	accept("#made-up", password).want(t, 410, "invite_invalid")

	owner.post("/team/"+m["id"].(string)+"/invite", nil).want(t, 200, "")
	second := last()
	accept(first, password).want(t, 410, "invite_invalid")
	s.now = s.now.Add(24*time.Hour + time.Second)
	accept(second, password).want(t, 410, "invite_invalid")

	owner.signIn(op)
	owner.reauth(op)
	owner.post("/team/"+m["id"].(string)+"/invite", nil).want(t, 200, "")
	p := &person{email: email}
	// Set a password, close the page, come back: the link still works until setup is finished.
	accept(last(), password).want(t, 200, "")
	s.browser().password(p, password).want(t, 401, "bad_credentials")
	b := s.browser()
	b.setUp(last(), p)
	accept(last(), password).want(t, 410, "invite_invalid")
	b.do("GET", "/auth/me", nil).want(t, 200, "")

	owner.post("/team/"+m["id"].(string)+"/invite", nil).want(t, 409, "already_active")
	owner.post("/team/"+uuid.NewString()+"/invite", nil).want(t, 404, "not_found")
	owner.post("/team/not-an-id/invite", nil).want(t, 404, "not_found")

	s.mail.down = true
	if r := add("second"+email).want(t, 201, ""); r.body["emailSent"] != false {
		t.Fatal("a failed email must be reported")
	}
}

func TestDoubleSubmit(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	owner.reauth(op)
	parallel := func(f func() int) map[int]int {
		codes := map[int]int{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				c := f()
				mu.Lock()
				codes[c]++
				mu.Unlock()
			})
		}
		wg.Wait()
		return codes
	}
	email := uuid.NewString()[:8] + "@hms.com"
	codes := parallel(func() int {
		return owner.post("/team", body{"name": "Ravi", "email": email, "role": "viewer"}).code
	})
	if codes[201] != 1 || codes[422] != 4 {
		t.Fatal("invite:", codes)
	}
	if n := s.mail.count(email, "Set up"); n != 1 {
		t.Fatal("emails:", n)
	}

	_, token, _ := strings.Cut(linkIn(s.mail.all[len(s.mail.all)-1]), "#")
	b, p := s.browser(), &person{email: email}
	ticket := b.post("/invites/accept", body{"token": token, "password": password}).body["ticket"]
	p.secret = b.post("/mfa/setup", body{"ticket": ticket}).body["secret"].(string)
	code := s.code(p)
	codes = parallel(func() int { return b.post("/mfa/confirm", body{"ticket": ticket, "code": code}).code })
	if codes[200] != 1 {
		t.Fatal("setup:", codes)
	}

	ticket = b.password(p, password).want(t, 200, "").body["ticket"]
	code = s.code(p)
	codes = parallel(func() int { return b.post("/auth/mfa", body{"ticket": ticket, "code": code}).code })
	if codes[200] != 1 {
		t.Fatal("sign-in:", codes)
	}
}

func TestParallelGuessesStillLock(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	var wg sync.WaitGroup
	for range 20 {
		b := s.browser()
		wg.Go(func() { b.password(p, "wrong") })
	}
	wg.Wait()
	s.browser().password(p, password).want(t, 401, "bad_credentials")
	if n := s.audited(p.id, "platform.account.locked"); n != 1 {
		t.Fatal("locks:", n)
	}
}

func TestRealm(t *testing.T) {
	s := newServer(t)
	b, p := s.owner()
	for _, origin := range []string{"https://evil.com", "http://sun.localhost:5173", "null", ""} {
		b.origin = origin
		b.password(p, password).want(t, 403, "wrong_origin")
		b.post("/auth/logout", nil).want(t, 403, "wrong_origin")
		if origin != "" {
			r := b.do("GET", "/auth/me", nil).want(t, 403, "wrong_origin")
			if r.head.Get("Access-Control-Allow-Origin") != "" {
				t.Error("CORS headers for", origin)
			}
			b.do("OPTIONS", "/auth/login", nil).want(t, 403, "wrong_origin")
		}
	}
	b.do("GET", "/auth/me", nil).want(t, 200, "") // no Origin: a same-origin read
	b.origin = console
	r := b.do("OPTIONS", "/auth/login", nil).want(t, 204, "")
	if r.head.Get("Access-Control-Allow-Origin") != console || r.head.Get("Access-Control-Allow-Credentials") != "true" {
		t.Error(r.head)
	}
}

func TestCookie(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	r := s.browser().signIn(p)
	c := (&http.Response{Header: r.head}).Cookies()[0]
	if c.Name != "hms_ps" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode ||
		c.Path != "/api/v1/platform" || c.Domain != "" || strings.Contains(r.raw, c.Value) {
		t.Fatalf("%+v", c)
	}
	if r.head.Get("Cache-Control") != "no-store" {
		t.Error("signed-in data may be cached")
	}
}

func TestNoSecretInPlainText(t *testing.T) {
	s := newServer(t)
	_, p := s.owner()
	var dump string
	err := s.deps.DB.QueryRow(context.Background(), `SELECT
		(SELECT string_agg(u::text, '') FROM platform_users u) || (SELECT string_agg(encode(mfa_secret, 'escape'), '') FROM platform_users)
		|| (SELECT string_agg(r::text, '') FROM platform_recovery_codes r) || (SELECT string_agg(a::text, '') FROM platform_audit_log a)`).Scan(&dump)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{password, p.secret, p.recovery[0], strings.ReplaceAll(p.recovery[0], "-", "")} {
		if strings.Contains(dump, secret) {
			t.Errorf("found %q", secret)
		}
	}
}

func TestCommandLine(t *testing.T) {
	ctx := context.Background()
	s := newServer(t)
	for _, in := range [][2]string{{"", "a@b.in"}, {"Asha", "nope"}, {"Asha", ""}} {
		if _, _, err := s.auth.CreateOwner(ctx, in[0], in[1]); err == nil {
			t.Error("accepted", in)
		}
	}
	email := uuid.NewString()[:8] + "@hms.com"
	first, _, err := s.auth.CreateOwner(ctx, "Asha", email)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := s.auth.CreateOwner(ctx, "Asha", email) // lost the first link
	if err != nil || again == first {
		t.Fatal(err)
	}
	b, p := s.browser(), &person{email: email}
	b.setUp(again, p)
	if _, _, err := s.auth.CreateOwner(ctx, "Eve", "eve@hms.com"); err == nil {
		t.Fatal("a second Owner from the command line")
	}

	if _, _, err := s.auth.ResetMFA(ctx, "nobody@hms.com"); err == nil {
		t.Fatal("reset for nobody")
	}
	link, _, err := s.auth.ResetMFA(ctx, strings.ToUpper(email))
	if err != nil {
		t.Fatal(err)
	}
	b.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
	s.browser().password(p, password).want(t, 401, "bad_credentials")
	old := p.recovery[0]
	b.setUp(link, p)
	ticket := b.password(p, password).want(t, 200, "").body["ticket"]
	b.post("/auth/mfa", body{"ticket": ticket, "code": old}).want(t, 401, "bad_code")
	s.wantAudit(p, "platform.mfa.reset")
}

func TestTeamManagement(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	fin, fp := s.member(owner, op, "finance")
	other, otherP := s.member(owner, op, "owner")
	path := func(p *person, what string) string { return "/team/" + p.id + "/" + what }

	// Every change asks for the password and code again.
	s.now = s.now.Add(6 * time.Minute)
	owner.do("PUT", path(fp, "role"), body{"role": "support"}).want(t, 403, "reauth_required")
	owner.reauth(op)
	owner.do("PUT", path(fp, "role"), body{"role": "boss"}).want(t, 422, "invalid_input")
	r := owner.do("PUT", path(fp, "role"), body{"role": "support"}).want(t, 200, "")
	if r.body["member"].(map[string]any)["role"] != "support" {
		t.Fatal(r.raw)
	}
	owner.do("PUT", path(fp, "role"), body{"role": "support"}).want(t, 409, "no_change")
	fin.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in") // signed out on a role change
	s.wantAudit(op, "platform.team.role_changed")

	// Never yourself.
	owner.do("PUT", path(op, "role"), body{"role": "viewer"}).want(t, 409, "not_yourself")
	owner.post(path(op, "disable"), nil).want(t, 409, "not_yourself")

	// Disable signs them out at once and stops sign-in; enable brings them back as they were.
	fin.signIn(fp)
	owner.post(path(fp, "disable"), nil).want(t, 200, "")
	fin.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
	fin.password(fp, password).want(t, 401, "bad_credentials")
	owner.post(path(fp, "disable"), nil).want(t, 409, "no_change")
	if m := owner.post(path(fp, "enable"), nil).want(t, 200, "").body["member"].(map[string]any); m["status"] != "active" {
		t.Fatal(m)
	}
	fin.signIn(fp)
	s.wantAudit(op, "platform.team.disabled", "platform.team.enabled")

	// An invited person disabled loses the link; enabled, they're invited again.
	invitee := "inv." + uuid.NewString()[:8] + "@hms.com"
	id := owner.post("/team", body{"name": "Ravi", "email": invitee, "role": "viewer"}).want(t, 201, "").body["member"].(map[string]any)["id"].(string)
	link := linkIn(s.mail.all[len(s.mail.all)-1])
	owner.post("/team/"+id+"/disable", nil).want(t, 200, "")
	_, token, _ := strings.Cut(link, "#")
	s.browser().post("/invites/accept", body{"token": token, "password": password}).want(t, 410, "invite_invalid")
	if m := owner.post("/team/"+id+"/enable", nil).want(t, 200, "").body["member"].(map[string]any); m["status"] != "invited" {
		t.Fatal(m)
	}

	// Unlock after five wrong passwords.
	for range 5 {
		s.browser().password(fp, "wrong-"+password)
	}
	fin.password(fp, password).want(t, 401, "bad_credentials")
	if m := s.teamMember(owner, fp.id); m["locked"] != true {
		t.Fatal(m)
	}
	owner.post(path(fp, "unlock"), nil).want(t, 200, "")
	owner.post(path(fp, "unlock"), nil).want(t, 409, "no_change")
	fin.signIn(fp)

	// A lost phone: reset 2-step. Sessions end, the old password and codes stop, a new link sets both up again.
	owner.post(path(fp, "reset-mfa"), nil).want(t, 200, "")
	fin.do("GET", "/auth/me", nil).want(t, 401, "not_signed_in")
	fin.password(fp, password).want(t, 401, "bad_credentials")
	s.wantMail(fp.email, "Set up your HMS Console account")
	fin.setUp(linkIn(s.mail.all[len(s.mail.all)-1]), fp)
	owner.post("/team/"+id+"/reset-mfa", nil).want(t, 409, "not_active")
	s.wantAudit(op, "platform.team.unlocked", "platform.team.mfa_reset")

	// Another Owner can act on this one; a non-Owner can't act on anyone.
	other.reauth(otherP)
	other.do("PUT", path(op, "role"), body{"role": "finance"}).want(t, 200, "")
	owner.signIn(op)
	owner.do("GET", "/team", nil).want(t, 403, "forbidden")
	fin.reauth(fp)
	for _, what := range []string{"disable", "enable", "unlock", "reset-mfa"} {
		fin.post(path(otherP, what), nil).want(t, 403, "forbidden")
	}
	fin.do("PUT", path(otherP, "role"), body{"role": "viewer"}).want(t, 403, "forbidden")

	other.post("/team/"+uuid.NewString()+"/disable", nil).want(t, 404, "not_found")
	other.post("/team/nope/disable", nil).want(t, 404, "not_found")
}

func (s *server) teamMember(b *browser, id string) map[string]any {
	s.t.Helper()
	for _, m := range b.do("GET", "/team", nil).want(s.t, 200, "").body["members"].([]any) {
		if mm := m.(map[string]any); mm["id"] == id {
			return mm
		}
	}
	s.t.Fatal("not on the team:", id)
	return nil
}

func TestTeamChangesAtOnce(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	_, fp := s.member(owner, op, "finance")
	owner.reauth(op)
	var wg sync.WaitGroup
	codes := make(chan int, 10)
	for range 10 {
		wg.Go(func() { codes <- owner.post("/team/"+fp.id+"/disable", nil).code })
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == 200 {
			ok++
		} else if c != 409 {
			t.Error(c)
		}
	}
	if ok != 1 || s.audited(op.id, "platform.team.disabled") != 1 {
		t.Fatal("disabled", ok, "times")
	}
}

func TestAuditLog(t *testing.T) {
	s := newServer(t)
	owner, op := s.owner()
	viewer, vp := s.member(owner, op, "viewer")
	fin, fp := s.member(owner, op, "finance")

	r := viewer.do("GET", "/audit?user="+op.id+"&action=platform.team.", nil).want(t, 200, "")
	rows := r.body["rows"].([]any)
	if len(rows) != 2 || r.body["next"] != "" {
		t.Fatal(r.raw)
	}
	first := rows[0].(map[string]any)
	if first["by"] != "Asha Owner" || first["action"] != "platform.team.invited" || first["targetId"] != fp.id {
		t.Fatal(first)
	}
	people := r.body["people"].([]any)
	if len(people) < 3 {
		t.Fatal(people)
	}
	viewer.do("GET", "/audit?user=ravi", nil).want(t, 422, "invalid_input")
	viewer.do("GET", "/audit?from=2026-12-02&to=2026-12-01", nil).want(t, 422, "invalid_input")

	// Pages of 50, newest first, each row once.
	for range 55 {
		viewer.post("/auth/reauth", body{"password": password, "code": s.code(vp)}).want(t, 204, "")
	}
	page1 := viewer.do("GET", "/audit?user="+vp.id+"&action=platform.reauth", nil).want(t, 200, "").body
	next, _ := page1["next"].(string)
	if len(page1["rows"].([]any)) != 50 || next == "" {
		t.Fatal(len(page1["rows"].([]any)), next)
	}
	page2 := viewer.do("GET", "/audit?user="+vp.id+"&action=platform.reauth&before="+next, nil).want(t, 200, "").body
	if len(page2["rows"].([]any)) != 5 || page2["next"] != "" {
		t.Fatal(page2)
	}

	// Export: Owners only, after the password again, and the export itself is logged.
	// (The 55 codes above moved the clock past the idle timeout: sign in again.)
	fin.signIn(fp)
	fin.do("GET", "/audit.csv", nil).want(t, 403, "forbidden")
	owner.signIn(op)
	s.now = s.now.Add(6 * time.Minute)
	owner.do("GET", "/audit.csv?user="+vp.id, nil).want(t, 403, "reauth_required")
	owner.reauth(op)
	csv := owner.do("GET", "/audit.csv?user="+vp.id+"&action=platform.reauth", nil)
	if csv.code != 200 || !strings.HasPrefix(csv.head.Get("Content-Type"), "text/csv") || !strings.Contains(csv.head.Get("Content-Disposition"), "hms-platform-audit-") {
		t.Fatal(csv.code, csv.head)
	}
	if lines := strings.Count(csv.raw, "\n"); lines != 56 || !strings.Contains(csv.raw, "Team viewer") {
		t.Fatal(lines, csv.raw[:200])
	}
	s.wantAudit(op, "platform.audit.exported")
}
