// Package apitest calls the real API in tests, as any team member or from any hospital's page.
package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hms/internal/access"
	"hms/internal/httpapi"
	"hms/internal/modules"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/testenv"
)

const Console = "http://admin.localhost:5173"

type Body = map[string]any

type Server struct {
	T      *testing.T
	Deps   *platform.Deps
	Auth   *platformauth.Service
	Routes []access.Route
	mux    http.Handler
}

func New(t *testing.T) *Server {
	t.Helper()
	cfg, deps := testenv.Open(t)
	auth, err := platformauth.Open(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	tenants, err := tenant.Open(cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	mux, routes := httpapi.NewRouter(cfg, deps, auth, tenants, modules.Open(deps, tenants))
	return &Server{t, deps, auth, routes, mux}
}

// Browser is one browser on one page's address.
type Browser struct {
	s      *Server
	Origin string
	Cookie *http.Cookie
	UserID uuid.UUID
}

func (s *Server) From(origin string) *Browser   { return &Browser{s: s, Origin: origin} }
func (s *Server) Hospital(slug string) *Browser { return s.From("http://" + slug + ".localhost:5173") }

// As signs in a new team member who just confirmed their password. Signing in itself is tested in platformauth.
func (s *Server) As(role string) *Browser {
	s.T.Helper()
	b := s.From(Console)
	b.UserID = uuid.New()
	_, err := s.Deps.DB.Exec(context.Background(), `INSERT INTO platform_users (id, name, email, role, status, password_hash, mfa_secret,
		mfa_key_id, mfa_enabled_at) VALUES ($1, $2, $3, $4, 'active', 'none', 'none', 'none', now())`,
		b.UserID, "Test "+role, b.UserID.String()+"@hms.com", role)
	if err != nil {
		s.T.Fatal(err)
	}
	token, _, err := s.Auth.Sessions.Create(context.Background(), b.UserID)
	if err != nil {
		s.T.Fatal(err)
	}
	if err := s.Auth.Sessions.MarkReauth(context.Background(), token); err != nil {
		s.T.Fatal(err)
	}
	b.Cookie = &http.Cookie{Name: "hms_ps", Value: token}
	return b
}

// Stale gives the same person a session that hasn't confirmed the password lately.
func (b *Browser) Stale() *Browser {
	b.s.T.Helper()
	token, _, err := b.s.Auth.Sessions.Create(context.Background(), b.UserID)
	if err != nil {
		b.s.T.Fatal(err)
	}
	return &Browser{s: b.s, Origin: b.Origin, UserID: b.UserID, Cookie: &http.Cookie{Name: "hms_ps", Value: token}}
}

type Reply struct {
	Code int
	Head http.Header
	Raw  string
	Body map[string]any
}

// Do sends body as JSON; a string goes as it is.
func (b *Browser) Do(method, path string, body any) Reply {
	t := b.s.T
	t.Helper()
	var buf bytes.Buffer
	if raw, ok := body.(string); ok {
		buf.WriteString(raw)
	} else if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, &buf)
	r.Header.Set("Content-Type", "application/json")
	if b.Origin != "" {
		r.Header.Set("Origin", b.Origin)
	}
	if b.Cookie != nil {
		r.AddCookie(b.Cookie)
	}
	w := httptest.NewRecorder()
	b.s.mux.ServeHTTP(w, r)
	out := Reply{Code: w.Code, Head: w.Header(), Raw: w.Body.String()}
	if strings.HasPrefix(out.Raw, "{") {
		if err := json.Unmarshal(w.Body.Bytes(), &out.Body); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return out
}

func (r Reply) err() map[string]any { e, _ := r.Body["error"].(map[string]any); return e }

func (r Reply) ErrCode() string { c, _ := r.err()["code"].(string); return c }

func (r Reply) Field(name string) string {
	f, _ := r.err()["fields"].(map[string]any)
	v, _ := f[name].(string)
	return v
}

// Want checks the status and, for failures, the error code.
func (r Reply) Want(t *testing.T, code int, errCode string) Reply {
	t.Helper()
	if r.Code != code || r.ErrCode() != errCode {
		t.Fatalf("got %d %s, want %d %s", r.Code, r.Raw, code, errCode)
	}
	return r
}
