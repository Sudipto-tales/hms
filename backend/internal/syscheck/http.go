package syscheck

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/syscheck/syscheckdb"
	"hms/internal/validate"
)

type Row struct {
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	Threshold string    `json:"threshold"`
	Severity  string    `json:"severity"`
	Every     int       `json:"everySecs"`
	Status    Status    `json:"status"`
	Value     string    `json:"value"`
	Detail    string    `json:"detail"`
	At        time.Time `json:"at"`
	Runbook   string    `json:"runbook"`
}

type Group struct {
	Key    string         `json:"key"`
	Status Status         `json:"status"`
	Counts map[Status]int `json:"counts"`
	Checks []Row          `json:"checks,omitempty"` // left out for the summary roles
}

type Report struct {
	Status  Status         `json:"status"`
	Counts  map[Status]int `json:"counts"`
	LastRun time.Time      `json:"lastRun"`
	Groups  []Group        `json:"groups"`
	Full    bool           `json:"full"`
}

// API is the System Check's console side: the registry plus who may see what.
type API struct {
	*Service
	Redis *redis.Client
	facts *Facts
}

func (a *API) ConsoleRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/syscheck", access.Can(platformauth.PermHealth), a.handleList)
	r.Handle(http.MethodGet, "/syscheck/{key}/history", access.Can(platformauth.PermSystem), a.handleHistory)
	r.Handle(http.MethodPost, "/syscheck/run", access.Can(platformauth.PermSystem), a.handleRun)
	r.Handle(http.MethodGet, "/syscheck/tenants", access.Can(platformauth.PermSystem), a.handleHospitals)
	r.Handle(http.MethodGet, "/alerts", access.Can(platformauth.PermSystem), a.handleAlerts)
	r.Handle(http.MethodPost, "/alerts/{id}/ack", access.Can(platformauth.PermSystem), a.handleAlert("ack"))
	r.Handle(http.MethodPost, "/alerts/{id}/resolve", access.Can(platformauth.PermSystem), a.handleAlert("resolve"))
}

// Report: the latest result of every check. Core checks without a fresh result (the worker is
// down, or Redis) are run here and now, so the page never depends on what it checks.
func (a *API) Report(ctx context.Context) (Report, error) {
	latest := map[string]Outcome{}
	rows, err := syscheckdb.New(a.DB).Latest(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "syscheck latest", "err", err)
	}
	for _, l := range rows {
		latest[l.Key] = Outcome{Key: l.Key, At: l.At, Result: Result{Status(l.Status), l.Value, l.Detail}}
	}
	var stale []Check
	now := a.Now()
	for _, c := range a.Checks() {
		if o, ok := latest[c.Key]; c.Core && (!ok || now.Sub(o.At) > 2*c.Every+time.Minute) {
			stale = append(stale, c)
		}
	}
	if len(stale) > 0 {
		outs := a.Run(ctx, stale)
		if err := a.Save(ctx, outs); err != nil {
			slog.ErrorContext(ctx, "syscheck results not saved", "err", err)
		}
		for _, o := range outs {
			latest[o.Key] = o
		}
	}
	return build(a.Checks(), latest), nil
}

func build(cs []Check, latest map[string]Outcome) Report {
	r := Report{Status: OK, Counts: map[Status]int{}}
	for _, g := range Groups {
		grp := Group{Key: g, Status: OK, Counts: map[Status]int{}}
		for _, c := range cs {
			if c.Group != g {
				continue
			}
			o, ok := latest[c.Key]
			if !ok {
				o.Result = Bad(Unknown, "not run yet", "")
			}
			grp.Status = Worse(grp.Status, o.Result.Status)
			grp.Counts[o.Result.Status]++
			r.Counts[o.Result.Status]++
			if o.At.After(r.LastRun) {
				r.LastRun = o.At
			}
			grp.Checks = append(grp.Checks, Row{Key: c.Key, Name: c.Name, Threshold: c.Threshold, Severity: c.Severity, Every: int(c.Every / time.Second),
				Status: o.Result.Status, Value: o.Result.Value, Detail: o.Result.Detail, At: o.At, Runbook: c.Runbook})
		}
		if len(grp.Checks) == 0 {
			continue
		}
		r.Status = Worse(r.Status, grp.Status)
		r.Groups = append(r.Groups, grp)
	}
	return r
}

func (a *API) reply(w http.ResponseWriter, r *http.Request, rep Report) {
	if rep.Full = platformauth.Can(platformauth.From(r.Context()).User.Role, platformauth.PermSystem); !rep.Full {
		for i := range rep.Groups {
			rep.Groups[i].Checks = nil
		}
	}
	httpx.Write(w, http.StatusOK, rep)
}

func (a *API) handleList(w http.ResponseWriter, r *http.Request) error {
	rep, err := a.Report(r.Context())
	if err != nil {
		return err
	}
	a.reply(w, r, rep)
	return nil
}

type point struct {
	At     time.Time `json:"at"`
	Status Status    `json:"status"`
	Value  string    `json:"value"`
}

func (a *API) handleHistory(w http.ResponseWriter, r *http.Request) error {
	key := chi.URLParam(r, "key")
	if _, ok := a.find(key); !ok {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such check."}
	}
	rows, err := syscheckdb.New(a.DB).History(r.Context(), syscheckdb.HistoryParams{Key: key, Since: a.Now().Add(-24 * time.Hour)})
	if err != nil {
		return err
	}
	out := make([]point, 0, len(rows))
	for _, p := range rows {
		out = append(out, point{p.At, Status(p.Status), p.Value})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"points": out})
	return nil
}

type runBody struct {
	Key string `json:"key"`
}

func (b *runBody) Validate(validate.Fields) {}

var errTooSoon = &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "All checks ran less than a minute ago. Try again in a moment."}

// handleRun runs here, not in the worker: "run now" must work while the worker is the thing that's down.
func (a *API) handleRun(w http.ResponseWriter, r *http.Request) error {
	var b runBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	cs := a.Checks()
	lock, wait := "syscheck:run:all", time.Minute
	if b.Key != "" {
		c, ok := a.find(b.Key)
		if !ok {
			return httpx.Invalid(validate.Fields{"key": "There is no such check."})
		}
		cs, lock, wait = []Check{c}, "syscheck:run:"+b.Key, 5*time.Second
	}
	ctx := r.Context()
	// A second click, or two people at once: one run a minute. Redis down: run anyway.
	if ok, err := a.Redis.SetNX(ctx, lock, 1, wait).Result(); err == nil && !ok {
		if b.Key != "" {
			return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "This check is already running."}
		}
		return errTooSoon
	} else if err != nil && !errors.Is(err, redis.Nil) {
		slog.WarnContext(ctx, "syscheck run lock", "err", err)
	}
	p := platformauth.From(ctx)
	details := map[string]string{"checks": "all"}
	if b.Key != "" {
		details["checks"] = b.Key
	}
	if err := pgx.BeginFunc(ctx, a.DB, func(tx pgx.Tx) error {
		return audit.Platform(ctx, tx, audit.Event{At: a.Now(), UserID: &p.User.ID, Action: "platform.syscheck.run", TargetType: "syscheck",
			TargetID: details["checks"], Client: httpx.ClientOf(r), Details: details})
	}); err != nil {
		return err
	}
	outs := a.Run(ctx, cs)
	if err := a.Save(ctx, outs); err != nil {
		slog.ErrorContext(ctx, "syscheck results not saved", "err", err)
	}
	rep, err := a.Report(ctx)
	if err != nil {
		return err
	}
	if b.Key == "" {
		rep.LastRun = slices.MaxFunc(outs, func(x, y Outcome) int { return x.At.Compare(y.At) }).At
	}
	a.reply(w, r, rep)
	return nil
}
