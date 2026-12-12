package subscription

import (
	"testing"
	"time"
)

func TestTax(t *testing.T) {
	for _, c := range []struct {
		name                              string
		taxable                           int64
		same                              bool
		cgst, sgst, igst, roundOff, total int64
	}{
		{"Hospital Pro yearly, same state", 9999000, true, 899910, 899910, 0, -20, 11798800},
		{"Hospital Pro yearly, other state", 9999000, false, 0, 0, 1799820, -20, 11798800},
		{"Standard monthly", 699900, true, 62991, 62991, 0, 18, 825900},
		{"half a paisa rounds up", 50, true, 5, 5, 0, 40, 100},
		{"a rupee exactly", 10000, false, 0, 0, 1800, 0, 11800},
		{"tax to the paisa", 4237, false, 0, 0, 763, 0, 5000},
		{"50 paise rounds up", 2500, false, 0, 0, 450, 50, 3000},
	} {
		got := taxOf(c.taxable, c.same)
		want := Tax{c.taxable, c.cgst, c.sgst, c.igst, c.roundOff, c.total}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, want)
		}
		if got.Total%100 != 0 || got.Total != got.Taxable+got.CGST+got.SGST+got.IGST+got.RoundOff || got.RoundOff < -50 || got.RoundOff > 50 {
			t.Errorf("%s: doesn't add up: %+v", c.name, got)
		}
	}
}

func TestWords(t *testing.T) {
	for paise, want := range map[int64]string{
		11798800:    "Rupees One Lakh Seventeen Thousand Nine Hundred Eighty Eight Only",
		100:         "Rupees One Only",
		0:           "Rupees Zero Only",
		1200000000:  "Rupees One Crore Twenty Lakh Only",
		10101000:    "Rupees One Lakh One Thousand Ten Only",
		99999999900: "Rupees Ninety Nine Crore Ninety Nine Lakh Ninety Nine Thousand Nine Hundred Ninety Nine Only",
	} {
		if got := inWords(paise); got != want {
			t.Errorf("%d: got %q, want %q", paise, got, want)
		}
	}
}

func TestRupees(t *testing.T) {
	for paise, want := range map[int64]string{11798800: "Rs. 1,17,988.00", 5: "Rs. 0.05", -20: "-Rs. 0.20", 123456789012: "Rs. 1,23,45,67,890.12", 99900: "Rs. 999.00"} {
		if got := rupees(paise); got != want {
			t.Errorf("%d: got %q, want %q", paise, got, want)
		}
	}
}

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, india)
	if err != nil {
		panic(err)
	}
	return t
}

func TestFinancialYear(t *testing.T) {
	for when, want := range map[string]string{"2026-03-31 23:59": "25-26", "2026-04-01 00:00": "26-27", "2027-01-15 12:00": "26-27", "2099-12-31 10:00": "99-00"} {
		if got := fyOf(at(when)); got != want {
			t.Errorf("%s: got %s, want %s", when, got, want)
		}
	}
	// 31 March 20:00 UTC is already 1 April in India.
	if got := fyOf(time.Date(2026, 3, 31, 20, 0, 0, 0, time.UTC)); got != "26-27" {
		t.Errorf("got %s", got)
	}
	if got := number("HMS", "26-27", 42); got != "HMS/26-27/00042" {
		t.Errorf("got %s", got)
	}
}

func TestPlaceOfSupply(t *testing.T) {
	for _, c := range []struct{ gstin, state, code, name string }{
		{"", "West Bengal", "19", "West Bengal"},
		{"29ABCDE1234F1Z5", "West Bengal", "29", "Karnataka"}, // the GSTIN says where it is registered
		{"", "", "", ""},
		{"", "Atlantis", "", "Atlantis"},
	} {
		code, name := placeOf(c.gstin, c.state)
		if code != c.code || (c.code != "" && name != c.name) {
			t.Errorf("%+v: got %s %s", c, code, name)
		}
	}
	if len(stateCodes) != 36 {
		t.Errorf("%d states and territories, want 36", len(stateCodes))
	}
}

// Every state change the clock makes. Payments (08b) and the console's switch are tested through the API.
func TestStates(t *testing.T) {
	renews := at("2027-01-10 00:00")
	for _, c := range []struct {
		status, now string
		phase       string
		ended       bool
		invoice     bool
		remind      string
	}{
		{Trial, "2026-12-01 10:00", Trial, false, false, ""},
		{Trial, "2026-12-26 00:00", Trial, false, true, "d15"}, // 15 days ahead: invoice and first reminder
		{Active, "2026-12-25 23:59", Active, false, false, ""},
		{Active, "2026-12-26 00:00", Active, false, true, "d15"},
		{Due, "2026-12-30 09:00", Due, false, false, "d15"},
		{Due, "2027-01-03 09:00", Due, false, false, "d7"},
		{Due, "2027-01-07 09:00", Due, false, false, "d3"},
		{Due, "2027-01-08 09:00", Due, false, false, "d3"}, // 2 days left: the 3-day one, if it was missed
		{Due, "2027-01-09 09:00", Due, false, false, "d1"},
		{Due, "2027-01-10 00:00", Grace, false, false, ""},
		{Trial, "2027-01-10 00:00", Grace, false, true, ""}, // never invoiced: still invoiced, and in grace
		{Grace, "2027-01-16 23:59", Grace, false, false, ""},
		{Grace, "2027-01-17 00:00", Expired, true, false, ""},
		{Due, "2027-02-01 00:00", Expired, true, false, ""},     // the daily run was down: the clock still closes it
		{Expired, "2027-01-11 00:00", Expired, true, false, ""}, // switched off by hand
		{Expired, "2030-01-01 00:00", Expired, true, false, ""},
		{Archived, "2030-01-01 00:00", Archived, true, false, ""},
		{Active, "2027-01-09 23:00", Active, false, true, "d1"},
	} {
		now := at(c.now)
		if got := phase(c.status, renews, now); got != c.phase {
			t.Errorf("%s at %s: phase %s, want %s", c.status, c.now, got, c.phase)
		}
		if got := ended(c.status, renews, now); got != c.ended {
			t.Errorf("%s at %s: ended %v", c.status, c.now, got)
		}
		if got := invoiceDue(c.status, renews, now); got != c.invoice {
			t.Errorf("%s at %s: invoice %v", c.status, c.now, got)
		}
		if got := reminder(c.status, renews, now); got != c.remind {
			t.Errorf("%s at %s: reminder %q, want %q", c.status, c.now, got, c.remind)
		}
	}
}

func TestPeriods(t *testing.T) {
	start, end := periodOf(at("2027-01-10 00:00"), "yearly")
	if start != at("2027-01-10 00:00") || end != at("2028-01-09 00:00") {
		t.Errorf("yearly: %v to %v", start, end)
	}
	start, end = periodOf(at("2027-01-31 15:30"), "monthly")
	if start != at("2027-01-31 00:00") || end != at("2027-03-02 00:00") {
		t.Errorf("monthly from the 31st: %v to %v", start, end)
	}
	if got := daysLeft(at("2027-01-10 00:00"), at("2027-01-09 23:59")); got != 1 {
		t.Errorf("days left: %d", got)
	}
	if got := daysLeft(at("2027-01-10 00:00"), at("2027-01-12 08:00")); got != -2 {
		t.Errorf("days left after: %d", got)
	}
}
