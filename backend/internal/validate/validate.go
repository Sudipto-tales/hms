// Package validate holds the input checks shared by every request body (Doc 14 §2.1).
package validate

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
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

// Optional is Text that may be left empty.
func (f Fields) Optional(field string, s *string, limit int) {
	if *s = strings.TrimSpace(*s); *s != "" {
		f.Text(field, s, limit)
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

var username = regexp.MustCompile(`^[a-z0-9._-]{3,40}$`)

// Username is a sign-in name: 3–40 of a–z 0–9 . _ -, kept in lower case. It never holds an @.
func (f Fields) Username(field string, s *string) {
	f.Text(field, s, 40)
	if _, bad := f[field]; bad {
		return
	}
	*s = strings.ToLower(*s)
	if !username.MatchString(*s) {
		f.Add(field, "Use 3–40 letters, digits, dots, dashes or underscores.")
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

// StateCodes are the GST state codes; a GSTIN starts with one.
var StateCodes = map[string]string{
	"Jammu and Kashmir": "01", "Himachal Pradesh": "02", "Punjab": "03", "Chandigarh": "04", "Uttarakhand": "05",
	"Haryana": "06", "Delhi": "07", "Rajasthan": "08", "Uttar Pradesh": "09", "Bihar": "10", "Sikkim": "11",
	"Arunachal Pradesh": "12", "Nagaland": "13", "Manipur": "14", "Mizoram": "15", "Tripura": "16", "Meghalaya": "17",
	"Assam": "18", "West Bengal": "19", "Jharkhand": "20", "Odisha": "21", "Chhattisgarh": "22", "Madhya Pradesh": "23",
	"Gujarat": "24", "Dadra and Nagar Haveli and Daman and Diu": "26", "Maharashtra": "27", "Karnataka": "29",
	"Goa": "30", "Lakshadweep": "31", "Kerala": "32", "Tamil Nadu": "33", "Puducherry": "34",
	"Andaman and Nicobar Islands": "35", "Telangana": "36", "Andhra Pradesh": "37", "Ladakh": "38",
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

// Paise requires an amount above zero and at most limit, in paise (never a float).
func (f Fields) Paise(field string, n int64, limit int64) {
	switch {
	case n <= 0:
		f.Add(field, "Enter an amount above zero.")
	case n > limit:
		f.Add(field, fmt.Sprintf("Enter at most ₹%d.", limit/100))
	}
}

// Date reads a YYYY-MM-DD day in loc that must lie between from and to, both days included.
func (f Fields) Date(field, s string, loc *time.Location, from, to time.Time) time.Time {
	d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(s), loc)
	switch {
	case err != nil:
		f.Add(field, "Enter a date.")
	case d.Before(from) || d.After(to):
		f.Add(field, fmt.Sprintf("Choose a date from %s to %s.", from.Format("2 Jan 2006"), to.Format("2 Jan 2006")))
	}
	return d
}

var pan = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)

// PAN is required: 10 characters, AAAAA9999A.
func (f Fields) PAN(field string, s *string) {
	*s = strings.ToUpper(strings.TrimSpace(*s))
	if !pan.MatchString(*s) {
		f.Add(field, "Enter the 10-character PAN, like AAACS1234F.")
	}
}

const gstAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// GSTINChecks reports why a well-formed GSTIN can't be right: its last character, its state, or
// the PAN inside it. Empty: it can be.
func GSTINChecks(g, pan, state string) string {
	sum := 0
	for i, c := range g[:14] {
		v := strings.IndexRune(gstAlphabet, c) * (1 + i%2)
		sum += v/36 + v%36
	}
	switch {
	case gstAlphabet[(36-sum%36)%36] != g[14]:
		return "This GSTIN has a typing mistake: its last character doesn't match."
	case pan != "" && g[2:12] != pan:
		return "A GSTIN contains the PAN: characters 3–12 must be " + pan + "."
	case state != "" && StateCodes[state] != g[:2]:
		return "A GSTIN starts with the state's code: " + state + " is " + StateCodes[state] + "."
	}
	return ""
}
