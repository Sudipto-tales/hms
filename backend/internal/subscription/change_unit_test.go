package subscription

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"hms/internal/modules"
)

func TestProrate(t *testing.T) {
	for _, c := range []struct {
		name         string
		old, new     int64
		renews, now  string
		cycle        string
		days, period int
		taxable      int64
	}{
		{"yearly, 110 of 365 days", 6999000, 9999000, "2027-04-01 12:00", "2026-12-12 12:00", "yearly", 110, 365, 904110},
		{"monthly, 24 of 31 days", 699900, 999900, "2027-01-05 12:00", "2026-12-12 12:00", "monthly", 24, 31, 232258},
		{"late in the evening is still the same day", 6999000, 9999000, "2027-04-01 12:00", "2026-12-12 23:59", "yearly", 110, 365, 904110},
		{"last day", 6999000, 9999000, "2026-12-13 12:00", "2026-12-12 12:00", "yearly", 1, 365, 8219},
		{"leap year", 100000, 466000, "2028-03-01 12:00", "2027-03-01 12:00", "yearly", 366, 366, 366000},
		{"cheaper: nothing", 9999000, 6999000, "2027-04-01 12:00", "2026-12-12 12:00", "yearly", 110, 365, 0},
		{"passed: nothing", 6999000, 9999000, "2026-12-01 12:00", "2026-12-12 12:00", "yearly", 0, 365, 0},
	} {
		days, period, taxable := prorate(c.old, c.new, at(c.renews), at(c.now), c.cycle)
		if days != c.days || period != c.period || taxable != c.taxable {
			t.Errorf("%s: %d of %d days, %d paise; want %d of %d, %d", c.name, days, period, taxable, c.days, c.period, c.taxable)
		}
	}
}

func TestChangeKind(t *testing.T) {
	std, pro := uuid.New(), uuid.New()
	p := func(n int64) *int64 { return &n }
	now := at("2026-12-12 12:00")
	base := changeIn{status: Active, started: at("2026-04-01 12:00"), renews: at("2027-04-01 12:00"), now: now,
		fromVersion: std, fromCycle: "yearly", fromPrice: p(6999000), toVersion: pro, toCycle: "yearly", toPrice: p(9999000), toPriceSameCycle: p(9999000)}
	for _, c := range []struct {
		name string
		edit func(c *changeIn)
		want string
		err  error
	}{
		{"dearer, same cycle: upgrade", func(*changeIn) {}, ChangeUpgrade, nil},
		{"cheaper: at renewal", func(c *changeIn) { c.toPrice, c.toPriceSameCycle = p(100), p(100) }, ChangeRenewal, nil},
		{"equal price: at renewal", func(c *changeIn) { c.toPrice, c.toPriceSameCycle = p(6999000), p(6999000) }, ChangeRenewal, nil},
		{"dearer but a cycle switch: at renewal", func(c *changeIn) { c.toCycle, c.toPrice = "monthly", p(999900) }, ChangeRenewal, nil},
		{"cycle only: at renewal", func(c *changeIn) { c.toVersion, c.toCycle = std, "monthly" }, ChangeRenewal, nil},
		{"same plan and cycle", func(c *changeIn) { c.toVersion = std }, "", modules.ErrSamePlan},
		{"trial: at once", func(c *changeIn) { c.status = Trial }, ChangeNow, nil},
		{"just started, nothing paid: at once", func(c *changeIn) { c.started, c.renews = now, now }, ChangeNow, nil},
		{"to a custom price: at once", func(c *changeIn) { c.toPrice, c.toPriceSameCycle = nil, nil }, ChangeNow, nil},
		{"from a custom price: at once", func(c *changeIn) { c.fromPrice = nil; c.status = Expired }, ChangeNow, nil},
		{"renewal invoice out", func(c *changeIn) { c.status = Due }, "", errChangeWait},
		{"grace", func(c *changeIn) { c.status = Grace }, "", errChangeWait},
		{"expired", func(c *changeIn) { c.status = Expired }, "", errChangeWait},
		{"archived", func(c *changeIn) { c.status = Archived }, "", errChangeWait},
		{"active but the date passed", func(c *changeIn) { c.renews = at("2026-12-01 12:00") }, "", errChangeWait},
		{"upgrade worth nothing: at once", func(c *changeIn) { c.toPrice, c.toPriceSameCycle = p(6999001), p(6999001) }, ChangeNow, nil},
	} {
		in := base
		c.edit(&in)
		got, err := changeKind(in)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %q %v, want %q %v", c.name, got, err, c.want, c.err)
		}
	}
}

func TestOverLimit(t *testing.T) {
	two := int32(2)
	l := modules.Limits{Branches: &two, Users: &two}
	if overLimit(l, usage{2, 2}) != "" || overLimit(modules.Limits{}, usage{99, 99}) != "" {
		t.Error("fits, but refused")
	}
	if overLimit(l, usage{logins: 3}) == "" || overLimit(l, usage{branches: 3}) == "" {
		t.Error("over the limit, but allowed")
	}
}
