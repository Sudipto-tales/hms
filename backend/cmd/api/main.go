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

	"hms/internal/appointments"
	"hms/internal/billing"
	"hms/internal/config"
	"hms/internal/dashboard"
	"hms/internal/deploys"
	"hms/internal/deptuse"
	"hms/internal/doctors"
	"hms/internal/encounters"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/hr"
	"hms/internal/httpapi"
	"hms/internal/inventory"
	"hms/internal/ipd"
	"hms/internal/lab"
	"hms/internal/modules"
	"hms/internal/movers"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/payroll"
	"hms/internal/personal"
	"hms/internal/pharmacy"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/portal"
	"hms/internal/prescriptions"
	"hms/internal/provision"
	"hms/internal/radiology"
	"hms/internal/reports"
	"hms/internal/settings"
	"hms/internal/subscription"
	"hms/internal/syscheck"
	"hms/internal/tenant"
	"hms/internal/usage"
	"hms/internal/wards"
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
	people := &hospitalauth.Service{DB: deps.Data, Redis: deps.Redis, Mail: auth.Mail, Tenants: tenants, Modules: mods, Secure: !cfg.Local(), Now: time.Now, Team: auth}
	makes := &provision.Service{DB: deps.Data, Redis: deps.Redis, Tenants: tenants, Modules: mods, People: people,
		Enqueue: provision.Queue(asynq.NewClientFromRedisClient(deps.Redis))}
	channels, err := notify.Open(deps.Data, cfg.MasterKeys, notify.LiveProviders(cfg.Local()), notify.Queue(asynq.NewClientFromRedisClient(deps.Redis)))
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	subs := &subscription.Service{DB: deps.Data, Redis: deps.Redis, Files: store, Mail: auth.Mail, Plans: mods, Tenants: tenants, People: people, Box: auth.Box, Team: auth, Now: time.Now}
	people.Subscriptions, mods.AfterPlan = subs, subs.Start
	use := &usage.Service{DB: deps.Data, Redis: deps.Redis, Modules: mods, Tenants: tenants, People: people, Now: time.Now}
	mods.Used = use.Count
	sys := syscheck.Open(cfg, deps, store, auth)
	sys.AddHospitals(syscheck.Facts{Tenants: tenants.All, Subs: subs.Board, Channels: channels.Health, Admins: people.AdminSafety, Failed: makes.FailedRuns, Storage: use.StorageOf, Ledger: inventory.Mismatched(deps.Data), Now: time.Now})
	set := settings.Open(deps.Data, deps.Redis, mods, tenants)
	set.Files, set.Box, set.Mail, set.Admins, set.Team, set.Room = store, auth.Box, auth.Mail, people, auth, use.Room
	people.Policies, people.Messages = set, channels
	docs := doctors.Open(deps.Data, mods.Gate, set)
	beds := wards.Open(deps.Data, mods.Gate, set)
	pts := patients.Open(deps.Data, mods.Gate, auth.Box)
	pts.Files, pts.Room, pts.Movers = store, use.Room, movers.All()
	beds.Redis = deps.Redis
	items := inventory.Open(deps.Data, mods.Gate, set)
	appts := appointments.Open(deps.Data, mods.Gate, docs, channels, deps.Redis, auth.Box)
	appts.OnComplete = append(appts.OnComplete, billing.VisitDone)
	bills, err := billing.Open(deps.Data, mods.Gate, tenants, cfg.MasterKeys, billing.LiveGateways(cfg.Local()))
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	enc := encounters.New(deps.Data, mods.Gate, appts)
	rx := prescriptions.Open(deps.Data, mods.Gate)
	rx.Files, rx.Room = store, use.Room
	mine := personal.Open(deps.Data, deps.Redis)
	labs := lab.Open(deps.Data, mods.Gate, channels, auth.Box, tenants)
	rads := radiology.Open(deps.Data, mods.Gate, channels, auth.Box, tenants)
	rads.Files, rads.Room = store, use.Room
	shops := pharmacy.Open(deps.Data, mods.Gate)
	inpatient := ipd.Open(deps.Data, mods.Gate, channels, deps.Redis)
	depts := deptuse.Open(deps.Data, mods.Gate)
	staff := hr.Open(deps.Data, mods.Gate, channels)
	pay := payroll.Open(deps.Data, mods.Gate, channels, auth.Box, mods.Switcher("attendance"))
	labs.Bell, rads.Bell, depts.Bell, staff.Bell, pay.Bell = mine.Ring, mine.Ring, mine.Ring, mine.Ring, mine.Ring
	doors := portal.Open(portal.Service{DB: deps.Data, Redis: deps.Redis, Modules: mods, Ended: subs.Ended, Tenants: tenants, Texts: channels, Patients: pts, Appts: appts,
		Rx: rx, Lab: labs, Rad: rads, Bills: bills, Secure: !cfg.Local()})
	if cfg.Local() {
		doors.LocalMail = auth.Mail
	}
	figures := reports.Open(deps.Data, mods.Gate, mods.Switcher("inventory"))
	board := &dashboard.Service{Redis: deps.Redis, Tenants: tenants, Subs: subs, People: people, Team: auth, Checks: sys, Now: time.Now}
	if err := people.SeedAllRoles(context.Background()); err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	if err := sys.Sync(context.Background()); err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	ships := &deploys.Service{DB: deps.DB, Data: deps.Data, Cfg: cfg, Now: time.Now}
	if err := ships.Record(context.Background(), "api"); err != nil {
		slog.Error("deployment not recorded", "err", err)
	}
	router, _ := httpapi.NewRouter(cfg, deps, auth, tenants, mods, people, makes, channels, subs, use, board, sys, ships, set, docs, beds, pts, appts, items, enc, rx, bills, labs, rads, shops, inpatient, depts, staff, pay, doors, figures, mine)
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
