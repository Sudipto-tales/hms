package hospitalauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// The hospital's owner is one admin who answers for it and can't be removed (step 04d). Handing it on
// needs the owner's password again and a code sent to each of the two people (user's choice 2026-12-13).

const transferFor = 10 * time.Minute

var (
	errNotOwner   = &httpx.Error{Status: http.StatusForbidden, Code: "not_owner", Message: "Only the hospital's owner can hand ownership on."}
	errOwner      = &httpx.Error{Status: http.StatusConflict, Code: "owner", Message: "This is the hospital's owner. They must hand ownership to someone else first."}
	errNoTransfer = &httpx.Error{Status: http.StatusGone, Code: "transfer_gone", Message: "This transfer has ended. Start again."}
	errTransferTo = &httpx.Error{Status: http.StatusConflict, Code: "not_admin", Message: "Ownership can go only to another active admin."}
)

func (s *Service) transferKey(t tenant.Tenant) string {
	return tenant.SessionRealm(t.ID) + ":owner_transfer"
}

func sealTransfer(t tenant.Tenant, who, code string) string {
	sum := sha256.Sum256([]byte(t.ID.String() + ":" + who + ":" + code))
	return hex.EncodeToString(sum[:])
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n), nil
}

type transferBody struct {
	To string `json:"to"`

	to uuid.UUID
}

func (b *transferBody) Validate(f validate.Fields) {
	id, err := uuid.Parse(b.To)
	if err != nil {
		f.Add("to", "Choose an admin.")
	}
	b.to = id
}

// handleStartTransfer sends a code to the owner and one to the admin taking over.
func (s *Service) handleStartTransfer(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b transferBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.User.Owner {
		return errNotOwner
	}
	if b.to == p.User.ID {
		return httpx.Invalid(validate.Fields{"to": "Choose someone else."})
	}
	if err := s.limit(ctx, t, "owner_transfer", c, 10); err != nil {
		return err
	}
	var to hospitaldb.User
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		to, err = q.UserByID(ctx, hospitaldb.UserByIDParams{TenantID: t.ID, ID: b.to})
		if errors.Is(err, pgx.ErrNoRows) {
			return errTransferTo
		}
		if err != nil {
			return err
		}
		admin, err := s.isAdmin(ctx, q, t, to.ID)
		if err != nil {
			return err
		}
		if !admin || to.Status != "active" || !to.Employed {
			return errTransferTo
		}
		return audit.Tenant(ctx, tx, t.ID, s.change(p, "owner.transfer_started", to.ID, c, nil))
	})
	if err != nil {
		return err
	}
	mine, err := newCode()
	if err != nil {
		return err
	}
	theirs, err := newCode()
	if err != nil {
		return err
	}
	until := s.Now().Add(transferFor)
	key := s.transferKey(t)
	if _, err := s.Redis.TxPipelined(ctx, func(pl redis.Pipeliner) error {
		pl.Del(ctx, key)
		pl.HSet(ctx, key, "from", p.User.ID.String(), "to", to.ID.String(), "from_code", sealTransfer(t, "from", mine),
			"to_code", sealTransfer(t, "to", theirs), "until", until.UnixMilli())
		pl.Expire(ctx, key, transferFor)
		return nil
	}); err != nil {
		return err
	}
	text := func(u hospitaldb.User, code, role string) string {
		return fmt.Sprintf("Hello %s,\n\nYour code to %s ownership of %s on HMS is %s. It works for 10 minutes.\n\nIf you didn't expect this, tell HMS support now.", u.Name, role, t.Name, code)
	}
	subject := "Ownership of " + t.Name + ": your code"
	if !s.sendOTP(ctx, t, p.User, mine, OwnerTemplate, subject, text(p.User, mine, "hand on")) ||
		!s.sendOTP(ctx, t, to, theirs, OwnerTemplate, subject, text(to, theirs, "take over")) {
		s.Redis.Del(ctx, key)
		return &httpx.Error{Status: http.StatusConflict, Code: "no_channel", Message: "A code couldn't be sent to both of you. Each needs an email, or the hospital an SMS or WhatsApp channel."}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"to": to.Name, "until": until})
	return nil
}

type confirmBody struct {
	Mine   string `json:"mine"`   // the code the owner got
	Theirs string `json:"theirs"` // the code the new owner got
}

func (b *confirmBody) Validate(f validate.Fields) {
	checkCode(f, &b.Mine)
	if f["code"] != "" {
		f.Add("mine", f["code"])
		delete(f, "code")
	}
	checkCode(f, &b.Theirs)
	if f["code"] != "" {
		f.Add("theirs", f["code"])
		delete(f, "code")
	}
}

// handleConfirmTransfer moves ownership once both codes are right. Five wrong tries end it.
func (s *Service) handleConfirmTransfer(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b confirmBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.User.Owner {
		return errNotOwner
	}
	key := s.transferKey(t)
	m, err := s.Redis.HGetAll(ctx, key).Result()
	if err != nil {
		return err
	}
	until, _ := strconv.ParseInt(m["until"], 10, 64)
	if len(m) == 0 || m["from"] != p.User.ID.String() || !s.Now().Before(time.UnixMilli(until)) {
		return errNoTransfer
	}
	tries, err := s.Redis.HIncrBy(ctx, key, "tries", 1).Result()
	if err != nil {
		return err
	}
	ok := subtle.ConstantTimeCompare([]byte(m["from_code"]), []byte(sealTransfer(t, "from", b.Mine))) == 1
	ok = subtle.ConstantTimeCompare([]byte(m["to_code"]), []byte(sealTransfer(t, "to", b.Theirs))) == 1 && ok
	if !ok {
		if tries >= otpTries {
			s.Redis.Del(ctx, key)
			return &httpx.Error{Status: http.StatusGone, Code: "transfer_failed", Message: "Too many wrong codes. Start again."}
		}
		return errCode
	}
	s.Redis.Del(ctx, key)
	to, err := uuid.Parse(m["to"])
	if err != nil {
		return err
	}
	var newOwner hospitaldb.User
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		if err := q.LockOwner(ctx, t.ID); err != nil {
			return err
		}
		admin, err := s.isAdmin(ctx, q, t, to)
		if err != nil {
			return err
		}
		if !admin {
			return errTransferTo
		}
		if err := q.DropOwner(ctx, hospitaldb.DropOwnerParams{TenantID: t.ID, ID: p.User.ID}); err != nil {
			return err
		}
		n, err := q.MakeOwner(ctx, hospitaldb.MakeOwnerParams{TenantID: t.ID, ID: to})
		if err != nil || n != 1 {
			return cmp(err, errTransferTo)
		}
		if newOwner, err = q.UserByID(ctx, hospitaldb.UserByIDParams{TenantID: t.ID, ID: to}); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.change(p, "owner.transferred", to, c, map[string]string{"from": p.User.ID.String()}))
	})
	if err != nil {
		return err
	}
	if err := s.console(ctx, func(tx pgx.Tx, _ *hospitaldb.Queries) error {
		return audit.Platform(ctx, tx, audit.Event{At: s.Now(), Action: "platform.tenant.owner_transferred", TargetType: "tenant", TargetID: t.ID.String(),
			Details: map[string]string{"slug": t.Slug, "from": p.User.ID.String(), "to": to.String()}})
	}); err != nil {
		return err
	}
	for _, u := range []hospitaldb.User{p.User, newOwner} {
		s.alert(u.Email, "Ownership of "+t.Name+" changed", fmt.Sprintf("Hello %s,\n\n%s is now the owner of %s on HMS (from %s), since %s.\n\nIf you didn't expect this, tell HMS support now.",
			u.Name, newOwner.Name, t.Name, p.User.Name, clock(s.Now())))
	}
	httpx.Write(w, http.StatusOK, map[string]any{"owner": newOwner.Name})
	return nil
}

func (s *Service) handleCancelTransfer(w http.ResponseWriter, r *http.Request) error {
	t, p := tenant.From(r.Context()), From(r.Context())
	if !p.User.Owner {
		return errNotOwner
	}
	if err := s.Redis.Del(r.Context(), s.transferKey(t)).Err(); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ownerName is who owns the hospital, for the Account page.
func (s *Service) ownerName(ctx context.Context, t tenant.Tenant) (string, error) {
	var name string
	err := s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		o, err := q.Owner(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		name = o.Name
		return err
	})
	return name, err
}
