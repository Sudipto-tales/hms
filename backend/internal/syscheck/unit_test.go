package syscheck

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Every check's judge, forced into each status it can give.
func TestJudges(t *testing.T) {
	s, m := time.Second, time.Millisecond
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		got  Result
		want Status
	}{
		{"api ok", judgeAPI(200, 30*m), OK},
		{"api slow", judgeAPI(200, 3*s), Warn},
		{"api degraded", judgeAPI(503, 30*m), Fail},
		{"heartbeat fresh", judgeAge(10*s, time.Minute, time.Minute), OK},
		{"heartbeat old", judgeAge(61*s, time.Minute, time.Minute), Fail},
		{"postgres ok", judgePostgres(3*m, 10, 100), OK},
		{"postgres slow ping", judgePostgres(80*m, 10, 100), Warn},
		{"postgres very slow", judgePostgres(600*m, 10, 100), Fail},
		{"postgres 80% connections", judgePostgres(3*m, 85, 100), Warn},
		{"postgres connections gone", judgePostgres(3*m, 96, 100), Fail},
		{"redis ok", judgeRedis(10<<20, 256<<20), OK},
		{"redis 80%", judgeRedis(210<<20, 256<<20), Warn},
		{"redis full", judgeRedis(250<<20, 256<<20), Fail},
		{"redis no limit", judgeRedis(10<<20, 0), Warn},
		{"queue ok", judgeQueue(3, 0), OK},
		{"queue failing", judgeQueue(3, 25), Warn},
		{"queue growing", judgeQueue(1500, 0), Warn},
		{"queue far behind", judgeQueue(20000, 0), Fail},
		{"migrations ok", judgeMigrations(22, false, 22), OK},
		{"migrations behind", judgeMigrations(21, false, 22), Fail},
		{"migrations dirty", judgeMigrations(22, true, 22), Fail},
		{"migrations ahead", judgeMigrations(23, false, 22), Warn},
		{"slow none", judgeCount(0, 1, 5, "running > 2 s"), OK},
		{"slow one", judgeCount(1, 1, 5, "running > 2 s"), Warn},
		{"slow many", judgeCount(5, 1, 5, "running > 2 s"), Fail},
		{"size ok", judgeShare(5, 100, 70, 90, ""), OK},
		{"size 70%", judgeShare(75, 100, 70, 90, ""), Warn},
		{"size 90%", judgeShare(95, 100, 70, 90, ""), Fail},
		{"size no budget", judgeShare(5, 0, 70, 90, ""), Unknown},
		{"rls ok", judgeList(nil, "30 tables", ""), OK},
		{"rls leak", judgeList([]string{"patients"}, "", "leak: "), Fail},
		{"disk 86%", judgeShare(86, 100, 85, 95, "used"), Warn},
		{"disk full", judgeShare(97, 100, 85, 95, "used"), Fail},
		{"load ok", judgeLoad(0.5, 2, 8<<30, 4<<30), OK},
		{"load busy", judgeLoad(2.5, 2, 8<<30, 4<<30), Warn},
		{"load overloaded", judgeLoad(4.5, 2, 8<<30, 4<<30), Fail},
		{"memory low", judgeLoad(0.5, 2, 100, 10), Warn},
		{"memory gone", judgeLoad(0.5, 2, 100, 3), Fail},
		{"memory unknown", judgeLoad(0.5, 2, 0, 0), Unknown},
		{"tls ok", judgeExpiry(60 * 24 * time.Hour), OK},
		{"tls soon", judgeExpiry(10 * 24 * time.Hour), Warn},
		{"tls expiring", judgeExpiry(2 * 24 * time.Hour), Fail},
		{"clock ok", judgeDrift(300 * m), OK},
		{"clock drifting", judgeDrift(-3 * s), Warn},
		{"clock wrong", judgeDrift(6 * s), Fail},
		{"team ok", judgeTeam(0, 0), OK},
		{"team unused owner", judgeTeam(0, 1), Warn},
		{"team without 2-step", judgeTeam(1, 0), Fail},
		{"logins calm", judgeCount(3, 50, 200, "in 15 min"), OK},
		{"logins spike", judgeCount(60, 50, 200, "in 15 min"), Warn},
		{"logins attack", judgeCount(250, 50, 200, "in 15 min"), Fail},
		{"jobs on time", judgeScheduler([]string{"a"}, map[string]jobRun{"a": {ok: true, at: now.Add(-2 * time.Hour)}}, now.Add(-48*time.Hour), now), OK},
		{"jobs late", judgeScheduler([]string{"a"}, map[string]jobRun{"a": {ok: true, at: now.Add(-27 * time.Hour)}}, now.Add(-48*time.Hour), now), Fail},
		{"jobs never, worker new", judgeScheduler([]string{"a"}, nil, now.Add(-time.Hour), now), OK},
		{"jobs never, worker old", judgeScheduler([]string{"a"}, nil, now.Add(-30*time.Hour), now), Fail},
		{"jobs never, no worker", judgeScheduler([]string{"a"}, nil, time.Time{}, now), Fail},
		{"jobs last failed", judgeScheduler([]string{"a"}, map[string]jobRun{"a": {ok: true, at: now.Add(-25 * time.Hour), lastFail: true, lastErr: "boom"}}, now.Add(-48*time.Hour), now), Warn},
	}
	for _, c := range cases {
		if c.got.Status != c.want || c.got.Value == "" {
			t.Errorf("%s: %+v, want %s", c.name, c.got, c.want)
		}
	}
}

func TestInfoAndMeminfo(t *testing.T) {
	if infoInt("# Memory\r\nused_memory:1048576\r\nmaxmemory:268435456\r\n", "maxmemory") != 268435456 {
		t.Fatal("maxmemory")
	}
	if meminfo("MemTotal:       8000000 kB\nMemAvailable:   4000000 kB\n", "MemAvailable") != 4000000<<10 {
		t.Fatal("meminfo")
	}
}

func check(key string, run func(context.Context) Result) Check {
	return Check{Key: key, Group: "core", Name: key, Threshold: "t", Every: time.Minute, Severity: Warning, Runbook: "r", Run: run}
}

func TestRunGuards(t *testing.T) {
	s := &Service{Now: time.Now, Timeout: 300 * time.Millisecond}
	outs := s.Run(context.Background(), []Check{
		check("ok.one", func(context.Context) Result { return Okay(strings.Repeat("x", 300)) }),
		check("crash.one", func(context.Context) Result { panic("boom") }),
		check("slow.one", func(ctx context.Context) Result {
			<-ctx.Done()
			time.Sleep(100 * time.Millisecond)
			return Okay("late")
		}),
	})
	if outs[0].Result.Status != OK || len([]rune(outs[0].Result.Value)) != 200 {
		t.Error("long values are cut to fit:", len(outs[0].Result.Value))
	}
	if outs[1].Result.Status != Unknown {
		t.Error("a crash is unknown, not a crash of the runner:", outs[1])
	}
	if outs[2].Result.Status != Unknown || outs[2].Took > time.Second {
		t.Error("a check that overruns stops at the timeout:", outs[2])
	}
}

func TestRegisterRefusesBadDefinitions(t *testing.T) {
	good := check("core.x", func(context.Context) Result { return Okay("") })
	for name, c := range map[string]Check{
		"key":      func() Check { c := good; c.Key = "Bad Key"; return c }(),
		"group":    func() Check { c := good; c.Group = "misc"; return c }(),
		"interval": func() Check { c := good; c.Every = time.Second; return c }(),
		"severity": func() Check { c := good; c.Severity = "high"; return c }(),
		"runbook":  func() Check { c := good; c.Runbook = ""; return c }(),
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("accepted a bad", name)
				}
			}()
			(&Service{}).Register(c)
		}()
	}
	s := &Service{}
	s.Register(good)
	defer func() {
		if recover() == nil {
			t.Error("accepted the same key twice")
		}
	}()
	s.Register(good)
}

func TestDueAndReport(t *testing.T) {
	now := time.Now()
	a, b := check("core.a", nil), check("core.b", nil)
	b.Every = time.Hour
	due := Due([]Check{a, b}, map[string]time.Time{"core.a": now.Add(-55 * time.Second), "core.b": now.Add(-10 * time.Minute)}, now)
	if len(due) != 1 || due[0].Key != "core.a" {
		t.Fatal("a 1-minute check is due a little early, an hourly one isn't:", due)
	}
	if len(Due([]Check{a}, nil, now)) != 1 {
		t.Fatal("never run is due")
	}
	r := build([]Check{a, b}, map[string]Outcome{"core.a": {Key: "core.a", At: now, Result: Bad(Warn, "v", "")}})
	if r.Status != Warn || r.Groups[0].Status != Warn || r.Counts[Unknown] != 1 || r.Groups[0].Checks[1].Value != "not run yet" || !r.LastRun.Equal(now) {
		t.Fatalf("%+v", r)
	}
	if Worse(Fail, Warn) != Fail || Worse(OK, Unknown) != Unknown || Worse(Unknown, Warn) != Warn {
		t.Fatal("worse")
	}
}

func TestHospitalJudges(t *testing.T) {
	good := hospitalFacts{sub: "active", admins: hospitalauthSafety(1, 0)}
	if ps := judgeHospital(good); len(ps) != 0 {
		t.Fatal("a healthy hospital has no problems:", ps)
	}
	cases := map[string]struct {
		f    func(*hospitalFacts)
		key  string
		want Status
	}{
		"grace":           {func(f *hospitalFacts) { f.sub = "grace" }, "subscription", Warn},
		"expired":         {func(f *hospitalFacts) { f.sub = "expired" }, "subscription", Fail},
		"none":            {func(f *hospitalFacts) { f.sub = "" }, "subscription", Fail},
		"channel failing": {func(f *hospitalFacts) { f.channels.Failing, f.channels.Total = 1, 2 }, "channels", Warn},
		"unverified":      {func(f *hospitalFacts) { f.channels.Total = 1 }, "channels", Warn},
		"no admin":        {func(f *hospitalFacts) { f.admins.Active = 0 }, "admin", Fail},
		"no question":     {func(f *hospitalFacts) { f.admins.NoQuestion = 1 }, "admin", Warn},
		"failed step":     {func(f *hospitalFacts) { f.failed = true }, "provisioning", Fail},
		"storage 90%":     {func(f *hospitalFacts) { f.storage.Warn, f.storage.Percent = true, 92 }, "usage", Warn},
		"storage full":    {func(f *hospitalFacts) { f.storage.Full = true }, "usage", Fail},
	}
	for name, c := range cases {
		f := good
		c.f(&f)
		ps := judgeHospital(f)
		if len(ps) != 1 || ps[0].Key != c.key || ps[0].Status != c.want || ps[0].Text == "" {
			t.Errorf("%s: %+v", name, ps)
		}
	}
	if r := judgeHospitals([]HospitalRow{{Problems: []Problem{{Status: Fail}}}, {}}); r.Status != Warn || r.Value != "1 of 2 live with problems" {
		t.Error("a hospital's problem is a warning, not an outage:", r)
	}
	for _, c := range []struct {
		failing, sent, failed int
		want                  Status
	}{{0, 100, 2, OK}, {0, 90, 10, Warn}, {0, 70, 30, Fail}, {0, 5, 5, OK}, {1, 100, 0, Warn}} {
		if r := judgeChannels(c.failing, c.sent, c.failed); r.Status != c.want {
			t.Errorf("%+v: %+v", c, r)
		}
	}
	now := time.Now()
	for name, c := range map[string]struct {
		r    jobRun
		want Status
	}{
		"not set up":  {jobRun{}, Unknown},
		"never ok":    {jobRun{everRan: true, lastFail: true, lastErr: "x"}, Fail},
		"too old":     {jobRun{everRan: true, ok: true, at: now.Add(-30 * time.Hour)}, Fail},
		"just failed": {jobRun{everRan: true, ok: true, at: now.Add(-2 * time.Hour), lastFail: true}, Warn},
		"fine":        {jobRun{everRan: true, ok: true, at: now.Add(-2 * time.Hour)}, OK},
	} {
		if r := judgeLastJob(c.r, 26*time.Hour, now); r.Status != c.want {
			t.Errorf("backup %s: %+v", name, r)
		}
	}
}
