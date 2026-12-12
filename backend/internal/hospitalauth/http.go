package hospitalauth

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"hms/internal/access"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/password"
	"hms/internal/session"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Principal is the signed-in person.
type Principal struct {
	User     hospitaldb.User
	Admin    bool
	Accepted bool // the current terms
	Reauth   time.Time
	token    string
}

// Can: until staff roles exist (step 04b), only admins may do anything.
func (p Principal) Can(string) bool { return p.Admin }

type principalKey struct{}

func From(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

var signInAgain = map[session.State]*httpx.Error{
	session.None:    {Status: http.StatusUnauthorized, Code: "not_signed_in", Message: "Please sign in."},
	session.Idle:    {Status: http.StatusUnauthorized, Code: "idle_timeout", Message: "Signed out after 30 minutes without activity."},
	session.Expired: {Status: http.StatusUnauthorized, Code: "session_expired", Message: "Please sign in again."},
	session.Evicted: {Status: http.StatusUnauthorized, Code: "signed_in_elsewhere", Message: "Signed out because this account signed in elsewhere."},
}

var (
	errRenewOnly = &httpx.Error{Status: http.StatusPaymentRequired, Code: "renew_only", Message: "Your hospital's subscription has ended. Renew it to continue."}
	errEnded     = &httpx.Error{Status: http.StatusPaymentRequired, Code: "subscription_ended", Message: "Your organisation's HMS subscription has ended. Please contact your administrator to renew."}
)

func (s *Service) Guard(_ http.ResponseWriter, r *http.Request, rule access.Rule) (*http.Request, error) {
	if rule.Public {
		return r, nil
	}
	p, err := s.principal(r)
	if err != nil {
		return r, err
	}
	switch {
	case p.Admin && !p.Accepted && !rule.BeforeTerms:
		return r, &httpx.Error{Status: http.StatusForbidden, Code: "terms_required", Message: "Please accept the terms first."}
	case rule.Perm != "" && !p.Can(rule.Perm):
		return r, &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Your role doesn't allow this."}
	case rule.Reauth && s.Now().Sub(p.Reauth) > reauthFor:
		return r, &httpx.Error{Status: http.StatusForbidden, Code: "reauth_required", Message: "Please confirm your password."}
	}
	if !rule.OpenWhenEnded && s.Subscriptions != nil {
		ended, err := s.Subscriptions.Ended(r.Context(), tenant.From(r.Context()))
		if err != nil {
			return r, err
		}
		if ended && p.Admin {
			return r, errRenewOnly
		}
		if ended {
			return r, errEnded
		}
	}
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p)), nil
}

func (s *Service) principal(r *http.Request) (Principal, error) {
	ctx, t := r.Context(), tenant.From(r.Context())
	token := cookieOf(r, sessionCookie)
	if token == "" {
		return Principal{}, signInAgain[session.None]
	}
	state, sess, err := s.sessions(t).Touch(ctx, token)
	if err != nil {
		return Principal{}, err
	}
	if state == session.Idle {
		if err := s.log(ctx, t, s.event(&sess.UserID, "session.idle_timeout", httpx.ClientOf(r), nil)); err != nil {
			return Principal{}, err
		}
	}
	if state != session.Active {
		return Principal{}, signInAgain[state]
	}
	// Read fresh each time, so a changed role or a disabled account takes effect at once.
	p, err := s.person(ctx, t, sess.UserID)
	if err != nil {
		return Principal{}, err
	}
	if p.User.Status != "active" {
		return Principal{}, signInAgain[session.None]
	}
	return Principal{p.User, p.Admin, p.Accepted, sess.Reauth, token}, nil
}

// Live, every hospital's pages call one API address: the hospital's ID keeps their cookies apart.
const (
	sessionCookie = "hms_ts_"
	deviceCookie  = "hms_td_"
)

func cookieName(kind string, t tenant.Tenant) string {
	return kind + strings.ReplaceAll(t.ID.String(), "-", "")
}

func cookieOf(r *http.Request, kind string) string {
	c, err := r.Cookie(cookieName(kind, tenant.From(r.Context())))
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Service) setCookie(w http.ResponseWriter, t tenant.Tenant, kind, value string, maxAge int) {
	//nolint:gosec // Secure is off only on local http
	http.SetCookie(w, &http.Cookie{Name: cookieName(kind, t), Value: value, Path: tenant.Prefix, MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode})
}

func (s *Service) Routes(r *access.Router) {
	const post, get = http.MethodPost, http.MethodGet
	r.Handle(post, "/auth/login", access.Public(), s.handleLogin)
	r.Handle(post, "/auth/check/qr", access.Public(), s.handleQR)
	r.Handle(post, "/auth/check/status", access.Public(), s.handleStatus)
	r.Handle(post, "/auth/check/question", access.Public(), s.handleQuestion)
	r.Handle(post, "/auth/check/email", access.Public(), s.handleEmail)
	r.Handle(post, "/auth/check/code", access.Public(), s.handleCode)
	r.Handle(post, "/auth/check/sum", access.Public(), s.handleSum)
	r.Handle(post, "/verify/open", access.Public(), s.handleVerifyOpen)
	r.Handle(post, "/verify/resend", access.Public(), s.handleVerifyResend)
	r.Handle(post, "/verify/code", access.Public(), s.handleVerifyCode)
	r.Handle(post, "/verify/deny", access.Public(), s.handleVerifyDeny)
	r.Handle(post, "/invites/open", access.Public(), s.handleInviteOpen)
	r.Handle(post, "/invites/accept", access.Public(), s.handleInviteAccept)

	early := access.SignedIn().Early().WhenEnded()
	r.Handle(get, "/auth/me", early, s.handleMe)
	r.Handle(post, "/auth/logout", early, s.handleLogout)
	r.Handle(post, "/auth/terms", early, s.handleTerms)
	r.Handle(post, "/auth/device/forget", early, s.handleForget)
}

type me struct {
	User struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		Email string    `json:"email"`
		Admin bool      `json:"admin"`
	} `json:"user"`
	Modules      map[string]modules.Status `json:"modules"`
	Terms        string                    `json:"terms"` // the version still to accept; empty: none
	TrustedUntil *time.Time                `json:"trustedUntil"`
	Subscription any                       `json:"subscription"`
	// Who staff should call when the subscription has ended.
	Contact *Contact `json:"contact"`
}

func (s *Service) me(ctx context.Context, t tenant.Tenant, p Principal, device string) (out me, err error) {
	out.User.ID, out.User.Name, out.User.Email, out.User.Admin = p.User.ID, p.User.Name, p.User.Email, p.Admin
	if p.Admin && !p.Accepted {
		out.Terms = TermsVersion
	}
	if p.Admin {
		if out.TrustedUntil, err = s.trustedUntil(ctx, t, p.User.ID, device); err != nil {
			return out, err
		}
	}
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return out, err
	}
	out.Modules = st.Modules
	if s.Subscriptions == nil {
		return out, nil
	}
	if out.Subscription, err = s.Subscriptions.Summary(ctx, t); err != nil {
		return out, err
	}
	ended, err := s.Subscriptions.Ended(ctx, t)
	if err != nil || !ended || p.Admin {
		return out, err
	}
	admins, err := s.Admins(ctx, t.ID)
	if len(admins) > 0 {
		out.Contact = &admins[0]
	}
	return out, err
}

func (s *Service) writeSignedIn(w http.ResponseWriter, t tenant.Tenant, in *signedIn) {
	s.setCookie(w, t, sessionCookie, in.token, 0)
	if in.device != "" {
		s.setCookie(w, t, deviceCookie, in.device, int(trustFor.Seconds()))
	}
	httpx.Write(w, http.StatusOK, map[string]any{"me": in.me})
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
	t := tenant.From(r.Context())
	in, ck, err := s.login(r.Context(), t, b.Email, b.Password, cookieOf(r, deviceCookie), httpx.ClientOf(r))
	if err != nil {
		return err
	}
	if ck != nil {
		httpx.Write(w, http.StatusOK, map[string]any{"check": ck})
		return nil
	}
	s.writeSignedIn(w, t, in)
	return nil
}

// decode reads the body and counts the request against its address.
func (s *Service) decode(w http.ResponseWriter, r *http.Request, what string, n int64, b httpx.Body) (context.Context, tenant.Tenant, httpx.Client, error) {
	ctx, t, c := r.Context(), tenant.From(r.Context()), httpx.ClientOf(r)
	if err := httpx.Decode(w, r, b); err != nil {
		return ctx, t, c, err
	}
	return ctx, t, c, s.limit(ctx, t, what, c, n)
}

type ticketBody struct {
	Ticket string `json:"ticket"`
}

func (b *ticketBody) Validate(f validate.Fields) { f.Secret("ticket", b.Ticket, 100) }

func (s *Service) handleQR(w http.ResponseWriter, r *http.Request) error {
	var b ticketBody
	ctx, t, _, err := s.decode(w, r, "check", 200, &b)
	if err != nil {
		return err
	}
	url, image, err := s.newQR(ctx, t, b.Ticket)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"url": url, "image": image, "seconds": int(qrFor.Seconds())})
	return nil
}

// Asked every 2 seconds, so it isn't counted: an unknown ticket costs one Redis read.
func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) error {
	var b ticketBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	t := tenant.From(r.Context())
	in, state, err := s.progress(r.Context(), t, b.Ticket, cookieOf(r, deviceCookie), httpx.ClientOf(r))
	if err != nil {
		return err
	}
	if in != nil {
		s.writeSignedIn(w, t, in)
		return nil
	}
	httpx.Write(w, http.StatusOK, map[string]string{"state": state})
	return nil
}

type answerBody struct {
	Ticket string `json:"ticket"`
	Answer string `json:"answer"`
}

func (b *answerBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	f.Text("answer", &b.Answer, 100)
}

func (s *Service) handleQuestion(w http.ResponseWriter, r *http.Request) error {
	var b answerBody
	ctx, t, c, err := s.decode(w, r, "check", 200, &b)
	if err != nil {
		return err
	}
	in, err := s.answerQuestion(ctx, t, b.Ticket, b.Answer, cookieOf(r, deviceCookie), c)
	if err != nil {
		return err
	}
	s.writeSignedIn(w, t, in)
	return nil
}

func (s *Service) handleEmail(w http.ResponseWriter, r *http.Request) error {
	var b ticketBody
	ctx, t, _, err := s.decode(w, r, "check", 200, &b)
	if err != nil {
		return err
	}
	wait, err := s.emailCode(ctx, t, b.Ticket)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]int{"wait": wait})
	return nil
}

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

func checkCode(f validate.Fields, s *string) {
	*s = strings.NewReplacer(" ", "", "-", "").Replace(*s)
	if !sixDigits.MatchString(*s) {
		f.Add("code", "Enter all 6 digits.")
	}
}

type codeBody struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

func (b *codeBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	checkCode(f, &b.Code)
}

func (s *Service) handleCode(w http.ResponseWriter, r *http.Request) error {
	var b codeBody
	ctx, t, c, err := s.decode(w, r, "check", 200, &b)
	if err != nil {
		return err
	}
	sum, err := s.verifyEmail(ctx, t, b.Ticket, b.Code, c)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"sum": sum})
	return nil
}

type sumBody struct {
	Ticket string `json:"ticket"`
	Answer string `json:"answer"` // empty: give me another sum
}

func (b *sumBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	if b.Answer = strings.TrimSpace(b.Answer); len(b.Answer) > 5 {
		f.Add("answer", "Enter a number.")
	}
}

func (s *Service) handleSum(w http.ResponseWriter, r *http.Request) error {
	var b sumBody
	ctx, t, c, err := s.decode(w, r, "check", 200, &b)
	if err != nil {
		return err
	}
	in, sum, err := s.solve(ctx, t, b.Ticket, b.Answer, cookieOf(r, deviceCookie), c)
	if err != nil {
		return err
	}
	if in != nil {
		s.writeSignedIn(w, t, in)
		return nil
	}
	httpx.Write(w, http.StatusOK, map[string]string{"sum": sum})
	return nil
}

type tokenBody struct {
	Token string `json:"token"`
}

func (b *tokenBody) Validate(f validate.Fields) { f.Secret("token", b.Token, 100) }

func (s *Service) handleVerifyOpen(w http.ResponseWriter, r *http.Request) error {
	var b tokenBody
	ctx, t, _, err := s.decode(w, r, "phone", 200, &b)
	if err != nil {
		return err
	}
	out, err := s.openLink(ctx, t, b.Token)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleVerifyResend(w http.ResponseWriter, r *http.Request) error {
	var b tokenBody
	ctx, t, _, err := s.decode(w, r, "phone", 200, &b)
	if err != nil {
		return err
	}
	wait, err := s.resendPhone(ctx, t, b.Token)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]int{"wait": wait})
	return nil
}

type approveBody struct {
	Token string `json:"token"`
	Code  string `json:"code"`
}

func (b *approveBody) Validate(f validate.Fields) {
	f.Secret("token", b.Token, 100)
	checkCode(f, &b.Code)
}

func (s *Service) handleVerifyCode(w http.ResponseWriter, r *http.Request) error {
	var b approveBody
	ctx, t, c, err := s.decode(w, r, "phone", 200, &b)
	if err != nil {
		return err
	}
	if err := s.approve(ctx, t, b.Token, b.Code, c); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleVerifyDeny(w http.ResponseWriter, r *http.Request) error {
	var b tokenBody
	ctx, t, c, err := s.decode(w, r, "phone", 200, &b)
	if err != nil {
		return err
	}
	if err := s.deny(ctx, t, b.Token, c); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleInviteOpen(w http.ResponseWriter, r *http.Request) error {
	var b tokenBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	inv, err := s.openInvite(r.Context(), tenant.From(r.Context()), b.Token, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"name": inv.Name, "email": inv.Email, "questions": Questions})
	return nil
}

type acceptBody struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func (b *acceptBody) Validate(f validate.Fields) {
	f.Secret("token", b.Token, 100)
	f.Secret("password", b.Password, password.MaxLength)
	f.OneOf("question", &b.Question, Questions...)
	f.Text("answer", &b.Answer, 100)
	if len([]rune(b.Answer)) < 3 {
		f.Add("answer", "Use at least 3 characters.")
	}
}

func (s *Service) handleInviteAccept(w http.ResponseWriter, r *http.Request) error {
	var b acceptBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.acceptInvite(r.Context(), tenant.From(r.Context()), &b, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) error {
	out, err := s.me(r.Context(), tenant.From(r.Context()), From(r.Context()), cookieOf(r, deviceCookie))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) error {
	t := tenant.From(r.Context())
	if err := s.logout(r.Context(), t, From(r.Context()), httpx.ClientOf(r)); err != nil {
		return err
	}
	s.setCookie(w, t, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type termsBody struct {
	Version string `json:"version"`
}

func (b *termsBody) Validate(f validate.Fields) { f.Text("version", &b.Version, 50) }

func (s *Service) handleTerms(w http.ResponseWriter, r *http.Request) error {
	var b termsBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.acceptTerms(r.Context(), tenant.From(r.Context()), From(r.Context()), b.Version, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// The cookie itself stays: other people on this browser may be trusted by it.
func (s *Service) handleForget(w http.ResponseWriter, r *http.Request) error {
	err := s.forgetDevice(r.Context(), tenant.From(r.Context()), From(r.Context()), cookieOf(r, deviceCookie), httpx.ClientOf(r))
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
