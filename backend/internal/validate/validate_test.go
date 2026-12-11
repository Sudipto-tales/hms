package validate

import (
	"strings"
	"testing"
)

func TestEmail(t *testing.T) {
	for in, ok := range map[string]bool{
		"a@b.in": true, " ravi@hms.com ": true, "ravi.k+x@mail.hms.co.in": true,
		"": false, "   ": false, "ravi": false, "ravi@": false, "@hms.com": false, "a@localhost": false,
		"Ravi <a@b.in>": false, "a@b.in, c@d.in": false, "a b@c.in": false, "a@b.in\r\nBcc: x@y.in": false,
		"a\x00@b.in": false, "a@-b.in": false, "a@b..in": false,
		strings.Repeat("a", 65) + "@b.in": false, "a@" + strings.Repeat("b", 260) + ".in": false,
	} {
		f, s := Fields{}, in
		f.Email("email", &s)
		if (len(f) == 0) != ok {
			t.Errorf("%q: %v", in, f)
		}
	}
}

func TestText(t *testing.T) {
	for in, ok := range map[string]bool{
		"Ravi": true, "  Ravi  ": true, "সুদীপ্ত": true, strings.Repeat("é", 10): true,
		"": false, " \t ": false, strings.Repeat("a", 11): false, "a\nb": false, "a\x00b": false, "a\u202eb": false,
	} {
		f, s := Fields{}, in
		f.Text("name", &s, 10)
		if (len(f) == 0) != ok {
			t.Errorf("%q: %v", in, f)
		}
		if ok && s != strings.TrimSpace(in) {
			t.Errorf("%q not trimmed: %q", in, s)
		}
	}
}

func TestOneOfAndSecret(t *testing.T) {
	f, good, bad := Fields{}, "owner", "root"
	f.OneOf("a", &good, "owner", "viewer")
	f.OneOf("b", &bad, "owner", "viewer")
	f.Secret("c", " x ", 3)
	f.Secret("d", "", 3)
	f.Secret("e", "1234", 3)
	if len(f) != 3 || f["b"] == "" || f["d"] == "" || f["e"] == "" {
		t.Fatal(f)
	}
}
