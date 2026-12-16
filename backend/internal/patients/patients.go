// Package patients is the hospital's patient registry (step 13): one record per hospital,
// shared by all branches, found by name, phone or MRN.
package patients

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
)

var india = time.FixedZone("IST", 5*3600+1800)

var (
	errNoPatient = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't in your list."}
	errStale     = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone else changed this record. Reload it and try again."}
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Box  *crypto.Box // seals ID numbers other than Aadhaar
	Now  func() time.Time

	Files *files.Store
	Room  func(ctx context.Context, tx pgx.Tx, t tenant.Tenant, size int64) error // storage left (usage.Room)
	// Movers move other modules' records when an emergency record is merged.
	Movers []Mover
}

func Open(data *db.DB, gate access.Gate, box *crypto.Box) *Service {
	return &Service{DB: data, Gate: gate, Box: box, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("patients", s.Gate)
	read, create, update := access.Can("patient:read"), access.Can("patient:create"), access.Can("patient:update")
	in.Handle(http.MethodGet, "/patients", read, s.handleList)
	in.Handle(http.MethodGet, "/patients/counts", read, s.handleCounts)
	in.Handle(http.MethodGet, "/patients/duplicates", create, s.handleDuplicates)
	in.Handle(http.MethodGet, "/patients/by-card", read, s.handleByCard)
	in.Handle(http.MethodGet, "/patients/{id}/card", read, s.handleCard)
	in.Handle(http.MethodPost, "/patients", create, s.handleRegister)
	in.Handle(http.MethodGet, "/patients/{id}", read, s.handleGet)
	in.Handle(http.MethodPost, "/patients/{id}/merge", access.Can("patient:merge").Again(), s.handleMerge)
	in.Handle(http.MethodPut, "/patients/{id}", update, s.handleEdit)
	in.Handle(http.MethodGet, "/patients/{id}/files", read, s.handleFiles)
	in.Handle(http.MethodPost, "/patients/{id}/files", update, s.handleUpload)
	in.Handle(http.MethodGet, "/patients/{id}/files/{file}", read, s.handleFile)
	in.Handle(http.MethodDelete, "/patients/{id}/files/{file}", update, s.handleRemoveFile)
	in.Handle(http.MethodPost, "/patients/{id}/consents/{purpose}", update, s.handleConsent(true))
	in.Handle(http.MethodDelete, "/patients/{id}/consents/{purpose}", update, s.handleConsent(false))
}

// Summary is what other modules may know about a patient.
type Summary struct {
	ID        uuid.UUID  `json:"id"`
	MRN       string     `json:"mrn"`
	Name      string     `json:"name"`
	Sex       string     `json:"sex"`
	Age       *int       `json:"age"`
	Born      *time.Time `json:"-"` // for age-banded lab ranges
	Phone     string     `json:"-"` // for messages only; screens show the last 4 digits
	Allergies string     `json:"allergies"`
	Address   string     `json:"-"` // for bills only
	Marketing bool       `json:"-"`
	Temporary bool       `json:"temporary"` // emergency record not yet identified or completed
	Merged    bool       `json:"-"`         // now part of another record: nothing new goes here
}

// Get reads one patient inside the caller's tenant transaction.
func Get(ctx context.Context, tx pgx.Tx, id uuid.UUID, now time.Time) (Summary, error) {
	q := patientsdb.New(tx)
	p, err := q.Patient(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Summary{}, errNoPatient
	}
	if err != nil {
		return Summary{}, fmt.Errorf("patient: %w", err)
	}
	m, err := q.Marketing(ctx, id)
	if err != nil {
		return Summary{}, fmt.Errorf("marketing consent: %w", err)
	}
	return Summary{ID: p.ID, MRN: p.Mrn, Name: p.Name, Sex: p.Sex, Age: AgeOn(p.Dob, now), Born: p.Dob, Phone: p.Phone, Allergies: p.Allergies, Address: p.Address, Marketing: m, Temporary: p.Temporary, Merged: p.MergedInto != nil}, nil
}

// Many reads several patients at once, for lists such as the day's appointments. Marketing isn't read.
func Many(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, now time.Time) (map[uuid.UUID]Summary, error) {
	rows, err := patientsdb.New(tx).Many(ctx, append([]uuid.UUID{}, ids...))
	if err != nil {
		return nil, fmt.Errorf("patients: %w", err)
	}
	out := make(map[uuid.UUID]Summary, len(rows))
	for _, p := range rows {
		out[p.ID] = Summary{ID: p.ID, MRN: p.Mrn, Name: p.Name, Sex: p.Sex, Age: AgeOn(p.Dob, now), Born: p.Dob, Phone: p.Phone, Allergies: p.Allergies, Temporary: p.Temporary}
	}
	return out, nil
}

// ErrNoPatient is Get's answer for an id that isn't this hospital's patient.
var ErrNoPatient = errNoPatient

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *patientsdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, patientsdb.New(tx)) })
}

// record never puts patient details in the log: the target id says who, details say what changed.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "patient." + action,
		TargetType: "patient", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func idParam(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	return id, err == nil
}

func (s *Service) patient(ctx context.Context, q *patientsdb.Queries, r *http.Request, lock bool) (patientsdb.Patient, error) {
	id, ok := idParam(r)
	if !ok {
		return patientsdb.Patient{}, errNoPatient
	}
	get := q.Patient
	if lock {
		get = q.LockPatient
	}
	p, err := get(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, errNoPatient
	}
	if err != nil {
		return p, fmt.Errorf("patient: %w", err)
	}
	return p, nil
}

// MRNPrefix is the hospital's address up to the first dash, in capitals: sun-hospital → SUN.
func MRNPrefix(slug string) string {
	head, _, _ := strings.Cut(slug, "-")
	out := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToUpper(r)
		}
		return -1
	}, head)
	if len(out) > 8 {
		out = out[:8]
	}
	if out == "" {
		out = "MRN"
	}
	return out
}

func MRN(prefix string, n int64) string { return fmt.Sprintf("%s-%06d", prefix, n) }

// AgeOn is whole years on now's date in India; nil when the date of birth isn't known.
func AgeOn(dob *time.Time, now time.Time) *int {
	if dob == nil {
		return nil
	}
	t := now.In(india)
	age := t.Year() - dob.Year()
	if t.Month() < dob.Month() || t.Month() == dob.Month() && t.Day() < dob.Day() {
		age--
	}
	age = max(age, 0)
	return &age
}

func last4(phone string) string {
	if len(phone) < 4 {
		return phone
	}
	return phone[len(phone)-4:]
}

// minWord: a single letter would match most of the registry.
const minWord = 2

const (
	top = "\U0010FFFF"
	// dense: a prefix with more terms than this is faster found by walking recent patients.
	dense = 4000
)

type ranges struct{ lo, hi []string }

// rangesOf turns words into prefix ranges [w, w+top), longest word first: it is the most selective.
func rangesOf(words []string) ranges {
	words = slices.Clone(words)
	slices.SortStableFunc(words, func(a, b string) int { return len([]rune(b)) - len([]rune(a)) })
	r := ranges{lo: []string{}, hi: []string{}}
	for _, w := range words {
		r.lo, r.hi = append(r.lo, w), append(r.hi, w+top)
	}
	return r
}

// search finds patients whose terms start with every word, newest first.
func search(ctx context.Context, q *patientsdb.Queries, words []string, insured, noconsent bool, limit int32) ([]patientsdb.Patient, error) {
	if len(words) == 0 {
		return q.Recent(ctx, patientsdb.RecentParams{Insured: insured, Noconsent: noconsent, Lim: limit})
	}
	r := rangesOf(words)
	ids, err := q.Candidates(ctx, patientsdb.CandidatesParams{Lo: r.lo[0], Hi: r.hi[0], Lim: dense})
	if err != nil {
		return nil, fmt.Errorf("candidates: %w", err)
	}
	if len(ids) < dense {
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		rows, err := q.Among(ctx, patientsdb.AmongParams{Ids: slices.Compact(ids), Los: r.lo[1:], His: r.hi[1:], Insured: insured, Noconsent: noconsent, Lim: limit})
		out := make([]patientsdb.Patient, len(rows))
		for i, x := range rows {
			out[i] = patientsdb.Patient(x)
		}
		return out, err
	}
	return q.Walk(ctx, patientsdb.WalkParams{Los: r.lo, His: r.hi, Insured: insured, Noconsent: noconsent, Lim: limit})
}

// searchWords turns what was typed into prefixes of the stored terms (see migration 000033):
// a phone number becomes its 10 digits, anything else its words.
func searchWords(q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if digits := strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '+' {
			return -1
		}
		return r
	}, q); len(digits) >= 4 && strings.Trim(digits, "0123456789") == "" {
		switch {
		case len(digits) == 12 && strings.HasPrefix(digits, "91"):
			digits = digits[2:]
		case len(digits) == 11 && strings.HasPrefix(digits, "0"):
			digits = digits[1:]
		}
		return []string{digits}
	}
	out := []string{}
	for _, w := range wordsOf(q, 40) {
		if len([]rune(w)) < minWord {
			continue
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
		if len(out) == 5 {
			break
		}
	}
	return out
}

// wordsOf splits on spaces, punctuation and symbols. Marks stay: Indian scripts write vowels as marks.
func wordsOf(s string, limit int) []string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsControl(r)
	})
	for i, w := range words {
		if r := []rune(w); len(r) > limit {
			words[i] = string(r[:limit])
		}
	}
	return words
}

// termsOf is what a patient can be found by; searchWords must match their prefixes.
func termsOf(name, phone, mrn string) []string {
	out := wordsOf(name, 100)
	if len(phone) >= 10 {
		out = append(out, phone[len(phone)-10:], phone[len(phone)-4:])
	}
	out = append(out, strings.ToLower(mrn))
	if _, n, ok := strings.Cut(mrn, "-"); ok {
		out = append(out, n)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func saveTerms(ctx context.Context, q *patientsdb.Queries, p uuid.UUID, name, phone, mrn string) error {
	if err := q.DropTerms(ctx, p); err != nil {
		return fmt.Errorf("drop terms: %w", err)
	}
	if err := q.AddTerms(ctx, patientsdb.AddTermsParams{PatientID: p, Terms: termsOf(name, phone, mrn)}); err != nil {
		return fmt.Errorf("add terms: %w", err)
	}
	return nil
}

// homeBranch: the branch the browser works in, else the main one.
func homeBranch(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	p := hospitalauth.From(ctx)
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return uuid.Nil, err
	}
	i := slices.IndexFunc(bs, func(b tenant.Branch) bool {
		return b.Active && (p.Branch != nil && b.ID == *p.Branch || p.Branch == nil && b.Main)
	})
	if i < 0 || !p.CanAt("patient:create", &bs[i].ID) {
		return uuid.Nil, errNoBranch
	}
	return bs[i].ID, nil
}
