package reports

import (
	"testing"
	"time"
)

func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		period, today string
		fy            int
		want          [4]string
	}{
		{"month", "2026-12-18", 4, [4]string{"2026-12-01", "2026-12-18", "2026-11-01", "2026-11-18"}},
		{"month", "2027-03-31", 4, [4]string{"2027-03-01", "2027-03-31", "2027-02-01", "2027-02-28"}},
		{"month", "2027-01-05", 4, [4]string{"2027-01-01", "2027-01-05", "2026-12-01", "2026-12-05"}},
		{"last_month", "2027-01-05", 4, [4]string{"2026-12-01", "2026-12-31", "2026-11-01", "2026-11-30"}},
		{"quarter", "2027-02-10", 4, [4]string{"2027-01-01", "2027-02-10", "2026-10-01", "2026-11-10"}},
		{"quarter", "2026-12-18", 4, [4]string{"2026-10-01", "2026-12-18", "2026-07-01", "2026-09-18"}},
		{"year", "2027-02-10", 4, [4]string{"2026-04-01", "2027-02-10", "2025-04-01", "2026-02-10"}},
		{"year", "2028-02-29", 4, [4]string{"2027-04-01", "2028-02-29", "2026-04-01", "2027-02-28"}},
		{"year", "2026-12-18", 1, [4]string{"2026-01-01", "2026-12-18", "2025-01-01", "2025-12-18"}},
	} {
		day, _ := time.Parse(time.DateOnly, c.today)
		now, before := periods(c.period, day, c.fy)
		got := [4]string{now.From.Format(time.DateOnly), now.To.Format(time.DateOnly), before.From.Format(time.DateOnly), before.To.Format(time.DateOnly)}
		if got != c.want {
			t.Errorf("%s %s: got %v want %v", c.period, c.today, got, c.want)
		}
	}
}

func TestRupees(t *testing.T) {
	for n, want := range map[int64]string{0: "Rs. 0.00", 5: "Rs. 0.05", -118000: "-Rs. 1,180.00", 12345678900: "Rs. 12,34,56,789.00"} {
		if got := rupees(n); got != want {
			t.Errorf("%d: %s", n, got)
		}
	}
}
