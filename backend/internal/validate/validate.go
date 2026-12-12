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

var (
	phone      = regexp.MustCompile(`^(\+?91|0)?([6-9][0-9]{9})$`)
	phoneExtra = strings.NewReplacer(" ", "", "-", "")
)

// Phone is an Indian mobile number, kept as +919830012345.
func (f Fields) Phone(field string, s *string) {
	if f.Text(field, s, 20); f[field] != "" {
		return
	}
	m := phone.FindStringSubmatch(phoneExtra.Replace(*s))
	if m == nil {
		f.Add(field, "Enter a 10-digit mobile number.")
		return
	}
	*s = "+91" + m[2]
}

var gstin = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$`)

// GSTIN may be empty.
func (f Fields) GSTIN(field string, s *string) {
	*s = strings.ToUpper(strings.TrimSpace(*s))
	if *s != "" && !gstin.MatchString(*s) {
		f.Add(field, "Enter a valid 15-character GSTIN, or leave this blank.")
	}
}

// States of India, and union territories.
var States = []string{"Andaman and Nicobar Islands", "Andhra Pradesh", "Arunachal Pradesh", "Assam", "Bihar", "Chandigarh", "Chhattisgarh",
	"Dadra and Nagar Haveli and Daman and Diu", "Delhi", "Goa", "Gujarat", "Haryana", "Himachal Pradesh", "Jammu and Kashmir", "Jharkhand",
	"Karnataka", "Kerala", "Ladakh", "Lakshadweep", "Madhya Pradesh", "Maharashtra", "Manipur", "Meghalaya", "Mizoram", "Nagaland", "Odisha",
	"Puducherry", "Punjab", "Rajasthan", "Sikkim", "Tamil Nadu", "Telangana", "Tripura", "Uttar Pradesh", "Uttarakhand", "West Bengal"}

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
