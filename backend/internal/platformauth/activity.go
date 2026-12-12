package platformauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/platformauth/authdb"
)

type activity struct {
	At      time.Time       `json:"at"`
	By      string          `json:"by"` // empty: not a team member
	Action  string          `json:"action"`
	Details json.RawMessage `json:"details"`
}

// handleActivity lists what the team did to one hospital, newest first. The log holds no patient data.
func (s *Service) handleActivity(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This hospital doesn't exist."}
	}
	rows, err := audit.About(r.Context(), s.DB, "tenant", id.String())
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, row := range rows {
		if row.UserID != nil {
			ids = append(ids, *row.UserID)
		}
	}
	people, err := authdb.New(s.DB).Names(r.Context(), ids)
	if err != nil {
		return err
	}
	name := map[uuid.UUID]string{}
	for _, p := range people {
		name[p.ID] = p.Name
	}
	out := []activity{}
	for _, row := range rows {
		a := activity{At: row.At, Action: row.Action, Details: row.Details}
		if row.UserID != nil {
			a.By = name[*row.UserID]
		}
		out = append(out, a)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"activity": out})
	return nil
}

// named fills in who did each row.
func (s *Service) named(ctx context.Context, rows []audit.Row) error {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.UserID != nil {
			ids = append(ids, *r.UserID)
		}
	}
	people, err := authdb.New(s.DB).Names(ctx, ids)
	if err != nil {
		return err
	}
	name := map[uuid.UUID]string{}
	for _, p := range people {
		name[p.ID] = p.Name
	}
	for i, r := range rows {
		if r.UserID != nil {
			rows[i].By = name[*r.UserID]
		}
	}
	return nil
}

type person struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Service) handleAudit(w http.ResponseWriter, r *http.Request) error {
	f, err := audit.ParseFilter(r)
	if err != nil {
		return err
	}
	var rows []audit.Row
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) (err error) {
		rows, err = audit.List(r.Context(), tx, f, audit.PageSize+1)
		return err
	})
	if err != nil {
		return err
	}
	page, next := audit.Page(rows)
	if err := s.named(r.Context(), page); err != nil {
		return err
	}
	users, err := authdb.New(s.DB).Users(r.Context())
	if err != nil {
		return err
	}
	people := make([]person, 0, len(users))
	for _, u := range users {
		people = append(people, person{u.ID, u.Name})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"rows": page, "next": next, "people": people})
	return nil
}

func (s *Service) handleAuditCSV(w http.ResponseWriter, r *http.Request) error {
	f, err := audit.ParseFilter(r)
	if err != nil {
		return err
	}
	var rows []audit.Row
	err = s.tx(r.Context(), func(tx pgx.Tx, _ *authdb.Queries) (err error) {
		if rows, err = audit.List(r.Context(), tx, f, audit.ExportMax); err != nil {
			return err
		}
		p := From(r.Context())
		return audit.Platform(r.Context(), tx, s.event(&p.User.ID, "platform.audit.exported", httpx.ClientOf(r),
			map[string]string{"filter": r.URL.RawQuery, "rows": strconv.Itoa(len(rows))}))
	})
	if err != nil {
		return err
	}
	if err := s.named(r.Context(), rows); err != nil {
		return err
	}
	return audit.WriteCSV(w, "hms-platform-audit-"+s.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")+".csv", rows)
}

// Recent is the newest n platform rows with who did them, for the dashboard.
func (s *Service) Recent(ctx context.Context, n int) (rows []audit.Row, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) (err error) {
		rows, err = audit.List(ctx, tx, audit.Filter{Since: time.Unix(0, 0), Until: s.Now().Add(time.Hour)}, n)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rows, s.named(ctx, rows)
}

// TeamSecurity: active members without 2-step (the schema refuses that, so above 0 means tampering)
// and Owners who haven't signed in since unusedSince.
func (s *Service) TeamSecurity(ctx context.Context, unusedSince time.Time) (withoutMFA, unusedOwners int, err error) {
	r, err := authdb.New(s.DB).TeamSecurity(ctx, unusedSince)
	if err != nil {
		return 0, 0, fmt.Errorf("team security: %w", err)
	}
	return int(r.WithoutMfa), int(r.UnusedOwners), nil
}

// FailedSignIns: see audit.FailedSignIns.
func (s *Service) FailedSignIns(ctx context.Context, since time.Time) (int, error) {
	return audit.FailedSignIns(ctx, s.DB, since)
}

// Tell emails every active member with one of the roles. It tries them all and joins the failures.
func (s *Service) Tell(ctx context.Context, roles []string, subject, text string) error {
	to, err := authdb.New(s.DB).ActiveEmails(ctx, roles)
	if err != nil {
		return fmt.Errorf("team emails: %w", err)
	}
	var errs []error
	for _, a := range to {
		if err := s.Mail.Send(ctx, mailer.Message{To: a, Subject: subject, Text: text}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Names gives team members' names by id, for other modules' lists.
func (s *Service) Names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	people, err := authdb.New(s.DB).Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("team names: %w", err)
	}
	out := map[uuid.UUID]string{}
	for _, p := range people {
		out[p.ID] = p.Name
	}
	return out, nil
}
