// Package httpapi wires the Chi router. Modules mount their routes under /api/v1 in later steps.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"hms/internal/access"
	"hms/internal/config"
	"hms/internal/hospitalauth"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/provision"
	"hms/internal/subscription"
	"hms/internal/tenant"
)

// NewRouter also returns every declared route, so a test can spot undeclared ones.
func NewRouter(cfg config.Config, deps *platform.Deps, auth *platformauth.Service, tenants *tenant.Service, mods *modules.Service, people *hospitalauth.Service, makes *provision.Service, channels *notify.Service, subs *subscription.Service) (chi.Router, []access.Route) {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Logger, middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/api/healthz", health(cfg, deps))
	var console, hospital *access.Router
	r.Route(platformauth.Prefix, func(r chi.Router) {
		r.Use(auth.Realm)
		console = access.NewRouter(r, platformauth.Prefix, auth.Guard)
		auth.Routes(console)
		tenants.ConsoleRoutes(console)
		mods.ConsoleRoutes(console)
		people.ConsoleRoutes(console)
		makes.ConsoleRoutes(console)
		channels.ConsoleRoutes(console)
		subs.ConsoleRoutes(console)
	})
	r.Route(tenant.Prefix, func(r chi.Router) {
		r.Use(tenants.Realm)
		hospital = access.NewRouter(r, tenant.Prefix, people.Guard)
		tenants.HospitalRoutes(hospital)
		people.Routes(hospital)
		channels.HospitalRoutes(hospital)
		subs.HospitalRoutes(hospital)
	})
	return r, append(console.Routes, hospital.Routes...)
}

// health reports the API and its dependencies. 200 only when every check passes.
func health(cfg config.Config, deps *platform.Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		checks := map[string]string{"postgres": "ok", "redis": "ok"}
		if err := errors.Join(deps.DB.Ping(ctx), deps.Data.Ping(ctx)); err != nil {
			checks["postgres"] = err.Error()
		}
		if err := deps.Redis.Ping(ctx).Err(); err != nil {
			checks["redis"] = err.Error()
		}
		status, code := "ok", http.StatusOK
		for k, v := range checks {
			if v != "ok" {
				status, code = "degraded", http.StatusServiceUnavailable
				if cfg.Env != "local" { // never expose connection details outside local dev
					checks[k] = "fail"
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status, "checks": checks, "host": req.Host, "version": cfg.Version,
		})
	}
}
