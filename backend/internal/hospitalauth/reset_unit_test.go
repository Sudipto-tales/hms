package hospitalauth

import (
	"testing"
	"time"
)

func TestBackoffDoubles(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 5 * time.Minute, 2: 10 * time.Minute, 3: 20 * time.Minute, 4: 40 * time.Minute, 5: 80 * time.Minute} {
		if got := nextWait(n); got != want {
			t.Errorf("request %d: %v, want %v", n, got, want)
		}
	}
	if nextWait(1000) <= 0 {
		t.Fatal("overflow")
	}
}

// The day turns at midnight in India, not in UTC.
func TestBackoffDayIsIndiaTime(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	base := dayOf(at("2026-12-11T18:00:00Z")) // 23:30 IST
	if !dayOf(at("2026-12-11T18:20:00Z")).Equal(base) {
		t.Error("23:50 IST is the same day")
	}
	if dayOf(at("2026-12-11T18:40:00Z")).Equal(base) {
		t.Error("00:10 IST is the next day")
	}
}

func TestLiveStatus(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Second), now.Add(time.Minute)
	cases := []struct {
		status string
		window *time.Time
		pend   time.Time
		want   string
	}{
		{"pending", nil, future, "pending"},
		{"pending", nil, past, "expired"},
		{"approved", &future, past, "approved"},
		{"approved", &past, future, "expired"},
		{"otp_sent", &past, future, "expired"},
		{"otp_ok", &past, future, "expired"},
		{"otp_ok", nil, future, "expired"},
		{"done", &past, past, "done"},
		{"rejected", nil, past, "rejected"},
	}
	for _, c := range cases {
		if got := liveStatus(c.status, c.pend, c.window, now); got != c.want {
			t.Errorf("%s: %s, want %s", c.status, got, c.want)
		}
	}
}
