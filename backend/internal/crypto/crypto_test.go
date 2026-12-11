package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func key(id string, fill byte) string {
	return id + ":" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func box(t *testing.T, spec string) *Box {
	t.Helper()
	b, err := New(spec)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSealOpen(t *testing.T) {
	old := box(t, key("k1", 1))
	sealed, id, err := old.Seal([]byte("secret"), "row1")
	if err != nil || id != "k1" || bytes.Contains(sealed, []byte("secret")) {
		t.Fatal(id, err)
	}
	again, _, _ := old.Seal([]byte("secret"), "row1")
	if bytes.Equal(sealed, again) {
		t.Fatal("same output twice")
	}

	rotated := box(t, key("k2", 2)+","+key("k1", 1))
	if got, err := rotated.Open(sealed, id, "row1"); err != nil || string(got) != "secret" {
		t.Fatal("old key after rotation:", err)
	}
	if _, id, _ := rotated.Seal([]byte("x"), "row1"); id != "k2" {
		t.Fatal("rotation must encrypt with the new key")
	}

	flipped := bytes.Clone(sealed)
	flipped[len(flipped)-1] ^= 1
	for name, err := range map[string]error{
		"wrong key":    open(box(t, key("k1", 9)), sealed, "k1", "row1"),
		"unknown key":  open(box(t, key("k3", 1)), sealed, "k1", "row1"),
		"other row":    open(old, sealed, "k1", "row2"),
		"changed":      open(old, flipped, "k1", "row1"),
		"cut short":    open(old, sealed[:20], "k1", "row1"),
		"only the key": open(old, sealed[:wrappedLen], "k1", "row1"),
	} {
		if err == nil {
			t.Errorf("%s: opened", name)
		}
	}
}

func open(b *Box, sealed []byte, id, owner string) error {
	_, err := b.Open(sealed, id, owner)
	return err
}

func TestBadKeys(t *testing.T) {
	for _, spec := range []string{"", "k1", "k1:", "k1:notbase64!", "k1:c2hvcnQ=", ":" + key("", 1)[1:], key("k1", 1) + "," + key("k1", 2)} {
		if _, err := New(spec); err == nil {
			t.Errorf("%q accepted", spec)
		}
	}
}
