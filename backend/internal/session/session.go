// Package session keeps sign-in sessions in Redis: one per user, with idle and absolute limits.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type State string

const (
	Active  State = "active"
	None    State = "none"
	Idle    State = "idle"
	Expired State = "expired"
	Evicted State = "evicted" // the same account signed in somewhere else
)

type Session struct {
	UserID  uuid.UUID
	Created time.Time
	Reauth  time.Time // zero if never
}

type Store struct {
	Redis          *redis.Client
	Realm          string // separates platform sessions from hospital ones
	Idle, Absolute time.Duration
	Now            func() time.Time
}

// Only the hash is stored: a leaked Redis dump can't be used to sign in.
func (s *Store) key(token string) (key, id string) {
	sum := sha256.Sum256([]byte(token))
	id = hex.EncodeToString(sum[:])
	return s.Realm + ":sess:" + id, id
}

func (s *Store) pointer(user string) string { return s.Realm + ":user:" + user }

// Kept a little past the limit, so the user is told why they were signed out.
func (s *Store) ttl() time.Duration { return s.Absolute + 10*time.Minute }

// Create ends the user's earlier session and reports whether there was one.
func (s *Store) Create(ctx context.Context, user uuid.UUID) (token string, evicted bool, err error) {
	token = rand.Text() + rand.Text()
	key, id := s.key(token)
	now := s.Now().UnixMilli()
	var previous *redis.StatusCmd
	_, err = s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key, "uid", user.String(), "created", now, "seen", now)
		p.PExpire(ctx, key, s.ttl())
		previous = p.SetArgs(ctx, s.pointer(user.String()), id, redis.SetArgs{TTL: s.ttl(), Get: true})
		return nil
	})
	if err != nil && !errors.Is(err, redis.Nil) {
		return "", false, fmt.Errorf("create session: %w", err)
	}
	if previous.Val() == "" {
		return token, false, nil
	}
	evicted, err = s.peek(ctx, previous.Val())
	return token, evicted, err
}

// peek says whether an older session was still usable when a new one replaced it.
func (s *Store) peek(ctx context.Context, id string) (bool, error) {
	v, err := s.Redis.HMGet(ctx, s.Realm+":sess:"+id, "created", "seen").Result()
	if err != nil {
		return false, fmt.Errorf("read old session: %w", err)
	}
	created, ok1 := v[0].(string)
	seen, ok2 := v[1].(string)
	if !ok1 || !ok2 {
		return false, nil
	}
	now := s.Now()
	return now.Sub(millis(created)) <= s.Absolute && now.Sub(millis(seen)) <= s.Idle, nil
}

// One script, so a sign-out can't slip between the check and the idle-timer update.
var touch = redis.NewScript(`
local v = redis.call('HMGET', KEYS[1], 'uid', 'created', 'seen', 'reauth')
if not v[1] then return {'none'} end
local pointer = ARGV[1] .. v[1]
local current = redis.call('GET', pointer)
if not current then redis.call('DEL', KEYS[1]) return {'none', v[1]} end
if current ~= ARGV[2] then return {'evicted', v[1]} end
local now, state = tonumber(ARGV[3]), 'active'
if now - tonumber(v[2]) > tonumber(ARGV[5]) then state = 'expired'
elseif now - tonumber(v[3]) > tonumber(ARGV[4]) then state = 'idle' end
if state ~= 'active' then redis.call('DEL', KEYS[1], pointer)
else redis.call('HSET', KEYS[1], 'seen', ARGV[3]) end
return {state, v[1], v[2], v[4] or ''}
`)

// Touch looks the session up and, if it is still good, restarts its idle timer.
func (s *Store) Touch(ctx context.Context, token string) (State, Session, error) {
	key, id := s.key(token)
	v, err := touch.Run(ctx, s.Redis, []string{key}, s.Realm+":user:", id, s.Now().UnixMilli(),
		s.Idle.Milliseconds(), s.Absolute.Milliseconds()).StringSlice()
	if err != nil {
		return None, Session{}, fmt.Errorf("read session: %w", err)
	}
	var out Session
	if len(v) > 1 {
		if out.UserID, err = uuid.Parse(v[1]); err != nil {
			return None, Session{}, fmt.Errorf("read session: %w", err)
		}
	}
	if len(v) > 3 {
		out.Created = millis(v[2])
		if v[3] != "" {
			out.Reauth = millis(v[3])
		}
	}
	return State(v[0]), out, nil
}

var markReauth = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then redis.call('HSET', KEYS[1], 'reauth', ARGV[1]) end
return 1`)

func (s *Store) MarkReauth(ctx context.Context, token string) error {
	key, _ := s.key(token)
	return markReauth.Run(ctx, s.Redis, []string{key}, s.Now().UnixMilli()).Err()
}

var end = redis.NewScript(`
redis.call('DEL', KEYS[1])
if redis.call('GET', KEYS[2]) == ARGV[1] then redis.call('DEL', KEYS[2]) end
return 1`)

// End signs out this session only.
func (s *Store) End(ctx context.Context, token string, user uuid.UUID) error {
	key, id := s.key(token)
	return end.Run(ctx, s.Redis, []string{key, s.pointer(user.String())}, id).Err()
}

// EndAll signs the user out wherever they are.
func (s *Store) EndAll(ctx context.Context, user uuid.UUID) error {
	return s.Redis.Del(ctx, s.pointer(user.String())).Err()
}

func millis(v string) time.Time {
	n, _ := strconv.ParseInt(v, 10, 64)
	return time.UnixMilli(n)
}
