package hospitalauth

import (
	"context"
	"net/http"

	"hms/internal/httpx"
	"hms/internal/password"
	"hms/internal/session"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Re-auth: the password again before a route marked .Again() (bank details, security settings).

var errReauth = httpx.Invalid(validate.Fields{"password": "That password isn't right. Too many wrong tries sign you out."})

type reauthBody struct {
	Password string `json:"password"`
}

func (b *reauthBody) Validate(f validate.Fields) {
	f.Secret("password", b.Password, password.MaxLength)
}

func (s *Service) handleReauth(w http.ResponseWriter, r *http.Request) error {
	var b reauthBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.reauth(r.Context(), tenant.From(r.Context()), From(r.Context()), b.Password, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) reauth(ctx context.Context, t tenant.Tenant, p Principal, pw string, c httpx.Client) error {
	if err := s.limit(ctx, t, "reauth", c, 30); err != nil {
		return err
	}
	hash := ""
	if p.User.PasswordHash != nil && !s.locked(p.User) {
		hash = *p.User.PasswordHash
	}
	ok, err := password.Verify(ctx, pw, hash)
	if err != nil {
		return err
	}
	if ok {
		if err := s.log(ctx, t, s.event(&p.User.ID, "reauth.passed", c, nil)); err != nil {
			return err
		}
		return s.sessions(t).MarkReauth(ctx, p.token)
	}
	locked, err := s.fail(ctx, t, p.User, "reauth.failed", c)
	if err != nil {
		return err
	}
	if locked {
		// Wrong again and again inside a session: likely not the owner at the keyboard.
		if err := s.sessions(t).EndAll(context.WithoutCancel(ctx), p.User.ID); err != nil {
			return err
		}
		return signInAgain[session.None]
	}
	return errReauth
}
