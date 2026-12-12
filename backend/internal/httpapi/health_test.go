package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hms/internal/config"
	"hms/internal/dashboard"
	"hms/internal/hospitalauth"
	"hms/internal/httpapi"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/provision"
	"hms/internal/subscription"
	"hms/internal/tenant"
	"hms/internal/testenv"
	"hms/internal/usage"
)

type healthBody struct {
	Status  string
	Checks  map[string]string
	Host    string
	Version string
}

func router(t *testing.T, cfg config.Config, deps *platform.Deps) http.Handler {
	t.Helper()
	auth, err := platformauth.Open(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	tenants, err := tenant.Open(cfg, deps, nil)
	if err != nil {
		t.Fatal(err)
	}
	mods := modules.Open(deps, tenants)
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: auth.Mail, Tenants: tenants, Modules: mods, Now: time.Now}
	r, _ := httpapi.NewRouter(cfg, deps, auth, tenants, mods, people, &provision.Service{}, &notify.Service{}, &subscription.Service{}, &usage.Service{}, &dashboard.Service{})
	return r
}

func getHealth(t *testing.T, cfg config.Config, deps *platform.Deps) (int, healthBody) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://sun.localhost/api/healthz", nil)
	rec := httptest.NewRecorder()
	router(t, cfg, deps).ServeHTTP(rec, req)
	var b healthBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return rec.Code, b
}

func TestHealthAllUp(t *testing.T) {
	cfg, deps := testenv.Open(t)
	code, b := getHealth(t, cfg, deps)
	if code != http.StatusOK || b.Status != "ok" || b.Checks["postgres"] != "ok" || b.Checks["redis"] != "ok" {
		t.Fatalf("got %d %+v", code, b)
	}
	if b.Host != "sun.localhost" || b.Version != "test" {
		t.Fatalf("host/version: %+v", b)
	}
}

func TestHealthServiceDown(t *testing.T) {
	for _, service := range []string{"postgres", "redis"} {
		for _, env := range []string{"local", "production"} {
			t.Run(service+"/"+env, func(t *testing.T) {
				cfg, deps := testenv.Open(t)
				cfg.Env = env
				other := "redis"
				if service == "postgres" {
					deps.DB.Close()
				} else {
					other = "postgres"
					_ = deps.Redis.Close()
				}
				code, b := getHealth(t, cfg, deps)
				if code != http.StatusServiceUnavailable || b.Status != "degraded" || b.Checks[other] != "ok" {
					t.Fatalf("got %d %+v", code, b)
				}
				detail := b.Checks[service]
				if env == "production" && detail != "fail" {
					t.Fatalf("production leaked %q", detail)
				}
				if env == "local" && (detail == "fail" || detail == "ok") {
					t.Fatalf("local should show the real error, got %q", detail)
				}
			})
		}
	}
}

func TestUnknownRoute(t *testing.T) {
	cfg, deps := testenv.Open(t)
	rec := httptest.NewRecorder()
	router(t, cfg, deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestMigrationsApplied(t *testing.T) {
	_, deps := testenv.Open(t)
	var n int
	err := deps.DB.QueryRow(context.Background(),
		"SELECT count(*) FROM pg_extension WHERE extname IN ('pgcrypto', 'citext')").Scan(&n)
	if err != nil || n != 2 {
		t.Fatalf("extensions: %d, %v", n, err)
	}
}
