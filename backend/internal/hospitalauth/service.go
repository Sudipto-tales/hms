// Package hospitalauth is sign-in for a hospital's own people, and its admins' accounts.
package hospitalauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/password"
	"hms/internal/ratelimit"
	"hms/internal/safe"
	"hms/internal/session"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const (
	IdleTimeout     = 30 * time.Minute
	AbsoluteTimeout = 12 * time.Hour
	trustFor        = 30 * 24 * time.Hour
	inviteFor       = 24 * time.Hour
	reauthFor       = 5 * time.Minute

	// TermsVersion: a new one asks every admin again.
	TermsVersion = "draft-1"
)

// Questions are the security questions on offer. The page holds their wording.
var Questions = []string{"birth_city", "first_school", "childhood_friend", "first_job_city", "favourite_teacher"}

var (
	errCredentials = &httpx.Error{Status: http.StatusUnauthorized, Code: "bad_credentials", Message: "Email or password is incorrect. Too many wrong tries pause sign-in for a while."}
	errInvite      = &httpx.Error{Status: http.StatusGone, Code: "invite_invalid", Message: "This invite link has expired or was already used. Ask HMS support for a new one."}
	errMail        = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "email_failed", Message: "The email could not be sent. Please try again in a moment."}
)

type Service struct {
	DB      *db.DB
	Redis   *redis.Client
	Mail    mailer.Mailer
	Tenants *tenant.Service
	Modules *modules.Service
	Secure  bool // cookies over HTTPS only
	Now     func() time.Time
	// Set, a hospital whose subscription has ended is closed to all but its admins' Renew screen.
	Subscriptions Subscriptions
	Team          Team     // told of password reset requests
	Policies      Policies // nil: DefaultPolicy
	Messages      Messages // the hospital's own channels; nil: HMS's email only
}

func (s *Service) sessions(t tenant.Tenant) *session.Store {
	return &session.Store{Redis: s.Redis, Realm: tenant.SessionRealm(t.ID), Idle: IdleTimeout, Absolute: AbsoluteTimeout, Now: s.Now}
}

func (s *Service) in(ctx context.Context, t tenant.Tenant, f func(tx pgx.Tx, q *hospitaldb.Queries) error) error {
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error { return f(tx, hospitaldb.New(tx)) })
}

func (s *Service) event(u *uuid.UUID, action string, c httpx.Client, details map[string]string) audit.Event {
	e := audit.Event{At: s.Now(), UserID: u, Action: action, TargetType: "user", Client: c, Details: details}
	if u != nil {
		e.TargetID = u.String()
	}
	return e
}

func (s *Service) log(ctx context.Context, t tenant.Tenant, e audit.Event) error {
	return s.in(ctx, t, func(tx pgx.Tx, _ *hospitaldb.Queries) error { return audit.Tenant(ctx, tx, t.ID, e) })
}

// limit counts per address. A whole hospital often shares one, so the numbers are generous: the lock
// after 5 wrong passwords is what protects an account.
func (s *Service) limit(ctx context.Context, t tenant.Tenant, what string, c httpx.Client, n int64) error {
	return s.allow(ctx, "hospital:"+t.ID.String()+":"+what+":"+c.IP, n)
}

func (s *Service) allow(ctx context.Context, key string, n int64) error {
	ok, wait, err := ratelimit.Allow(ctx, s.Redis, key, n, 15*time.Minute)
	if err != nil {
		return err
	}
	if !ok {
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_tries",
			Message: fmt.Sprintf("Too many tries. Please wait %d minutes.", int(wait.Minutes())+1)}
	}
	return nil
}

func (s *Service) locked(u hospitaldb.User) bool {
	return u.LockedUntil != nil && u.LockedUntil.After(s.Now())
}

func (s *Service) person(ctx context.Context, t tenant.Tenant, id uuid.UUID) (p hospitaldb.PersonRow, err error) {
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		p, err = q.Person(ctx, hospitaldb.PersonParams{TenantID: t.ID, ID: id, Terms: TermsVersion})
		return err
	})
	return p, err
}

// fail records a wrong password or code; the 5th in a row locks the account.
func (s *Service) fail(ctx context.Context, t tenant.Tenant, u hospitaldb.User, action string, c httpx.Client) (locked bool, err error) {
	// Hanging up early must not make a guess free.
	ctx = context.WithoutCancel(ctx)
	var after hospitaldb.User
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		var err error
		after, err = q.RecordFailure(ctx, hospitaldb.RecordFailureParams{TenantID: t.ID, ID: u.ID, At: s.Now()})
		switch {
		case errors.Is(err, pgx.ErrNoRows): // another request locked it meanwhile
			locked = true
		case err != nil:
			return err
		}
		if err := audit.Tenant(ctx, tx, t.ID, s.event(&u.ID, action, c, nil)); err != nil {
			return err
		}
		if after.LockedUntil == nil {
			return nil
		}
		locked = true
		return audit.Tenant(ctx, tx, t.ID, s.event(&u.ID, "account.locked", c,
			map[string]string{"until": after.LockedUntil.UTC().Format(time.RFC3339)}))
	})
	if err == nil && after.LockedUntil != nil {
		s.alert(u.Email, "Your "+t.Name+" account is locked", fmt.Sprintf(
			"Hello %s,\n\nThere were 5 wrong sign-in tries, so your account is locked until %s.\n\nLast try from IP address %s.\nIf this wasn't you, tell HMS support.",
			u.Name, clock(*after.LockedUntil), c.IP))
	}
	return locked, err
}

// Hospitals are in India for now; the hospital's own time zone comes with its settings.
func clock(at time.Time) string {
	return at.In(time.FixedZone("IST", 5*3600+1800)).Format("2 Jan 2006, 3:04 pm") + " (India time)"
}

// alert emails in the background: a mail failure doesn't fail the request.
func (s *Service) alert(to, subject, text string) {
	if to == "" { // staff without email
		return
	}
	safe.Go("email", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.Mail.Send(ctx, mailer.Message{To: to, Subject: subject, Text: text}); err != nil {
			slog.Error("email not sent", "subject", subject, "err", err)
		}
	})
}

type signedIn struct {
	token  string // session cookie
	device string // trusted-device cookie; empty: leave it as it is
	me     me
}

// login gives a session, or the second check an admin needs on a new device.
func (s *Service) login(ctx context.Context, t tenant.Tenant, login, pw, device string, c httpx.Client) (in *signedIn, ck *check, err error) {
	if err := s.limit(ctx, t, "login", c, 100); err != nil {
		return nil, nil, err
	}
	var u hospitaldb.User
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		u, err = q.UserByLogin(ctx, hospitaldb.UserByLoginParams{TenantID: t.ID, Login: login})
		return err
	})
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	usable := known && u.Status == "active" && !s.locked(u)
	hash := ""
	if usable {
		hash = *u.PasswordHash
	}
	ok, err := password.Verify(ctx, pw, hash)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case !known:
		// What was typed isn't logged: people sometimes type their password there.
		err = s.log(ctx, t, s.event(nil, "login.failed", c, map[string]string{"reason": "unknown account"}))
	case !usable:
		reason := u.Status
		if s.locked(u) {
			reason = "locked"
		}
		err = s.log(ctx, t, s.event(&u.ID, "login.failed", c, map[string]string{"reason": reason}))
	case !ok:
		_, err = s.fail(ctx, t, u, "login.failed", c)
	default:
		return s.admit(ctx, t, u, device, c)
	}
	if err != nil {
		return nil, nil, err
	}
	return nil, nil, errCredentials
}

// admit comes after the right password.
func (s *Service) admit(ctx context.Context, t tenant.Tenant, u hospitaldb.User, device string, c httpx.Client) (*signedIn, *check, error) {
	p, err := s.person(ctx, t, u.ID)
	if err != nil {
		return nil, nil, err
	}
	pol, err := s.policy(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	// A printed slip's first sign-in can only set a password, and then signs out: the check comes next time.
	if (p.Admin || pol.StaffSecondCheck) && (!u.MustChangePassword || u.Question != nil) {
		until, err := s.trustedUntil(ctx, t, u.ID, device)
		if err != nil {
			return nil, nil, err
		}
		if until == nil {
			ck, err := s.newCheck(ctx, t, u, c)
			return nil, ck, err
		}
	}
	in, err := s.finish(ctx, t, u.ID, finishing{how: "password", device: device, client: c, otherwise: errCredentials})
	return in, nil, err
}

func (s *Service) trustedUntil(ctx context.Context, t tenant.Tenant, user uuid.UUID, device string) (*time.Time, error) {
	if device == "" {
		return nil, nil
	}
	var until time.Time
	err := s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		until, err = q.TrustedUntil(ctx, hospitaldb.TrustedUntilParams{TenantID: t.ID, UserID: user, TokenHash: hashToken(device), At: s.Now()})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &until, err
}

type finishing struct {
	how       string
	device    string // the browser's trusted-device cookie
	trust     bool   // the second check was passed: trust this device
	client    httpx.Client
	otherwise error // the account was locked or disabled meanwhile
	claim     func(ctx context.Context) error
}

// finish signs the person in.
func (s *Service) finish(ctx context.Context, t tenant.Tenant, user uuid.UUID, f finishing) (*signedIn, error) {
	out := &signedIn{}
	device := f.device
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.SignedIn(ctx, hospitaldb.SignedInParams{TenantID: t.ID, ID: user, At: s.Now()})
		if err != nil {
			return err
		}
		if n != 1 {
			return f.otherwise
		}
		if f.trust {
			if device, err = s.trust(ctx, t, q, user, f); err != nil {
				return err
			}
			out.device = device
		}
		if f.claim != nil {
			if err := f.claim(ctx); err != nil {
				return err
			}
		}
		if err := s.expire(ctx, t, q, user); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&user, "login.success", f.client, map[string]string{"check": f.how}))
	})
	if err != nil {
		return nil, err
	}
	token, evicted, err := s.sessions(t).Create(ctx, user)
	if err != nil {
		return nil, err
	}
	out.token = token
	if evicted {
		if err := s.log(ctx, t, s.event(&user, "session.evicted", f.client, nil)); err != nil {
			return nil, err
		}
	}
	p, err := s.person(ctx, t, user)
	if err != nil {
		return nil, err
	}
	if f.trust {
		s.alert(p.User.Email, "New device signed in to "+t.Name, fmt.Sprintf(
			"Hello %s,\n\nYour account signed in on a new device.\n\nTime: %s\nIP address: %s\nDevice: %s\n\nIf this wasn't you, tell HMS support now.",
			p.User.Name, clock(s.Now()), f.client.IP, deviceName(f.client.UserAgent)))
	}
	who, err := s.principalOf(ctx, t, p)
	if err != nil {
		return nil, err
	}
	out.me, err = s.me(ctx, t, who, device)
	return out, err
}

// trust remembers this browser. Several people may share it, so a known cookie is kept.
func (s *Service) trust(ctx context.Context, t tenant.Tenant, q *hospitaldb.Queries, user uuid.UUID, f finishing) (device string, err error) {
	device = f.device
	known := false
	if device != "" {
		if known, err = q.DeviceKnown(ctx, hospitaldb.DeviceKnownParams{TenantID: t.ID, TokenHash: hashToken(device)}); err != nil {
			return "", err
		}
	}
	if !known {
		device = rand.Text() + rand.Text()
	}
	if err := q.DropOldDevices(ctx, hospitaldb.DropOldDevicesParams{TenantID: t.ID, UserID: user, At: s.Now()}); err != nil {
		return "", err
	}
	return device, q.Trust(ctx, hospitaldb.TrustParams{TenantID: t.ID, UserID: user, TokenHash: hashToken(device),
		UserAgent: f.client.UserAgent, Ip: f.client.IP, ExpiresAt: s.Now().Add(trustFor)})
}

func (s *Service) forgetDevice(ctx context.Context, t tenant.Tenant, p Principal, device string, c httpx.Client) error {
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.ForgetDevice(ctx, hospitaldb.ForgetDeviceParams{TenantID: t.ID, UserID: p.User.ID, TokenHash: hashToken(device)})
		if err != nil || n == 0 {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&p.User.ID, "device.forgotten", c, nil))
	})
}

func (s *Service) logout(ctx context.Context, t tenant.Tenant, p Principal, c httpx.Client) error {
	if err := s.sessions(t).End(ctx, p.token, p.User.ID); err != nil {
		return err
	}
	return s.log(ctx, t, s.event(&p.User.ID, "logout", c, nil))
}

func (s *Service) acceptTerms(ctx context.Context, t tenant.Tenant, p Principal, version string, c httpx.Client) error {
	if version != TermsVersion {
		return &httpx.Error{Status: http.StatusConflict, Code: "terms_changed", Message: "The terms have changed. Please reload the page and read them again."}
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.AcceptTerms(ctx, hospitaldb.AcceptTermsParams{TenantID: t.ID, UserID: p.User.ID, Version: version, Ip: c.IP, At: s.Now()})
		if err != nil || n == 0 {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&p.User.ID, "terms.accepted", c, map[string]string{"version": version}))
	})
}

func (s *Service) openInvite(ctx context.Context, t tenant.Tenant, token string, c httpx.Client) (inv hospitaldb.OpenInviteRow, err error) {
	if err := s.limit(ctx, t, "invite", c, 30); err != nil {
		return inv, err
	}
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		inv, err = q.OpenInvite(ctx, hospitaldb.OpenInviteParams{TenantID: t.ID, TokenHash: hashToken(token), At: s.Now()})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return inv, errInvite
	}
	return inv, err
}

func (s *Service) acceptInvite(ctx context.Context, t tenant.Tenant, b *acceptBody, c httpx.Client) error {
	inv, err := s.openInvite(ctx, t, b.Token, c)
	if err != nil {
		return err
	}
	f := validate.Fields{}
	if problem := password.Problem(b.Password, inv.Name, inv.Email); problem != "" {
		f.Add("password", problem)
	}
	if strings.Contains(strings.ToLower(b.Password), tidy(b.Answer)) {
		f.Add("answer", "Don't use part of your password as the answer.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	hash, err := password.Hash(ctx, b.Password)
	if err != nil {
		return err
	}
	answer, err := password.Hash(ctx, tidy(b.Answer))
	if err != nil {
		return err
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.AcceptInvite(ctx, hospitaldb.AcceptInviteParams{TenantID: t.ID, ID: inv.ID, At: s.Now()})
		if err != nil {
			return err
		}
		if n != 1 {
			return errInvite
		}
		n, err = q.Activate(ctx, hospitaldb.ActivateParams{TenantID: t.ID, ID: inv.UserID, PasswordHash: &hash, Question: &b.Question, AnswerHash: &answer, At: s.Now()})
		if err != nil {
			return err
		}
		if n != 1 {
			return errInvite
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&inv.UserID, "account.activated", c, nil))
	})
}

// tidy makes "  New   Delhi" and "new delhi" the same answer.
func tidy(answer string) string { return strings.Join(strings.Fields(strings.ToLower(answer)), " ") }

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// deviceName turns a browser's self-description into words: "Chrome on Windows".
func deviceName(ua string) string {
	first := func(pairs ...[2]string) string {
		i := slices.IndexFunc(pairs, func(p [2]string) bool { return strings.Contains(ua, p[0]) })
		if i < 0 {
			return ""
		}
		return pairs[i][1]
	}
	// The order matters: Edge also calls itself Chrome, and Chrome also calls itself Safari.
	browser := first([2]string{"Edg", "Edge"}, [2]string{"OPR/", "Opera"}, [2]string{"Firefox/", "Firefox"},
		[2]string{"Chrome/", "Chrome"}, [2]string{"Safari/", "Safari"})
	system := first([2]string{"Android", "Android"}, [2]string{"iPhone", "iPhone"}, [2]string{"iPad", "iPad"},
		[2]string{"Windows", "Windows"}, [2]string{"Mac OS", "Mac"}, [2]string{"Linux", "Linux"})
	switch {
	case browser == "" && system == "":
		return "Unknown device"
	case system == "":
		return browser
	case browser == "":
		return system
	}
	return browser + " on " + system
}
