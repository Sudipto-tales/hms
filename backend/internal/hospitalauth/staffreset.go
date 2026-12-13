package hospitalauth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/notify"
	"hms/internal/tenant"
)

// Staff reset their own password by a code (Doc 06 §2, G7; user's choice 2026-12-13). The page asks
// "staff or admin" first. On the staff path an unknown account, an admin or someone who can't reset
// gets a stand-in kept in Redis that walks the same steps, so the path reveals nobody.

// staffPrefix marks a staff-path browser's reset cookie. rand.Text() never makes lower case.
const staffPrefix = "s."

func staffPath(browser string) bool { return strings.HasPrefix(browser, staffPrefix) }

// Messages sends through the hospital's own channels (step 07).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

// ResetTemplate is the hospital's template for the code; {{name}}, {{code}} and {{hospital}} fill it.
const ResetTemplate = "password_reset"

// OwnerTemplate is the hospital's template for an ownership-transfer code; the same fields fill it.
const OwnerTemplate = "ownership_code"

// deliver sends a staff member's reset code.
func (s *Service) deliver(ctx context.Context, t tenant.Tenant, u hospitaldb.User, code string) bool {
	return s.sendOTP(ctx, t, u, code, ResetTemplate, "Your "+t.Name+" password reset code", fmt.Sprintf(
		"Hello %s,\n\nYour password reset code is %s. It works for 5 minutes, on the page where you asked for the reset.\n\nNever share this code. Nobody from the hospital or HMS will ask for it.",
		u.Name, code))
}

// sendOTP: the hospital's OTP channel first, else HMS's own email. False: there was nowhere to send it.
func (s *Service) sendOTP(ctx context.Context, t tenant.Tenant, u hospitaldb.User, code, template, subject, text string) bool {
	phone := str(u.Phone)
	if s.Messages != nil {
		_, err := s.Messages.Send(ctx, t.ID, notify.Message{Purpose: "otp", Template: template, Email: u.Email, Phone: phone,
			Data: map[string]string{"name": u.Name, "code": code, "hospital": t.Name}})
		if err == nil {
			return true
		}
		if !errors.Is(err, notify.ErrNoRoute) {
			slog.Error("code not queued", "user", u.ID, "err", err)
		}
	}
	if u.Email == "" {
		return false
	}
	err := s.Mail.Send(ctx, mailer.Message{To: u.Email, Subject: subject, Text: text})
	if err != nil {
		slog.Error("code not sent", "user", u.ID, "err", err)
		return false
	}
	return true
}

// ---- the stand-in ----

func (s *Service) decoyKey(t tenant.Tenant, browser string) string {
	return redisKey(t, "reset_decoy", browser)
}

func (s *Service) startDecoy(ctx context.Context, t tenant.Tenant, browser string) error {
	key := s.decoyKey(t, browser)
	_, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key, "until", s.Now().Add(resetWindow).UnixMilli(), "status", "approved")
		p.Expire(ctx, key, pendingFor)
		return nil
	})
	return err
}

type decoy struct {
	status string
	until  time.Time
	sent   *time.Time
	tries  int
}

// readDecoy: ok false when there is none. Its time running out reads as expired, as a real one does.
func (s *Service) readDecoy(ctx context.Context, t tenant.Tenant, browser string) (d decoy, ok bool, err error) {
	m, err := s.Redis.HGetAll(ctx, s.decoyKey(t, browser)).Result()
	if err != nil || len(m) == 0 {
		return d, false, err
	}
	ms := func(k string) time.Time { n, _ := strconv.ParseInt(m[k], 10, 64); return time.UnixMilli(n) }
	d.status, d.until = m["status"], ms("until")
	if m["sent"] != "" {
		at := ms("sent")
		d.sent = &at
	}
	d.tries, _ = strconv.Atoi(m["tries"])
	if d.status != "failed" && !s.Now().Before(d.until) {
		d.status = "expired"
	}
	return d, true, nil
}

func (s *Service) decoyStatus(ctx context.Context, t tenant.Tenant, browser string) (resetState, error) {
	d, ok, err := s.readDecoy(ctx, t, browser)
	if err != nil || !ok {
		return resetState{State: "expired"}, err
	}
	out := resetState{State: d.status}
	if d.status == "approved" || d.status == "otp_sent" {
		out.Seconds = int(d.until.Sub(s.Now()).Seconds())
		if d.sent != nil {
			out.Wait = max(0, int(d.sent.Add(resendWait).Sub(s.Now()).Seconds())+1)
		}
	}
	return out, nil
}

func (s *Service) decoySend(ctx context.Context, t tenant.Tenant, browser string) (int, error) {
	d, ok, err := s.readDecoy(ctx, t, browser)
	switch {
	case err != nil:
		return 0, err
	case !ok, d.status == "expired":
		return 0, errResetExpired
	case d.status != "approved" && d.status != "otp_sent":
		return 0, errResetStep
	case d.sent != nil && s.Now().Before(d.sent.Add(resendWait)):
		return int(d.sent.Add(resendWait).Sub(s.Now()).Seconds()) + 1, nil
	}
	return int(resendWait.Seconds()), s.Redis.HSet(ctx, s.decoyKey(t, browser), "status", "otp_sent", "sent", s.Now().UnixMilli()).Err()
}

// decoyCode: every code is wrong, and the fifth wrong one ends it, as for a real request.
func (s *Service) decoyCode(ctx context.Context, t tenant.Tenant, browser string) error {
	d, ok, err := s.readDecoy(ctx, t, browser)
	switch {
	case err != nil:
		return err
	case !ok, d.status == "expired":
		return errResetExpired
	case d.status != "otp_sent":
		return errResetStep
	}
	n, err := s.Redis.HIncrBy(ctx, s.decoyKey(t, browser), "tries", 1).Result()
	if err != nil {
		return err
	}
	if n >= otpTries {
		if err := s.Redis.HSet(ctx, s.decoyKey(t, browser), "status", "failed").Err(); err != nil {
			return err
		}
		return &httpx.Error{Status: http.StatusGone, Code: "reset_failed", Message: "Too many wrong codes. Ask again from “Forgot password”."}
	}
	return errCode
}

// sentTo names where a code went, masked, for the audit log.
func sentTo(u hospitaldb.User, staff bool) string {
	if !staff || u.Email != "" && str(u.Phone) == "" {
		return maskEmail(u.Email)
	}
	return "hospital channel"
}
