package tenant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/httpx"
	"hms/internal/tenant/tenantdb"
)

const (
	Prefix   = "/api/v1/app"
	cacheFor = time.Minute
)

// Tenant is the hospital a request belongs to.
type Tenant struct {
	ID       uuid.UUID `json:"id"`
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Status   string    `json:"status"`
	Category string    `json:"category"`
	Theme    Theme     `json:"theme"` // only in a request's own hospital
}

func fromRow(r tenantdb.Tenant) Tenant {
	return Tenant{ID: r.ID, Slug: r.Slug, Name: r.Name, Status: r.Status, Category: r.Category}
}

type tenantKey struct{}

// From gives the request's hospital. Its ID is uuid.Nil outside hospital routes, which db.InTenant refuses.
func From(ctx context.Context) Tenant {
	t, _ := ctx.Value(tenantKey{}).(Tenant)
	return t
}

var (
	errUnknown   = &httpx.Error{Status: http.StatusNotFound, Code: "hospital_not_found", Message: "There is no hospital at this address."}
	errSuspended = &httpx.Error{Status: http.StatusLocked, Code: "hospital_suspended", Message: "Access to this hospital is suspended. Please contact HMS support."}
	errOrigin    = &httpx.Error{Status: http.StatusForbidden, Code: "wrong_origin", Message: "Open this from your hospital's own address."}
)

// Realm finds the hospital from the page's address (Doc 10 §2.2) and lets only its pages in.
func (s *Service) Realm(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		slug, ok := s.slugOf(origin)
		if !ok {
			httpx.Fail(w, r, errOrigin)
			return
		}
		// Allowed even for an unknown hospital, or the browser would hide the reason from the page.
		if httpx.Origin(w, r, origin) {
			return
		}
		t, err := s.bySlug(r.Context(), slug)
		if err == nil {
			err = open(t)
		}
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantKey{}, t)))
	})
}

// ByPath finds the hospital from the {slug} in the path, for callers that aren't browsers
// (payment gateways). Those routes check their caller themselves, by signature.
func (s *Service) ByPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug := chi.URLParam(r, "slug")
		if slug == consoleSlug || !slugOK(slug) {
			httpx.Fail(w, r, errUnknown)
			return
		}
		t, err := s.bySlug(r.Context(), slug)
		if err == nil {
			err = open(t)
		}
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantKey{}, t)))
	})
}

func open(t Tenant) error {
	switch t.Status {
	case "setup", "live":
		return nil
	case "inactive":
		return errSuspended
	default:
		return errUnknown
	}
}

// URL is the address of a hospital's pages.
func (s *Service) URL(t Tenant) string { return s.scheme + t.Slug + s.domain }

var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

const slugMin, slugMax = 3, 30

func slugOK(slug string) bool {
	return len(slug) >= slugMin && len(slug) <= slugMax && slugPattern.MatchString(slug)
}

func (s *Service) slugOf(origin string) (string, bool) {
	rest, ok := strings.CutPrefix(origin, s.scheme)
	if !ok {
		return "", false
	}
	slug, ok := strings.CutSuffix(rest, s.domain)
	return slug, ok && slug != consoleSlug && slugOK(slug)
}

func cacheKeys(slug string) (key, changes string) {
	return "tenant:slug:" + slug, "tenant:changes:" + slug
}

// A read that began before a change must not put the old answer back after it.
var fill = redis.NewScript(`
if (redis.call('GET', KEYS[2]) or '') == ARGV[1] then redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3]) end
return 1`)

func (s *Service) bySlug(ctx context.Context, slug string) (Tenant, error) {
	key, changes := cacheKeys(slug)
	v, err := s.redis.MGet(ctx, key, changes).Result()
	if err != nil {
		return Tenant{}, fmt.Errorf("tenant cache: %w", err)
	}
	var t Tenant
	if cached, ok := v[0].(string); ok && json.Unmarshal([]byte(cached), &t) == nil {
		return t, nil
	}
	version, _ := v[1].(string)
	var row tenantdb.Tenant
	var theme Theme
	err = s.db.AsPlatform(ctx, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		if row, err = q.BySlug(ctx, slug); err != nil {
			return err
		}
		theme, err = readTheme(ctx, q, row.ID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, errUnknown
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("find tenant: %w", err)
	}
	t = fromRow(row)
	t.Theme = theme
	return t, s.remember(ctx, t, version)
}

// remember caches t, unless the hospital changed since version was read.
func (s *Service) remember(ctx context.Context, t Tenant, version string) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	key, changes := cacheKeys(t.Slug)
	if err := fill.Run(ctx, s.redis, []string{key, changes}, version, b, cacheFor.Milliseconds()).Err(); err != nil {
		return fmt.Errorf("tenant cache: %w", err)
	}
	return nil
}

// forget drops the cached hospital. Call it after the change is committed.
func (s *Service) forget(ctx context.Context, slugs ...string) error {
	_, err := s.redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		for _, slug := range slugs {
			key, changes := cacheKeys(slug)
			p.Incr(ctx, changes)
			p.Expire(ctx, changes, time.Hour)
			p.Del(ctx, key)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("tenant cache: %w", err)
	}
	return nil
}

// SessionRealm names a hospital's sessions in Redis, so that endSessions finds them all.
func SessionRealm(id uuid.UUID) string { return "tenant:" + id.String() }

func (s *Service) endSessions(ctx context.Context, id uuid.UUID) error {
	var keys []string
	all := s.redis.Scan(ctx, 0, SessionRealm(id)+":*", 500).Iterator()
	for key := range all.Vals(ctx) {
		keys = append(keys, key)
	}
	if err := all.Err(); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	if len(keys) == 0 {
		return nil
	}
	return s.redis.Del(ctx, keys...).Err()
}
