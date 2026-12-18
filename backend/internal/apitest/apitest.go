// Package apitest calls the real API in tests, as any team member or from any hospital's page.
package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"hms/internal/appointments"
	"hms/internal/billing"
	"hms/internal/encounters"
	"hms/internal/inventory"
	"hms/internal/ipd"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/access"
	"hms/internal/dashboard"
	"hms/internal/deploys"
	"hms/internal/deptuse"
	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/hr"
	"hms/internal/httpapi"
	"hms/internal/lab"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/movers"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/payroll"
	"hms/internal/personal"
	"hms/internal/pharmacy"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/portal"
	"hms/internal/prescriptions"
	"hms/internal/provision"
	"hms/internal/radiology"
	"hms/internal/reports"
	"hms/internal/session"
	"hms/internal/settings"
	"hms/internal/subscription"
	"hms/internal/syscheck"
	"hms/internal/tenant"
	"hms/internal/testenv"
	"hms/internal/usage"
	"hms/internal/wards"
)

const Console = "http://admin.localhost:5173"

type Body = map[string]any

// Upload is a body that goes as a file.
type Upload []byte

// CSV is a body that goes as text/csv.
type CSV string

type Server struct {
	T          *testing.T
	Deps       *platform.Deps
	Auth       *platformauth.Service
	People     *hospitalauth.Service
	Mail       *Outbox // what hospitals were sent
	Ahead      time.Duration
	Makes      *provision.Service
	Queued     []uuid.UUID // hospitals waiting for the worker
	Notify     *notify.Service
	Sends      []notify.Job // messages waiting for the worker
	Subs       *subscription.Service
	Use        *usage.Service
	Board      *dashboard.Service
	Sys        *syscheck.API
	Ships      *deploys.Service
	Set        *settings.Service
	Doctors    *doctors.Service
	Wards      *wards.Service
	Patients   *patients.Service
	Appts      *appointments.Service
	ApptJobs   *appointments.Jobs
	Items      *inventory.Service
	Enc        *encounters.Service
	Rx         *prescriptions.Service
	Bills      *billing.Service
	Lab        *lab.Service
	Rad        *radiology.Service
	Shops      *pharmacy.Service
	IPD        *ipd.Service
	IPDJobs    *ipd.Jobs
	Depts      *deptuse.Service
	HR         *hr.Service
	Pay        *payroll.Service
	Mine       *personal.Service
	Portal     *portal.Service
	Figures    *reports.Service
	FigureJobs *reports.Jobs
	// Set, it can't be handed anything.
	QueueDown bool
	Routes    []access.Route
	mux       http.Handler
}

func New(t *testing.T) *Server {
	t.Helper()
	cfg, deps := testenv.Open(t)
	auth, err := platformauth.Open(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	store := testenv.Files(t, cfg, deps)
	tenants, err := tenant.Open(cfg, deps, store)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{T: t, Deps: deps, Auth: auth, Mail: &Outbox{}}
	mods := modules.Open(deps, tenants)
	s.People = &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: s.Mail, Tenants: tenants, Modules: mods, Secure: true,
		Now: func() time.Time { return time.Now().Add(s.Ahead) }, Team: auth}
	s.Makes = &provision.Service{DB: deps.Data, Redis: deps.Redis, Tenants: tenants, Modules: mods, People: s.People,
		Enqueue: func(_ context.Context, id uuid.UUID) error {
			if s.QueueDown {
				return errors.New("queue down")
			}
			s.Queued = append(s.Queued, id)
			return nil
		}}
	s.Notify, err = notify.Open(deps.Data, cfg.MasterKeys, &notify.Providers{HTTP: &http.Client{Timeout: 5 * time.Second}, AllowPrivate: true},
		func(_ context.Context, j notify.Job) error {
			if s.QueueDown {
				return errors.New("queue down")
			}
			s.Sends = append(s.Sends, j)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	s.Subs = &subscription.Service{DB: deps.Data, Redis: deps.Redis, Files: store, Mail: s.Mail, Plans: mods, Tenants: tenants, People: s.People, Box: auth.Box, Team: auth,
		Now: s.People.Now}
	s.People.Subscriptions, mods.AfterPlan = s.Subs, s.Subs.Start
	s.Use = &usage.Service{DB: deps.Data, Redis: deps.Redis, Modules: mods, Tenants: tenants, People: s.People, Now: s.People.Now}
	mods.Used = s.Use.Count
	s.Ships = &deploys.Service{DB: deps.DB, Data: deps.Data, Cfg: cfg, Now: s.People.Now}
	s.Sys = syscheck.Open(cfg, deps, store, auth)
	s.Sys.Now = s.People.Now
	s.Sys.AddHospitals(syscheck.Facts{Tenants: tenants.All, Subs: s.Subs.Board, Channels: s.Notify.Health, Admins: s.People.AdminSafety, Failed: s.Makes.FailedRuns, Storage: s.Use.StorageOf, Ledger: inventory.Mismatched(s.Deps.Data), Now: s.People.Now})
	s.Board = &dashboard.Service{Redis: deps.Redis, Tenants: tenants, Subs: s.Subs, People: s.People, Team: auth, Checks: s.Sys, Now: s.People.Now}
	s.Set = settings.Open(deps.Data, deps.Redis, mods, tenants)
	s.Set.Now = s.People.Now
	s.Set.Files, s.Set.Box, s.Set.Mail, s.Set.Admins, s.Set.Team, s.Set.Room = store, auth.Box, s.Mail, s.People, auth, s.Use.Room
	s.People.Policies, s.People.Messages = s.Set, s.Notify
	s.Doctors = doctors.Open(deps.Data, mods.Gate, s.Set)
	s.Doctors.Now = s.People.Now
	s.Wards = wards.Open(deps.Data, mods.Gate, s.Set)
	s.Patients = patients.Open(deps.Data, mods.Gate, auth.Box)
	s.Patients.Files, s.Patients.Room, s.Patients.Movers = store, s.Use.Room, movers.All()
	s.Wards.Redis = deps.Redis
	s.Wards.Now = s.People.Now
	s.Patients.Now = s.People.Now
	s.Appts = appointments.Open(deps.Data, mods.Gate, s.Doctors, s.Notify, deps.Redis, auth.Box)
	s.Appts.Now = s.People.Now
	s.Appts.OnComplete = append(s.Appts.OnComplete, billing.VisitDone)
	s.Items = inventory.Open(deps.Data, mods.Gate, s.Set)
	s.Items.Now = s.People.Now
	s.Enc = encounters.New(deps.Data, mods.Gate, s.Appts)
	s.Enc.Now = s.People.Now
	s.Rx = prescriptions.Open(deps.Data, mods.Gate)
	s.Rx.Now, s.Rx.Files, s.Rx.Room = s.People.Now, store, s.Use.Room
	if s.Bills, err = billing.Open(deps.Data, mods.Gate, tenants, cfg.MasterKeys, &billing.Gateways{HTTP: &http.Client{Timeout: 5 * time.Second}, Local: true}); err != nil {
		t.Fatal(err)
	}
	s.Bills.Now = s.People.Now
	s.Lab = lab.Open(deps.Data, mods.Gate, s.Notify, auth.Box, tenants)
	s.Lab.Now = s.People.Now
	s.Rad = radiology.Open(deps.Data, mods.Gate, s.Notify, auth.Box, tenants)
	s.Rad.Now, s.Rad.Files, s.Rad.Room = s.People.Now, store, s.Use.Room
	s.Shops = pharmacy.Open(deps.Data, mods.Gate)
	s.Shops.Now = s.People.Now
	s.IPD = ipd.Open(deps.Data, mods.Gate, s.Notify, deps.Redis)
	s.IPD.Now = s.People.Now
	s.Depts = deptuse.Open(deps.Data, mods.Gate)
	s.Depts.Now = s.People.Now
	s.HR = hr.Open(deps.Data, mods.Gate, s.Notify)
	s.HR.Now = s.People.Now
	s.Pay = payroll.Open(deps.Data, mods.Gate, s.Notify, auth.Box, mods.Switcher("attendance"))
	s.Pay.Now = s.People.Now
	s.Portal = portal.Open(portal.Service{DB: deps.Data, Redis: deps.Redis, Modules: mods, Ended: s.Subs.Ended, Tenants: tenants, Texts: s.Notify, Patients: s.Patients, Appts: s.Appts,
		Rx: s.Rx, Lab: s.Lab, Rad: s.Rad, Bills: s.Bills, Secure: true})
	s.Portal.Now, s.Portal.Later = s.People.Now, func(_ string, f func()) { f() }
	s.Figures = reports.Open(deps.Data, mods.Gate, mods.Switcher("inventory"))
	s.Figures.Now = s.People.Now
	s.FigureJobs = &reports.Jobs{DB: deps.Data, Tenants: tenants.All, Now: s.People.Now}
	s.Mine = personal.Open(deps.Data, deps.Redis)
	s.Mine.Now = s.People.Now
	s.Lab.Bell, s.Rad.Bell, s.Depts.Bell, s.HR.Bell, s.Pay.Bell = s.Mine.Ring, s.Mine.Ring, s.Mine.Ring, s.Mine.Ring, s.Mine.Ring
	s.IPDJobs = &ipd.Jobs{Service: s.IPD, Tenants: tenants.All, Switched: mods.Switcher("ipd")}
	s.ApptJobs = &appointments.Jobs{Service: s.Appts, Tenants: tenants.All, Switched: mods.Switcher("appointments")}
	if err := s.Sys.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.mux, s.Routes = httpapi.NewRouter(cfg, deps, auth, tenants, mods, s.People, s.Makes, s.Notify, s.Subs, s.Use, s.Board, s.Sys, s.Ships, s.Set, s.Doctors, s.Wards, s.Patients, s.Appts, s.Items, s.Enc, s.Rx, s.Bills, s.Lab, s.Rad, s.Shops, s.IPD, s.Depts, s.HR, s.Pay, s.Portal, s.Figures, s.Mine)
	return s
}

// AddHospital makes a hospital that is ready to use, without the wizard.
func (s *Server) AddHospital(slug, name string) (id string) {
	s.T.Helper()
	if err := s.Deps.DB.QueryRow(context.Background(), "INSERT INTO tenants (slug, name) VALUES ($1, $2) RETURNING id::text", slug, name).Scan(&id); err != nil {
		s.T.Fatal(err)
	}
	if err := s.People.SeedAllRoles(context.Background()); err != nil {
		s.T.Fatal(err)
	}
	return id
}

func (b *Browser) AddHospital(slug, name string) string { return b.s.AddHospital(slug, name) }

// Wizard is a complete answer to the new-hospital wizard, on Hospital Pro.
func (s *Server) Wizard(slug string) Body {
	s.T.Helper()
	var plan string
	if err := s.Deps.DB.QueryRow(context.Background(), "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&plan); err != nil {
		s.T.Fatal(err)
	}
	return Body{"name": "Star Hospital", "slug": slug, "city": "Kolkata", "state": "West Bengal", "gstin": "19ABCDE1234F1Z5", "address": "1 Park Street",
		"planId": plan, "cycle": "yearly", "trialDays": 14, "modules": Body{}, "displayName": "Star", "primary": "#0369a1", "accent": "#06b6d4",
		"adminName": "Anita Sen", "adminEmail": slug + "@star.com", "adminPhone": "98300 12345"}
}

// Outbox keeps emails instead of sending them.
type Outbox struct {
	mu   sync.Mutex
	all  []mailer.Message
	Down bool
}

func (o *Outbox) Send(_ context.Context, m mailer.Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Down {
		return errors.New("mail server down")
	}
	o.all = append(o.all, m)
	return nil
}

// To gives the emails sent to an address, oldest first.
func (o *Outbox) To(address string) (out []mailer.Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, m := range o.all {
		if m.To == address {
			out = append(out, m)
		}
	}
	return out
}

// Browser is one browser on one page's address. It keeps the cookies it is given.
type Browser struct {
	s       *Server
	Origin  string
	Agent   string
	Cookie  *http.Cookie
	Jar     map[string]*http.Cookie
	UserID  uuid.UUID
	Branch  string            // sent as X-Branch-Id
	Headers map[string]string // anything else, e.g. a webhook's signature
}

func (s *Server) From(origin string) *Browser {
	return &Browser{s: s, Origin: origin, Jar: map[string]*http.Cookie{}}
}
func (s *Server) Hospital(slug string) *Browser { return s.From("http://" + slug + ".localhost:5173") }

// As signs in a new team member who just confirmed their password. Signing in itself is tested in platformauth.
func (s *Server) As(role string) *Browser {
	s.T.Helper()
	b := s.From(Console)
	b.UserID = uuid.New()
	_, err := s.Deps.DB.Exec(context.Background(), `INSERT INTO platform_users (id, name, email, role, status, password_hash, mfa_secret,
		mfa_key_id, mfa_enabled_at) VALUES ($1, $2, $3, $4, 'active', 'none', 'none', 'none', now())`,
		b.UserID, "Test "+role, b.UserID.String()+"@hms.com", role)
	if err != nil {
		s.T.Fatal(err)
	}
	token, _, err := s.Auth.Sessions.Create(context.Background(), b.UserID)
	if err != nil {
		s.T.Fatal(err)
	}
	if err := s.Auth.Sessions.MarkReauth(context.Background(), token); err != nil {
		s.T.Fatal(err)
	}
	b.Cookie = &http.Cookie{Name: "hms_ps", Value: token}
	return b
}

// Stale gives the same person a session that hasn't confirmed the password lately.
func (b *Browser) Stale() *Browser {
	b.s.T.Helper()
	token, _, err := b.s.Auth.Sessions.Create(context.Background(), b.UserID)
	if err != nil {
		b.s.T.Fatal(err)
	}
	return &Browser{s: b.s, Origin: b.Origin, UserID: b.UserID, Cookie: &http.Cookie{Name: "hms_ps", Value: token}}
}

// Admin signs in a new admin of a hospital who has accepted the terms. Signing in itself is tested in hospitalauth.
func (s *Server) Admin(slug string) *Browser { s.T.Helper(); return s.person(slug, true) }

// Staff signs in a new member of a hospital's staff who isn't an admin.
func (s *Server) Staff(slug string) *Browser { s.T.Helper(); return s.person(slug, false) }

func (s *Server) person(slug string, admin bool) *Browser {
	s.T.Helper()
	ctx := context.Background()
	b := s.Hospital(slug)
	b.UserID = uuid.New()
	var id uuid.UUID
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id FROM tenants WHERE slug = $1", slug).Scan(&id); err != nil {
		s.T.Fatal(err)
	}
	steps := []string{
		"INSERT INTO users (tenant_id, id, name, email, status, password_hash, phone) VALUES ($1, $2::uuid, 'Test Admin', $2::uuid::text || '@sun.com', 'active', 'none', '+919830012345')",
		"INSERT INTO roles (tenant_id, name, system_key) SELECT $1, 'Hospital Admin', 'admin' WHERE $2::uuid IS NOT NULL ON CONFLICT DO NOTHING",
		"INSERT INTO user_roles (tenant_id, user_id, role_id) SELECT $1, $2, id FROM roles WHERE tenant_id = $1 AND system_key = 'admin'",
		"INSERT INTO terms_acceptances (tenant_id, user_id, version, ip, at) VALUES ($1, $2, '" + hospitalauth.TermsVersion + "', '', now())",
	}
	if !admin {
		steps = []string{"INSERT INTO users (tenant_id, id, name, email, status, password_hash) VALUES ($1, $2::uuid, 'Test Staff', $2::uuid::text || '@sun.com', 'active', 'none')"}
	}
	for _, sql := range steps {
		if _, err := s.Deps.DB.Exec(ctx, sql, id, b.UserID); err != nil {
			s.T.Fatal(err)
		}
	}
	s.signIn(b, id)
	return b
}

// SignInAs opens a session for an account that already exists, such as a doctor added through Staff.
func (s *Server) SignInAs(slug, user string) *Browser {
	s.T.Helper()
	b := s.Hospital(slug)
	b.UserID = uuid.MustParse(user)
	var id uuid.UUID
	if err := s.Deps.DB.QueryRow(context.Background(), "SELECT id FROM tenants WHERE slug = $1", slug).Scan(&id); err != nil {
		s.T.Fatal(err)
	}
	if _, err := s.Deps.DB.Exec(context.Background(), "UPDATE users SET status = 'active', password_hash = 'none', email = CASE WHEN email = '' THEN id::text || '@sun.com' ELSE email END WHERE tenant_id = $1 AND id = $2", id, b.UserID); err != nil {
		s.T.Fatal(err)
	}
	s.signIn(b, id)
	return b
}

func (s *Server) signIn(b *Browser, id uuid.UUID) {
	ctx := context.Background()
	sessions := &session.Store{Redis: s.Deps.Redis, Realm: tenant.SessionRealm(id), Idle: hospitalauth.IdleTimeout,
		Absolute: hospitalauth.AbsoluteTimeout, Now: s.People.Now}
	token, _, err := sessions.Create(ctx, b.UserID)
	if err != nil {
		s.T.Fatal(err)
	}
	// As console test users: just re-authenticated. hospitalauth tests the real step.
	if err := sessions.MarkReauth(ctx, token); err != nil {
		s.T.Fatal(err)
	}
	b.Cookie = &http.Cookie{Name: "hms_ts_" + strings.ReplaceAll(id.String(), "-", ""), Value: token}
}

// StaleIn gives the same hospital person a session that hasn't confirmed the password lately.
func (s *Server) StaleIn(slug string, b *Browser) *Browser {
	s.T.Helper()
	var id uuid.UUID
	if err := s.Deps.DB.QueryRow(context.Background(), "SELECT id FROM tenants WHERE slug = $1", slug).Scan(&id); err != nil {
		s.T.Fatal(err)
	}
	sessions := &session.Store{Redis: s.Deps.Redis, Realm: tenant.SessionRealm(id), Idle: hospitalauth.IdleTimeout,
		Absolute: hospitalauth.AbsoluteTimeout, Now: s.People.Now}
	token, _, err := sessions.Create(context.Background(), b.UserID)
	if err != nil {
		s.T.Fatal(err)
	}
	return &Browser{s: s, Origin: b.Origin, UserID: b.UserID, Branch: b.Branch,
		Cookie: &http.Cookie{Name: "hms_ts_" + strings.ReplaceAll(id.String(), "-", ""), Value: token}}
}

type Reply struct {
	Code int
	Head http.Header
	Raw  string
	Body map[string]any
}

// Do sends body as JSON; a string goes as it is.
func (b *Browser) Do(method, path string, body any) Reply {
	t := b.s.T
	t.Helper()
	var buf bytes.Buffer
	if raw, ok := body.(string); ok {
		buf.WriteString(raw)
	} else if _, img := body.(Upload); !img && body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, &buf)
	r.Header.Set("Content-Type", "application/json")
	if c, ok := body.(CSV); ok {
		r = httptest.NewRequest(method, path, strings.NewReader(string(c)))
		r.Header.Set("Content-Type", "text/csv")
	}
	if img, ok := body.(Upload); ok {
		buf.Write(img)
		r = httptest.NewRequest(method, path, &buf)
		r.Header.Set("Content-Type", "image/png")
	}
	if b.Origin != "" {
		r.Header.Set("Origin", b.Origin)
	}
	if b.Cookie != nil {
		r.AddCookie(b.Cookie)
	}
	for _, c := range b.Jar {
		r.AddCookie(c)
	}
	if b.Agent != "" {
		r.Header.Set("User-Agent", b.Agent)
	}
	if b.Branch != "" {
		r.Header.Set("X-Branch-Id", b.Branch)
	}
	for k, v := range b.Headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	b.s.mux.ServeHTTP(w, r)
	if b.Jar != nil {
		for _, c := range w.Result().Cookies() {
			if c.MaxAge < 0 {
				delete(b.Jar, c.Name)
			} else {
				b.Jar[c.Name] = c
			}
		}
	}
	out := Reply{Code: w.Code, Head: w.Header(), Raw: w.Body.String()}
	if strings.HasPrefix(out.Raw, "{") {
		if err := json.Unmarshal(w.Body.Bytes(), &out.Body); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return out
}

func (r Reply) err() map[string]any { e, _ := r.Body["error"].(map[string]any); return e }

func (r Reply) ErrCode() string { c, _ := r.err()["code"].(string); return c }

func (r Reply) Field(name string) string {
	f, _ := r.err()["fields"].(map[string]any)
	v, _ := f[name].(string)
	return v
}

// Want checks the status and, for failures, the error code.
func (r Reply) Want(t *testing.T, code int, errCode string) Reply {
	t.Helper()
	if r.Code != code || r.ErrCode() != errCode {
		t.Fatalf("got %d %s, want %d %s", r.Code, r.Raw, code, errCode)
	}
	return r
}

// Bells lists what waits unread in this person's bell, newest first, as "kind link".
func (b *Browser) Bells() []string {
	b.s.T.Helper()
	r := b.Do("GET", tenant.Prefix+"/me/notifications", nil).Want(b.s.T, 200, "")
	if strings.Contains(strings.ToLower(r.Raw), "test ") {
		b.s.T.Fatal("a patient is named in the bell: " + r.Raw)
	}
	out := []string{}
	for _, x := range r.Body["list"].([]any) {
		if n := x.(map[string]any); n["read"] != true {
			out = append(out, n["kind"].(string)+" "+n["link"].(string))
		}
	}
	return out
}
