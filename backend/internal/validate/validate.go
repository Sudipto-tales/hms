// Package validate holds the input checks shared by every request body (Doc 14 §2.1).
package validate

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Fields maps a JSON field name to what is wrong with it.
type Fields map[string]string

// Add keeps the first problem found for a field.
func (f Fields) Add(field, problem string) {
	if _, taken := f[field]; !taken {
		f[field] = problem
	}
}

// Text trims s and requires 1 to limit characters on a single line.
func (f Fields) Text(field string, s *string, limit int) {
	*s = strings.TrimSpace(*s)
	switch {
	case *s == "":
		f.Add(field, "This is required.")
	case utf8.RuneCountInString(*s) > limit:
		f.Add(field, fmt.Sprintf("Use at most %d characters.", limit))
	case hasControl(*s):
		f.Add(field, "Remove the line breaks or special characters.")
	}
}

// Note is optional text that may run over several lines.
func (f Fields) Note(field string, s *string, limit int) {
	*s = strings.TrimSpace(strings.ReplaceAll(*s, "\r\n", "\n"))
	switch {
	case utf8.RuneCountInString(*s) > limit:
		f.Add(field, fmt.Sprintf("Use at most %d characters.", limit))
	case hasControl(strings.ReplaceAll(*s, "\n", "")):
		f.Add(field, "Remove the special characters.")
	}
}

var emailDomain = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z]{2,}$`)

func (f Fields) Email(field string, s *string) {
	f.Text(field, s, 254)
	if _, bad := f[field]; bad {
		return
	}
	a, err := mail.ParseAddress(*s)
	if err != nil || a.Address != *s {
		f.Add(field, "Enter a valid email address.")
		return
	}
	local, domain, _ := strings.Cut(*s, "@")
	if len(local) > 64 || !emailDomain.MatchString(domain) {
		f.Add(field, "Enter a valid email address.")
	}
}

func (f Fields) OneOf(field string, s *string, allowed ...string) {
	f.Text(field, s, 100)
	if !slices.Contains(allowed, *s) {
		f.Add(field, "Choose one of the listed options.")
	}
}

// Secret is for passwords and tokens: never trimmed, so what was typed is what is checked.
func (f Fields) Secret(field, s string, limit int) {
	switch {
	case s == "":
		f.Add(field, "This is required.")
	case len(s) > limit:
		f.Add(field, "This is too long.")
	}
}

func hasControl(s string) bool {
	// Bidi and zero-width characters can disguise a name.
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}
