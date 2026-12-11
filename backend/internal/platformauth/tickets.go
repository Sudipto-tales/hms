package platformauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// A ticket proves the password step was passed, before the code step.
const (
	ticketSignIn = "mfa"
	ticketSetup  = "mfa_setup"

	signInTTL = 5 * time.Minute
	setupTTL  = 15 * time.Minute
)

type ticket struct {
	UserID uuid.UUID
	Invite uuid.UUID // setup only
}

func ticketKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "platform:ticket:" + hex.EncodeToString(sum[:])
}

func (s *Service) newTicket(ctx context.Context, kind string, ttl time.Duration, t ticket) (string, error) {
	token := rand.Text() + rand.Text()
	_, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, ticketKey(token), "kind", kind, "uid", t.UserID.String(), "invite", t.Invite.String())
		p.Expire(ctx, ticketKey(token), ttl)
		return nil
	})
	return token, err
}

// Counts the try before the code is checked, so parallel guesses can't exceed 5.
var readTicket = redis.NewScript(`
local v = redis.call('HMGET', KEYS[1], 'kind', 'uid', 'invite')
if v[1] ~= ARGV[1] then return {} end
if redis.call('HINCRBY', KEYS[1], 'tries', ARGV[2]) > 5 then redis.call('DEL', KEYS[1]) return {} end
return {v[2], v[3]}`)

func (s *Service) readTicket(ctx context.Context, kind, token string, countTry bool) (ticket, error) {
	try := 0
	if countTry {
		try = 1
	}
	v, err := readTicket.Run(ctx, s.Redis, []string{ticketKey(token)}, kind, try).StringSlice()
	if err != nil {
		return ticket{}, err
	}
	if len(v) != 2 {
		return ticket{}, errTicket
	}
	user, err := uuid.Parse(v[0])
	if err != nil {
		return ticket{}, err
	}
	invite, err := uuid.Parse(v[1])
	return ticket{user, invite}, err
}

// claimTicket lets only one of several identical submits through.
func (s *Service) claimTicket(ctx context.Context, token string) error {
	n, err := s.Redis.Del(ctx, ticketKey(token)).Result()
	if err == nil && n != 1 {
		err = errTicket
	}
	return err
}
