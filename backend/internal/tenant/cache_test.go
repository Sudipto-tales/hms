package tenant

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"hms/internal/testenv"
)

// A page load that read the database just before a hospital was switched off must not cache the old
// answer after it.
func TestOldReadCantUndoAChange(t *testing.T) {
	ctx := context.Background()
	cfg, deps := testenv.Open(t)
	s, err := Open(cfg, deps, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := Tenant{ID: uuid.New(), Slug: "t" + uuid.NewString()[:8], Name: "Old", Status: "setup", Category: "hospital"}
	key, changes := cacheKeys(h.Slug)
	cached := func() bool {
		n, err := deps.Redis.Exists(ctx, key).Result()
		if err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	if err := s.remember(ctx, h, ""); err != nil || !cached() {
		t.Fatal("not cached at all:", err)
	}
	if err := s.forget(ctx, h.Slug); err != nil || cached() {
		t.Fatal("still cached:", err)
	}
	if err := s.remember(ctx, h, ""); err != nil || cached() { // the slow reader, with the version from before
		t.Fatal("the old answer came back:", err)
	}
	now := deps.Redis.Get(ctx, changes).Val()
	if err := s.remember(ctx, h, now); err != nil || !cached() {
		t.Fatal("never caches again:", err)
	}
	if ttl := deps.Redis.PTTL(ctx, key).Val(); ttl <= 0 || ttl > cacheFor {
		t.Fatal("ttl", ttl)
	}
}

func TestOpenNeedsTheConsoleAddress(t *testing.T) {
	cfg, deps := testenv.Open(t)
	for _, url := range []string{"", "hms.com", "https://hms.com", "admin.hms.com"} {
		cfg.ConsoleURL = url
		if _, err := Open(cfg, deps, nil); err == nil {
			t.Errorf("%q accepted", url)
		}
	}
}
