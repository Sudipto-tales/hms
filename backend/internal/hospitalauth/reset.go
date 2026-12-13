package hospitalauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/password"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Tenant Admin password reset, approved by the platform (Doc 06 §2):
// pending → approved (5-minute window) → otp_sent → otp_ok → done. The window works only in the
// browser that asked, which holds the reset cookie.
const (
	resetWindow  = 5 * time.Minute
	pendingFor   = 24 * time.Hour
	backoffStart = 5 * time.Minute
	otpTries     = 5
	resetCookie  = "hms_tr_"
)

// Team is the platform's people, who approve resets.
type Team interface {
	WithPermission(ctx context.Context, perm string) ([]platformauth.Member, error)
}

var (
	errResetGone    = &httpx.Error{Status: http.StatusGone, Code: "reset_gone", Message: "This reset request has ended. Start again from “Forgot password”."}
	errResetExpired = &httpx.Error{Status: http.StatusGone, Code: "reset_expired", Message: "The 5 minutes ran out. Ask again from “Forgot password”."}
	errResetStep    = &httpx.Error{Status: http.StatusConflict, Code: "reset_wrong_step", Message: "This step isn't open yet. Reload the page."}
	errResetDecided = &httpx.Error{Status: http.StatusConflict, Code: "already_decided", Message: "Someone has already dealt with this request."}
	errNoRequest    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This request doesn't exist."}
	errSamePassword = httpx.Invalid(validate.Fields{"password": "Choose a password you haven't used here."})
)

// India for now (decision 06); the backoff restarts at the hospital's midnight.
var hospitalZone = time.FixedZone("IST", 5*3600+1800)

func dayOf(at time.Time) time.Time {
	y, m, d := at.In(hospitalZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// nextWait is the cooldown after the n-th request of the day (n from 1): 5, 10, 20, 40 … minutes.
func nextWait(n int) time.Duration { return backoffStart << min(n-1, 12) }

func emailHash(email string) []byte {
	sum := sha256.Sum256([]byte("reset:" + strings.ToLower(strings.TrimSpace(email))))
	return sum[:]
}

// live is a request's status as it stands now: one whose time ran out is expired.
func (s *Service) live(r hospitaldb.AccessRequest) string {
	return liveStatus(r.Status, r.PendingUntil, r.WindowExpiresAt, s.Now())
}

func liveStatus(status string, pendingUntil time.Time, window *time.Time, now time.Time) string {
	switch status {
	case "pending":
		if !pendingUntil.After(now) {
			return "expired"
		}
	case "approved", "otp_sent", "otp_ok":
		if window == nil || !window.After(now) {
			return "expired"
		}
	}
	return status
}

func (s *Service) resetEvent(r hospitaldb.AccessRequest, action string, c httpx.Client, details map[string]string) audit.Event {
	e := s.event(&r.UserID, action, c, details)
	if e.Details == nil {
		e.Details = map[string]string{}
	}
	e.Details["request"] = r.ID.String()
	return e
}

// requestReset answers every account the same way on each path, so it can't be used to find out who
// is an admin, or who works here. staff: the staff path (a code at once); else the admin path (HMS approves).
func (s *Service) requestReset(ctx context.Context, t tenant.Tenant, login string, staff bool, c httpx.Client) (browser string, err error) {
	if err := s.limit(ctx, t, "reset", c, 20); err != nil {
		return "", err
	}
	browser = rand.Text() + rand.Text()
	if staff {
		browser = staffPrefix + browser
	}
	real := false
	now := s.Now()
	var made *hospitaldb.AccessRequest
	var limited time.Duration
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		key := emailHash(login)
		attempts := 0
		// The row exists before it is locked, so two requests at once take turns.
		if err := q.StartBackoff(ctx, hospitaldb.StartBackoffParams{TenantID: t.ID, EmailHash: key}); err != nil {
			return err
		}
		b, err := q.Backoff(ctx, hospitaldb.BackoffParams{TenantID: t.ID, EmailHash: key})
		switch {
		case err != nil:
			return err
		case b.DayKey.Valid && b.DayKey.Time.Equal(dayOf(now)):
			attempts = int(b.Attempts)
			if left := b.NextAllowedAt.Sub(now); left > 0 {
				limited = left
			}
		}
		u, err := q.UserByLogin(ctx, hospitaldb.UserByLoginParams{TenantID: t.ID, Login: login})
		known := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if limited > 0 {
			if !known {
				return nil
			}
			return audit.Tenant(ctx, tx, t.ID, s.event(&u.ID, "reset.rate_limited", c, nil))
		}
		attempts++
		if err := q.SetBackoff(ctx, hospitaldb.SetBackoffParams{TenantID: t.ID, EmailHash: key, DayKey: pgtype.Date{Time: dayOf(now), Valid: true},
			Attempts: int32(attempts), NextAllowedAt: now.Add(nextWait(attempts))}); err != nil {
			return err
		}
		if !known || u.Status != "active" || !u.Employed {
			return nil
		}
		p, err := q.Person(ctx, hospitaldb.PersonParams{TenantID: t.ID, ID: u.ID, Terms: TermsVersion})
		if err != nil || p.Admin == staff { // the other path's people look unknown here
			return err
		}
		if staff {
			r, err := q.CreateSelfRequest(ctx, hospitaldb.CreateSelfRequestParams{TenantID: t.ID, UserID: u.ID, BrowserHash: hashToken(browser),
				Attempt: int32(attempts), Ip: c.IP, UserAgent: c.UserAgent, At: now, WindowUntil: now.Add(resetWindow)})
			if err != nil {
				return err
			}
			real = true
			return audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "reset.self_started", c, map[string]string{"attempt": strconv.Itoa(attempts)}))
		}
		if _, err := q.ReplaceRequests(ctx, hospitaldb.ReplaceRequestsParams{TenantID: t.ID, UserID: u.ID}); err != nil {
			return err
		}
		r, err := q.CreateRequest(ctx, hospitaldb.CreateRequestParams{TenantID: t.ID, UserID: u.ID, BrowserHash: hashToken(browser),
			Attempt: int32(attempts), Ip: c.IP, UserAgent: c.UserAgent, RequestedAt: now, PendingUntil: now.Add(pendingFor)})
		if err != nil {
			return err
		}
		made = &r
		return audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "reset.requested", c, map[string]string{"attempt": strconv.Itoa(attempts)}))
	})
	if err != nil {
		return "", err
	}
	if limited > 0 {
		return "", &httpx.Error{Status: http.StatusTooManyRequests, Code: "try_later",
			Message: fmt.Sprintf("A request was sent a short while ago. Try again in %d min.", int(limited.Minutes())+1)}
	}
	if made != nil {
		s.tellTeam(ctx, t, *made)
	}
	if staff && !real {
		return browser, s.startDecoy(ctx, t, browser)
	}
	return browser, nil
}

func (s *Service) tellTeam(ctx context.Context, t tenant.Tenant, r hospitaldb.AccessRequest) {
	if s.Team == nil {
		return
	}
	team, err := s.Team.WithPermission(ctx, platformauth.PermReset)
	if err != nil {
		slog.Error("reset request: team not found", "err", err)
		return
	}
	for _, m := range team {
		s.alert(m.Email, "Password reset request: "+t.Name, fmt.Sprintf(
			"Hello %s,\n\nA Tenant Admin of %s asked to reset their password (request %d today).\n\nCall them on the number on file before you approve it: HMS Console → Access Requests.\n",
			m.Name, t.Name, r.Attempt))
	}
}

// byBrowser finds this browser's request, locked, and moves it to expired once its time is up.
func (s *Service) byBrowser(ctx context.Context, q *hospitaldb.Queries, tx pgx.Tx, t tenant.Tenant, browser string, c httpx.Client) (hospitaldb.AccessRequest, error) {
	if browser == "" {
		return hospitaldb.AccessRequest{}, errResetGone
	}
	r, err := q.RequestByBrowser(ctx, hospitaldb.RequestByBrowserParams{TenantID: t.ID, BrowserHash: hashToken(browser)})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, errResetGone
	}
	if err != nil {
		return r, err
	}
	if s.live(r) == "expired" && r.Status != "expired" {
		if err := q.ExpireRequest(ctx, hospitaldb.ExpireRequestParams{TenantID: t.ID, ID: r.ID}); err != nil {
			return r, err
		}
		if err := audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "reset.expired", c, map[string]string{"at": r.Status})); err != nil {
			return r, err
		}
		r.Status = "expired"
	}
	return r, nil
}

type resetState struct {
	State   string `json:"state"`
	Seconds int    `json:"seconds,omitempty"` // left in the window
	SentTo  string `json:"sentTo,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Wait    int    `json:"wait,omitempty"` // until another code may be sent
}

// resetStatus is what the waiting page asks every few seconds. An unknown browser looks like a
// request nobody has looked at yet, as an unknown email does.
func (s *Service) resetStatus(ctx context.Context, t tenant.Tenant, browser string, c httpx.Client) (out resetState, err error) {
	if browser == "" {
		return resetState{State: "none"}, nil
	}
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		r, err := s.byBrowser(ctx, q, tx, t, browser, c)
		if errors.Is(err, errResetGone) && staffPath(browser) {
			out, err = s.decoyStatus(ctx, t, browser)
			return err
		}
		if errors.Is(err, errResetGone) {
			out.State = "pending"
			return nil
		}
		if err != nil {
			return err
		}
		out.State = r.Status
		switch r.Status {
		case "approved", "otp_sent", "otp_ok":
			out.Seconds = int(r.WindowExpiresAt.Sub(s.Now()).Seconds())
			u, err := q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: r.UserID})
			if err != nil {
				return err
			}
			if !staffPath(browser) { // a staff code may go to a phone or an email: where isn't shown, as for the stand-in
				out.SentTo = maskEmail(u.Email)
			}
			if r.OtpSentAt != nil {
				out.Wait = max(0, int(r.OtpSentAt.Add(resendWait).Sub(s.Now()).Seconds())+1)
			}
		case "rejected":
			if r.Reason != nil {
				out.Reason = *r.Reason
			}
		}
		return nil
	})
	return out, err
}

func sealOTP(r hospitaldb.AccessRequest, code string) []byte {
	sum := sha256.Sum256([]byte(r.ID.String() + ":" + code))
	return sum[:]
}

// sendResetCode sends the code to the email on file only: the person can't choose where it goes.
func (s *Service) sendResetCode(ctx context.Context, t tenant.Tenant, browser string, c httpx.Client) (wait int, err error) {
	var u hospitaldb.User
	var code string
	expired := false
	gone := false
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		r, err := s.byBrowser(ctx, q, tx, t, browser, c)
		if errors.Is(err, errResetGone) && staffPath(browser) {
			gone = true
			return nil
		}
		if err != nil {
			return err
		}
		switch r.Status {
		case "expired":
			expired = true
			return nil
		case "approved", "otp_sent":
		default:
			return errResetStep
		}
		if r.OtpSentAt != nil {
			if left := r.OtpSentAt.Add(resendWait).Sub(s.Now()); left > 0 {
				wait = int(left.Seconds()) + 1
				return nil
			}
		}
		if u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: r.UserID}); err != nil {
			return err
		}
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return err
		}
		code = fmt.Sprintf("%06d", n)
		until := s.Now().Add(codeFor)
		if r.WindowExpiresAt.Before(until) {
			until = *r.WindowExpiresAt
		}
		if err := q.SetRequestOTP(ctx, hospitaldb.SetRequestOTPParams{TenantID: t.ID, ID: r.ID, OtpHash: sealOTP(r, code),
			OtpExpiresAt: &until, OtpSentAt: ptr(s.Now())}); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "otp.sent", c, map[string]string{"to": sentTo(u, staffPath(browser))}))
	})
	if err == nil && gone {
		return s.decoySend(ctx, t, browser)
	}
	if err == nil && expired {
		err = errResetExpired
	}
	if err != nil || code == "" {
		return wait, err
	}
	if staffPath(browser) {
		if !s.deliver(ctx, t, u, code) {
			// Nowhere to send it: the page looks the same; their admin can still give a new slip.
			slog.Warn("staff reset code had nowhere to go", "user", u.ID)
		}
		return int(resendWait.Seconds()), nil
	}
	err = s.Mail.Send(ctx, mailer.Message{To: u.Email, Subject: "Your " + t.Name + " password reset code", Text: fmt.Sprintf(
		"Hello %s,\n\nYour password reset code is %s. It works for 5 minutes, on the page where you asked for the reset.\n\nNever share this code. HMS staff will never ask for it.",
		u.Name, code)})
	if err != nil {
		slog.Error("reset code not sent", "user", u.ID, "err", err)
		return 0, errMail
	}
	return int(resendWait.Seconds()), nil
}

func ptr[T any](v T) *T { return &v }

func (s *Service) resetCode(ctx context.Context, t tenant.Tenant, browser, code string, c httpx.Client) error {
	// The try is counted in its own transaction, so a wrong code can't be undone by an error after it.
	ctx = context.WithoutCancel(ctx)
	var reply error
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		r, err := s.byBrowser(ctx, q, tx, t, browser, c)
		if errors.Is(err, errResetGone) && staffPath(browser) {
			reply = s.decoyCode(ctx, t, browser)
			return nil
		}
		if err != nil {
			return err
		}
		switch r.Status {
		case "expired":
			reply = errResetExpired
			return nil
		case "otp_sent":
		default:
			return errResetStep
		}
		tries, err := q.CountOTPTry(ctx, hospitaldb.CountOTPTryParams{TenantID: t.ID, ID: r.ID})
		if err != nil {
			return err
		}
		ok := r.OtpExpiresAt != nil && r.OtpExpiresAt.After(s.Now()) && subtle.ConstantTimeCompare(r.OtpHash, sealOTP(r, code)) == 1
		switch {
		case ok && tries <= otpTries:
			if err := q.SetRequestStatus(ctx, hospitaldb.SetRequestStatusParams{TenantID: t.ID, ID: r.ID, Status: "otp_ok"}); err != nil {
				return err
			}
			return audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "otp.verified", c, nil))
		case tries >= otpTries:
			if err := q.SetRequestStatus(ctx, hospitaldb.SetRequestStatusParams{TenantID: t.ID, ID: r.ID, Status: "failed"}); err != nil {
				return err
			}
			reply = &httpx.Error{Status: http.StatusGone, Code: "reset_failed", Message: "Too many wrong codes. Ask again from “Forgot password”."}
		default:
			reply = errCode
		}
		return audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "otp.failed", c, map[string]string{"try": strconv.Itoa(int(tries))}))
	})
	if err != nil {
		return err
	}
	return reply
}

func makeSum() (text string, answer int64, err error) {
	pick := func(low, high int64) (int64, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(high-low+1))
		if err != nil {
			return 0, err
		}
		return low + n.Int64(), nil
	}
	op, err1 := pick(0, 2)
	a, err2 := pick(20, 49)
	b, err3 := pick(2, 15)
	if err := errors.Join(err1, err2, err3); err != nil {
		return "", 0, err
	}
	switch op {
	case 1:
		return fmt.Sprintf("%d − %d", a, b), a - b, nil
	case 2:
		a, b = a%11+2, b%8+2
		return fmt.Sprintf("%d × %d", a, b), a * b, nil
	}
	return fmt.Sprintf("%d + %d", a, b), a + b, nil
}

// newPassword checks the password, then asks a sum; with the sum's answer it sets the password.
// The password itself is never kept between the two calls.
func (s *Service) newPassword(ctx context.Context, t tenant.Tenant, browser, pw, answer string, c httpx.Client) (sum string, done bool, err error) {
	var u hospitaldb.User
	var others []hospitaldb.User
	expired := false
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		r, err := s.byBrowser(ctx, q, tx, t, browser, c)
		if err != nil {
			return err
		}
		switch r.Status {
		case "expired":
			expired = true
			return nil
		case "otp_ok":
		default:
			return errResetStep
		}
		if u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: r.UserID}); err != nil {
			return err
		}
		if problem := password.Problem(pw, u.Name, u.Email); problem != "" {
			return httpx.Invalid(validate.Fields{"password": problem})
		}
		if u.PasswordHash != nil {
			same, err := password.Verify(ctx, pw, *u.PasswordHash)
			if err != nil {
				return err
			}
			if same {
				return errSamePassword
			}
		}
		if answer == "" || r.SumAnswer == nil || answer != strconv.Itoa(int(*r.SumAnswer)) {
			text, value, err := makeSum()
			if err != nil {
				return err
			}
			sum = text
			v := int32(value) //nolint:gosec // a sum of two numbers under 50
			return q.SetRequestStatus(ctx, hospitaldb.SetRequestStatusParams{TenantID: t.ID, ID: r.ID, Status: "otp_ok", SumAnswer: &v})
		}
		hash, err := password.Hash(ctx, pw)
		if err != nil {
			return err
		}
		n, err := q.FinishRequest(ctx, hospitaldb.FinishRequestParams{TenantID: t.ID, ID: r.ID, At: s.Now()})
		if err != nil {
			return err
		}
		if n != 1 {
			return errResetGone
		}
		if n, err = q.SetPassword(ctx, hospitaldb.SetPasswordParams{TenantID: t.ID, ID: u.ID, PasswordHash: &hash}); err != nil {
			return err
		}
		if n != 1 {
			return errResetGone
		}
		if err := q.ForgetAllDevices(ctx, hospitaldb.ForgetAllDevicesParams{TenantID: t.ID, UserID: u.ID}); err != nil {
			return err
		}
		if others, err = q.Admins(ctx, t.ID); err != nil {
			return err
		}
		for _, a := range []string{"captcha.passed", "password.changed", "sessions.invalidated"} {
			if err := audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, a, c, nil)); err != nil {
				return err
			}
		}
		done = true
		return nil
	})
	if err == nil && expired {
		err = errResetExpired
	}
	if err != nil || !done {
		return sum, false, err
	}
	// The database says done; a Redis failure here must not let old sessions live on unnoticed.
	if err := s.sessions(t).EndAll(ctx, u.ID); err != nil {
		return "", false, fmt.Errorf("end sessions after reset: %w", err)
	}
	if staffPath(browser) {
		s.alert(u.Email, "Your "+t.Name+" password was changed", fmt.Sprintf(
			"Hello %s,\n\nYour password was reset at %s with a code sent to you. Every device was signed out.\n\nIP address: %s\nDevice: %s\n\nIf this wasn't you, tell your hospital's admin now.",
			u.Name, clock(s.Now()), c.IP, deviceName(c.UserAgent)))
		return "", true, nil
	}
	s.alert(u.Email, "Your "+t.Name+" password was changed", fmt.Sprintf(
		"Hello %s,\n\nYour password was reset at %s, after HMS support approved the request. Every device was signed out.\n\nIP address: %s\nDevice: %s\n\nIf this wasn't you, tell HMS support now.",
		u.Name, clock(s.Now()), c.IP, deviceName(c.UserAgent)))
	for _, a := range others {
		if a.ID != u.ID && a.Status == "active" {
			s.alert(a.Email, "An admin password was reset at "+t.Name, fmt.Sprintf(
				"Hello %s,\n\nThe password of %s was reset at %s, after HMS support approved the request.\n\nIf you didn't expect this, tell HMS support.",
				a.Name, u.Name, clock(s.Now())))
		}
	}
	return "", true, nil
}

// The console's side.

type resetRow struct {
	ID          uuid.UUID  `json:"id"`
	TenantID    uuid.UUID  `json:"tenantId"`
	Hospital    string     `json:"hospital"`
	Slug        string     `json:"slug"`
	UserName    string     `json:"userName"`
	Email       string     `json:"email"`
	Phone       string     `json:"phone"`
	Status      string     `json:"status"`
	Attempt     int32      `json:"attempt"`
	IP          string     `json:"ip"`
	RequestedAt time.Time  `json:"requestedAt"`
	DecidedBy   string     `json:"decidedBy"`
	DecidedAt   *time.Time `json:"decidedAt"`
	Reason      string     `json:"reason"`
	WindowEnds  *time.Time `json:"windowEnds"`
	FinishedAt  *time.Time `json:"finishedAt"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// names finds hospitals' names through the tenant module.
func (s *Service) names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]tenant.Tenant, error) {
	out := map[uuid.UUID]tenant.Tenant{}
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		t, err := s.Tenants.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, nil
}

func (s *Service) resets(ctx context.Context) ([]resetRow, error) {
	var rows []hospitaldb.RequestsRow
	err := s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		rows, err = q.Requests(ctx, s.Now().Add(-7*24*time.Hour))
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
	out := make([]resetRow, 0, len(rows))
	for _, r := range rows {
		t := names[r.TenantID]
		out = append(out, resetRow{r.ID, r.TenantID, t.Name, t.Slug, r.UserName, r.UserEmail, deref(r.UserPhone),
			liveStatus(r.Status, r.PendingUntil, r.WindowExpiresAt, s.Now()), r.Attempt, r.Ip, r.RequestedAt,
			deref(r.DecidedByName), r.DecidedAt, deref(r.Reason), r.WindowExpiresAt, r.FinishedAt})
	}
	return out, nil
}

// decide approves (reason empty) or rejects a request that is still waiting.
func (s *Service) decide(ctx context.Context, t tenant.Tenant, id uuid.UUID, reason string, c httpx.Client) (hospitaldb.AccessRequest, error) {
	team := platformauth.From(ctx).User
	var r hospitaldb.AccessRequest
	var u hospitaldb.User
	err := s.console(ctx, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		if r, err = q.LockRequest(ctx, hospitaldb.LockRequestParams{TenantID: t.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
			return errNoRequest
		} else if err != nil {
			return err
		}
		if s.live(r) != "pending" {
			return errResetDecided
		}
		if u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: r.UserID}); err != nil {
			return err
		}
		if reason == "" && u.Status != "active" {
			return &httpx.Error{Status: http.StatusConflict, Code: "user_inactive", Message: "This account is no longer active."}
		}
		p := hospitaldb.DecideRequestParams{TenantID: t.ID, ID: id, Status: "approved", DecidedBy: team.ID, DecidedByName: team.Name, At: s.Now()}
		action := "reset.approved"
		if reason != "" {
			p.Status, p.Reason, action = "rejected", &reason, "reset.rejected"
		} else {
			p.WindowExpiresAt = ptr(s.Now().Add(resetWindow))
		}
		if r, err = q.DecideRequest(ctx, p); errors.Is(err, pgx.ErrNoRows) {
			return errResetDecided
		} else if err != nil {
			return err
		}
		if err := audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, action, httpx.Client{}, map[string]string{"by": "HMS team"})); err != nil {
			return err
		}
		if reason == "" {
			if err := audit.Tenant(ctx, tx, t.ID, s.resetEvent(r, "reset.window_opened", httpx.Client{}, nil)); err != nil {
				return err
			}
		}
		return audit.Platform(ctx, tx, audit.Event{At: s.Now(), UserID: &team.ID, Action: "platform." + action, TargetType: "tenant",
			TargetID: t.ID.String(), Client: c, Details: map[string]string{"slug": t.Slug, "user": r.UserID.String(), "request": r.ID.String()}})
	})
	if err != nil {
		return r, err
	}
	if reason == "" {
		s.alert(u.Email, "Your password reset is approved", fmt.Sprintf(
			"Hello %s,\n\nHMS support approved your password reset. Go back to the page where you asked for it, on the same device, within 5 minutes.\n\nIf you didn't ask for this, tell HMS support now.",
			u.Name))
	} else {
		s.alert(u.Email, "Your password reset was not approved", fmt.Sprintf(
			"Hello %s,\n\nHMS support didn't approve your password reset request.\n\nReason: %s\n", u.Name, reason))
	}
	return r, nil
}

// WaitingReset is a password reset nobody has decided yet, for the console dashboard.
type WaitingReset struct {
	TenantID uuid.UUID
	Hospital string
	UserName string
}

func (s *Service) WaitingResets(ctx context.Context) ([]WaitingReset, error) {
	rows, err := s.resets(ctx)
	if err != nil {
		return nil, err
	}
	var out []WaitingReset
	for _, r := range rows {
		if r.Status == "pending" {
			out = append(out, WaitingReset{r.TenantID, r.Hospital, r.UserName})
		}
	}
	return out, nil
}
