package subscription

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/subscription/subdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) changeRoutes(r *access.Router) {
	change := access.Can(platformauth.PermTenant)
	r.Handle(http.MethodPost, "/tenants/{id}/plan", change.Again(), s.handleConsoleChange)
	r.Handle(http.MethodGet, "/tenants/{id}/plan-change", change, s.handleConsoleQuote)
	r.Handle(http.MethodDelete, "/tenants/{id}/plan-change", change.Again(), s.handleConsoleCancel)
}

func (s *Service) hospitalChangeRoutes(r *access.Router) {
	admin := access.Can("subscription:view")
	r.Handle(http.MethodGet, "/subscription/plan-change", admin, s.handleHospitalQuote)
	r.Handle(http.MethodPost, "/subscription/plan-change", admin, s.handleHospitalChange)
	r.Handle(http.MethodDelete, "/subscription/plan-change", admin, s.handleHospitalCancel)
}

func pendingOut(ctx context.Context, q *subdb.Queries, id uuid.UUID) (*ChangeOut, error) {
	c, err := q.PendingChange(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return toChange(c), nil
}

type changeBody struct {
	PlanID string `json:"planId"`
	Cycle  string `json:"cycle"` // empty: keep the current one
	plan   uuid.UUID
}

func (b *changeBody) Validate(f validate.Fields) {
	id, err := uuid.Parse(b.PlanID)
	if err != nil {
		f.Add("planId", "Choose one of the listed plans.")
	}
	b.plan = id
	if b.Cycle != "" {
		f.OneOf("cycle", &b.Cycle, "monthly", "yearly")
	}
}

func quoteBody(r *http.Request) (changeBody, error) {
	b := changeBody{PlanID: r.URL.Query().Get("planId"), Cycle: r.URL.Query().Get("cycle")}
	f := validate.Fields{}
	if b.Validate(f); len(f) > 0 {
		return b, httpx.Invalid(f)
	}
	return b, nil
}

func hospitalRequester(r *http.Request) requester {
	who := hospitalauth.From(r.Context())
	return requester{hospital: &hospitalUser{who.User.ID, who.User.Name, httpx.ClientOf(r)}}
}

func (s *Service) handleConsoleQuote(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	b, err := quoteBody(r)
	if err != nil {
		return err
	}
	res, err := s.changePlan(r.Context(), requester{console: actorOf(r)}, t, b.plan, b.Cycle, true)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, res.Quote)
	return nil
}

// handleConsoleChange answers 204 when the plan changed at once, 202 when it waits for an invoice or the renewal.
func (s *Service) handleConsoleChange(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	var b changeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	res, err := s.changePlan(r.Context(), requester{console: actorOf(r)}, t, b.plan, b.Cycle, false)
	if err != nil {
		return err
	}
	if res.Applied {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	httpx.Write(w, http.StatusAccepted, res)
	return nil
}

func (s *Service) handleConsoleCancel(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	if err := s.cancelChange(r.Context(), requester{console: actorOf(r)}, t); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleHospitalQuote(w http.ResponseWriter, r *http.Request) error {
	b, err := quoteBody(r)
	if err != nil {
		return err
	}
	res, err := s.changePlan(r.Context(), hospitalRequester(r), tenant.From(r.Context()), b.plan, b.Cycle, true)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, res.Quote)
	return nil
}

func (s *Service) handleHospitalChange(w http.ResponseWriter, r *http.Request) error {
	var b changeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	res, err := s.changePlan(r.Context(), hospitalRequester(r), tenant.From(r.Context()), b.plan, b.Cycle, false)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, res)
	return nil
}

func (s *Service) handleHospitalCancel(w http.ResponseWriter, r *http.Request) error {
	if err := s.cancelChange(r.Context(), hospitalRequester(r), tenant.From(r.Context())); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
