package patients

import (
	"slices"
	"testing"
)

func TestSearchWords(t *testing.T) {
	for q, want := range map[string][]string{
		"":                  {},
		"  Test  Patient ":  {"test", "patient"},
		"3210":              {"3210"},
		"98765 43210":       {"9876543210"},
		"+91 98765-43210":   {"9876543210"},
		"09876543210":       {"9876543210"},
		"321":               {"321"},
		"SUN-000001":        {"sun", "000001"},
		"rahul rahul":       {"rahul"},
		"a b c d e f g":     {},
		"ab cd ef gh ij kl": {"ab", "cd", "ef", "gh", "ij"},
		"t":                 {},
		"p-104":             {"104"},
		"50% off_now\\":     {"50", "off", "now"},
		"ரமேஷ் குமார்":      {"ரமேஷ்", "குமார்"},
		"राम-कुमार":         {"राम", "कुमार"},
	} {
		if got := searchWords(q); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
}

func TestTermsOf(t *testing.T) {
	got := termsOf("Ramesh  Kumar-Rao", "+919876543210", "SUN-000042")
	want := []string{"000042", "3210", "9876543210", "kumar", "ramesh", "rao", "sun-000042"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	// Every word typed is a prefix of some term.
	for _, q := range []string{"ram", "kumar rao", "3210", "98765 43210", "sun-0000", "000042"} {
		r := rangesOf(searchWords(q))
		lo, hi := r.lo, r.hi
		for i := range lo {
			if !slices.ContainsFunc(got, func(term string) bool { return term >= lo[i] && term < hi[i] }) {
				t.Errorf("%q: range %q matches no term", q, lo[i])
			}
		}
		for _, w := range searchWords(q) {
			if !slices.ContainsFunc(got, func(term string) bool { return len(term) >= len(w) && term[:len(w)] == w }) {
				t.Errorf("%q: %q matches no term", q, w)
			}
		}
	}
	if tamil := termsOf("ரமேஷ் குமார்", "+919876543210", "X-1"); !slices.Contains(tamil, "ரமேஷ்") {
		t.Fatal(tamil)
	}
}

func TestRanges(t *testing.T) {
	if r := rangesOf(nil); r.lo == nil || r.hi == nil || len(r.lo) != 0 {
		t.Fatal(r)
	}
	r := rangesOf([]string{"ram", "kumar", "rao"})
	if !slices.Equal(r.lo, []string{"kumar", "ram", "rao"}) || r.hi[0] != "kumar\U0010FFFF" {
		t.Fatal(r)
	}
}
