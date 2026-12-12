package syscheck

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/syscheck/syscheckdb"
)

// An alert opens after two failures in a row and closes itself after 10 minutes green (Doc 13 §2).
const (
	failsToOpen = 2
	greenToShut = 10 * time.Minute
)

// alerts runs after each saved batch. The unique index keeps it to one alert a check, so the
// worker and the API can both get here at once.
func (s *Service) alerts(ctx context.Context, outs []Outcome) error {
	q := syscheckdb.New(s.DB)
	var errs []error
	for _, o := range outs {
		c, ok := s.find(o.Key)
		if !ok {
			continue
		}
		switch o.Result.Status {
		case Fail:
			last, err := q.LastResults(ctx, syscheckdb.LastResultsParams{Key: o.Key, N: failsToOpen})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if len(last) < failsToOpen || last[0].Status != string(Fail) || last[1].Status != string(Fail) {
				continue
			}
			msg := clip(c.Name+": "+o.Result.Value+detailOf(o.Result), 500)
			id, err := q.OpenAlert(ctx, syscheckdb.OpenAlertParams{Key: o.Key, Severity: c.Severity, Message: msg, OpenedAt: s.Now()})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // already open
			}
			if err != nil {
				errs = append(errs, err)
				continue
			}
			slog.WarnContext(ctx, "alert opened", "alert", id, "check", o.Key)
			if c.Severity == Critical && s.Tell != nil {
				if err := s.Tell(ctx, []string{platformauth.RoleOwner, platformauth.RoleDeveloper}, "[HMS] Failing: "+c.Name, s.mail(c, o)); err != nil {
					errs = append(errs, fmt.Errorf("alert email: %w", err))
				}
			}
		case OK:
			id, err := q.OpenAlertFor(ctx, o.Key)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				errs = append(errs, err)
				continue
			}
			bad, err := q.LastBad(ctx, o.Key)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if s.Now().Sub(bad) >= greenToShut {
				if err := q.CloseAlert(ctx, syscheckdb.CloseAlertParams{ID: id, ResolvedAt: ptr(s.Now())}); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

func detailOf(r Result) string {
	if r.Detail == "" {
		return ""
	}
	return " — " + r.Detail
}

func (s *Service) mail(c Check, o Outcome) string {
	return fmt.Sprintf("%s is failing.\n\nValue: %s\n%s\nHealthy when: %s\n\nWhat to do first: %s\n\nSystem Check: %s/system\n",
		c.Name, o.Result.Value, o.Result.Detail, c.Threshold, c.Runbook, s.Console)
}

type alertRow struct {
	ID         uuid.UUID  `json:"id"`
	Key        string     `json:"key"`
	Name       string     `json:"name"`
	Severity   string     `json:"severity"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	OpenedAt   time.Time  `json:"openedAt"`
	AckedBy    string     `json:"ackedBy,omitempty"`
	AckedAt    *time.Time `json:"ackedAt"`
	ResolvedAt *time.Time `json:"resolvedAt"`
	ResolvedBy string     `json:"resolvedBy,omitempty"` // empty and resolved: closed by itself
}

func (a *API) handleAlerts(w http.ResponseWriter, r *http.Request) error {
	filter := r.URL.Query().Get("status")
	if filter == "" {
		filter = "open"
	}
	if filter != "open" && filter != "resolved" && filter != "all" {
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_filter", Message: "Show open, resolved or all alerts."}
	}
	rows, err := syscheckdb.New(a.DB).Alerts(r.Context(), filter)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, x := range rows {
		for _, u := range []*uuid.UUID{x.AckedBy, x.ResolvedBy} {
			if u != nil {
				ids = append(ids, *u)
			}
		}
	}
	names, err := a.Names(r.Context(), ids)
	if err != nil {
		return err
	}
	out := make([]alertRow, 0, len(rows))
	for _, x := range rows {
		row := alertRow{ID: x.ID, Key: x.Key, Name: x.Name, Severity: x.Severity, Status: x.Status, Message: x.Message, OpenedAt: x.OpenedAt, AckedAt: x.AckedAt, ResolvedAt: x.ResolvedAt}
		if x.AckedBy != nil {
			row.AckedBy = names[*x.AckedBy]
		}
		if x.ResolvedBy != nil {
			row.ResolvedBy = names[*x.ResolvedBy]
		}
		out = append(out, row)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"alerts": out})
	return nil
}

var errAlertGone = &httpx.Error{Status: http.StatusConflict, Code: "alert_changed", Message: "Someone already handled this alert. The list has been refreshed."}

func (a *API) handleAlert(act string) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such alert."}
		}
		ctx := r.Context()
		p := platformauth.From(ctx)
		return pgx.BeginFunc(ctx, a.DB, func(tx pgx.Tx) error {
			q := syscheckdb.New(tx)
			var key string
			if act == "ack" {
				key, err = q.AckAlert(ctx, syscheckdb.AckAlertParams{ID: id, AckedBy: &p.User.ID, AckedAt: ptr(a.Now())})
			} else {
				key, err = q.ResolveAlert(ctx, syscheckdb.ResolveAlertParams{ID: id, ResolvedBy: &p.User.ID, ResolvedAt: ptr(a.Now())})
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return errAlertGone // a second click, someone else, or no such alert
			}
			if err != nil {
				return err
			}
			if err := audit.Platform(ctx, tx, audit.Event{At: a.Now(), UserID: &p.User.ID, Action: "platform.alert." + map[string]string{"ack": "acknowledged", "resolve": "resolved"}[act],
				TargetType: "alert", TargetID: id.String(), Client: httpx.ClientOf(r), Details: map[string]string{"check": key}}); err != nil {
				return err
			}
			httpx.Write(w, http.StatusOK, map[string]any{"ok": true})
			return nil
		})
	}
}

// OpenAlerts is the bell's count.
func (s *Service) OpenAlerts(ctx context.Context) (int, error) {
	n, err := syscheckdb.New(s.DB).OpenAlerts(ctx)
	if err != nil {
		return 0, fmt.Errorf("open alerts: %w", err)
	}
	return int(n), nil
}
