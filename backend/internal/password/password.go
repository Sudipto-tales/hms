// Package password hashes passwords with Argon2id and refuses weak ones.
package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinLength = 12
	MaxLength = 128 // bytes

	time, memory, threads = 2, 19 * 1024, 1 // OWASP minimum for Argon2id
)

// Each hash takes 19 MB: the cap keeps a flood of sign-ins from using up the server's memory.
var slots = make(chan struct{}, 8)

func derive(ctx context.Context, pw string, salt []byte, t, m uint32, p uint8) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(pw), salt, t, m, p, 32), nil
}

func Hash(ctx context.Context, pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := derive(ctx, pw, salt, time, memory, threads)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memory, time, threads,
		e.EncodeToString(salt), e.EncodeToString(key)), nil
}

var decoy = sync.OnceValue(func() string {
	h, err := Hash(context.Background(), rand.Text())
	if err != nil {
		panic(err)
	}
	return h
})

// Verify takes the same time when hash is empty, so timing doesn't reveal which accounts exist.
func Verify(ctx context.Context, pw, hash string) (bool, error) {
	real := hash != ""
	if !real {
		hash = decoy()
	}
	parts := strings.Split(hash, "$")
	var v int
	var m, t uint32
	var p uint8
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, fmt.Errorf("unknown password hash format")
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, fmt.Errorf("unknown argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, fmt.Errorf("password hash settings: %w", err)
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != 32 {
		return false, fmt.Errorf("password hash encoding")
	}
	got, err := derive(ctx, pw, salt, t, m, p)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1 && real, nil
}

// Common passwords of 12+ characters, lowercase, one per line, from the MIT-licensed SecLists.
//
//go:embed common.txt
var commonList string

var common = sync.OnceValue(func() map[string]struct{} {
	m := map[string]struct{}{}
	for line := range strings.Lines(commonList) {
		m[strings.TrimRight(line, "\n")] = struct{}{}
	}
	return m
})

// Problem explains why pw is too weak, or returns "". about holds the person's name and email.
func Problem(pw string, about ...string) string {
	lower := strings.ToLower(pw)
	if !utf8.ValidString(pw) || len(pw) > MaxLength {
		return fmt.Sprintf("Use at most %d characters.", MaxLength)
	}
	if utf8.RuneCountInString(pw) < MinLength {
		return fmt.Sprintf("Use at least %d characters.", MinLength)
	}
	seen := map[rune]bool{}
	for _, r := range lower {
		seen[r] = true
	}
	if _, found := common()[lower]; found || len(seen) < 5 {
		return "This password is too easy to guess. Choose another."
	}
	for _, a := range about {
		name, _, _ := strings.Cut(strings.ToLower(a), "@")
		if len(name) >= 4 && strings.Contains(lower, name) {
			return "Don't use your name or email in the password."
		}
	}
	return ""
}
