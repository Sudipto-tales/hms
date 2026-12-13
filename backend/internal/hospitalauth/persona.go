package hospitalauth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

// Persona access (Doc 06 §1, Doc 08 §8, Doc 11 G1 and G10): a platform member views a hospital as one
// of its users, only with that user's consent, for 30 minutes, read-only unless "allow changes" was ticked.
// The console gets a one-time code; the hospital's page trades it for a session cookie.
const (
	personaFor     = 30 * time.Minute
	personaCodeFor = 60 * time.Second
)

// Persona is the HMS team member behind a support session.
type Persona struct {
	ID    uuid.UUID
	By    string
	Write bool
	Ends  time.Time
}

var (
	errNoConsent  = &httpx.Error{Status: http.StatusForbidden, Code: "no_consent", Message: "This person hasn't allowed platform support to access their account. Ask them to turn it on."}
	errPersonaUse = &httpx.Error{Status: http.StatusGone, Code: "persona_code_invalid", Message: "This support link has expired or was already used. Start a new session from the HMS Console."}
	errReadOnly   = &httpx.Error{Status: http.StatusForbidden, Code: "read_only", Message: "This support session is read-only. Nothing was changed."}
	errOwnOnly    = &httpx.Error{Status: http.StatusForbidden, Code: "not_in_support_session", Message: "Only the account's owner can do this, not a support session."}
	errNoPersona  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This support session doesn't exist."}
	errNotUser    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This person isn't a user of this hospital."}
)

// personaPrincipal finds a support session by its cookie. Consent that ran out ends it at once.
func (s *Service) personaPrincipal(ctx context.Context, t tenant.Tenant, token string) (p Principal, ok bool, err error) {
	var row hospitaldb.PersonaSession
	var who hospitaldb.PersonRow
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		row, err = q.PersonaBySession(ctx, hospitaldb.PersonaBySessionParams{TenantID: t.ID, SessionHash: hashToken(token), At: s.Now()})
		if err != nil {
			return err
		}
		if _, err := q.Consent(ctx, hospitaldb.ConsentParams{TenantID: t.ID, UserID: row.UserID, At: s.Now()}); err != nil {
			return err
		}
		who, err = q.Person(ctx, hospitaldb.PersonParams{TenantID: t.ID, ID: row.UserID, Terms: TermsVersion})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	if err != nil || who.User.Status != "active" {
		return p, false, err
	}
	if p, err = s.principalOf(ctx, t, who); err != nil {
		return p, false, err
	}
	p.token, p.Persona = token, &Persona{row.ID, row.PlatformUserName, row.CanWrite, row.ExpiresAt}
	return p, true, nil
}

// The hospital's side: consent.

type consentState struct {
	Allowed  bool           `json:"allowed"`
	Until    *time.Time     `json:"until"` // null while allowed: until turned off
	Sessions []supportVisit `json:"sessions"`
}

type supportVisit struct {
	By      string     `json:"by"`
	Reason  string     `json:"reason"`
	Write   bool       `json:"write"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended"`
	Expires time.Time  `json:"expires"`
}

func (s *Service) consent(ctx context.Context, t tenant.Tenant, user uuid.UUID) (out consentState, err error) {
	out.Sessions = []supportVisit{}
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		c, err := q.Consent(ctx, hospitaldb.ConsentParams{TenantID: t.ID, UserID: user, At: s.Now()})
		switch {
		case err == nil:
			out.Allowed, out.Until = true, c.ExpiresAt
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		rows, err := q.TenantPersonas(ctx, t.ID)
		for _, r := range rows {
			if r.UserID == user {
				out.Sessions = append(out.Sessions, supportVisit{r.PlatformUserName, r.Reason, r.CanWrite, *r.RedeemedAt, r.EndedAt, r.ExpiresAt})
			}
		}
		return err
	})
	return out, err
}

// setConsent: hours 0 means until turned off. Turning it off ends any session under way.
func (s *Service) setConsent(ctx context.Context, t tenant.Tenant, p Principal, allow bool, hours int, c httpx.Client) error {
	return s.setConsentFor(ctx, t, p, p.User.ID, allow, hours, c)
}

// setConsentFor: by someone for themselves, or by an admin for a staff member (Doc 09 §1).
func (s *Service) setConsentFor(ctx context.Context, t tenant.Tenant, p Principal, user uuid.UUID, allow bool, hours int, c httpx.Client) error {
	var ended []hospitaldb.PersonaSession
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		if _, err := q.RevokeConsent(ctx, hospitaldb.RevokeConsentParams{TenantID: t.ID, UserID: user, At: s.Now()}); err != nil {
			return err
		}
		if !allow {
			var err error
			ended, err = q.EndUserPersonas(ctx, hospitaldb.EndUserPersonasParams{TenantID: t.ID, UserID: user, Keep: uuid.Nil, At: s.Now(), How: "consent_off"})
			if err != nil {
				return err
			}
			return audit.Tenant(ctx, tx, t.ID, s.change(p, "support_access.revoked", user, c, nil))
		}
		var until *time.Time
		details := map[string]string{"until": "turned off"}
		if hours > 0 {
			until = ptr(s.Now().Add(time.Duration(hours) * time.Hour))
			details["until"] = until.UTC().Format(time.RFC3339)
		}
		if err := q.GrantConsent(ctx, hospitaldb.GrantConsentParams{TenantID: t.ID, UserID: user, GrantedBy: p.User.ID, CreatedAt: s.Now(), ExpiresAt: until}); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.change(p, "support_access.allowed", user, c, details))
	})
	if err != nil || len(ended) == 0 {
		return err
	}
	return s.console(ctx, func(tx pgx.Tx, _ *hospitaldb.Queries) error {
		for _, e := range ended {
			err := audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &e.PlatformUserID, Action: "platform.persona.ended", TargetType: "tenant",
				TargetID: t.ID.String(), Details: map[string]string{"slug": t.Slug, "session": e.ID.String(), "how": "consent_off"}})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// redeem trades the one-time code for a 30-minute session.
func (s *Service) redeem(ctx context.Context, t tenant.Tenant, code string, c httpx.Client) (*signedIn, error) {
	token := rand.Text() + rand.Text()
	var row hospitaldb.PersonaSession
	var replaced []hospitaldb.PersonaSession
	err := s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		row, err = q.RedeemPersona(ctx, hospitaldb.RedeemPersonaParams{TenantID: t.ID, CodeHash: hashToken(code), At: s.Now(),
			ExpiresAt: s.Now().Add(personaFor), SessionHash: hashToken(token)})
		if errors.Is(err, pgx.ErrNoRows) {
			return errPersonaUse
		}
		if err != nil {
			return err
		}
		if _, err := q.Consent(ctx, hospitaldb.ConsentParams{TenantID: t.ID, UserID: row.UserID, At: s.Now()}); errors.Is(err, pgx.ErrNoRows) {
			return errNoConsent
		} else if err != nil {
			return err
		}
		// One support session per user at a time.
		if replaced, err = q.EndUserPersonas(ctx, hospitaldb.EndUserPersonasParams{TenantID: t.ID, UserID: row.UserID, Keep: row.ID, At: s.Now(), How: "replaced"}); err != nil {
			return err
		}
		mode := "read-only"
		if row.CanWrite {
			mode = "read and write"
		}
		details := map[string]string{"session": row.ID.String(), "by": row.PlatformUserName, "mode": mode, "reason": row.Reason}
		if err := audit.Tenant(ctx, tx, t.ID, s.event(&row.UserID, "support_session.started", c, details)); err != nil {
			return err
		}
		return audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &row.PlatformUserID, Action: "platform.persona.opened", TargetType: "tenant",
			TargetID: t.ID.String(), Client: c, Details: map[string]string{"slug": t.Slug, "session": row.ID.String(), "user": row.UserID.String(),
				"replaced": fmt.Sprint(len(replaced))}})
	})
	if err != nil {
		return nil, err
	}
	p, ok, err := s.personaPrincipal(ctx, t, token)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errPersonaUse
	}
	out := &signedIn{token: token}
	out.me, err = s.me(ctx, t, p, "")
	return out, err
}

// endPersona closes a support session: how is "exit" from the hospital's page or "console".
func (s *Service) endPersona(ctx context.Context, t tenant.Tenant, id uuid.UUID, how string, c httpx.Client) error {
	return s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		row, err := q.EndPersona(ctx, hospitaldb.EndPersonaParams{TenantID: t.ID, ID: id, At: s.Now(), How: how})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPersona
		}
		if err != nil {
			return err
		}
		by := row.PlatformUserID
		if how == "console" {
			by = platformauth.From(ctx).User.ID
		}
		details := map[string]string{"session": row.ID.String(), "how": how}
		if err := audit.Tenant(ctx, tx, t.ID, s.event(&row.UserID, "support_session.ended", c, details)); err != nil {
			return err
		}
		return audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &by, Action: "platform.persona.ended", TargetType: "tenant",
			TargetID: t.ID.String(), Client: c, Details: map[string]string{"slug": t.Slug, "session": row.ID.String(), "how": how}})
	})
}

// The console's side.

// startPersona checks consent and gives the address that opens the session, valid for 60 seconds.
func (s *Service) startPersona(ctx context.Context, t tenant.Tenant, user uuid.UUID, reason string, write bool, c httpx.Client) (string, error) {
	if t.Status != "live" && t.Status != "setup" {
		return "", &httpx.Error{Status: http.StatusConflict, Code: "hospital_closed", Message: "This hospital is switched off."}
	}
	pol, err := s.policy(ctx, t)
	if err != nil {
		return "", err
	}
	if pol.SupportAccess == "never" {
		return "", errSupportOff
	}
	team := platformauth.From(ctx).User
	code := rand.Text() + rand.Text()
	err = s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		u, err := q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: user})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotUser
		}
		if err != nil {
			return err
		}
		if u.Status != "active" {
			return &httpx.Error{Status: http.StatusConflict, Code: "user_inactive", Message: "This account isn't active."}
		}
		if _, err := q.Consent(ctx, hospitaldb.ConsentParams{TenantID: t.ID, UserID: user, At: s.Now()}); errors.Is(err, pgx.ErrNoRows) {
			return errNoConsent
		} else if err != nil {
			return err
		}
		row, err := q.CreatePersona(ctx, hospitaldb.CreatePersonaParams{TenantID: t.ID, UserID: user, PlatformUserID: team.ID, PlatformUserName: team.Name,
			Reason: reason, CanWrite: write, CodeHash: hashToken(code), CodeExpiresAt: s.Now().Add(personaCodeFor), CreatedAt: s.Now(),
			ExpiresAt: s.Now().Add(personaCodeFor)})
		if err != nil {
			return err
		}
		return audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &team.ID, Action: "platform.persona.started", TargetType: "tenant",
			TargetID: t.ID.String(), Client: c, Details: map[string]string{"slug": t.Slug, "session": row.ID.String(), "user": user.String(),
				"write": fmt.Sprint(write), "reason": reason}})
	})
	if err != nil {
		return "", err
	}
	return s.Tenants.URL(t) + "/persona#" + code, nil // after "#" it never reaches a server log
}

type personaRow struct {
	ID       uuid.UUID  `json:"id"`
	TenantID uuid.UUID  `json:"tenantId"`
	Hospital string     `json:"hospital"`
	Slug     string     `json:"slug"`
	UserName string     `json:"userName"`
	By       string     `json:"by"`
	Reason   string     `json:"reason"`
	Write    bool       `json:"write"`
	Status   string     `json:"status"` // waiting (code not used), active, ended, expired, unused
	Started  time.Time  `json:"started"`
	Expires  time.Time  `json:"expires"`
	Ended    *time.Time `json:"ended"`
	EndedHow string     `json:"endedHow"`
}

func (s *Service) personas(ctx context.Context) ([]personaRow, error) {
	var rows []hospitaldb.PersonasRow
	err := s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		rows, err = q.Personas(ctx, s.Now().Add(-7*24*time.Hour))
		return err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.TenantID
	}
	names, err := s.names(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]personaRow, 0, len(rows))
	for _, r := range rows {
		status := "active"
		switch {
		case r.EndedAt != nil:
			status = "ended"
		case r.RedeemedAt == nil && r.ExpiresAt.After(s.Now()):
			status = "waiting"
		case r.RedeemedAt == nil:
			status = "unused"
		case !r.ExpiresAt.After(s.Now()):
			status = "expired"
		}
		t := names[r.TenantID]
		out = append(out, personaRow{r.ID, r.TenantID, t.Name, t.Slug, r.UserName, r.PlatformUserName, r.Reason, r.CanWrite, status,
			r.CreatedAt, r.ExpiresAt, r.EndedAt, deref(r.EndedHow)})
	}
	return out, nil
}

// askConsent emails the person, at most once an hour.
func (s *Service) askConsent(ctx context.Context, t tenant.Tenant, user uuid.UUID, c httpx.Client) error {
	var u hospitaldb.User
	err := s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		if u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: user}); errors.Is(err, pgx.ErrNoRows) {
			return errNotUser
		} else if err != nil {
			return err
		}
		if u.Status != "active" {
			return &httpx.Error{Status: http.StatusConflict, Code: "user_inactive", Message: "This account isn't active."}
		}
		if err := s.once(ctx, "consent-ask:"+user.String()); err != nil {
			return err
		}
		return s.record(ctx, tx, t, user, "support_access.asked", c)
	})
	if err != nil {
		return err
	}
	s.alert(u.Email, "HMS support asks for access to your account", fmt.Sprintf(
		"Hello %s,\n\nHMS support would like to look at %s as you, to help with a problem. They can't until you allow it.\n\nTo allow it: sign in at %s → your name at the top → Support access. You choose for how long, and you can turn it off at any time. Every session shows a banner and is in your audit log.\n\nIf you didn't contact support, you can ignore this email.",
		u.Name, t.Name, s.Tenants.URL(t)))
	return nil
}

// once refuses a second call within the hour.
func (s *Service) once(ctx context.Context, key string) error {
	ok, err := s.Redis.SetNX(ctx, "platform:"+key, 1, time.Hour).Result()
	if err != nil {
		return err
	}
	if !ok {
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "Already asked within the last hour."}
	}
	return nil
}

// consents says, for the console's admin list, who allows support access and until when.
func (s *Service) consents(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant) (map[uuid.UUID]*time.Time, error) {
	rows, err := q.Consents(ctx, hospitaldb.ConsentsParams{TenantID: t.ID, At: s.Now()})
	out := map[uuid.UUID]*time.Time{}
	for _, r := range rows {
		out[r.UserID] = r.ExpiresAt
	}
	return out, err
}
