package syscheck

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"

	"hms/internal/db"
	"hms/internal/syscheck/syscheckdb"
)

const HeartbeatKey = "syscheck:worker"

// Beat is the worker's heartbeat: every 15 s, until ctx ends.
func Beat(ctx context.Context, rdb *redis.Client, now func() time.Time) {
	for {
		rdb.Set(ctx, HeartbeatKey, now().Unix(), 2*time.Minute)
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}

// DailyJobs are the scheduled jobs the Scheduler check expects to run every night.
var DailyJobs = []string{"audit:maintain", "notify:maintain", "usage:daily", "subscription:daily", "syscheck:maintain", "appointments:missed", "reports:daily"}

const WorkerStarted = "worker.start"

type Probes struct {
	Admin *db.DB // catalog reads
	Redis *redis.Client
	Queue *asynq.Inspector
	SQL   syscheckdb.DBTX                 // the console's own tables
	Ping  func(ctx context.Context) error // Postgres, as the app role
	Files interface{ Probe(context.Context) error }
	Mail  interface{ Hello(context.Context) error }
	Team  interface {
		TeamSecurity(context.Context, time.Time) (int, int, error)
	}
	Logins   func(ctx context.Context, since time.Time) (int, error)
	HTTP     *http.Client
	APIURL   string
	Domain   string // BASE_DOMAIN; "localhost" has no certificates
	Disk     string // the path whose disk is measured
	Proc     string // normally /proc
	Budget   int64  // database bytes allowed
	Expected int64  // the migration this code expects
	Now      func() time.Time
}

func (p Probes) Checks() []Check {
	m, h := time.Minute, time.Hour
	return []Check{
		{Key: "core.api", Group: "core", Name: "API", Threshold: "/api/healthz answers 200", Every: m, Severity: Critical, Core: true,
			Runbook: "Check the api container is running (docker compose ps api) and read its last log lines.", Run: p.api},
		{Key: "core.worker", Group: "core", Name: "Worker heartbeat", Threshold: "< 60 s old", Every: m, Severity: Critical, Core: true,
			Runbook: "Start the worker (docker compose up -d worker). Until it runs, emails, reminders and provisioning wait.", Run: p.worker},
		{Key: "core.postgres", Group: "core", Name: "PostgreSQL", Threshold: "ping < 50 ms; connections < 80% of max", Every: m, Severity: Critical, Core: true,
			Runbook: "Check the postgres container and its disk. Many connections: look for a stuck job in pg_stat_activity.", Run: p.postgres},
		{Key: "core.redis", Group: "core", Name: "Redis", Threshold: "ping; memory < 80% of maxmemory", Every: m, Severity: Critical, Core: true,
			Runbook: "Check the redis container. Memory high: look for a growing queue in Job queue before raising maxmemory.", Run: p.redis},
		{Key: "core.queue", Group: "core", Name: "Job queue", Threshold: "< 1,000 waiting; < 20 failed an hour", Every: m, Severity: Warning, Core: true,
			Runbook: "Open Asynq Monitor: a growing queue means the worker is down or slow; failures show their error there.", Run: p.queue},
		{Key: "core.scheduler", Group: "core", Name: "Scheduler", Threshold: "nightly jobs ran within 26 h", Every: 15 * m, Severity: Critical, Core: true,
			Runbook: "A job that didn't run: check the worker was up overnight. A failed job: its error is shown here; run it again from Asynq Monitor.", Run: p.scheduler},
		{Key: "db.migrations", Group: "database", Name: "Migrations", Threshold: "database version = code version, not dirty", Every: 15 * m, Severity: Critical,
			Runbook: "Run make migrate-up. Dirty: a migration stopped halfway; fix it by hand before anything else.", Run: p.migrations},
		{Key: "db.slow", Group: "database", Name: "Slow queries", Threshold: "none running > 2 s", Every: m, Severity: Warning,
			Runbook: "Find the query in pg_stat_activity; cancel it with pg_cancel_backend if it blocks others.", Run: p.slow},
		{Key: "db.size", Group: "database", Name: "Database size", Threshold: "< 70% of the disk budget", Every: h, Severity: Warning,
			Runbook: "Look for the biggest tables (pgweb). Old audit and result partitions are dropped nightly; plan more disk if it keeps growing.", Run: p.size},
		{Key: "safety.rls_selftest", Group: "safety", Name: "RLS self-test", Threshold: "no rows without a hospital set", Every: 15 * m, Severity: Critical,
			Runbook: "STOP: a hospital's data may be visible to others. Turn the listed table's policy back on, then check the audit log for access.", Run: p.selftest},
		{Key: "safety.rls_coverage", Group: "safety", Name: "RLS coverage", Threshold: "every tenant table has one forced policy", Every: h, Severity: Critical,
			Runbook: "Add the missing policy in a migration (see migrations/000005_rls.up.sql) before the table holds data.", Run: p.coverage},
		{Key: "safety.audit_chain", Group: "safety", Name: "Audit chain", Threshold: "nightly check passed within 26 h", Every: 15 * m, Severity: Critical,
			Runbook: "A broken chain means rows were changed or deleted. Don't fix it: tell the Owner, keep the backups, find the row in the error.", Run: p.auditChain},
		{Key: "backups.last", Group: "backups", Name: "Last backup", Threshold: "a backup finished within 26 h", Every: 15 * m, Severity: Critical,
			Runbook: "Check the backup job's error here and in the worker log; run it again by hand. Until one succeeds, no data loss can be undone.", Run: p.backup},
		{Key: "backups.restore", Group: "backups", Name: "Restore test", Threshold: "the weekly restore passed within 8 days", Every: h, Severity: Warning,
			Runbook: "Run the restore test by hand and read its error: a backup that can't be restored isn't a backup.", Run: p.restore},
		{Key: "server.disk", Group: "server", Name: "Disk", Threshold: "< 85% used", Every: 5 * m, Severity: Critical,
			Runbook: "Free space: docker system prune, old logs. Then plan a bigger disk.", Run: p.disk},
		{Key: "server.load", Group: "server", Name: "CPU / RAM", Threshold: "15-min load < cores; > 15% memory free", Every: 5 * m, Severity: Warning,
			Runbook: "Find the busy container (docker stats). Steady high load: a bigger VPS.", Run: p.load},
		{Key: "server.tls", Group: "server", Name: "TLS certificates", Threshold: "> 14 days to expiry", Every: 6 * h, Severity: Critical,
			Runbook: "Check Caddy's log: certificate renewal failed. Usually DNS or port 80 blocked.", Run: p.tls},
		{Key: "server.clock", Group: "server", Name: "Clock", Threshold: "app and database differ < 2 s", Every: 15 * m, Severity: Warning,
			Runbook: "Check time sync on the server (timedatectl). Codes and sessions depend on the clock.", Run: p.clock},
		{Key: "providers.email", Group: "providers", Name: "Platform email", Threshold: "the mail server accepts a sign-in", Every: 15 * m, Severity: Critical,
			Runbook: "Check SMTP_ADDR, user and password, and the provider's status page. Invites and resets can't go out meanwhile.", Run: p.email},
		{Key: "providers.storage", Group: "providers", Name: "Object storage", Threshold: "write, read and delete a probe file", Every: 15 * m, Severity: Critical,
			Runbook: "Check the bucket, its keys and the provider's status page. Uploads fail meanwhile.", Run: p.storage},
		{Key: "security.team", Group: "security", Name: "Platform team", Threshold: "every member has 2-step; no Owner unused > 90 days", Every: h, Severity: Warning,
			Runbook: "Disable unused Owner accounts in Team. A member without 2-step means the database was changed by hand: check the audit log.", Run: p.team},
		{Key: "security.failed_logins", Group: "security", Name: "Failed sign-ins", Threshold: "< 50 in 15 min", Every: 5 * m, Severity: Warning,
			Runbook: "Open the Audit Log filtered to login: many from one address is an attack; accounts lock by themselves.", Run: p.logins},
	}
}

func unknown(err error) Result { return Bad(Unknown, "error", err.Error()) }

func (p Probes) api(ctx context.Context) Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.APIURL+"/api/healthz", nil)
	if err != nil {
		return unknown(err)
	}
	start := p.Now()
	res, err := p.HTTP.Do(req)
	if err != nil {
		return Bad(Fail, "no answer", "the API didn't answer")
	}
	_ = res.Body.Close()
	return judgeAPI(res.StatusCode, p.Now().Sub(start))
}

func judgeAPI(code int, took time.Duration) Result {
	v := fmt.Sprintf("%d in %d ms", code, took.Milliseconds())
	switch {
	case code != http.StatusOK:
		return Bad(Fail, v, "health check says degraded: Postgres or Redis is down")
	case took > 2*time.Second:
		return Bad(Warn, v, "slow to answer")
	}
	return Okay(v)
}

func (p Probes) worker(ctx context.Context) Result {
	v, err := p.Redis.Get(ctx, HeartbeatKey).Int64()
	if errors.Is(err, redis.Nil) {
		return Bad(Fail, "no heartbeat", "the worker isn't running")
	}
	if err != nil {
		return Bad(Unknown, "Redis down", "can't read the heartbeat")
	}
	return judgeAge(p.Now().Sub(time.Unix(v, 0)), time.Minute, time.Minute)
}

func judgeAge(age, warn, fail time.Duration) Result {
	v := fmt.Sprintf("%d s ago", int(age.Seconds()))
	switch {
	case age >= fail:
		return Bad(Fail, v, "too old")
	case age >= warn:
		return Bad(Warn, v, "getting old")
	}
	return Okay(v)
}

func (p Probes) postgres(ctx context.Context) Result {
	start := p.Now()
	if err := p.Ping(ctx); err != nil {
		return Bad(Fail, "down", "no answer from the database")
	}
	took := p.Now().Sub(start)
	c, err := p.Admin.Catalog(ctx, 2*time.Second)
	if err != nil {
		return unknown(err)
	}
	return judgePostgres(took, c.Connections, c.MaxConns)
}

func judgePostgres(ping time.Duration, conns, limit int) Result {
	pct := 100 * conns / max(1, limit)
	v := fmt.Sprintf("%d ms · %d/%d connections", ping.Milliseconds(), conns, limit)
	r := Okay(v)
	if ping >= 50*time.Millisecond {
		r = Bad(Warn, v, "slow ping")
	}
	if ping >= 500*time.Millisecond {
		r = Bad(Fail, v, "very slow ping")
	}
	if pct >= 95 {
		return Bad(Fail, v, "connections almost used up")
	}
	if pct >= 80 {
		r = Bad(Worse(r.Status, Warn), v, "connections above 80%")
	}
	return r
}

func (p Probes) redis(ctx context.Context) Result {
	if err := p.Redis.Ping(ctx).Err(); err != nil {
		return Bad(Fail, "down", "no answer from Redis")
	}
	info, err := p.Redis.Info(ctx, "memory").Result()
	if err != nil {
		return unknown(err)
	}
	return judgeRedis(infoInt(info, "used_memory"), infoInt(info, "maxmemory"))
}

func infoInt(info, key string) int64 {
	for _, l := range strings.Split(info, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+":"); ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			return n
		}
	}
	return 0
}

func judgeRedis(used, limit int64) Result {
	if limit <= 0 {
		return Bad(Warn, mb(used)+" used, no limit", "set maxmemory, or Redis can take the whole server's memory")
	}
	v := fmt.Sprintf("%s of %s", mb(used), mb(limit))
	switch pct := 100 * used / limit; {
	case pct >= 95:
		return Bad(Fail, v, "memory almost full: new jobs will be refused")
	case pct >= 80:
		return Bad(Warn, v, "memory above 80%")
	}
	return Okay(v)
}

func mb(n int64) string { return fmt.Sprintf("%d MB", n>>20) }

const queueSample = "syscheck:queue:sample"

func (p Probes) queue(ctx context.Context) Result {
	names, err := p.Queue.Queues()
	if err != nil {
		return Bad(Unknown, "Redis down", "can't read the queues")
	}
	waiting, failed := 0, 0
	for _, n := range names {
		q, err := p.Queue.GetQueueInfo(n)
		if err != nil {
			return unknown(err)
		}
		waiting += q.Pending + q.Scheduled + q.Retry
		failed += q.FailedTotal
	}
	perHour := p.failedPerHour(ctx, failed)
	return judgeQueue(waiting, perHour)
}

// failedPerHour compares the failure count with a sample kept from up to an hour ago.
func (p Probes) failedPerHour(ctx context.Context, total int) int {
	now := p.Now()
	var s struct {
		Total int
		At    int64
	}
	raw, err := p.Redis.Get(ctx, queueSample).Bytes()
	if err != nil || json.Unmarshal(raw, &s) != nil || total < s.Total {
		s.Total, s.At = total, now.Unix()
		b, _ := json.Marshal(s)
		p.Redis.Set(ctx, queueSample, b, 2*time.Hour)
		return 0
	}
	since := now.Sub(time.Unix(s.At, 0))
	rate := total - s.Total
	if since > 10*time.Minute {
		rate = int(float64(rate) * float64(time.Hour) / float64(since))
	}
	if since >= time.Hour {
		s.Total, s.At = total, now.Unix()
		b, _ := json.Marshal(s)
		p.Redis.Set(ctx, queueSample, b, 2*time.Hour)
	}
	return rate
}

func judgeQueue(waiting, failedPerHour int) Result {
	v := fmt.Sprintf("%d waiting · %d failed/h", waiting, failedPerHour)
	r := Okay(v)
	if failedPerHour >= 20 {
		r = Bad(Warn, v, "many jobs failing")
	}
	if waiting >= 1000 {
		r = Bad(Worse(r.Status, Warn), v, "the queue is growing")
	}
	if waiting >= 10000 {
		r = Bad(Fail, v, "the queue is far behind")
	}
	return r
}

type jobRun struct {
	ok       bool
	at       time.Time // last good finish
	lastErr  string
	everRan  bool
	lastFail bool
}

func (p Probes) jobs(ctx context.Context) (map[string]jobRun, time.Time, error) {
	q := syscheckdb.New(p.SQL)
	rows, err := q.LastJobs(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	out := map[string]jobRun{}
	var started time.Time
	for _, r := range rows {
		if r.Job == WorkerStarted {
			continue
		}
		j := jobRun{everRan: true, lastFail: r.Status == "failed"}
		if r.Error != nil {
			j.lastErr = *r.Error
		}
		out[r.Job] = j
	}
	for name, j := range out {
		good, err := q.LastGoodJob(ctx, name)
		if err != nil {
			return nil, time.Time{}, err
		}
		if good.Unix() > 0 {
			j.ok, j.at = true, good
		}
		out[name] = j
	}
	first, err := q.FirstJob(ctx, WorkerStarted)
	if err != nil {
		return nil, time.Time{}, err
	}
	if first.Unix() > 0 {
		started = first
	}
	return out, started, nil
}

func (p Probes) scheduler(ctx context.Context) Result {
	runs, since, err := p.jobs(ctx)
	if err != nil {
		return unknown(err)
	}
	return judgeScheduler(DailyJobs, runs, since, p.Now())
}

// judgeScheduler: each nightly job finished well within 26 h. A job that never ran is fine only
// while the worker's first start is less than 26 h ago.
func judgeScheduler(jobs []string, runs map[string]jobRun, firstStart, now time.Time) Result {
	const limit = 26 * time.Hour
	var late, failing []string
	for _, j := range jobs {
		r := runs[j]
		switch {
		case !r.ok && (firstStart.IsZero() || now.Sub(firstStart) >= limit):
			late = append(late, j)
		case r.ok && now.Sub(r.at) >= limit:
			late = append(late, j)
		}
		if r.lastFail {
			failing = append(failing, j+": "+r.lastErr)
		}
	}
	v := fmt.Sprintf("%d of %d on time", len(jobs)-len(late), len(jobs))
	switch {
	case len(late) > 0:
		return Bad(Fail, v, "not run within 26 h: "+strings.Join(late, ", "))
	case len(failing) > 0:
		return Bad(Warn, v, "last run failed: "+strings.Join(failing, "; "))
	}
	return Okay(v)
}

func (p Probes) migrations(ctx context.Context) Result {
	c, err := p.Admin.Catalog(ctx, 2*time.Second)
	if err != nil {
		return unknown(err)
	}
	return judgeMigrations(c.SchemaVersion, c.Dirty, p.Expected)
}

func judgeMigrations(have int64, dirty bool, want int64) Result {
	v := fmt.Sprintf("%d (code %d)", have, want)
	switch {
	case dirty:
		return Bad(Fail, v, "a migration stopped halfway (dirty)")
	case have < want:
		return Bad(Fail, v, "the database is behind the code")
	case have > want:
		return Bad(Warn, v, "the database is ahead: is an older version running?")
	}
	return Okay(v)
}

func (p Probes) slow(ctx context.Context) Result {
	c, err := p.Admin.Catalog(ctx, 2*time.Second)
	if err != nil {
		return unknown(err)
	}
	return judgeCount(c.SlowNow, 1, 5, "running > 2 s")
}

func judgeCount(n, warn, fail int, what string) Result {
	v := fmt.Sprintf("%d %s", n, what)
	switch {
	case n >= fail:
		return Bad(Fail, v, "")
	case n >= warn:
		return Bad(Warn, v, "")
	}
	return Okay(v)
}

func (p Probes) size(ctx context.Context) Result {
	c, err := p.Admin.Catalog(ctx, 2*time.Second)
	if err != nil {
		return unknown(err)
	}
	return judgeShare(c.SizeBytes, p.Budget, 70, 90, "of the database budget")
}

func judgeShare(used, total int64, warn, fail int64, what string) Result {
	if total <= 0 {
		return Bad(Unknown, "no total", "")
	}
	pct := 100 * used / total
	v := fmt.Sprintf("%d%% %s (%s)", pct, what, gb(used))
	switch {
	case pct >= fail:
		return Bad(Fail, v, "")
	case pct >= warn:
		return Bad(Warn, v, "")
	}
	return Okay(v)
}

func gb(n int64) string {
	if n < 1<<30 {
		return mb(n)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func (p Probes) selftest(ctx context.Context) Result {
	leaking, tables, err := p.Admin.Leaking(ctx)
	if err != nil {
		return unknown(err)
	}
	return judgeList(leaking, fmt.Sprintf("%d tables", tables), "rows visible with no hospital set: ")
}

func judgeList(bad []string, ok, prefix string) Result {
	if len(bad) > 0 {
		return Bad(Fail, fmt.Sprintf("%d failing", len(bad)), prefix+strings.Join(bad, ", "))
	}
	return Okay(ok)
}

func (p Probes) coverage(ctx context.Context) Result {
	bad, err := p.Admin.Unprotected(ctx)
	if err != nil {
		return unknown(err)
	}
	return judgeList(bad, "all covered", "no single forced tenant policy: ")
}

func (p Probes) auditChain(ctx context.Context) Result {
	runs, since, err := p.jobs(ctx)
	if err != nil {
		return unknown(err)
	}
	r := runs["audit:maintain"]
	if r.lastFail && strings.Contains(r.lastErr, "the audit log was changed") {
		return Bad(Fail, "broken", r.lastErr)
	}
	return judgeScheduler([]string{"audit:maintain"}, runs, since, p.Now())
}

// The backup jobs come with step 18; until then these say so instead of pretending.
const (
	JobBackup  = "backup:nightly"
	JobRestore = "backup:restore-test"
)

func (p Probes) backup(ctx context.Context) Result { return p.lastJob(ctx, JobBackup, 26*time.Hour) }
func (p Probes) restore(ctx context.Context) Result {
	return p.lastJob(ctx, JobRestore, 8*24*time.Hour)
}

func (p Probes) lastJob(ctx context.Context, job string, within time.Duration) Result {
	runs, _, err := p.jobs(ctx)
	if err != nil {
		return unknown(err)
	}
	return judgeLastJob(runs[job], within, p.Now())
}

func judgeLastJob(r jobRun, within time.Duration, now time.Time) Result {
	switch {
	case !r.everRan:
		return Bad(Unknown, "not set up", "no backup job has run yet (step 18)")
	case !r.ok:
		return Bad(Fail, "never passed", r.lastErr)
	case now.Sub(r.at) >= within:
		return Bad(Fail, fmt.Sprintf("%d h ago", int(now.Sub(r.at).Hours())), "too long since the last good run")
	case r.lastFail:
		return Bad(Warn, fmt.Sprintf("%d h ago", int(now.Sub(r.at).Hours())), "the latest run failed: "+r.lastErr)
	}
	return Okay(fmt.Sprintf("%d h ago", int(now.Sub(r.at).Hours())))
}

func (p Probes) disk(context.Context) Result {
	var st syscall.Statfs_t
	if err := syscall.Statfs(p.Disk, &st); err != nil {
		return unknown(err)
	}
	total := int64(st.Blocks) * st.Bsize //nolint:gosec // block counts are far below 2^63
	free := int64(st.Bavail) * st.Bsize  //nolint:gosec // as above
	return judgeShare(total-free, total, 85, 95, "used")
}

func (p Probes) load(context.Context) Result {
	avg, err := os.ReadFile(p.Proc + "/loadavg")
	if err != nil {
		return unknown(err)
	}
	mem, err := os.ReadFile(p.Proc + "/meminfo")
	if err != nil {
		return unknown(err)
	}
	f := strings.Fields(string(avg))
	if len(f) < 3 {
		return unknown(fmt.Errorf("loadavg: %q", avg))
	}
	l15, _ := strconv.ParseFloat(f[2], 64)
	total, avail := meminfo(string(mem), "MemTotal"), meminfo(string(mem), "MemAvailable")
	return judgeLoad(l15, runtime.NumCPU(), total, avail)
}

func meminfo(s, key string) int64 {
	for _, l := range strings.Split(s, "\n") {
		if v, ok := strings.CutPrefix(l, key+":"); ok {
			n, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return n << 10
		}
	}
	return 0
}

func judgeLoad(load15 float64, cores int, memTotal, memAvail int64) Result {
	if memTotal <= 0 {
		return Bad(Unknown, "no memory figures", "")
	}
	free := 100 * memAvail / memTotal
	v := fmt.Sprintf("load %.2f on %d cores · %d%% memory free", load15, cores, free)
	per := load15 / float64(max(cores, 1))
	r := Okay(v)
	if per >= 1 || free < 15 {
		r = Bad(Warn, v, "busy for 15 minutes or memory low")
	}
	if per >= 2 || free < 5 {
		r = Bad(Fail, v, "overloaded or almost out of memory")
	}
	return r
}

func (p Probes) tls(ctx context.Context) Result {
	if p.Domain == "localhost" || strings.HasSuffix(p.Domain, ".localhost") {
		return Bad(Unknown, "local", "no certificates on a local machine")
	}
	least := time.Duration(1<<63 - 1)
	for _, host := range []string{"admin." + p.Domain, "status." + p.Domain} {
		d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		c, err := d.DialContext(ctx, "tcp", host+":443")
		if err != nil {
			return Bad(Fail, "no TLS", host+": "+err.Error())
		}
		certs := c.(*tls.Conn).ConnectionState().PeerCertificates
		_ = c.Close()
		if len(certs) > 0 {
			least = min(least, certs[0].NotAfter.Sub(p.Now()))
		}
	}
	return judgeExpiry(least)
}

func judgeExpiry(left time.Duration) Result {
	days := int(left.Hours() / 24)
	v := fmt.Sprintf("%d days left", days)
	switch {
	case days < 3:
		return Bad(Fail, v, "certificate about to expire")
	case days < 14:
		return Bad(Warn, v, "renewal hasn't happened yet")
	}
	return Okay(v)
}

func (p Probes) clock(ctx context.Context) Result {
	before := p.Now()
	c, err := p.Admin.Catalog(ctx, 2*time.Second)
	if err != nil {
		return unknown(err)
	}
	after := p.Now()
	mid := before.Add(after.Sub(before) / 2)
	return judgeDrift(c.Clock.Sub(mid))
}

func judgeDrift(d time.Duration) Result {
	d = d.Abs()
	v := fmt.Sprintf("%d ms apart", d.Milliseconds())
	switch {
	case d >= 5*time.Second:
		return Bad(Fail, v, "clocks disagree")
	case d >= 2*time.Second:
		return Bad(Warn, v, "clocks drifting")
	}
	return Okay(v)
}

func (p Probes) email(ctx context.Context) Result {
	if err := p.Mail.Hello(ctx); err != nil {
		return Bad(Fail, "can't sign in", err.Error())
	}
	return Okay("signed in")
}

func (p Probes) storage(ctx context.Context) Result {
	start := p.Now()
	if err := p.Files.Probe(ctx); err != nil {
		return Bad(Fail, "probe failed", err.Error())
	}
	return Okay(fmt.Sprintf("%d ms", p.Now().Sub(start).Milliseconds()))
}

func (p Probes) team(ctx context.Context) Result {
	noMFA, unused, err := p.Team.TeamSecurity(ctx, p.Now().AddDate(0, 0, -90))
	if err != nil {
		return unknown(err)
	}
	return judgeTeam(noMFA, unused)
}

func judgeTeam(noMFA, unusedOwners int) Result {
	v := fmt.Sprintf("%d without 2-step · %d unused Owners", noMFA, unusedOwners)
	switch {
	case noMFA > 0:
		return Bad(Fail, v, "an active member has no 2-step")
	case unusedOwners > 0:
		return Bad(Warn, v, "an Owner hasn't signed in for 90 days")
	}
	return Okay(v)
}

func (p Probes) logins(ctx context.Context) Result {
	n, err := p.Logins(ctx, p.Now().Add(-15*time.Minute))
	if err != nil {
		return unknown(err)
	}
	return judgeCount(n, 50, 200, "in 15 min")
}
