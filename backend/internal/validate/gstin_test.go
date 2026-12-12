package validate

import "testing"

func TestGSTINChecks(t *testing.T) {
	// Published examples with a valid last character.
	for _, g := range []string{"27AAPFU0939F1ZV", "29AAGCB7383J1Z4"} {
		if p := GSTINChecks(g, "", ""); p != "" {
			t.Errorf("%s: %s", g, p)
		}
	}
	cases := map[string][3]string{
		"last character": {"27AAPFU0939F1ZW", "", ""},
		"PAN inside":     {"27AAPFU0939F1ZV", "AAPFU0940F", ""},
		"state":          {"27AAPFU0939F1ZV", "AAPFU0939F", "West Bengal"},
	}
	for name, c := range cases {
		if GSTINChecks(c[0], c[1], c[2]) == "" {
			t.Errorf("%s: not caught", name)
		}
	}
	if p := GSTINChecks("27AAPFU0939F1ZV", "AAPFU0939F", "Maharashtra"); p != "" {
		t.Error(p)
	}
	f := Fields{}
	for _, bad := range []string{"", "AAPFU0939", "aapfu09391", "12345ABCDE"} {
		s := bad
		if f.PAN("pan", &s); f["pan"] == "" {
			t.Errorf("%q accepted", bad)
		}
		delete(f, "pan")
	}
	s := " aapfu0939f "
	if f.PAN("pan", &s); f["pan"] != "" || s != "AAPFU0939F" {
		t.Error(f, s)
	}
}
