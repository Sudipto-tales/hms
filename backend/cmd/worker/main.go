// Command worker runs background jobs (Asynq on Redis).
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"

	"hms/internal/audit"
	"hms/internal/config"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/provision"
	"hms/internal/subscription"
	"hms/internal/tenant"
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
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: auth.Mail, Tenants: tenants, Modules: mods, Secure: !cfg.Local(), Now: time.Now}
	makes := &provision.Service{DB: deps.Data, Redis: deps.Redis, Tenants: tenants, Modules: mods, People: people}
	subs := &subscription.Service{DB: deps.Data, Redis: deps.Redis, Files: store, Mail: auth.Mail, Plans: mods, Tenants: tenants, People: people, Now: time.Now}
	people.Subscriptions, mods.AfterPlan = subs, subs.Start

	redis := asynq.RedisClientOpt{Addr: cfg.RedisAddr}
	srv := asynq.NewServer(
		redis,
		asynq.Config{Concurrency: 5, Queues: map[string]int{"critical": 6, "default": 3, "low": 1}},
	)
	mux := asynq.NewServeMux()
	mux.HandleFunc(audit.TaskMaintain, audit.Maintain(deps.DB))
	mux.HandleFunc(provision.Task, makes.Handle)
	channels, err := notify.Open(deps.Data, cfg.MasterKeys, notify.LiveProviders(cfg.Local()), notify.Queue(asynq.NewClient(redis)))
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	mux.HandleFunc(notify.Task, channels.Handle)
	mux.HandleFunc(notify.TaskMaintain, channels.Maintain)
	mux.HandleFunc(subscription.TaskDaily, func(ctx context.Context, _ *asynq.Task) error { return subs.Run(ctx) })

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
	// 03:30 UTC is 09:00 in India (G23): reminders arrive in working hours.
	if _, err := nightly.Register("30 3 * * *", asynq.NewTask(subscription.TaskDaily, nil), asynq.MaxRetry(2)); err != nil {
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
