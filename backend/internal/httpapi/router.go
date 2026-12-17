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
	"hms/internal/portal"
	"hms/internal/provision"
	"hms/internal/subscription"
	"hms/internal/tenant"
	"hms/internal/usage"
)

// NewRouter also returns every declared route, so a test can spot undeclared ones.
// Part is a module that adds console pages, hospital pages, or both.
type Part any

type consolePart interface{ ConsoleRoutes(*access.Router) }
type hospitalPart interface{ HospitalRoutes(*access.Router) }

// patientPart is the patient portal: its own realm, where no staff session works.
type patientPart interface {
	Guard(http.ResponseWriter, *http.Request, access.Rule) (*http.Request, error)
	Routes(*access.Router)
}
type hookPart interface{ HookRoutes(chi.Router) }

func NewRouter(cfg config.Config, deps *platform.Deps, auth *platformauth.Service, tenants *tenant.Service, mods *modules.Service, people *hospitalauth.Service, makes *provision.Service, channels *notify.Service, subs *subscription.Service, use *usage.Service, more ...Part) (chi.Router, []access.Route) {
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
		use.ConsoleRoutes(console)
		for _, m := range more {
			if c, ok := m.(consolePart); ok {
				c.ConsoleRoutes(console)
			}
		}
	})
	r.Route(tenant.Prefix, func(r chi.Router) {
		r.Use(tenants.Realm)
		hospital = access.NewRouter(r, tenant.Prefix, people.Guard)
		tenants.HospitalRoutes(hospital)
		people.Routes(hospital)
		channels.HospitalRoutes(hospital)
		subs.HospitalRoutes(hospital)
		for _, m := range more {
			if h, ok := m.(hospitalPart); ok {
				h.HospitalRoutes(hospital)
			}
		}
	})
	// Callers without a browser or session: each route proves its caller by signature.
	r.Route("/api/v1/hooks/{slug}", func(r chi.Router) {
		r.Use(tenants.ByPath)
		for _, m := range more {
			if h, ok := m.(hookPart); ok {
				h.HookRoutes(r)
			}
		}
	})
	routes := append(console.Routes, hospital.Routes...)
	for _, m := range more {
		if p, ok := m.(patientPart); ok {
			r.Route(portal.Prefix, func(r chi.Router) {
				r.Use(tenants.Realm)
				patient := access.NewRouter(r, portal.Prefix, p.Guard)
				p.Routes(patient)
				routes = append(routes, patient.Routes...)
			})
		}
	}
	return r, routes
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
