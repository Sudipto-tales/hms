// Package platformauth is sign-in for the Platform Console: passwords, codes, invites, sessions.
package platformauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/config"
	"hms/internal/crypto"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/password"
	"hms/internal/platform"
	"hms/internal/platformauth/authdb"
	"hms/internal/ratelimit"
	"hms/internal/safe"
	"hms/internal/session"
	"hms/internal/validate"
)

const (
	IdleTimeout     = 15 * time.Minute
	AbsoluteTimeout = 12 * time.Hour
	reauthFor       = 5 * time.Minute
	inviteFor       = 24 * time.Hour
)

var (
	errCredentials = &httpx.Error{Status: http.StatusUnauthorized, Code: "bad_credentials", Message: "Email or password is incorrect. Too many wrong tries pause sign-in for a while."}
	errTicket      = &httpx.Error{Status: http.StatusUnauthorized, Code: "ticket_expired", Message: "This took too long or had too many wrong codes. Please start again."}
	errCode        = &httpx.Error{Status: http.StatusUnauthorized, Code: "bad_code", Message: "That code is wrong or already used. Wait for the next one and try again."}
	errInvite      = &httpx.Error{Status: http.StatusGone, Code: "invite_invalid", Message: "This invite link has expired or was already used. Ask an Owner for a new one."}
	errLocked      = &httpx.Error{Status: http.StatusForbidden, Code: "account_locked", Message: "Too many wrong tries. Please wait and try again later."}
	errReauth      = &httpx.Error{Status: http.StatusForbidden, Code: "bad_credentials", Message: "The password or code is incorrect."}
)

type Service struct {
	DB         *pgxpool.Pool
	Redis      *redis.Client
	Box        *crypto.Box
	Mail       mailer.Mailer
	Sessions   *session.Store
	ConsoleURL string
	Secure     bool // cookies over HTTPS only
	Now        func() time.Time
}

// Open builds the service from the app's settings.
func Open(cfg config.Config, deps *platform.Deps) (*Service, error) {
	box, err := crypto.New(cfg.MasterKeys)
	if err != nil {
		return nil, err
	}
	mail := mailer.SMTP{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom, RequireTLS: !cfg.Local()}
	return New(deps.DB, deps.Redis, box, mail, cfg.ConsoleURL, !cfg.Local(), time.Now), nil
}

func New(db *pgxpool.Pool, rdb *redis.Client, box *crypto.Box, mail mailer.Mailer, consoleURL string, secure bool, now func() time.Time) *Service {
	return &Service{DB: db, Redis: rdb, Box: box, Mail: mail, ConsoleURL: consoleURL, Secure: secure, Now: now,
		Sessions: &session.Store{Redis: rdb, Realm: "platform", Idle: IdleTimeout, Absolute: AbsoluteTimeout, Now: now}}
}

func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx, q *authdb.Queries) error) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error { return f(tx, authdb.New(tx)) })
}

func (s *Service) event(u *uuid.UUID, action string, c httpx.Client, details map[string]string) audit.Event {
	e := audit.Event{At: s.Now(), UserID: u, Action: action, TargetType: "platform_user", Client: c, Details: details}
	if u != nil {
		e.TargetID = u.String()
	}
	return e
}

func (s *Service) log(ctx context.Context, e audit.Event) error {
	return s.tx(ctx, func(tx pgx.Tx, _ *authdb.Queries) error { return audit.Platform(ctx, tx, e) })
}

func (s *Service) limit(ctx context.Context, what string, c httpx.Client, n int64) error {
	ok, wait, err := ratelimit.Allow(ctx, s.Redis, "platform:"+what+":"+c.IP, n, 15*time.Minute)
	if err != nil {
		return err
	}
	if !ok {
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_tries",
			Message: fmt.Sprintf("Too many tries. Please wait %d minutes.", int(wait.Minutes())+1)}
	}
	return nil
}

func (s *Service) locked(u authdb.PlatformUser) bool {
	return u.LockedUntil != nil && u.LockedUntil.After(s.Now())
}

// fail records a wrong password or code; the 5th in a row locks the account.
func (s *Service) fail(ctx context.Context, u authdb.PlatformUser, action string, c httpx.Client) (locked bool, err error) {
	// Hanging up early must not make a guess free.
	ctx = context.WithoutCancel(ctx)
	var after authdb.PlatformUser
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		var err error
		after, err = q.RecordFailure(ctx, authdb.RecordFailureParams{ID: u.ID, At: s.Now()})
		switch {
		case errors.Is(err, pgx.ErrNoRows): // another request locked it meanwhile
			locked = true
		case err != nil:
			return err
		}
		if err := audit.Platform(ctx, tx, s.event(&u.ID, action, c, nil)); err != nil {
			return err
		}
		if after.LockedUntil == nil {
			return nil
		}
		locked = true
		return audit.Platform(ctx, tx, s.event(&u.ID, "platform.account.locked", c,
			map[string]string{"until": after.LockedUntil.UTC().Format(time.RFC3339)}))
	})
	if err == nil && after.LockedUntil != nil {
		s.send(u.Email, "Your HMS Console account is locked", fmt.Sprintf(
			"Hello %s,\n\nThere were 5 wrong sign-in tries, so your account is locked until %s.\n\nLast try from IP address %s.\nIf this wasn't you, tell an Owner.",
			u.Name, after.LockedUntil.UTC().Format("2 Jan 15:04 UTC"), c.IP))
	}
	return locked, err
}

// send is for alerts: in the background, and a mail failure doesn't fail the request.
func (s *Service) send(to, subject, text string) {
	safe.Go("email", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.Mail.Send(ctx, mailer.Message{To: to, Subject: subject, Text: text}); err != nil {
			slog.Error("email not sent", "subject", subject, "err", err)
		}
	})
}

func (s *Service) login(ctx context.Context, email, pw string, c httpx.Client) (string, error) {
	if err := s.limit(ctx, "login", c, 10); err != nil {
		return "", err
	}
	u, err := authdb.New(s.DB).UserByEmail(ctx, email)
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	usable := known && u.Status == "active" && !s.locked(u)
	hash := ""
	if usable {
		hash = *u.PasswordHash
	}
	ok, err := password.Verify(ctx, pw, hash)
	if err != nil {
		return "", err
	}
	switch {
	case !known:
		// The typed email isn't logged: people sometimes type their password there.
		err = s.log(ctx, s.event(nil, "platform.login.failed", c, map[string]string{"reason": "unknown account"}))
	case !usable:
		reason := u.Status
		if s.locked(u) {
			reason = "locked"
		}
		err = s.log(ctx, s.event(&u.ID, "platform.login.failed", c, map[string]string{"reason": reason}))
	case !ok:
		_, err = s.fail(ctx, u, "platform.login.failed", c)
	default:
		return s.newTicket(ctx, ticketSignIn, signInTTL, ticket{UserID: u.ID})
	}
	if err != nil {
		return "", err
	}
	return "", errCredentials
}

type signedIn struct {
	Token             string
	User              authdb.PlatformUser
	RecoveryCodes     []string // new ones, after setup
	RecoveryCodesLeft *int64   // only when one was just used
}

func (s *Service) secondStep(ctx context.Context, token, code string, c httpx.Client) (out signedIn, err error) {
	if err := s.limit(ctx, "code", c, 30); err != nil {
		return out, err
	}
	t, err := s.readTicket(ctx, ticketSignIn, token, true)
	if err != nil {
		return out, err
	}
	u, err := authdb.New(s.DB).User(ctx, t.UserID)
	if err != nil {
		return out, err
	}
	if u.Status != "active" || s.locked(u) {
		return out, errTicket
	}
	newPlace := false
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		ok, recovery, err := s.useSecondFactor(ctx, tx, u, code)
		if err != nil {
			return err
		}
		if !ok {
			return errCode
		}
		if err := one(errTicket)(q.ClearFailures(ctx, authdb.ClearFailuresParams{ID: u.ID, At: s.Now()})); err != nil {
			return err
		}
		if err := q.SetLastLogin(ctx, authdb.SetLastLoginParams{ID: u.ID, At: s.Now()}); err != nil {
			return err
		}
		if err := s.claimTicket(ctx, token); err != nil {
			return err
		}
		seen, err := audit.Seen(ctx, tx, u.ID, "platform.login.success", c)
		if err != nil {
			return err
		}
		newPlace = !seen
		if recovery {
			left, err := q.RecoveryCodesLeft(ctx, u.ID)
			if err != nil {
				return err
			}
			out.RecoveryCodesLeft = &left
			if err := audit.Platform(ctx, tx, s.event(&u.ID, "platform.recovery_code.used", c, nil)); err != nil {
				return err
			}
		}
		return audit.Platform(ctx, tx, s.event(&u.ID, "platform.login.success", c, nil))
	})
	if errors.Is(err, errCode) {
		locked, ferr := s.fail(ctx, u, "platform.mfa.failed", c)
		if ferr != nil {
			return out, ferr
		}
		if locked {
			_ = s.claimTicket(ctx, token)
			return out, errTicket
		}
	}
	if err != nil {
		return out, err
	}
	if out.RecoveryCodesLeft != nil {
		if err := s.tellOwners(ctx, u); err != nil {
			slog.Error("tell owners", "err", err)
		}
	}
	if newPlace {
		s.send(u.Email, "New sign-in to the HMS Console", fmt.Sprintf(
			"Hello %s,\n\nYour account signed in from a new place.\n\nTime: %s\nIP address: %s\nBrowser: %s\n\nIf this wasn't you, tell an Owner now.",
			u.Name, s.Now().UTC().Format("2 Jan 2006 15:04 UTC"), c.IP, c.UserAgent))
	}
	out.User = u
	out.Token, err = s.startSession(ctx, u, c)
	return out, err
}

func (s *Service) tellOwners(ctx context.Context, u authdb.PlatformUser) error {
	owners, err := authdb.New(s.DB).ActiveOwners(ctx)
	for _, o := range owners {
		s.send(o.Email, "A recovery code was used", fmt.Sprintf(
			"Hello %s,\n\n%s (%s) signed in to the HMS Console with a recovery code instead of their authenticator app.",
			o.Name, u.Name, u.Email))
	}
	return err
}

func (s *Service) startSession(ctx context.Context, u authdb.PlatformUser, c httpx.Client) (string, error) {
	token, evicted, err := s.Sessions.Create(ctx, u.ID)
	if err == nil && evicted {
		err = s.log(ctx, s.event(&u.ID, "platform.session.evicted", c, nil))
	}
	return token, err
}

func (s *Service) reauth(ctx context.Context, p Principal, pw, code string, c httpx.Client) error {
	if s.locked(p.User) {
		return errLocked
	}
	ok, err := password.Verify(ctx, pw, *p.User.PasswordHash)
	if err != nil {
		return err
	}
	if ok {
		err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
			ok, _, err := s.useSecondFactor(ctx, tx, p.User, code)
			if err != nil {
				return err
			}
			if !ok {
				return errReauth
			}
			if err := one(errLocked)(q.ClearFailures(ctx, authdb.ClearFailuresParams{ID: p.User.ID, At: s.Now()})); err != nil {
				return err
			}
			return audit.Platform(ctx, tx, s.event(&p.User.ID, "platform.reauth", c, nil))
		})
		if err == nil {
			return s.Sessions.MarkReauth(ctx, p.token)
		}
		if !errors.Is(err, errReauth) {
			return err
		}
	}
	locked, err := s.fail(ctx, p.User, "platform.reauth.failed", c)
	if err != nil {
		return err
	}
	if locked {
		// Five wrong tries inside a session suggest it isn't the owner at the keyboard.
		if err := s.Sessions.EndAll(context.WithoutCancel(ctx), p.User.ID); err != nil {
			return err
		}
		return errLocked
	}
	return errReauth
}

func (s *Service) logout(ctx context.Context, p Principal, c httpx.Client) error {
	if err := s.Sessions.End(ctx, p.token, p.User.ID); err != nil {
		return err
	}
	return s.log(ctx, s.event(&p.User.ID, "platform.logout", c, nil))
}

// one turns "no row changed" into the given error.
func one(otherwise error) func(int64, error) error {
	return func(n int64, err error) error {
		if err == nil && n != 1 {
			err = otherwise
		}
		return err
	}
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// issueInvite cancels the person's earlier links.
func (s *Service) issueInvite(ctx context.Context, tx pgx.Tx, user uuid.UUID, by *uuid.UUID) (token string, err error) {
	q := authdb.New(tx)
	if err := q.RevokeInvites(ctx, authdb.RevokeInvitesParams{UserID: user, At: s.Now()}); err != nil {
		return "", err
	}
	token = rand.Text() + rand.Text()
	return token, q.CreateInvite(ctx, authdb.CreateInviteParams{UserID: user, TokenHash: hashToken(token),
		InvitedBy: by, ExpiresAt: s.Now().Add(inviteFor)})
}

// After "#" the token never reaches a server log.
func (s *Service) inviteLink(token string) string { return s.ConsoleURL + "/invite#" + token }

func (s *Service) mailInvite(ctx context.Context, u authdb.PlatformUser, token string) bool {
	err := s.Mail.Send(ctx, mailer.Message{To: u.Email, Subject: "Set up your HMS Console account", Text: fmt.Sprintf(
		"Hello %s,\n\nOpen this link to set your password and authenticator app. It works once, for 24 hours:\n\n%s\n",
		u.Name, s.inviteLink(token))})
	if err != nil {
		slog.Error("invite email not sent", "user", u.ID, "err", err)
	}
	return err == nil
}

func (s *Service) invite(ctx context.Context, p Principal, name, email, role string, c httpx.Client) (u authdb.PlatformUser, sent bool, err error) {
	var token string
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		var err error
		u, err = q.CreateUser(ctx, authdb.CreateUserParams{Name: name, Email: email, Role: role})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Invalid(validate.Fields{"email": "Someone on the team already uses this email."})
		}
		if err != nil {
			return err
		}
		if token, err = s.issueInvite(ctx, tx, u.ID, &p.User.ID); err != nil {
			return err
		}
		e := s.event(&p.User.ID, "platform.team.invited", c, map[string]string{"role": role})
		e.TargetID = u.ID.String()
		return audit.Platform(ctx, tx, e)
	})
	if err != nil {
		return u, false, err
	}
	return u, s.mailInvite(ctx, u, token), nil
}

func (s *Service) resendInvite(ctx context.Context, p Principal, id uuid.UUID, c httpx.Client) (sent bool, err error) {
	var u authdb.PlatformUser
	var token string
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		var err error
		u, err = q.LockUser(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This person isn't on the team."}
		}
		if err != nil {
			return err
		}
		if u.Status != "invited" {
			return &httpx.Error{Status: http.StatusConflict, Code: "already_active", Message: "This person doesn't need an invite."}
		}
		if token, err = s.issueInvite(ctx, tx, id, &p.User.ID); err != nil {
			return err
		}
		e := s.event(&p.User.ID, "platform.team.invite_resent", c, nil)
		e.TargetID = id.String()
		return audit.Platform(ctx, tx, e)
	})
	if err != nil {
		return false, err
	}
	return s.mailInvite(ctx, u, token), nil
}

func (s *Service) acceptInvite(ctx context.Context, token, pw string, c httpx.Client) (string, error) {
	if err := s.limit(ctx, "invite", c, 20); err != nil {
		return "", err
	}
	q := authdb.New(s.DB)
	inv, err := q.OpenInvite(ctx, authdb.OpenInviteParams{TokenHash: hashToken(token), At: s.Now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errInvite
	}
	if err != nil {
		return "", err
	}
	u, err := q.User(ctx, inv.UserID)
	if err != nil {
		return "", err
	}
	if problem := password.Problem(pw, u.Name, u.Email); problem != "" {
		return "", httpx.Invalid(validate.Fields{"password": problem})
	}
	hash, err := password.Hash(ctx, pw)
	if err != nil {
		return "", err
	}
	if err := one(errInvite)(q.SetPassword(ctx, authdb.SetPasswordParams{ID: u.ID, PasswordHash: &hash})); err != nil {
		return "", err
	}
	if err := s.log(ctx, s.event(&u.ID, "platform.invite.password_set", c, nil)); err != nil {
		return "", err
	}
	return s.newTicket(ctx, ticketSetup, setupTTL, ticket{UserID: u.ID, Invite: inv.ID})
}

func (s *Service) setupMFA(ctx context.Context, token string) (secret, url, qr string, err error) {
	t, err := s.readTicket(ctx, ticketSetup, token, false)
	if err != nil {
		return "", "", "", err
	}
	q := authdb.New(s.DB)
	u, err := q.User(ctx, t.UserID)
	if err != nil {
		return "", "", "", err
	}
	if secret, url, qr, err = newTOTP(u.Email); err != nil {
		return "", "", "", err
	}
	sealed, keyID, err := s.Box.Seal([]byte(secret), u.ID.String())
	if err != nil {
		return "", "", "", err
	}
	if err := one(errTicket)(q.SetPendingMFA(ctx, authdb.SetPendingMFAParams{ID: u.ID, MfaSecret: sealed, MfaKeyID: &keyID})); err != nil {
		return "", "", "", err
	}
	return secret, url, qr, nil
}

func (s *Service) confirmMFA(ctx context.Context, token, code string, c httpx.Client) (out signedIn, err error) {
	if err := s.limit(ctx, "code", c, 30); err != nil {
		return out, err
	}
	t, err := s.readTicket(ctx, ticketSetup, token, true)
	if err != nil {
		return out, err
	}
	u, err := authdb.New(s.DB).User(ctx, t.UserID)
	if err != nil {
		return out, err
	}
	if u.MfaSecret == nil {
		return out, errTicket
	}
	secret, err := s.mfaSecret(u)
	if err != nil {
		return out, err
	}
	step, ok, err := matchStep(secret, code, s.Now())
	if err != nil {
		return out, err
	}
	if !ok {
		return out, errCode
	}
	err = s.tx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		if err := one(errInvite)(q.AcceptInvite(ctx, authdb.AcceptInviteParams{ID: t.Invite, At: s.Now()})); err != nil {
			return err
		}
		if err := one(errInvite)(q.Activate(ctx, authdb.ActivateParams{ID: u.ID, MfaLastStep: step, At: s.Now()})); err != nil {
			return err
		}
		var err error
		if out.RecoveryCodes, err = newRecoveryCodes(ctx, q, u.ID); err != nil {
			return err
		}
		if err := s.claimTicket(ctx, token); err != nil {
			return err
		}
		if err := audit.Platform(ctx, tx, s.event(&u.ID, "platform.account.activated", c, nil)); err != nil {
			return err
		}
		return audit.Platform(ctx, tx, s.event(&u.ID, "platform.login.success", c, nil))
	})
	if err != nil {
		return signedIn{}, err
	}
	out.User = u
	out.Token, err = s.startSession(ctx, u, c)
	return out, err
}
