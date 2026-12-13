package hospitalauth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// The console's side: a hospital's admins. Every query here names its hospital, because the console's
// database sign-in sees them all.

var (
	errNoAdmin  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This person isn't an admin of this hospital."}
	errActive   = &httpx.Error{Status: http.StatusConflict, Code: "already_active", Message: "This person has already set up their account."}
	errSameMail = httpx.Invalid(validate.Fields{"email": "Someone at this hospital already uses this email."})
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	manage := access.Can(platformauth.PermTenant).Again()
	r.Handle(http.MethodGet, "/tenants/{id}/admins", access.Can(platformauth.PermView), s.handleAdmins)
	r.Handle(http.MethodGet, "/tenants/{id}/users", access.Can(platformauth.PermView), s.handleUsers)
	r.Handle(http.MethodPost, "/tenants/{id}/admins", manage, s.handleAddAdmin)
	r.Handle(http.MethodPatch, "/tenants/{id}/admins/{user}", manage, s.handleEditAdmin)
	r.Handle(http.MethodPost, "/tenants/{id}/admins/{user}/invite", manage, s.handleInviteAgain)

	r.Handle(http.MethodGet, "/access/resets", access.Can(platformauth.PermReset), s.handleResets)
	r.Handle(http.MethodPost, "/tenants/{id}/resets/{req}/approve", access.Can(platformauth.PermReset).Again(), s.handleApprove)
	r.Handle(http.MethodPost, "/tenants/{id}/resets/{req}/reject", access.Can(platformauth.PermReset), s.handleReject)
	r.Handle(http.MethodGet, "/access/personas", access.Can(platformauth.PermPersona), s.handlePersonas)
	r.Handle(http.MethodPost, "/tenants/{id}/personas", access.Can(platformauth.PermPersona).Again(), s.handleStartPersona)
	r.Handle(http.MethodPost, "/tenants/{id}/personas/{session}/end", access.Can(platformauth.PermPersona), s.handleEndPersona)
	r.Handle(http.MethodPost, "/tenants/{id}/admins/{user}/ask-consent", access.Can(platformauth.PermPersona), s.handleAskConsent)
}

func (s *Service) console(ctx context.Context, f func(tx pgx.Tx, q *hospitaldb.Queries) error) error {
	return s.DB.AsPlatform(ctx, func(tx pgx.Tx) error { return f(tx, hospitaldb.New(tx)) })
}

// record tells both the platform and the hospital.
func (s *Service) record(ctx context.Context, tx pgx.Tx, t tenant.Tenant, user uuid.UUID, action string, c httpx.Client) error {
	team := platformauth.From(ctx).User
	e := audit.Event{At: s.Now(), Action: action, TargetType: "user", TargetID: user.String(), Client: httpx.Client{},
		Details: map[string]string{"by": "HMS team"}}
	if err := audit.Tenant(ctx, tx, t.ID, e); err != nil {
		return err
	}
	return audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &team.ID, Action: "platform.tenant." + action, TargetType: "tenant",
		TargetID: t.ID.String(), Client: c, Details: map[string]string{"slug": t.Slug, "user": user.String()}})
}

func (s *Service) invite(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, user uuid.UUID) (token string, err error) {
	if err := q.RevokeInvites(ctx, hospitaldb.RevokeInvitesParams{TenantID: t.ID, UserID: user, At: s.Now()}); err != nil {
		return "", err
	}
	token = rand.Text() + rand.Text()
	return token, q.CreateInvite(ctx, hospitaldb.CreateInviteParams{TenantID: t.ID, UserID: user, TokenHash: hashToken(token), ExpiresAt: s.Now().Add(inviteFor)})
}

func (s *Service) mailInvite(ctx context.Context, t tenant.Tenant, u hospitaldb.User, token string) bool {
	err := s.Mail.Send(ctx, mailer.Message{To: u.Email, Subject: "Set up your " + t.Name + " account", Text: fmt.Sprintf(
		"Hello %s,\n\nYou are an admin of %s on HMS. Open this link to set your password. It works once, for 24 hours:\n\n%s\n\nAfter that, sign in at %s\n",
		u.Name, t.Name, s.Tenants.URL(t)+"/invite#"+token, s.Tenants.URL(t))})
	if err != nil {
		slog.Error("invite email not sent", "user", u.ID, "err", err)
	}
	return err == nil
}

func (s *Service) addAdmin(ctx context.Context, t tenant.Tenant, name, email string, c httpx.Client) (u hospitaldb.User, sent bool, err error) {
	var token string
	err = s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.CountUsers(ctx, t.ID)
		if err != nil {
			return err
		}
		if n > 0 { // the first one needs no plan: someone has to set the hospital up
			err := s.Modules.RoomFor(ctx, tx, t, modules.Users, func(ctx context.Context, _ pgx.Tx) (int, error) {
				n, err := q.CountUsers(ctx, t.ID)
				return int(n), err
			})
			if err != nil {
				return err
			}
		}
		u, err = s.newAdmin(ctx, q, t, name, email)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSameMail
		}
		if err != nil {
			return err
		}
		if token, err = s.invite(ctx, q, t, u.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, t, u.ID, "admin_invited", c)
	})
	if err != nil {
		return u, false, err
	}
	return u, s.mailInvite(ctx, t, u, token), nil
}

// FirstAdmin gives a new hospital its admin and sends the invite. Repeating it sends a new link to the same person.
func (s *Service) FirstAdmin(ctx context.Context, t tenant.Tenant, name, email, phone string) error {
	var token string
	var u hospitaldb.User
	err := s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		u, err = q.UserByEmail(ctx, hospitaldb.UserByEmailParams{TenantID: t.ID, Email: email})
		if errors.Is(err, pgx.ErrNoRows) {
			u, err = s.newAdmin(ctx, q, t, name, email)
		}
		if err != nil || u.Status != "invited" {
			return err
		}
		if err := q.SetPhone(ctx, hospitaldb.SetPhoneParams{TenantID: t.ID, ID: u.ID, Phone: phone}); err != nil {
			return err
		}
		if token, err = s.invite(ctx, q, t, u.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, t, u.ID, "admin_invited", httpx.Client{})
	})
	if err != nil || token == "" {
		return err
	}
	if !s.mailInvite(ctx, t, u, token) {
		return errMail
	}
	return nil
}

func (s *Service) newAdmin(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, name, email string) (u hospitaldb.User, err error) {
	if u, err = q.CreateUser(ctx, hospitaldb.CreateUserParams{TenantID: t.ID, Name: name, Email: email}); err != nil {
		return u, err
	}
	if err := s.SeedRoles(ctx, q, t); err != nil {
		return u, err
	}
	if _, err = q.MakeAdmin(ctx, hospitaldb.MakeAdminParams{TenantID: t.ID, UserID: u.ID}); err != nil {
		return u, err
	}
	// The hospital's first admin owns it.
	return u, q.OwnIfNone(ctx, hospitaldb.OwnIfNoneParams{TenantID: t.ID, ID: u.ID})
}

// inviteAgain sends a new link, after correcting the name and email if b is given.
func (s *Service) inviteAgain(ctx context.Context, t tenant.Tenant, id uuid.UUID, b *adminBody, c httpx.Client) (u hospitaldb.User, sent bool, err error) {
	var token string
	err = s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoAdmin
		}
		if err != nil {
			return err
		}
		p, err := q.Person(ctx, hospitaldb.PersonParams{TenantID: t.ID, ID: id, Terms: TermsVersion})
		if err != nil {
			return err
		}
		if !p.Admin {
			return errNoAdmin
		}
		if u.Status != "invited" {
			return errActive
		}
		action := "admin_invited_again"
		if b != nil {
			action = "admin_corrected"
			u, err = q.UpdateInvited(ctx, hospitaldb.UpdateInvitedParams{TenantID: t.ID, ID: id, Name: b.Name, Email: b.Email})
			var e *pgconn.PgError
			if errors.As(err, &e) && e.Code == "23505" {
				return errSameMail
			}
			if err != nil {
				return err
			}
		}
		if token, err = s.invite(ctx, q, t, id); err != nil {
			return err
		}
		return s.record(ctx, tx, t, id, action, c)
	})
	if err != nil {
		return u, false, err
	}
	return u, s.mailInvite(ctx, t, u, token), nil
}

type admin struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	Locked      bool       `json:"locked"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
	// Allows platform support to view as them; SupportUntil null while allowed: until turned off.
	Support      bool       `json:"support"`
	SupportUntil *time.Time `json:"supportUntil"`
}

func (s *Service) admin(u hospitaldb.User) admin {
	return admin{ID: u.ID, Name: u.Name, Email: u.Email, Status: u.Status, Locked: s.locked(u), LastLoginAt: u.LastLoginAt}
}

func (s *Service) hospitalOf(r *http.Request) (tenant.Tenant, error) {
	id, err := tenant.IDOf(r)
	if err != nil {
		return tenant.Tenant{}, err
	}
	return s.Tenants.Get(r.Context(), id)
}

func (s *Service) handleAdmins(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	out := []admin{}
	err = s.console(r.Context(), func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.Admins(r.Context(), t.ID)
		if err != nil {
			return err
		}
		allowed, err := s.consents(r.Context(), q, t)
		for _, u := range rows {
			a := s.admin(u)
			a.SupportUntil, a.Support = allowed[u.ID]
			out = append(out, a)
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"admins": out})
	return nil
}

type adminBody struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (b *adminBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Email("email", &b.Email)
}

func (s *Service) handleAddAdmin(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	var b adminBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	u, sent, err := s.addAdmin(r.Context(), t, b.Name, b.Email, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"admin": s.admin(u), "emailSent": sent})
	return nil
}

func (s *Service) again(w http.ResponseWriter, r *http.Request, b *adminBody) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(chi.URLParam(r, "user"))
	if err != nil {
		return errNoAdmin
	}
	u, sent, err := s.inviteAgain(r.Context(), t, id, b, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"admin": s.admin(u), "emailSent": sent})
	return nil
}

func (s *Service) handleEditAdmin(w http.ResponseWriter, r *http.Request) error {
	var b adminBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.again(w, r, &b)
}

func (s *Service) handleInviteAgain(w http.ResponseWriter, r *http.Request) error {
	return s.again(w, r, nil)
}

type people struct {
	Key    string `json:"key"` // empty: the hospital's own role
	Name   string `json:"name"`
	People int64  `json:"people"`
}

// handleUsers gives counts only.
func (s *Service) handleUsers(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	status, roles := map[string]int64{"invited": 0, "active": 0, "disabled": 0}, []people{}
	err = s.console(r.Context(), func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.CountByStatus(r.Context(), t.ID)
		if err != nil {
			return err
		}
		for _, c := range rows {
			status[c.Status] = c.People
		}
		by, err := q.CountByRole(r.Context(), t.ID)
		for _, c := range by {
			p := people{Name: c.Name, People: c.People}
			if c.SystemKey != nil {
				p.Key = *c.SystemKey
			}
			roles = append(roles, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"status": status, "roles": roles})
	return nil
}

func (s *Service) handleResets(w http.ResponseWriter, r *http.Request) error {
	out, err := s.resets(r.Context())
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"requests": out})
	return nil
}

func pathID(r *http.Request, name string, missing error) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return id, missing
	}
	return id, nil
}

type approveResetBody struct {
	Confirmed bool `json:"confirmed"`
}

func (b *approveResetBody) Validate(f validate.Fields) {
	if !b.Confirmed {
		f.Add("confirmed", "Call the admin on the number on file and confirm first.")
	}
}

func (s *Service) handleApprove(w http.ResponseWriter, r *http.Request) error {
	var b approveResetBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.decideHTTP(w, r, "")
}

type rejectBody struct {
	Reason string `json:"reason"`
}

func (b *rejectBody) Validate(f validate.Fields) {
	f.Text("reason", &b.Reason, 300)
	if len([]rune(b.Reason)) < 3 { // an empty reason would read as an approval
		f.Add("reason", "Use at least 3 characters.")
	}
}

func (s *Service) handleReject(w http.ResponseWriter, r *http.Request) error {
	var b rejectBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.decideHTTP(w, r, b.Reason)
}

func (s *Service) decideHTTP(w http.ResponseWriter, r *http.Request, reason string) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "req", errNoRequest)
	if err != nil {
		return err
	}
	if _, err := s.decide(r.Context(), t, id, reason, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handlePersonas(w http.ResponseWriter, r *http.Request) error {
	out, err := s.personas(r.Context())
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"sessions": out})
	return nil
}

type startPersonaBody struct {
	UserID uuid.UUID `json:"userId"`
	Reason string    `json:"reason"`
	Write  bool      `json:"write"`
}

func (b *startPersonaBody) Validate(f validate.Fields) {
	if b.UserID == uuid.Nil {
		f.Add("userId", "Choose who to act as.")
	}
	f.Text("reason", &b.Reason, 300)
	if len([]rune(b.Reason)) < 3 {
		f.Add("reason", "Say why, in at least 3 characters. The hospital sees it.")
	}
}

func (s *Service) handleStartPersona(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	var b startPersonaBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	url, err := s.startPersona(r.Context(), t, b.UserID, b.Reason, b.Write, httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"url": url, "seconds": int(personaCodeFor.Seconds())})
	return nil
}

func (s *Service) handleEndPersona(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "session", errNoPersona)
	if err != nil {
		return err
	}
	if err := s.endPersona(r.Context(), t, id, "console", httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleAskConsent(w http.ResponseWriter, r *http.Request) error {
	t, err := s.hospitalOf(r)
	if err != nil {
		return err
	}
	id, err := pathID(r, "user", errNotUser)
	if err != nil {
		return err
	}
	if err := s.askConsent(r.Context(), t, id, httpx.ClientOf(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
