package password

import (
	"context"
	"strings"
	"testing"
)

func TestHashVerify(t *testing.T) {
	ctx := context.Background()
	h, err := Hash(ctx, "correct horse battery")
	if err != nil || !strings.HasPrefix(h, "$argon2id$") || strings.Contains(h, "horse") {
		t.Fatal(h, err)
	}
	for pw, want := range map[string]bool{"correct horse battery": true, "Correct horse battery": false, "": false} {
		if ok, err := Verify(ctx, pw, h); err != nil || ok != want {
			t.Errorf("%q: %v %v", pw, ok, err)
		}
	}
	if ok, err := Verify(ctx, "anything", ""); ok || err != nil {
		t.Error("an account without a password must never match", ok, err)
	}
	for _, bad := range []string{"plain", "$argon2id$v=19$m=x$a$b", "$2a$10$abc$d$e"} {
		if ok, err := Verify(ctx, "x", bad); ok || err == nil {
			t.Errorf("hash %q accepted", bad)
		}
	}
}

func TestProblem(t *testing.T) {
	for pw, ok := range map[string]bool{
		"blue-Kettle-42-moon": true, "পাসওয়ার্ড খুব ভালো": true,
		"short": false, "": false, "elevenchars": false, "aaaaaaaaaaaa": false, "121212121212": false,
		"Password1234": false, "ravi.kumar-2026!": false, strings.Repeat("abcdefgh", 17): false, "bad\xffutf8-bytes": false,
	} {
		if got := Problem(pw, "Ravi", "ravi.kumar@hms.com"); (got == "") != ok {
			t.Errorf("%q: %q", pw, got)
		}
	}
}
