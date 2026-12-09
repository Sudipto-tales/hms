// Package httpapi wires the Chi router. Modules mount their routes under /api/v1 in later steps.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"hms/internal/config"
	"hms/internal/platform"
)

func NewRouter(cfg config.Config, deps *platform.Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Logger, middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/api/healthz", health(cfg, deps))
	r.Route("/api/v1", func(r chi.Router) {
		// step 03+: tenant resolver, auth, module routes
	})
	return r
}

// health reports the API and its dependencies. 200 only when every check passes.
func health(cfg config.Config, deps *platform.Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		checks := map[string]string{"postgres": "ok", "redis": "ok"}
		if err := deps.DB.Ping(ctx); err != nil {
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
