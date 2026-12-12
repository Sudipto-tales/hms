package platformauth

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"hms/internal/access"
	"hms/internal/httpx"
	"hms/internal/password"
	"hms/internal/platformauth/authdb"
	"hms/internal/session"
	"hms/internal/validate"
)

const (
	Prefix = "/api/v1/platform"
	cookie = "hms_ps"
)

// Principal is the signed-in team member.
type Principal struct {
	User   authdb.PlatformUser
	Reauth time.Time
	token  string
}

type principalKey struct{}

func From(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

// Acting lets a background job work for the team member who asked for it.
func Acting(ctx context.Context, id uuid.UUID, name string) context.Context {
	return context.WithValue(ctx, principalKey{}, Principal{User: authdb.PlatformUser{ID: id, Name: name}})
}

// Realm lets in only the console's own pages (Doc 10 §2.1, §2.3).
func (s *Service) Realm(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		changes := r.Method != http.MethodGet && r.Method != http.MethodHead
		// Browsers leave Origin off same-origin reads, never off writes.
		if origin != s.ConsoleURL && (origin != "" || changes) {
			httpx.Fail(w, r, &httpx.Error{Status: http.StatusForbidden, Code: "wrong_origin", Message: "Open this from the HMS Console."})
			return
		}
		if httpx.Origin(w, r, origin) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

var signInAgain = map[session.State]*httpx.Error{
	session.None:    {Status: http.StatusUnauthorized, Code: "not_signed_in", Message: "Please sign in."},
	session.Idle:    {Status: http.StatusUnauthorized, Code: "idle_timeout", Message: "Signed out after 15 minutes without activity."},
	session.Expired: {Status: http.StatusUnauthorized, Code: "session_expired", Message: "Please sign in again."},
	session.Evicted: {Status: http.StatusUnauthorized, Code: "signed_in_elsewhere", Message: "Signed out because this account signed in elsewhere."},
}

func (s *Service) Guard(w http.ResponseWriter, r *http.Request, rule access.Rule) (*http.Request, error) {
	if rule.Public {
		return r, nil
	}
	p, err := s.principal(r)
	if err != nil {
		return r, err
	}
	if rule.Perm != "" && !Can(p.User.Role, rule.Perm) {
		return r, &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Your role doesn't allow this."}
	}
	if rule.Reauth && s.Now().Sub(p.Reauth) > reauthFor {
		return r, &httpx.Error{Status: http.StatusForbidden, Code: "reauth_required", Message: "Please confirm your password and code."}
	}
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p)), nil
}

func (s *Service) principal(r *http.Request) (Principal, error) {
	c, err := r.Cookie(cookie)
	if err != nil || c.Value == "" {
		return Principal{}, signInAgain[session.None]
	}
	ctx := r.Context()
	state, sess, err := s.Sessions.Touch(ctx, c.Value)
	if err != nil {
		return Principal{}, err
	}
	if state == session.Idle {
		if err := s.log(ctx, s.event(&sess.UserID, "platform.session.idle_timeout", httpx.ClientOf(r), nil)); err != nil {
			return Principal{}, err
		}
	}
	if state != session.Active {
		return Principal{}, signInAgain[state]
	}
	// Read fresh each time, so a changed role or a disabled account takes effect at once.
	u, err := authdb.New(s.DB).User(ctx, sess.UserID)
	if err != nil {
		return Principal{}, err
	}
	if u.Status != "active" {
		return Principal{}, signInAgain[session.None]
	}
	return Principal{User: u, Reauth: sess.Reauth, token: c.Value}, nil
}

func (s *Service) Routes(r *access.Router) {
	const post, get = http.MethodPost, http.MethodGet
	r.Handle(post, "/auth/login", access.Public(), s.handleLogin)
	r.Handle(post, "/auth/mfa", access.Public(), s.handleMFA)
	r.Handle(post, "/invites/accept", access.Public(), s.handleAccept)
	r.Handle(post, "/mfa/setup", access.Public(), s.handleSetup)
	r.Handle(post, "/mfa/confirm", access.Public(), s.handleConfirm)
	r.Handle(get, "/auth/me", access.SignedIn(), s.handleMe)
	r.Handle(get, "/tenants/{id}/activity", access.Can(PermView), s.handleActivity)
	r.Handle(get, "/audit", access.Can(PermView), s.handleAudit)
	r.Handle(get, "/audit.csv", access.Can(PermAuditExport).Again(), s.handleAuditCSV)
	r.Handle(post, "/auth/logout", access.SignedIn(), s.handleLogout)
	r.Handle(post, "/auth/reauth", access.SignedIn(), s.handleReauth)
	r.Handle(get, "/team", access.Can(PermTeam), s.handleTeam)
	r.Handle(post, "/team", access.Can(PermTeam).Again(), s.handleInvite)
	r.Handle(post, "/team/{id}/invite", access.Can(PermTeam).Again(), s.handleResend)
	r.Handle(http.MethodPut, "/team/{id}/role", access.Can(PermTeam).Again(), s.handleRole)
	r.Handle(post, "/team/{id}/disable", access.Can(PermTeam).Again(), s.teamAction(s.disable))
	r.Handle(post, "/team/{id}/enable", access.Can(PermTeam).Again(), s.teamAction(s.enable))
	r.Handle(post, "/team/{id}/unlock", access.Can(PermTeam).Again(), s.teamAction(s.unlock))
	r.Handle(post, "/team/{id}/reset-mfa", access.Can(PermTeam).Again(), s.handleResetMFA)
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (b *loginBody) Validate(f validate.Fields) {
	f.Email("email", &b.Email)
	f.Secret("password", b.Password, password.MaxLength)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var b loginBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.login(r.Context(), b.Email, b.Password, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"ticket": t})
	return nil
}

type ticketBody struct {
	Ticket string `json:"ticket"`
}

func (b *ticketBody) Validate(f validate.Fields) { f.Secret("ticket", b.Ticket, 100) }

type mfaBody struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

func (b *mfaBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	checkCode(f, &b.Code, true)
}

func (s *Service) handleMFA(w http.ResponseWriter, r *http.Request) error {
	var b mfaBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	in, err := s.secondStep(r.Context(), b.Ticket, b.Code, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	return s.writeSignedIn(w, in)
}

type confirmBody struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

func (b *confirmBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	checkCode(f, &b.Code, false)
}

func (s *Service) handleConfirm(w http.ResponseWriter, r *http.Request) error {
	var b confirmBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	in, err := s.confirmMFA(r.Context(), b.Ticket, b.Code, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	return s.writeSignedIn(w, in)
}

func (s *Service) writeSignedIn(w http.ResponseWriter, in signedIn) error {
	s.setCookie(w, in.Token, 0)
	body := me(in.User)
	if in.RecoveryCodes != nil {
		body["recoveryCodes"] = in.RecoveryCodes
	}
	if in.RecoveryCodesLeft != nil {
		body["recoveryCodesLeft"] = *in.RecoveryCodesLeft
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

func (s *Service) setCookie(w http.ResponseWriter, value string, maxAge int) {
	//nolint:gosec // Secure is off only on local http
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: value, Path: Prefix, MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode})
}

func me(u authdb.PlatformUser) map[string]any {
	return map[string]any{
		"user":        map[string]any{"id": u.ID, "name": u.Name, "email": u.Email, "role": u.Role},
		"permissions": slices.Clone(rolePerms[u.Role]),
	}
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) error {
	httpx.Write(w, http.StatusOK, me(From(r.Context()).User))
	return nil
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if err := s.logout(r.Context(), From(r.Context()), httpx.ClientOf(r)); err != nil {
		return err
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type reauthBody struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (b *reauthBody) Validate(f validate.Fields) {
	f.Secret("password", b.Password, password.MaxLength)
	checkCode(f, &b.Code, true)
}

func (s *Service) handleReauth(w http.ResponseWriter, r *http.Request) error {
	var b reauthBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.reauth(r.Context(), From(r.Context()), b.Password, b.Code, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type acceptBody struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

func (b *acceptBody) Validate(f validate.Fields) {
	f.Secret("token", b.Token, 100)
	f.Secret("password", b.Password, password.MaxLength)
}

func (s *Service) handleAccept(w http.ResponseWriter, r *http.Request) error {
	var b acceptBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t, err := s.acceptInvite(r.Context(), b.Token, b.Password, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"ticket": t})
	return nil
}

func (s *Service) handleSetup(w http.ResponseWriter, r *http.Request) error {
	var b ticketBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.limit(r.Context(), "setup", httpx.ClientOf(r), 30); err != nil {
		return err
	}
	secret, url, qr, err := s.setupMFA(r.Context(), b.Ticket)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"secret": secret, "url": url, "qr": qr})
	return nil
}

type member struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	Locked      bool       `json:"locked"`
	MFA         bool       `json:"mfa"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
}

func (s *Service) member(u authdb.PlatformUser) member {
	return member{u.ID, u.Name, u.Email, u.Role, u.Status, s.locked(u), u.MfaEnabledAt != nil, u.LastLoginAt}
}

func (s *Service) handleTeam(w http.ResponseWriter, r *http.Request) error {
	users, err := authdb.New(s.DB).Users(r.Context())
	if err != nil {
		return err
	}
	out := make([]member, 0, len(users))
	for _, u := range users {
		out = append(out, s.member(u))
	}
	httpx.Write(w, http.StatusOK, map[string]any{"members": out})
	return nil
}

type inviteBody struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

func (b *inviteBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Email("email", &b.Email)
	f.OneOf("role", &b.Role, Roles...)
}

func (s *Service) handleInvite(w http.ResponseWriter, r *http.Request) error {
	var b inviteBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	u, sent, err := s.invite(r.Context(), From(r.Context()), b.Name, b.Email, b.Role, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"member": s.member(u), "emailSent": sent})
	return nil
}

func (s *Service) handleResend(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This person isn't on the team."}
	}
	sent, err := s.resendInvite(r.Context(), From(r.Context()), id, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"emailSent": sent})
	return nil
}

func memberID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, errNoMember
	}
	return id, nil
}

type roleBody struct {
	Role string `json:"role"`
}

func (b *roleBody) Validate(f validate.Fields) { f.OneOf("role", &b.Role, Roles...) }

func (s *Service) handleRole(w http.ResponseWriter, r *http.Request) error {
	id, err := memberID(r)
	if err != nil {
		return err
	}
	var b roleBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	u, err := s.setRole(r.Context(), From(r.Context()), id, b.Role, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"member": s.member(u)})
	return nil
}

func (s *Service) teamAction(do func(context.Context, Principal, uuid.UUID, httpx.Client) (authdb.PlatformUser, error)) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := memberID(r)
		if err != nil {
			return err
		}
		u, err := do(r.Context(), From(r.Context()), id, httpx.ClientOf(r))
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"member": s.member(u)})
		return nil
	}
}

func (s *Service) handleResetMFA(w http.ResponseWriter, r *http.Request) error {
	id, err := memberID(r)
	if err != nil {
		return err
	}
	u, sent, err := s.resetMFA(r.Context(), From(r.Context()), id, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"member": s.member(u), "emailSent": sent})
	return nil
}
