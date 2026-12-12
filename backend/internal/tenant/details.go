package tenant

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/tenant/tenantdb"
	"hms/internal/validate"
)

// Details are a hospital's own particulars. Optional ones may be empty.
type Details struct {
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	City    string `json:"city"`
	State   string `json:"state"`
	GSTIN   string `json:"gstin"`
	Address string `json:"address"`
}

func (b *Details) Validate(f validate.Fields) {
	validateNames(f, &b.Name, &b.Slug)
	f.Text("city", &b.City, 100)
	f.OneOf("state", &b.State, validate.States...)
	f.GSTIN("gstin", &b.GSTIN)
	f.Note("address", &b.Address, 300)
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// SlugProblem refuses an address that can't be given out now.
func (s *Service) SlugProblem(ctx context.Context, slug string) error {
	return s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		if err := freeSlug(ctx, q, slug); err != nil {
			return err
		}
		_, err := q.BySlug(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return errTaken
	})
}

// Create adds a hospital that stays closed until Opened. tx sees every hospital.
func (s *Service) Create(ctx context.Context, tx pgx.Tx, d Details, category string, c httpx.Client) (Tenant, error) {
	q := tenantdb.New(tx)
	if err := freeSlug(ctx, q, d.Slug); err != nil {
		return Tenant{}, err
	}
	t, err := q.Create(ctx, tenantdb.CreateParams{Slug: d.Slug, Name: d.Name, Category: category, City: orNil(d.City),
		State: orNil(d.State), Gstin: orNil(d.GSTIN), Address: orNil(d.Address)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, errTaken
	}
	if err != nil {
		return Tenant{}, err
	}
	return fromRow(t), record(ctx, tx, actor{platformauth.From(ctx), c}, "created", t, map[string]string{"name": d.Name})
}

// Seed adds the first branch and its departments. Safe to repeat.
func (s *Service) Seed(ctx context.Context, t Tenant, branch string, departments []string) error {
	return s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		if err := q.AddBranch(ctx, tenantdb.AddBranchParams{TenantID: t.ID, Name: branch}); err != nil {
			return err
		}
		return q.AddDepartments(ctx, tenantdb.AddDepartmentsParams{TenantID: t.ID, Names: departments, Branch: branch})
	})
}

// Opened lets people in to a new hospital. Safe to repeat.
func (s *Service) Opened(ctx context.Context, t Tenant) error {
	err := s.tx(ctx, func(tx pgx.Tx, q *tenantdb.Queries) error {
		n, err := q.Opened(ctx, t.ID)
		if err != nil || n == 0 {
			return err
		}
		return record(ctx, tx, actor{platformauth.From(ctx), httpx.Client{}}, "opened", tenantdb.Tenant{ID: t.ID, Slug: t.Slug}, map[string]string{})
	})
	if err != nil {
		return err
	}
	return s.forget(context.WithoutCancel(ctx), t.Slug)
}

func (s *Service) of(r *http.Request) (Tenant, error) {
	id, err := IDOf(r)
	if err != nil {
		return Tenant{}, err
	}
	return s.Get(r.Context(), id)
}

type detailItem struct {
	item
	City     string   `json:"city"`
	State    string   `json:"state"`
	GSTIN    string   `json:"gstin"`
	Address  string   `json:"address"`
	Branches int64    `json:"branches"`
	History  []change `json:"history"`
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Service) handleDetails(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := IDOf(r)
	if err != nil {
		return err
	}
	out := detailItem{History: []change{}}
	var th Theme
	err = s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		t, err := q.Get(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoTenant
		}
		if err != nil {
			return err
		}
		events, err := q.Events(ctx, id)
		if err != nil {
			return err
		}
		for _, e := range events {
			out.History = append(out.History, change{e.ToStatus, e.Reason, e.Note, e.ByName, e.At})
		}
		out.item = toItem(t, nil)
		if len(events) > 0 {
			out.LastChange = &out.History[0]
		}
		out.City, out.State, out.GSTIN, out.Address = text(t.City), text(t.State), text(t.Gstin), text(t.Address)
		if out.Branches, err = q.CountBranches(ctx, id); err != nil {
			return err
		}
		th, err = readTheme(ctx, q, id)
		return err
	})
	if err != nil {
		return err
	}
	if out.Theme, err = s.show(ctx, th); err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tenant": out})
	return nil
}

func (s *Service) handleSignOut(w http.ResponseWriter, r *http.Request) error {
	t, err := s.of(r)
	if err != nil {
		return err
	}
	ctx := context.WithoutCancel(r.Context())
	if err := s.endSessions(ctx, t.ID); err != nil {
		return err
	}
	err = s.tx(ctx, func(tx pgx.Tx, _ *tenantdb.Queries) error {
		return record(ctx, tx, actorOf(r), "signed_out", tenantdb.Tenant{ID: t.ID, Slug: t.Slug}, map[string]string{})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type note struct {
	ID   uuid.UUID `json:"id"`
	Text string    `json:"text"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

func (s *Service) handleNotes(w http.ResponseWriter, r *http.Request) error {
	t, err := s.of(r)
	if err != nil {
		return err
	}
	out := []note{}
	err = s.tx(r.Context(), func(_ pgx.Tx, q *tenantdb.Queries) error {
		rows, err := q.Notes(r.Context(), t.ID)
		for _, n := range rows {
			out = append(out, note{n.ID, n.Text, n.ByName, n.At})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"notes": out})
	return nil
}

type noteBody struct {
	Text string `json:"text"`
}

func (b *noteBody) Validate(f validate.Fields) {
	f.Note("text", &b.Text, 1000)
	if b.Text == "" {
		f.Add("text", "This is required.")
	}
}

func (s *Service) handleAddNote(w http.ResponseWriter, r *http.Request) error {
	t, err := s.of(r)
	if err != nil {
		return err
	}
	var b noteBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	a := actorOf(r)
	var n tenantdb.TenantNote
	err = s.tx(r.Context(), func(tx pgx.Tx, q *tenantdb.Queries) error {
		n, err = q.AddNote(r.Context(), tenantdb.AddNoteParams{TenantID: t.ID, Text: b.Text, ByUser: a.User.ID, ByName: a.User.Name})
		if err != nil {
			return err
		}
		return record(r.Context(), tx, a, "note_added", tenantdb.Tenant{ID: t.ID, Slug: t.Slug}, map[string]string{})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"note": note{n.ID, n.Text, n.ByName, n.At}})
	return nil
}
