package syscheck_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hms/internal/apitest"
	"hms/internal/audit"
	"hms/internal/files"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/syscheck"
	"hms/internal/testenv"
	"hms/migrations"
)

const base = "/api/v1/platform/syscheck"

func fresh(t *testing.T, s *apitest.Server) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Deps.DB.Exec(ctx, "DELETE FROM checkpoint_results"); err != nil {
		t.Fatal(err)
	}
	if err := s.Deps.Redis.Del(ctx, "syscheck:run:all").Err(); err != nil {
		t.Fatal(err)
	}
}

func checks(b apitest.Body) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, g := range b["groups"].([]any) {
		cs, _ := g.(map[string]any)["checks"].([]any)
		for _, c := range cs {
			out[c.(map[string]any)["key"].(string)] = c.(map[string]any)
		}
	}
	return out
}

func TestWhoSeesWhat(t *testing.T) {
	s := apitest.New(t)
	fresh(t, s)
	groups := 0
	for _, role := range []string{"owner", "developer"} {
		b := s.As(role).Do("GET", base, nil).Want(t, 200, "").Body
		groups = len(b["groups"].([]any))
		if b["full"] != true || len(checks(b)) != len(s.Sys.Checks()) {
			t.Errorf("%s sees every check: %d", role, len(checks(b)))
		}
	}
	for _, role := range []string{"support", "viewer"} {
		b := s.As(role).Do("GET", base, nil).Want(t, 200, "").Body
		if b["full"] != false || len(checks(b)) != 0 || len(b["groups"].([]any)) != groups {
			t.Errorf("%s sees one status per group only: %v", role, b)
		}
		s.As(role).Do("POST", base+"/run", apitest.Body{}).Want(t, 403, "forbidden")
		s.As(role).Do("GET", base+"/db.migrations/history", nil).Want(t, 403, "forbidden")
	}
	s.As("finance").Do("GET", base, nil).Want(t, 403, "forbidden")
	slug := "s" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Sys")
	s.Hospital(slug).Do("GET", base, nil).Want(t, 403, "wrong_origin")
}

func TestOpeningThePageRunsCoreChecks(t *testing.T) {
	s := apitest.New(t)
	fresh(t, s)
	got := checks(s.As("owner").Do("GET", base, nil).Want(t, 200, "").Body)
	for key, c := range got {
		core := strings.HasPrefix(key, "core.")
		if notRun := c["value"] == "not run yet"; notRun == core {
			t.Errorf("%s: %v (core checks run when nothing recent is saved; others wait for the worker)", key, c["value"])
		}
	}
	if got["core.postgres"]["status"] == "fail" || got["core.redis"]["status"] == "fail" {
		t.Errorf("the test database and Redis are up: %v %v", got["core.postgres"], got["core.redis"])
	}
}

func TestRunNow(t *testing.T) {
	s := apitest.New(t)
	fresh(t, s)
	owner := s.As("owner")
	start := time.Now()
	b := owner.Do("POST", base+"/run", apitest.Body{}).Want(t, 200, "").Body
	if took := time.Since(start); took > 15*time.Second {
		t.Fatal("a full run takes under 15 s:", took)
	}
	got := checks(b)
	for key, c := range got {
		if c["value"] == "not run yet" {
			t.Errorf("%s didn't run", key)
		}
		for _, f := range []string{"value", "detail"} {
			if strings.Contains(c[f].(string), "@") {
				t.Errorf("%s: no addresses or people in results: %q", key, c[f])
			}
		}
	}
	for key, want := range map[string]string{
		"db.migrations": "ok", "safety.rls_selftest": "ok", "safety.rls_coverage": "ok", "providers.storage": "ok", "server.clock": "ok",
		"server.tls":      "unknown", // local: no certificates
		"providers.email": "fail",    // the test setup has no mail server
	} {
		if got[key]["status"] != want {
			t.Errorf("%s: %v, want %s", key, got[key], want)
		}
	}
	if !strings.Contains(got["safety.rls_selftest"]["value"].(string), "tables") {
		t.Error("the self-test reports how many tables it looked at:", got["safety.rls_selftest"])
	}

	owner.Do("POST", base+"/run", apitest.Body{}).Want(t, 429, "too_soon")
	owner.Do("POST", base+"/run", apitest.Body{"key": "server.clock"}).Want(t, 200, "")
	owner.Do("POST", base+"/run", apitest.Body{"key": "server.clock"}).Want(t, 429, "too_soon")
	if f := owner.Do("POST", base+"/run", apitest.Body{"key": "no.such"}).Want(t, 422, "invalid_input").Field("key"); f == "" {
		t.Error("an unknown key is refused")
	}
	owner.Do("POST", base+"/run", apitest.Body{"key": 5}).Want(t, 422, "invalid_input")

	h := owner.Do("GET", base+"/db.migrations/history", nil).Want(t, 200, "").Body["points"].([]any)
	if len(h) < 1 || h[len(h)-1].(map[string]any)["status"] != "ok" {
		t.Fatal("history:", h)
	}
	owner.Do("GET", base+"/no.such/history", nil).Want(t, 404, "not_found")

	rows := owner.Do("GET", "/api/v1/platform/audit?action=platform.syscheck", nil).Want(t, 200, "").Body["rows"].([]any)
	if len(rows) < 2 {
		t.Fatal("every run is audited:", rows)
	}
}

// probes: a set of checks wired to the real test services, each test breaking one thing.
func probes(t *testing.T) syscheck.Probes {
	t.Helper()
	cfg, deps := testenv.Open(t)
	s := apitest.New(t)
	return syscheck.Probes{
		Admin: s.Deps.Data, Redis: deps.Redis, Queue: asynq.NewInspectorFromRedisClient(deps.Redis), SQL: deps.DB, Ping: deps.Data.Ping,
		Files: testenv.Files(t, cfg, deps), Team: s.Auth, Logins: s.Auth.FailedSignIns,
		Mail: mailer.SMTP{Addr: "127.0.0.1:1"}, HTTP: &http.Client{Timeout: 2 * time.Second},
		Domain: "localhost", Disk: "/", Proc: "/proc", Budget: 20 << 30, Expected: migrations.Latest(), Now: time.Now,
	}
}

func run(t *testing.T, p syscheck.Probes, key string) syscheck.Result {
	t.Helper()
	for _, c := range p.Checks() {
		if c.Key == key {
			ctx, cancel := context.WithTimeout(context.Background(), syscheck.Timeout)
			defer cancel()
			return c.Run(ctx)
		}
	}
	t.Fatal("no check", key)
	return syscheck.Result{}
}

func want(t *testing.T, r syscheck.Result, s syscheck.Status, why string) {
	t.Helper()
	if r.Status != s {
		t.Errorf("%s: %+v, want %s", why, r, s)
	}
}

func TestForcedFailures(t *testing.T) {
	p := probes(t)
	ctx := context.Background()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	defer healthy.Close()
	degraded := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer degraded.Close()
	p.APIURL = healthy.URL
	want(t, run(t, p, "core.api"), syscheck.OK, "api up")
	p.APIURL = degraded.URL
	want(t, run(t, p, "core.api"), syscheck.Fail, "api degraded")
	p.APIURL = "http://127.0.0.1:1"
	want(t, run(t, p, "core.api"), syscheck.Fail, "api down")

	p.Redis.Del(ctx, syscheck.HeartbeatKey)
	want(t, run(t, p, "core.worker"), syscheck.Fail, "worker stopped")
	p.Redis.Set(ctx, syscheck.HeartbeatKey, time.Now().Add(-2*time.Minute).Unix(), time.Minute)
	want(t, run(t, p, "core.worker"), syscheck.Fail, "heartbeat stale")
	p.Redis.Set(ctx, syscheck.HeartbeatKey, time.Now().Unix(), time.Minute)
	want(t, run(t, p, "core.worker"), syscheck.OK, "worker beating")

	want(t, run(t, p, "core.redis"), syscheck.OK, "redis up with a limit")
	want(t, run(t, p, "core.queue"), syscheck.OK, "queue empty")
	down := p
	down.Redis = redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 200 * time.Millisecond})
	defer func() { _ = down.Redis.Close() }()
	down.Queue = asynq.NewInspectorFromRedisClient(down.Redis)
	want(t, run(t, down, "core.redis"), syscheck.Fail, "redis stopped")
	want(t, run(t, down, "core.worker"), syscheck.Unknown, "heartbeat unreadable")
	want(t, run(t, down, "core.queue"), syscheck.Unknown, "queue unreadable")

	want(t, run(t, p, "core.postgres"), syscheck.OK, "postgres up")
	pool, err := pgxpool.New(ctx, "postgres://x:x@127.0.0.1:1/x?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	down.Ping = pool.Ping
	want(t, run(t, down, "core.postgres"), syscheck.Fail, "postgres stopped")

	want(t, run(t, p, "db.migrations"), syscheck.OK, "schema current")
	ahead := p
	ahead.Expected++
	want(t, run(t, ahead, "db.migrations"), syscheck.Fail, "code newer than the database")

	want(t, run(t, p, "db.slow"), syscheck.OK, "nothing slow")
	slow := make(chan error, 1)
	go func() { _, err := p.SQL.Exec(ctx, "SELECT pg_sleep(3)"); slow <- err }()
	time.Sleep(2500 * time.Millisecond)
	want(t, run(t, p, "db.slow"), syscheck.Warn, "a query running 2 s+")
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
	small := p
	small.Budget = 1 << 20
	want(t, run(t, small, "db.size"), syscheck.Fail, "database over its budget")

	want(t, run(t, p, "providers.storage"), syscheck.OK, "storage works")
	cfg, deps := testenv.Open(t)
	cfg.S3Bucket = "no-such-bucket"
	broken, err := files.Open(cfg, deps.Redis)
	if err != nil {
		t.Fatal(err)
	}
	down.Files = broken
	want(t, run(t, down, "providers.storage"), syscheck.Fail, "storage refuses")
	want(t, run(t, p, "providers.email"), syscheck.Fail, "mail server unreachable")

	want(t, run(t, p, "server.disk"), syscheck.OK, "disk measured")
	lost := p
	lost.Disk = "/no/such/disk"
	lost.Proc = t.TempDir()
	want(t, run(t, lost, "server.disk"), syscheck.Unknown, "disk unreadable")
	want(t, run(t, lost, "server.load"), syscheck.Unknown, "no /proc")
	busy := p
	busy.Proc = t.TempDir()
	write(t, busy.Proc, "loadavg", "9.0 9.0 99.0 1/100 1\n")
	write(t, busy.Proc, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 10 kB\n")
	want(t, run(t, busy, "server.load"), syscheck.Fail, "overloaded server")

	want(t, run(t, p, "server.tls"), syscheck.Unknown, "local: nothing to check")
	want(t, run(t, p, "server.clock"), syscheck.OK, "clocks agree")
	off := p
	off.Now = func() time.Time { return time.Now().Add(6 * time.Second) }
	want(t, run(t, off, "server.clock"), syscheck.Fail, "app clock 6 s off")

	if r := run(t, p, "security.team"); r.Status == syscheck.Unknown {
		t.Error("team check runs:", r)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDataSafetyCatchesALeak(t *testing.T) {
	p := probes(t)
	ctx := context.Background()
	want(t, run(t, p, "safety.rls_coverage"), syscheck.OK, "all covered")
	want(t, run(t, p, "safety.rls_selftest"), syscheck.OK, "nothing leaks")

	owner := testenv.Owner(t)
	if _, err := owner.Exec(ctx, `CREATE TABLE syscheck_leak (tenant_id uuid NOT NULL); GRANT SELECT ON syscheck_leak TO hms_app;
		INSERT INTO syscheck_leak VALUES (gen_random_uuid())`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = owner.Exec(context.Background(), "DROP TABLE syscheck_leak") })
	r := run(t, p, "safety.rls_coverage")
	want(t, r, syscheck.Fail, "a tenant table without a policy")
	if !strings.Contains(r.Detail, "syscheck_leak") {
		t.Error("names the table:", r.Detail)
	}
	r = run(t, p, "safety.rls_selftest")
	want(t, r, syscheck.Fail, "rows visible with no hospital set")
	if !strings.Contains(r.Detail, "syscheck_leak") {
		t.Error("names the table:", r.Detail)
	}
}

func TestJobsAndTheAuditChain(t *testing.T) {
	p := probes(t)
	ctx := context.Background()
	if _, err := p.SQL.Exec(ctx, "DELETE FROM job_runs"); err != nil {
		t.Fatal(err)
	}
	want(t, run(t, p, "core.scheduler"), syscheck.Fail, "no worker ever started")
	ok := func(context.Context, *asynq.Task) error { return nil }
	job := func(name string, h asynq.HandlerFunc) error {
		return syscheck.Job(p.SQL.(*pgxpool.Pool), time.Now, name, h)(ctx, nil)
	}
	if err := job(syscheck.WorkerStarted, ok); err != nil {
		t.Fatal(err)
	}
	want(t, run(t, p, "core.scheduler"), syscheck.OK, "worker just started: tonight's jobs aren't late")
	for _, j := range syscheck.DailyJobs {
		if err := job(j, ok); err != nil {
			t.Fatal(err)
		}
	}
	want(t, run(t, p, "core.scheduler"), syscheck.OK, "every nightly job ran")
	want(t, run(t, p, "safety.audit_chain"), syscheck.OK, "chain checked last night")

	if err := job("usage:daily", func(context.Context, *asynq.Task) error { return errors.New("boom") }); err == nil {
		t.Fatal("the job's own error comes back")
	}
	want(t, run(t, p, "core.scheduler"), syscheck.Warn, "last run failed")
	_ = job(audit.TaskMaintain, func(context.Context, *asynq.Task) error { return audit.ErrBroken })
	r := run(t, p, "safety.audit_chain")
	want(t, r, syscheck.Fail, "chain broken")

	old := p
	old.Now = func() time.Time { return time.Now().Add(27 * time.Hour) }
	if _, err := p.SQL.Exec(ctx, "DELETE FROM job_runs WHERE status = 'failed'"); err != nil {
		t.Fatal(err)
	}
	want(t, run(t, old, "core.scheduler"), syscheck.Fail, "nothing ran for 27 h")
}

func TestFailedSignInSpike(t *testing.T) {
	p := probes(t)
	ctx := context.Background()
	now := time.Now()
	count := func() int {
		r := run(t, p, "security.failed_logins")
		n, err := strconv.Atoi(strings.Fields(r.Value)[0])
		if r.Status == syscheck.Unknown || err != nil {
			t.Fatal(r)
		}
		return n
	}
	before := count()
	err := pgx.BeginFunc(ctx, p.SQL.(*pgxpool.Pool), func(tx pgx.Tx) error {
		for range 60 {
			if err := audit.Platform(ctx, tx, audit.Event{At: now, Action: "platform.login.failed", TargetType: "platform_user", Client: httpx.Client{IP: "203.0.113.9"}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count() != before+60 {
		t.Fatal("console sign-in failures are counted")
	}
}

func TestAlertsOpenOnceAndClose(t *testing.T) {
	s := apitest.New(t)
	fresh(t, s)
	ctx := context.Background()
	if _, err := s.Deps.DB.Exec(ctx, "DELETE FROM alerts"); err != nil {
		t.Fatal(err)
	}
	status := syscheck.Fail
	flip := syscheck.Check{Key: "core.test_flip", Group: "core", Name: "Test flip", Threshold: "ok", Every: time.Minute, Severity: syscheck.Critical,
		Runbook: "Flip it back.", Run: func(context.Context) syscheck.Result { return syscheck.Bad(status, "v", "d") }}
	s.Sys.Register(flip)
	if err := s.Sys.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var mails []string
	s.Sys.Tell = func(_ context.Context, roles []string, subject, text string) error {
		mails = append(mails, strings.Join(roles, ",")+"|"+subject+"|"+text)
		return nil
	}
	clock := time.Now()
	s.Sys.Now = func() time.Time { return clock }
	once := func() {
		t.Helper()
		clock = clock.Add(time.Minute)
		if err := s.Sys.Save(ctx, s.Sys.Run(ctx, []syscheck.Check{flip})); err != nil {
			t.Fatal(err)
		}
	}
	owner := s.As("owner")
	open := func() []any {
		return owner.Do("GET", "/api/v1/platform/alerts", nil).Want(t, 200, "").Body["alerts"].([]any)
	}

	once()
	if len(open()) != 0 {
		t.Fatal("one failure doesn't open an alert")
	}
	once()
	once()
	got := open()
	if len(got) != 1 || len(mails) != 1 {
		t.Fatalf("two failures in a row open one alert and send one email: %v %v", got, mails)
	}
	a := got[0].(map[string]any)
	if a["name"] != "Test flip" || a["severity"] != "critical" || a["status"] != "open" || !strings.Contains(a["message"].(string), "v — d") {
		t.Fatal(a)
	}
	if !strings.HasPrefix(mails[0], "owner,developer|[HMS] Failing: Test flip|") || !strings.Contains(mails[0], "Flip it back.") || !strings.Contains(mails[0], "/system") {
		t.Fatal("critical: email the Owners and Developers with what to do:", mails[0])
	}

	status = syscheck.OK
	once()
	if len(open()) != 1 {
		t.Fatal("green for a minute isn't enough")
	}
	clock = clock.Add(10 * time.Minute)
	once()
	if len(open()) != 0 {
		t.Fatal("10 minutes green closes it")
	}
	all := owner.Do("GET", "/api/v1/platform/alerts?status=resolved", nil).Want(t, 200, "").Body["alerts"].([]any)
	if len(all) != 1 || all[0].(map[string]any)["resolvedBy"] != nil {
		t.Fatal("closed by itself: no one's name", all)
	}

	status = syscheck.Fail
	once()
	once()
	id := open()[0].(map[string]any)["id"].(string)
	s.As("viewer").Do("POST", "/api/v1/platform/alerts/"+id+"/ack", nil).Want(t, 403, "forbidden")
	s.As("support").Do("GET", "/api/v1/platform/alerts", nil).Want(t, 403, "forbidden")
	owner.Do("POST", "/api/v1/platform/alerts/"+id+"/ack", nil).Want(t, 200, "")
	owner.Do("POST", "/api/v1/platform/alerts/"+id+"/ack", nil).Want(t, 409, "alert_changed")
	a = open()[0].(map[string]any)
	if a["status"] != "ack" || a["ackedBy"] == "" || a["ackedBy"] == nil {
		t.Fatal("acknowledged, with who:", a)
	}
	s.As("developer").Do("POST", "/api/v1/platform/alerts/"+id+"/resolve", nil).Want(t, 200, "")
	owner.Do("POST", "/api/v1/platform/alerts/"+id+"/resolve", nil).Want(t, 409, "alert_changed")
	owner.Do("POST", "/api/v1/platform/alerts/nope/resolve", nil).Want(t, 404, "not_found")
	owner.Do("GET", "/api/v1/platform/alerts?status=bogus", nil).Want(t, 400, "bad_filter")
	if len(mails) != 2 {
		t.Fatal("a new alert after a resolved one emails again:", len(mails))
	}
	rows := owner.Do("GET", "/api/v1/platform/audit?action=platform.alert", nil).Want(t, 200, "").Body["rows"].([]any)
	if len(rows) < 2 {
		t.Fatal("acknowledging and resolving are audited:", rows)
	}

	warn := flip
	warn.Key, warn.Severity = "core.test_warn", syscheck.Warning
	s.Sys.Register(warn)
	if err := s.Sys.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		clock = clock.Add(time.Minute)
		if err := s.Sys.Save(ctx, s.Sys.Run(ctx, []syscheck.Check{warn})); err != nil {
			t.Fatal(err)
		}
	}
	if len(mails) != 2 || len(open()) != 1 {
		t.Fatal("a warning-level alert opens but emails no one", len(mails), len(open()))
	}
}

func TestHospitalsTab(t *testing.T) {
	s := apitest.New(t)
	ctx := context.Background()
	slug := "h" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	id := s.AddHospital(slug, "Moon Clinic")
	find := func() map[string]any {
		t.Helper()
		for _, h := range s.As("owner").Do("GET", base+"/tenants", nil).Want(t, 200, "").Body["hospitals"].([]any) {
			if h.(map[string]any)["slug"] == slug {
				return h.(map[string]any)
			}
		}
		return nil
	}
	if find() != nil {
		t.Fatal("only live hospitals are checked")
	}
	if _, err := s.Deps.DB.Exec(ctx, "UPDATE tenants SET status = 'live', live_at = now() WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	keys := func(h map[string]any) (out []string) {
		for _, p := range h["problems"].([]any) {
			out = append(out, p.(map[string]any)["key"].(string)+":"+p.(map[string]any)["status"].(string))
		}
		return out
	}
	h := find()
	if h["status"] != "fail" || strings.Join(keys(h), " ") != "subscription:fail admin:fail" {
		t.Fatal("no subscription and no admin:", h)
	}
	s.Admin(slug)
	if got := strings.Join(keys(find()), " "); got != "subscription:fail admin:warn" {
		t.Fatal("an admin without a security question:", got)
	}
	for _, role := range []string{"support", "viewer", "finance"} {
		s.As(role).Do("GET", base+"/tenants", nil).Want(t, 403, "forbidden")
	}
	for _, c := range s.Sys.Checks() {
		if c.Key == "hospitals.setup" {
			if r := c.Run(ctx); r.Status != syscheck.Warn {
				t.Fatal("a hospital with problems is a warning:", r)
			}
		}
	}
}
