package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/testenv"
)

func newStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	_, deps := testenv.Open(t)
	now := time.Now()
	return &Store{Redis: deps.Redis, Realm: "t" + uuid.NewString(), Idle: 15 * time.Minute, Absolute: 12 * time.Hour,
		Now: func() time.Time { return now }}, &now
}

func create(t *testing.T, s *Store, u uuid.UUID) (string, bool) {
	t.Helper()
	token, evicted, err := s.Create(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return token, evicted
}

func expect(t *testing.T, s *Store, token string, want State) Session {
	t.Helper()
	got, sess, err := s.Touch(context.Background(), token)
	if err != nil || got != want {
		t.Fatalf("got %s %v, want %s", got, err, want)
	}
	return sess
}

func TestIdleTimeout(t *testing.T) {
	s, now := newStore(t)
	u := uuid.New()
	token, _ := create(t, s, u)
	for range 3 { // activity keeps it alive well past 15 minutes
		*now = now.Add(15 * time.Minute)
		if got := expect(t, s, token, Active); got.UserID != u {
			t.Fatal(got)
		}
	}
	*now = now.Add(15*time.Minute + time.Millisecond)
	expect(t, s, token, Idle)
	expect(t, s, token, None)
}

func TestAbsoluteTimeout(t *testing.T) {
	s, now := newStore(t)
	token, _ := create(t, s, uuid.New())
	for range 48 { // 12 hours of constant use
		*now = now.Add(15 * time.Minute)
		expect(t, s, token, Active)
	}
	*now = now.Add(time.Second)
	expect(t, s, token, Expired)
	expect(t, s, token, None)
}

func TestSecondSignInEvictsFirst(t *testing.T) {
	s, now := newStore(t)
	u := uuid.New()
	first, evicted := create(t, s, u)
	if evicted {
		t.Fatal("nothing to evict yet")
	}
	second, evicted := create(t, s, u)
	if !evicted {
		t.Fatal("first session should be evicted")
	}
	expect(t, s, first, Evicted)
	expect(t, s, first, Evicted)
	expect(t, s, second, Active)

	if err := s.End(context.Background(), first, u); err != nil {
		t.Fatal(err)
	}
	expect(t, s, second, Active)

	*now = now.Add(time.Hour)
	if _, evicted := create(t, s, u); evicted {
		t.Fatal("a session that had already timed out wasn't evicted")
	}
}

func TestEnd(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	u := uuid.New()
	a, _ := create(t, s, u)
	if err := s.End(ctx, a, u); err != nil {
		t.Fatal(err)
	}
	expect(t, s, a, None)
	b, _ := create(t, s, u)
	if err := s.EndAll(ctx, u); err != nil {
		t.Fatal(err)
	}
	expect(t, s, b, None)
	expect(t, s, "made-up", None)
}

func TestReauth(t *testing.T) {
	s, now := newStore(t)
	token, _ := create(t, s, uuid.New())
	if !expect(t, s, token, Active).Reauth.IsZero() {
		t.Fatal("not re-authed yet")
	}
	if err := s.MarkReauth(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if got := expect(t, s, token, Active).Reauth; got.UnixMilli() != now.UnixMilli() {
		t.Fatal(got)
	}
}

func TestTokenNotStored(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	token, _ := create(t, s, uuid.New())
	keys, err := s.Redis.Keys(ctx, s.Realm+"*").Result()
	if err != nil || len(keys) != 2 {
		t.Fatal(keys, err)
	}
	for _, k := range keys {
		if strings.Contains(k, token) {
			t.Fatal("token in Redis")
		}
	}
	if ttl := s.Redis.TTL(ctx, keys[0]).Val(); ttl <= 0 {
		t.Fatal("session never expires")
	}
}
