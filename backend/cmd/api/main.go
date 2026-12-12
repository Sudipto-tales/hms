// Command api is the HTTP API server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"

	"hms/internal/config"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpapi"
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps, err := platform.Open(ctx, cfg)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	defer deps.Close()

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
	if cfg.Local() {
		if err := store.MakeBucket(ctx); err != nil {
			slog.Warn("file storage isn't ready: pictures can't be uploaded", "err", err)
		}
	}
	tenants, err := tenant.Open(cfg, deps, store)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	mods := modules.Open(deps, tenants)
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: auth.Mail, Tenants: tenants, Modules: mods, Secure: !cfg.Local(), Now: time.Now}
	makes := &provision.Service{DB: deps.Data, Redis: deps.Redis, Tenants: tenants, Modules: mods, People: people,
		Enqueue: provision.Queue(asynq.NewClientFromRedisClient(deps.Redis))}
	channels, err := notify.Open(deps.Data, cfg.MasterKeys, notify.LiveProviders(cfg.Local()), notify.Queue(asynq.NewClientFromRedisClient(deps.Redis)))
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	subs := &subscription.Service{DB: deps.Data, Redis: deps.Redis, Files: store, Mail: auth.Mail, Plans: mods, Tenants: tenants, People: people, Now: time.Now}
	people.Subscriptions, mods.AfterPlan = subs, subs.Start
	router, _ := httpapi.NewRouter(cfg, deps, auth, tenants, mods, people, makes, channels, subs)
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: router, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		slog.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("listen", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTTL)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	slog.Info("api stopped")
}
