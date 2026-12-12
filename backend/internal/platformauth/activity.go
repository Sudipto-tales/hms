package platformauth

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"hms/internal/audit"
	"hms/internal/httpx"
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
