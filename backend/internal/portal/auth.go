package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/portal/portaldb"
	"hms/internal/ratelimit"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Signing in is a mobile number and a 6-digit code. An unknown number gets the same replies at the
// same speed as a known one, so nobody can find out who is a patient here; only no message goes out.

// CodeTemplate is the hospital's SMS or WhatsApp template for the code; {{code}} and {{hospital}} fill it.
const CodeTemplate = "portal_code"

const (
	codeFor    = 5 * time.Minute
	codeTries  = 5
	resendWait = time.Minute
	// Per phone: a stranger can't flood someone's messages or guess for long (50 tries a day at most).
	codesPerQuarter, codesPerDay = 3, 10
	// Per address: many patients share one behind a mobile network.
	asksPerIP, triesPerIP = 30, 60
)

var (
	errNoTexts   = &httpx.Error{Status: http.StatusConflict, Code: "no_channel", Message: "This hospital can't send sign-in codes yet. Please call the hospital."}
	errWrongCode = &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Message: "Please check the code.", Fields: map[string]string{"code": "This code isn't right, or its time is over."}}
	errCodeGone  = &httpx.Error{Status: http.StatusGone, Code: "code_gone", Message: "This code can't be used any more. Ask for a new one."}
)

func tooMany(wait time.Duration) error {
	text := fmt.Sprintf("Too many tries. Please wait %d minutes.", int(wait.Minutes())+1)
	if wait > 2*time.Hour {
		text = fmt.Sprintf("Too many tries. Please wait %d hours.", int(wait.Hours())+1)
	}
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_tries", Message: text}
}

func (s *Service) allow(ctx context.Context, what string, n int64, window time.Duration) error {
	ok, wait, err := ratelimit.Allow(ctx, s.Redis, "portal:"+tenant.From(ctx).ID.String()+":"+what, n, window)
	if err != nil {
		return err
	}
	if !ok {
		return tooMany(wait)
	}
	return nil
}

func (s *Service) canSend(ctx context.Context) (bool, error) {
	if s.LocalMail != nil {
		return true, nil
	}
	return s.Texts.CanText(ctx, tenant.From(ctx).ID, "otp", CodeTemplate)
}

// handleDoor tells the sign-in page whether signing in can work.
func (s *Service) handleDoor(w http.ResponseWriter, r *http.Request) error {
	can, err := s.canSend(r.Context())
	if err != nil {
		return err
	}
	ended, err := s.Ended(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]bool{"canSend": can, "readOnly": ended})
	return nil
}

type codeBody struct {
	Phone string `json:"phone"`
}

func (b *codeBody) Validate(f validate.Fields) { f.Phone("phone", &b.Phone) }

func hashed(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

func codeKey(t tenant.Tenant, ticket string) string {
	return "portal:" + t.ID.String() + ":code:" + hashed(ticket)
}

func (s *Service) handleCode(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var b codeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.allow(ctx, "ask-ip:"+httpx.ClientOf(r).IP, asksPerIP, 15*time.Minute); err != nil {
		return err
	}
	if can, err := s.canSend(ctx); err != nil {
		return err
	} else if !can {
		return errNoTexts
	}
	phone := hashed(t.ID.String(), b.Phone)
	waitKey := "portal:" + t.ID.String() + ":wait:" + phone
	first, err := s.Redis.SetNX(ctx, waitKey, 1, resendWait).Result()
	if err != nil {
		return err
	}
	if !first {
		return &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_soon", Message: "A code was asked for a moment ago. Please wait a minute before asking again."}
	}
	if err := s.allow(ctx, "ask:"+phone, codesPerQuarter, 15*time.Minute); err != nil {
		return err
	}
	if err := s.allow(ctx, "ask-day:"+phone, codesPerDay, 24*time.Hour); err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code, ticket := fmt.Sprintf("%06d", n), rand.Text()
	key := codeKey(t, ticket)
	if _, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key, "phone", b.Phone, "code", hashed(ticket, code), "until", s.Now().Add(codeFor).UnixMilli())
		p.Expire(ctx, key, codeFor+time.Minute)
		return nil
	}); err != nil {
		return err
	}
	back := context.WithoutCancel(ctx)
	s.Later("portal code", func() {
		ctx, cancel := context.WithTimeout(back, 30*time.Second)
		defer cancel()
		if err := s.sendCode(ctx, b.Phone, code); err != nil {
			slog.Error("portal code not sent", "tenant", t.ID, "err", err)
		}
	})
	httpx.Write(w, http.StatusOK, map[string]any{"ticket": ticket, "wait": int(resendWait.Seconds())})
	return nil
}

func (s *Service) sendCode(ctx context.Context, phone, code string) error {
	t := tenant.From(ctx)
	var known bool
	err := s.in(ctx, func(tx pgx.Tx, _ *portaldb.Queries) error {
		ids, err := patients.IDsWithPhone(ctx, tx, phone)
		known = len(ids) > 0
		return err
	})
	if err != nil || !known {
		return err
	}
	if s.LocalMail != nil {
		can, err := s.Texts.CanText(ctx, t.ID, "otp", CodeTemplate)
		if err != nil {
			return err
		}
		if !can {
			return s.LocalMail.Send(ctx, mailer.Message{To: strings.TrimPrefix(phone, "+91") + "@portal.local", Subject: "Your " + t.Name + " portal code",
				Text: "Your sign-in code is " + code + ". It works for 5 minutes.\n\nThis email stands in for an SMS on a developer's machine."})
		}
	}
	_, err = s.Texts.Send(ctx, t.ID, notify.Message{Purpose: "otp", Template: CodeTemplate, Phone: phone, Data: map[string]string{"code": code, "hospital": t.Name}})
	return err
}

type verifyBody struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

func (b *verifyBody) Validate(f validate.Fields) {
	f.Secret("ticket", b.Ticket, 100)
	b.Code = strings.TrimSpace(b.Code)
	if !sixDigits.MatchString(b.Code) {
		f.Add("code", "Enter the 6 digits from the message.")
	}
}

// One script: the right code works once, and tries sent at the same moment are all counted.
var useCode = redis.NewScript(`
local v = redis.call('HMGET', KEYS[1], 'phone', 'code', 'until')
if not v[1] or tonumber(v[3]) <= tonumber(ARGV[2]) then redis.call('DEL', KEYS[1]) return {'gone'} end
if v[2] == ARGV[1] then redis.call('DEL', KEYS[1]) return {'ok', v[1]} end
if redis.call('HINCRBY', KEYS[1], 'tries', 1) >= tonumber(ARGV[3]) then redis.call('DEL', KEYS[1]) return {'gone'} end
return {'wrong'}`)

func (s *Service) handleVerify(w http.ResponseWriter, r *http.Request) error {
	ctx, t, c := r.Context(), tenant.From(r.Context()), httpx.ClientOf(r)
	var b verifyBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.allow(ctx, "try-ip:"+c.IP, triesPerIP, 15*time.Minute); err != nil {
		return err
	}
	v, err := useCode.Run(ctx, s.Redis, []string{codeKey(t, b.Ticket)}, hashed(b.Ticket, b.Code), s.Now().UnixMilli(), codeTries).StringSlice()
	if err != nil {
		return fmt.Errorf("portal code: %w", err)
	}
	switch v[0] {
	case "gone":
		return errCodeGone
	case "wrong":
		return errWrongCode
	}
	var sess uuid.UUID
	err = s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		ids, err := patients.IDsWithPhone(ctx, tx, v[1])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return errCodeGone // guessed for a number that is nobody's here
		}
		now := s.Now()
		a, err := q.SignIn(ctx, portaldb.SignInParams{Phone: v[1], At: now})
		if err != nil {
			return fmt.Errorf("sign in: %w", err)
		}
		if sess, err = q.AddSession(ctx, portaldb.AddSessionParams{AccountID: a.ID, StartedAt: now, Ip: c.IP, UserAgent: c.UserAgent}); err != nil {
			return fmt.Errorf("add session: %w", err)
		}
		return s.record(ctx, tx, r, "portal.signed_in", "portal_account", a.ID)
	})
	if err != nil {
		return err
	}
	// Each sign-in is a session of its own: a family sharing one number doesn't sign each other out.
	token, _, err := s.sessions(t).Create(ctx, sess)
	if err != nil {
		return err
	}
	s.setCookie(w, t, token, 0)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), from(r.Context())
	if err := s.sessions(tenant.From(ctx)).End(ctx, a.token, a.session); err != nil {
		return err
	}
	if err := s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		now := s.Now()
		if err := q.EndSession(ctx, portaldb.EndSessionParams{ID: a.session, EndedAt: &now}); err != nil {
			return fmt.Errorf("end session: %w", err)
		}
		return s.record(ctx, tx, r, "portal.signed_out", "portal_account", a.ID)
	}); err != nil {
		return err
	}
	s.setCookie(w, tenant.From(ctx), "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type personOut struct {
	patients.Card
	Relation string     `json:"relation"` // empty: registered with this number
	LinkID   *uuid.UUID `json:"linkId"`
}

type askOut struct {
	ID       uuid.UUID `json:"id"`
	MRN      string    `json:"mrn"`
	Relation string    `json:"relation"`
	Status   string    `json:"status"` // pending or rejected
	At       time.Time `json:"at"`
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) error {
	ctx, t, a, now := r.Context(), tenant.From(r.Context()), from(r.Context()), s.Now()
	people, asks, branches := []personOut{}, []askOut{}, []map[string]any{}
	err := s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		for _, id := range a.own {
			c, err := patients.CardOf(ctx, tx, id, now)
			if err != nil {
				return err
			}
			people = append(people, personOut{Card: c})
		}
		for _, l := range a.family {
			c, err := patients.CardOf(ctx, tx, *l.PatientID, now)
			if errors.Is(err, patients.ErrNoPatient) {
				continue
			}
			if err != nil {
				return err
			}
			if !containsID(a.own, c.ID) {
				people = append(people, personOut{c, l.Relation, &l.ID})
			}
		}
		bs, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		for _, b := range bs {
			branches = append(branches, map[string]any{"id": b.ID, "name": b.Name})
		}
		ls, err := q.LinksOf(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("links: %w", err)
		}
		for _, l := range ls {
			// Why a request was refused is for the desk to say: it could tell a stranger whose number it was.
			if l.Status == "pending" || l.Status == "rejected" && now.Sub(*l.DecidedAt) < 30*24*time.Hour {
				asks = append(asks, askOut{l.ID, l.Mrn, l.Relation, l.Status, l.RequestedAt})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return err
	}
	open := map[string]string{}
	for _, k := range []string{"appointments", "prescriptions", "lab", "radiology", "billing"} {
		open[k] = string(st.Modules[k])
	}
	httpx.Write(w, http.StatusOK, map[string]any{"user": map[string]any{"id": a.session}, "phone": a.Phone[len(a.Phone)-4:], "people": people, "requests": asks, "branches": branches,
		"modules": open, "readOnly": a.ended, "idleMinutes": int(idleTimeout.Minutes())})
	return nil
}
