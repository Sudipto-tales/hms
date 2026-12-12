// Package tenant owns hospitals: creating them, switching them on and off, and finding the one a
// request belongs to.
package tenant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/config"
	"hms/internal/db"
	"hms/internal/files"
	"hms/internal/httpx"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/tenant/tenantdb"
	"hms/internal/validate"
)

const consoleSlug = "admin"

type Service struct {
	db             *db.DB
	redis          *redis.Client
	files          *files.Store
	scheme, domain string // around the slug: "https://" and ".hms.com"
}

func Open(cfg config.Config, deps *platform.Deps, store *files.Store) (*Service, error) {
	u, err := url.Parse(cfg.ConsoleURL)
	if err != nil {
		return nil, fmt.Errorf("CONSOLE_URL: %w", err)
	}
	domain, ok := strings.CutPrefix(u.Host, consoleSlug+".")
	if !ok || u.Scheme == "" {
		return nil, fmt.Errorf("CONSOLE_URL must start with %s., got %q", consoleSlug, cfg.ConsoleURL)
	}
	return &Service{deps.Data, deps.Redis, store, u.Scheme + "://", "." + domain}, nil
}

// actor is the team member making a change.
type actor struct {
	platformauth.Principal
	client httpx.Client
}

func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx, q *tenantdb.Queries) error) error {
	return s.db.AsPlatform(ctx, func(tx pgx.Tx) error { return f(tx, tenantdb.New(tx)) })
}

func record(ctx context.Context, tx pgx.Tx, a actor, action string, t tenantdb.Tenant, details map[string]string) error {
	details["slug"] = t.Slug
	return audit.Platform(ctx, tx, audit.Event{At: time.Now(), UserID: &a.User.ID, Action: "platform.tenant." + action,
		TargetType: "tenant", TargetID: t.ID.String(), Client: a.client, Details: details})
}

var (
	errNoTenant = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This hospital doesn't exist."}
	errTaken    = httpx.Invalid(validate.Fields{"slug": "Another hospital already uses this address."})
	errReserved = httpx.Invalid(validate.Fields{"slug": "This address is reserved. Choose another."})
	errFixed    = httpx.Invalid(validate.Fields{"slug": "The address can't change after go-live."})
)

func (s *Service) list(ctx context.Context) (tenants []tenantdb.Tenant, last map[uuid.UUID]tenantdb.TenantStatusEvent, themes map[uuid.UUID]Theme, err error) {
	last, themes = map[uuid.UUID]tenantdb.TenantStatusEvent{}, map[uuid.UUID]Theme{}
	err = s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		if tenants, err = q.List(ctx); err != nil {
			return err
		}
		events, err := q.LastEvents(ctx)
		for _, e := range events {
			last[e.TenantID] = e
		}
		if err != nil {
			return err
		}
		rows, err := q.Themes(ctx)
		for _, r := range rows {
			themes[r.TenantID] = themeOf(r)
		}
		return err
	})
	return tenants, last, themes, err
}

// Get finds a hospital for console code. Unknown and deleted ones are a 404.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Tenant, error) {
	var row tenantdb.Tenant
	err := s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) (err error) {
		row, err = q.Get(ctx, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, errNoTenant
	}
	return fromRow(row), err
}

// All gives every hospital, by name, to console code.
func (s *Service) All(ctx context.Context) ([]Tenant, error) {
	rows, _, _, err := s.list(ctx)
	out := make([]Tenant, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, err
}

// Categories gives the kinds of customer HMS sells to now.
func (s *Service) Categories(ctx context.Context) (out []tenantdb.Category, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		out, err = q.Categories(ctx)
		return err
	})
	return out, err
}

func freeSlug(ctx context.Context, q *tenantdb.Queries, slug string) error {
	reserved, err := q.Reserved(ctx, slug)
	if err != nil {
		return err
	}
	if reserved {
		return errReserved
	}
	return nil
}

func (s *Service) update(ctx context.Context, a actor, id uuid.UUID, b *tenantBody) (t tenantdb.Tenant, err error) {
	var old tenantdb.Tenant
	name, slug := b.Name, b.Slug
	err = s.tx(ctx, func(tx pgx.Tx, q *tenantdb.Queries) error {
		if old, err = lock(ctx, q, id); err != nil {
			return err
		}
		if slug != old.Slug {
			if old.LiveAt != nil {
				return errFixed
			}
			if err := freeSlug(ctx, q, slug); err != nil {
				return err
			}
		}
		t, err = q.Update(ctx, tenantdb.UpdateParams{ID: id, Slug: slug, Name: name,
			City: kept(b.City, old.City), State: kept(b.State, old.State), Gstin: kept(b.GSTIN, old.Gstin), Address: kept(b.Address, old.Address)})
		var e *pgconn.PgError
		if errors.As(err, &e) && e.Code == "23505" {
			return errTaken
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, a, "updated", t, map[string]string{"name": name, "oldName": old.Name, "oldSlug": old.Slug})
	})
	if err != nil {
		return t, err
	}
	return t, s.forget(context.WithoutCancel(ctx), old.Slug, t.Slug)
}

// kept: not sent keeps what was there, sent empty clears it.
func kept(sent, old *string) *string {
	if sent == nil {
		return old
	}
	return orNil(*sent)
}

func lock(ctx context.Context, q *tenantdb.Queries, id uuid.UUID) (tenantdb.Tenant, error) {
	t, err := q.Lock(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errNoTenant
	}
	return t, err
}

func (s *Service) setStatus(ctx context.Context, a actor, id uuid.UUID, b *statusBody) (t tenantdb.Tenant, e tenantdb.TenantStatusEvent, err error) {
	// Hanging up must not leave a switched-off hospital's people signed in.
	ctx = context.WithoutCancel(ctx)
	err = s.tx(ctx, func(tx pgx.Tx, q *tenantdb.Queries) error {
		old, err := lock(ctx, q, id)
		if err != nil {
			return err
		}
		next, action := "inactive", "deactivated"
		if b.Status == "active" {
			next, action = "setup", "reactivated"
			if old.LiveAt != nil {
				next = "live"
			}
		} else if b.Confirm != old.Slug {
			return httpx.Invalid(validate.Fields{"confirm": "Type " + old.Slug + " exactly."})
		}
		from := []string{"setup", "live"}
		if b.Status == "active" {
			from = []string{"inactive"}
		}
		t = old
		if !slices.Contains(from, old.Status) {
			return &httpx.Error{Status: http.StatusConflict, Code: "already_done", Message: "Someone already changed this. Please reload the page."}
		}
		if t, err = q.SetStatus(ctx, tenantdb.SetStatusParams{ID: id, Status: next}); err != nil {
			return err
		}
		e = tenantdb.TenantStatusEvent{TenantID: id, FromStatus: old.Status, ToStatus: next, Reason: b.Reason, Note: b.Note,
			ByUser: a.User.ID, ByName: a.User.Name, At: time.Now()}
		if err := q.AddEvent(ctx, tenantdb.AddEventParams{TenantID: e.TenantID, FromStatus: e.FromStatus, ToStatus: e.ToStatus,
			Reason: e.Reason, Note: e.Note, ByUser: e.ByUser, ByName: e.ByName, At: e.At}); err != nil {
			return err
		}
		return record(ctx, tx, a, action, t, map[string]string{"reason": b.Reason})
	})
	// Also when it was already done: an earlier try may have stopped before this point.
	if t.ID != uuid.Nil {
		if ferr := s.forget(ctx, t.Slug); ferr != nil {
			return t, e, errors.Join(err, ferr)
		}
		if t.Status == "inactive" {
			err = errors.Join(err, s.endSessions(ctx, id))
		}
	}
	return t, e, err
}
