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

	"hms/internal/config"
	"hms/internal/httpapi"
	"hms/internal/modules"
	"hms/internal/platform"
	"hms/internal/platformauth"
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
	tenants, err := tenant.Open(cfg, deps)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	router, _ := httpapi.NewRouter(cfg, deps, auth, tenants, modules.Open(deps, tenants))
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
