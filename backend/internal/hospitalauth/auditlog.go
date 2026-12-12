package hospitalauth

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/tenant"
)

// The hospital's own audit log, for its Tenant Admin. It holds no patient data: the log never does.

// teamName stands in for a member of the HMS team, whose name the hospital doesn't need.
const teamName = "HMS team"

func (s *Service) auditRows(ctx context.Context, t tenant.Tenant, f audit.Filter, n int, export *Principal, c httpx.Client) (rows []audit.Row, err error) {
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		if rows, err = audit.ListTenant(ctx, tx, f, n); err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, r := range rows {
			if r.UserID != nil {
				ids = append(ids, *r.UserID)
			}
		}
		people, err := q.UserNames(ctx, ids)
		if err != nil {
			return err
		}
		name := map[uuid.UUID]string{}
		for _, p := range people {
			name[p.ID] = p.Name
		}
		for i, r := range rows {
			if r.UserID == nil {
				continue
			}
			if rows[i].By = name[*r.UserID]; rows[i].By == "" {
				rows[i].By = teamName
			}
		}
		if export == nil {
			return nil
		}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: s.Now(), UserID: &export.User.ID, Action: "audit.exported", TargetType: "tenant", TargetID: t.ID.String(),
			Client: c, Details: map[string]string{"rows": strconv.Itoa(len(rows))}})
	})
	return rows, err
}

func (s *Service) handleAudit(w http.ResponseWriter, r *http.Request) error {
	f, err := audit.ParseFilter(r)
	if err != nil {
		return err
	}
	t := tenant.From(r.Context())
	rows, err := s.auditRows(r.Context(), t, f, audit.PageSize+1, nil, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	page, next := audit.Page(rows)
	var people []hospitaldb.AllNamesRow
	err = s.in(r.Context(), t, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		people, err = q.AllNames(r.Context())
		return err
	})
	if err != nil {
		return err
	}
	type person struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	out := make([]person, 0, len(people))
	for _, p := range people {
		out = append(out, person{p.ID, p.Name})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"rows": page, "next": next, "people": out})
	return nil
}

func (s *Service) handleAuditCSV(w http.ResponseWriter, r *http.Request) error {
	f, err := audit.ParseFilter(r)
	if err != nil {
		return err
	}
	p := From(r.Context())
	t := tenant.From(r.Context())
	rows, err := s.auditRows(r.Context(), t, f, audit.ExportMax, &p, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	return audit.WriteCSV(w, "audit-log-"+t.Slug+"-"+s.Now().In(hospitalZone).Format(time.DateOnly)+".csv", rows)
}
