// Command worker runs background jobs (Asynq on Redis).
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"

	"hms/internal/appointments"
	"hms/internal/audit"
	"hms/internal/config"
	"hms/internal/crypto"
	"hms/internal/deploys"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/inventory"
	"hms/internal/ipd"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/personal"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/provision"
	"hms/internal/reports"
	"hms/internal/safe"
	"hms/internal/subscription"
	"hms/internal/syscheck"
	"hms/internal/tenant"
	"hms/internal/usage"
)

func main() {
	cfg := config.Load()
	deps, err := platform.Open(context.Background(), cfg)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	auth, err := platformauth.Open(cfg, deps)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	store, err := files.Open(cfg, deps.Redis)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	tenants, err := tenant.Open(cfg, deps, store)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	mods := modules.Open(deps, tenants)
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: auth.Mail, Tenants: tenants, Modules: mods, Secure: !cfg.Local(), Now: time.Now, Team: auth}
	makes := &provision.Service{DB: deps.Data, Redis: deps.Redis, Tenants: tenants, Modules: mods, People: people}
	subs := &subscription.Service{DB: deps.Data, Redis: deps.Redis, Files: store, Mail: auth.Mail, Plans: mods, Tenants: tenants, People: people, Box: auth.Box, Team: auth, Now: time.Now}
	people.Subscriptions, mods.AfterPlan = subs, subs.Start

	redis := asynq.RedisClientOpt{Addr: cfg.RedisAddr}
	srv := asynq.NewServer(
		redis,
		asynq.Config{Concurrency: 5, Queues: map[string]int{"critical": 6, "default": 3, "low": 1}},
	)
	mux := asynq.NewServeMux()
	job := func(name string, h asynq.HandlerFunc) asynq.HandlerFunc {
		return syscheck.Job(deps.DB, time.Now, name, h)
	}
	mux.HandleFunc(audit.TaskMaintain, job(audit.TaskMaintain, audit.Maintain(deps.DB)))
	mux.HandleFunc(provision.Task, makes.Handle)
	channels, err := notify.Open(deps.Data, cfg.MasterKeys, notify.LiveProviders(cfg.Local()), notify.Queue(asynq.NewClient(redis)))
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	mux.HandleFunc(notify.Task, channels.Handle)
	mux.HandleFunc(notify.TaskMaintain, job(notify.TaskMaintain, channels.Maintain))
	use := &usage.Service{DB: deps.Data, Redis: deps.Redis, Modules: mods, Tenants: tenants, People: people, Now: time.Now}
	mux.HandleFunc(usage.TaskDaily, job(usage.TaskDaily, use.Handle))
	mux.HandleFunc(subscription.TaskDaily, job(subscription.TaskDaily, func(ctx context.Context, _ *asynq.Task) error { return subs.Run(ctx) }))
	box, err := crypto.New(cfg.MasterKeys)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	appts := &appointments.Jobs{Service: appointments.Open(deps.Data, mods.Gate, nil, channels, deps.Redis, box), Tenants: tenants.All, Switched: mods.Switcher("appointments")}
	mux.HandleFunc(appointments.TaskRemind, job(appointments.TaskRemind, appts.Remind))
	mux.HandleFunc(appointments.TaskMissed, job(appointments.TaskMissed, appts.Missed))
	stock := &inventory.Jobs{DB: deps.Data, Tenants: tenants.All, Switched: mods.Switcher("inventory"), Now: time.Now, Bell: personal.Open(deps.Data, deps.Redis).Ring}
	mux.HandleFunc(inventory.TaskReconcile, job(inventory.TaskReconcile, stock.Reconcile))
	beds := &ipd.Jobs{Service: ipd.Open(deps.Data, mods.Gate, channels, deps.Redis), Tenants: tenants.All, Switched: mods.Switcher("ipd")}
	mux.HandleFunc(ipd.TaskBedDays, job(ipd.TaskBedDays, beds.BedDays))
	figures := &reports.Jobs{DB: deps.Data, Tenants: tenants.All, Now: time.Now}
	mux.HandleFunc(reports.TaskDaily, job(reports.TaskDaily, figures.Daily))
	sys := syscheck.Open(cfg, deps, store, auth)
	sys.AddHospitals(syscheck.Facts{Tenants: tenants.All, Subs: subs.Board, Channels: channels.Health, Admins: people.AdminSafety, Failed: makes.FailedRuns, Storage: use.StorageOf, Ledger: inventory.Mismatched(deps.Data), Now: time.Now})
	if err := sys.Sync(context.Background()); err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	mux.HandleFunc(syscheck.TaskTick, sys.HandleTick)
	mux.HandleFunc(syscheck.TaskMaintain, job(syscheck.TaskMaintain, sys.HandleMaintain))
	if err := syscheck.Job(deps.DB, time.Now, syscheck.WorkerStarted, func(context.Context, *asynq.Task) error { return nil })(context.Background(), nil); err != nil {
		slog.Error("startup", "err", err)
	}
	ships := &deploys.Service{DB: deps.DB, Data: deps.Data, Cfg: cfg, Now: time.Now}
	if err := ships.Record(context.Background(), "worker"); err != nil {
		slog.Error("deployment not recorded", "err", err)
	}
	beat, stop := context.WithCancel(context.Background())
	defer stop()
	safe.Go("worker heartbeat", func() { syscheck.Beat(beat, deps.Redis, time.Now) })

	// 20:30 UTC is 2 am in India.
	nightly := asynq.NewScheduler(redis, nil)
	if _, err := nightly.Register("30 20 * * *", asynq.NewTask(audit.TaskMaintain, nil)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if _, err := nightly.Register("40 20 * * *", asynq.NewTask(notify.TaskMaintain, nil)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// 18:45 UTC is 00:15 in India: yesterday's counters are complete.
	if _, err := nightly.Register("45 18 * * *", asynq.NewTask(usage.TaskDaily, nil), asynq.MaxRetry(3)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// 03:30 UTC is 09:00 in India (G23): reminders arrive in working hours.
	if _, err := nightly.Register("30 3 * * *", asynq.NewTask(subscription.TaskDaily, nil), asynq.MaxRetry(2)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if _, err := nightly.Register("50 20 * * *", asynq.NewTask(syscheck.TaskMaintain, nil), asynq.MaxRetry(3)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if _, err := nightly.Register("*/10 * * * *", asynq.NewTask(appointments.TaskRemind, nil), asynq.MaxRetry(0), asynq.Unique(9*time.Minute)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// 21:00 UTC is 02:30 in India: the quietest hour for stock.
	if _, err := nightly.Register("0 21 * * *", asynq.NewTask(inventory.TaskReconcile, nil), asynq.MaxRetry(2)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// 18:40 UTC is 00:10 in India: yesterday's unseen bookings become no-shows.
	// 18:35 UTC is 00:05 in India: yesterday's bed-days.
	if _, err := nightly.Register("35 18 * * *", asynq.NewTask(ipd.TaskBedDays, nil), asynq.MaxRetry(3)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if _, err := nightly.Register("40 18 * * *", asynq.NewTask(appointments.TaskMissed, nil), asynq.MaxRetry(3)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// 20:00 UTC is 01:30 in India: after the bed-days and no-shows of the day that ended.
	if _, err := nightly.Register("0 20 * * *", asynq.NewTask(reports.TaskDaily, nil), asynq.MaxRetry(3)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	// Every minute; Unique: a slow tick never piles up behind itself.
	if _, err := nightly.Register("* * * * *", asynq.NewTask(syscheck.TaskTick, nil), asynq.MaxRetry(0), asynq.Timeout(50*time.Second), asynq.Unique(55*time.Second)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if err := nightly.Start(); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	defer nightly.Shutdown()

	slog.Info("worker starting", "redis", cfg.RedisAddr, "env", cfg.Env)
	if err := srv.Run(mux); err != nil {
		slog.Error("worker", "err", err)
		os.Exit(1)
	}
}
