package provision

import (
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/provision/provisiondb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	manage := access.Can(platformauth.PermTenant)
	r.Handle(http.MethodPost, "/tenants", manage.Again(), s.handleCreate)
	r.Handle(http.MethodPost, "/tenants/check", manage, s.handleCheck)
	r.Handle(http.MethodGet, "/tenants/{id}/provisioning", access.Can(platformauth.PermView), s.handleProgress)
	r.Handle(http.MethodPost, "/tenants/{id}/provisioning/retry", manage, s.handleRetry)
}

// hospitalBody is everything the wizard asks.
type hospitalBody struct {
	tenant.Details
	tenant.Look
	PlanID     string          `json:"planId"`
	Cycle      string          `json:"cycle"`
	TrialDays  int32           `json:"trialDays"`
	Modules    map[string]bool `json:"modules"` // where it differs from the plan
	AdminName  string          `json:"adminName"`
	AdminEmail string          `json:"adminEmail"`
	AdminPhone string          `json:"adminPhone"`
}

func (b *hospitalBody) choice() modules.Choice {
	id, _ := uuid.Parse(b.PlanID) // checked in Validate
	return modules.Choice{Plan: id, Cycle: b.Cycle, Trial: b.TrialDays, Modules: b.Modules}
}

func (b *hospitalBody) Validate(f validate.Fields) {
	b.Details.Validate(f)
	b.Look.Validate(f)
	if uuid.Validate(b.PlanID) != nil {
		f.Add("planId", "Choose one of the listed plans.")
	}
	f.OneOf("cycle", &b.Cycle, "monthly", "yearly")
	if !slices.Contains([]int32{0, 7, 14, 30}, b.TrialDays) {
		f.Add("trialDays", "Choose one of the listed options.")
	}
	f.Text("adminName", &b.AdminName, 100)
	f.Email("adminEmail", &b.AdminEmail)
	f.Phone("adminPhone", &b.AdminPhone)
}

// fieldsOf says which wizard step asks for what.
var fieldsOf = map[string][]string{
	"slug":    {"slug"}, // asked while typing it
	"basics":  {"name", "slug", "city", "state", "gstin", "address"},
	"plan":    {"planId", "cycle", "trialDays"},
	"modules": {"modules"},
	"theme":   {"displayName", "primary", "accent"},
	"admin":   {"adminName", "adminEmail", "adminPhone"},
}

// checkBody is the wizard so far: only the named step's problems count.
type checkBody struct {
	Step string `json:"step"`
	hospitalBody
}

func (b *checkBody) Validate(f validate.Fields) {
	f.OneOf("step", &b.Step, slices.Collect(maps.Keys(fieldsOf))...)
	all := validate.Fields{}
	b.hospitalBody.Validate(all)
	for _, field := range fieldsOf[b.Step] {
		if problem, bad := all[field]; bad {
			f.Add(field, problem)
		}
	}
}

func (s *Service) handleCheck(w http.ResponseWriter, r *http.Request) error {
	var b checkBody
	err := httpx.Decode(w, r, &b)
	if err == nil {
		switch b.Step {
		case "basics", "slug":
			err = s.Tenants.SlugProblem(r.Context(), b.Slug)
		case "plan":
			c := b.choice()
			c.Modules = nil
			_, err = s.Modules.Check(r.Context(), c)
		case "modules":
			_, err = s.Modules.Check(r.Context(), b.choice())
		}
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleCreate(w http.ResponseWriter, r *http.Request) error {
	var b hospitalBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.start(r.Context(), &b, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"tenant": map[string]any{"id": t.ID, "slug": t.Slug, "name": t.Name}})
	return nil
}

type stepItem struct {
	Key  string `json:"key"`
	Done bool   `json:"done"`
}

func (s *Service) handleProgress(w http.ResponseWriter, r *http.Request) error {
	id, err := tenant.IDOf(r)
	if err != nil {
		return err
	}
	var run provisiondb.ProvisioningRun
	err = s.tx(r.Context(), func(_ pgx.Tx, q *provisiondb.Queries) error {
		run, err = q.Run(r.Context(), id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This hospital wasn't made by the wizard."}
	}
	if err != nil {
		return err
	}
	steps := []stepItem{}
	for _, key := range Steps {
		steps = append(steps, stepItem{key, run.Status == "done" || slices.Contains(run.Done, key)})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"status": run.Status, "steps": steps, "error": run.Error})
	return nil
}

func (s *Service) handleRetry(w http.ResponseWriter, r *http.Request) error {
	id, err := tenant.IDOf(r)
	if err != nil {
		return err
	}
	if err := s.retry(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
