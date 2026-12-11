package tenant

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/tenant/tenantdb"
	"hms/internal/validate"
)

func (s *Service) HospitalRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/tenant", access.Public(), s.handlePublic)
}

func (s *Service) ConsoleRoutes(r *access.Router) {
	manage := access.Can(platformauth.PermTenant)
	r.Handle(http.MethodGet, "/tenants", access.Can(platformauth.PermView), s.handleList)
	r.Handle(http.MethodPost, "/tenants", manage, s.handleCreate)
	r.Handle(http.MethodPatch, "/tenants/{id}", manage, s.handleUpdate)
	r.Handle(http.MethodPost, "/tenants/{id}/status", manage.Again(), s.handleStatus)
}

// handlePublic answers anyone, so it says only what the sign-in page shows.
func (s *Service) handlePublic(w http.ResponseWriter, r *http.Request) error {
	t := From(r.Context())
	httpx.Write(w, http.StatusOK, map[string]string{"name": t.Name, "slug": t.Slug, "status": t.Status})
	return nil
}

type item struct {
	ID         uuid.UUID `json:"id"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	Category   string    `json:"category"`
	Status     string    `json:"status"`
	SlugFixed  bool      `json:"slugFixed"`
	CreatedAt  time.Time `json:"createdAt"`
	LastChange *change   `json:"lastChange"`
}

type change struct {
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	Note   string    `json:"note"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

func toItem(t tenantdb.Tenant, e *tenantdb.TenantStatusEvent) item {
	i := item{ID: t.ID, Slug: t.Slug, Name: t.Name, Category: t.Category, Status: t.Status, SlugFixed: t.LiveAt != nil, CreatedAt: t.CreatedAt}
	if e != nil {
		i.LastChange = &change{e.ToStatus, e.Reason, e.Note, e.ByName, e.At}
	}
	return i
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	tenants, last, err := s.list(r.Context())
	if err != nil {
		return err
	}
	out := make([]item, 0, len(tenants))
	for _, t := range tenants {
		if e, ok := last[t.ID]; ok {
			out = append(out, toItem(t, &e))
		} else {
			out = append(out, toItem(t, nil))
		}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tenants": out})
	return nil
}

type tenantBody struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (b *tenantBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Text("slug", &b.Slug, slugMax)
	b.Slug = strings.ToLower(b.Slug)
	if !slugOK(b.Slug) {
		f.Add("slug", "Use 3 to 30 letters, numbers or single hyphens, starting with a letter.")
	}
}

func actorOf(r *http.Request) actor {
	return actor{platformauth.From(r.Context()), httpx.ClientOf(r)}
}

func (s *Service) handleCreate(w http.ResponseWriter, r *http.Request) error {
	var b tenantBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.create(r.Context(), actorOf(r), b.Name, b.Slug)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"tenant": toItem(t, nil)})
	return nil
}

// IDOf reads the hospital's ID from the address.
func IDOf(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, errNoTenant
	}
	return id, nil
}

func (s *Service) handleUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := IDOf(r)
	if err != nil {
		return err
	}
	var b tenantBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.update(r.Context(), actorOf(r), id, b.Name, b.Slug)
	if err != nil {
		return err
	}
	var last *tenantdb.TenantStatusEvent
	err = s.tx(r.Context(), func(_ pgx.Tx, q *tenantdb.Queries) error {
		events, err := q.LastEvent(r.Context(), id)
		if len(events) > 0 {
			last = &events[0]
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tenant": toItem(t, last)})
	return nil
}

// Doc 08 §4.
var reasons = map[string][]string{
	"inactive": {"non_payment", "contract_ended", "policy", "security", "own_request", "other"},
	"active":   {"payment_received", "issue_resolved", "contract_renewed", "by_mistake", "other"},
}

type statusBody struct {
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Note    string `json:"note"`
	Confirm string `json:"confirm"` // the slug, when switching off
}

func (b *statusBody) Validate(f validate.Fields) {
	f.OneOf("status", &b.Status, "active", "inactive")
	f.OneOf("reason", &b.Reason, reasons[b.Status]...)
	f.Note("note", &b.Note, 500)
	if b.Note == "" && slices.Contains([]string{"other", "security"}, b.Reason) {
		f.Add("note", "Add a short note for this reason.")
	}
	b.Confirm = strings.TrimSpace(b.Confirm)
}

func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) error {
	id, err := IDOf(r)
	if err != nil {
		return err
	}
	var b statusBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, e, err := s.setStatus(r.Context(), actorOf(r), id, &b)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tenant": toItem(t, &e)})
	return nil
}
