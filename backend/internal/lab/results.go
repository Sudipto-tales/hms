package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errStale      = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "These results were saved again meanwhile. Reload and check them."}
	errNotEntered = &httpx.Error{Status: http.StatusConflict, Code: "not_entered", Message: "Enter the results first."}
)

// Line is one reported value with the range it was judged against, copied into the result.
type Line struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Flag     string `json:"flag"` // "", L, H, LL, HH (critical), A (text not the normal answer)
	Ref      string `json:"ref"`  // the range as printed, such as 13–17
	Low      string `json:"low"`
	High     string `json:"high"`
	CritLow  string `json:"critLow"`
	CritHigh string `json:"critHigh"`
	Normal   string `json:"normal"`
}

// ageAt is the patient's age in days on a date, or nil without a date of birth.
func ageAt(born *time.Time, at time.Time) *float64 {
	if born == nil {
		return nil
	}
	d := at.Sub(*born).Hours() / 24
	return &d
}

// fits says whether a range is for this sex and age. A range with an age limit never fits an unknown age.
func fits(r Range, sex string, age *float64) bool {
	if r.Sex != "" && r.Sex != sex {
		return false
	}
	for i, a := range []string{r.AgeFrom, r.AgeTo} {
		if a == "" {
			continue
		}
		d, ok := ageDays(a)
		if !ok || age == nil || i == 0 && *age < d || i == 1 && *age >= d {
			return false
		}
	}
	return true
}

// template gives the report lines of a test for this patient, with the first range that fits.
func template(ps []Param, sex string, age *float64) []Line {
	out := make([]Line, len(ps))
	for i, p := range ps {
		l := Line{Name: p.Name, Unit: p.Unit, Kind: p.Kind, Normal: p.Normal, Ref: p.Normal}
		if p.Kind == "number" {
			if j := slices.IndexFunc(p.Ranges, func(r Range) bool { return fits(r, sex, age) }); j >= 0 {
				r := p.Ranges[j]
				l.Low, l.High, l.CritLow, l.CritHigh = r.Low, r.High, r.CritLow, r.CritHigh
				switch {
				case r.Low != "" && r.High != "":
					l.Ref = r.Low + "–" + r.High
				case r.Low != "":
					l.Ref = "≥ " + r.Low
				default:
					l.Ref = "≤ " + r.High
				}
			}
		}
		out[i] = l
	}
	return out
}

// judge flags a value against its line's range. Below or above the critical limits is LL or HH.
func judge(l *Line) {
	l.Flag = ""
	if l.Kind == "text" {
		if l.Normal != "" && !strings.EqualFold(strings.TrimSpace(l.Value), l.Normal) {
			l.Flag = "A"
		}
		return
	}
	v, ok := num(l.Value)
	if !ok {
		return
	}
	below := func(lim string) bool { n, ok := num(lim); return ok && v < n }
	above := func(lim string) bool { n, ok := num(lim); return ok && v > n }
	switch {
	case below(l.CritLow):
		l.Flag = "LL"
	case above(l.CritHigh):
		l.Flag = "HH"
	case below(l.Low):
		l.Flag = "L"
	case above(l.High):
		l.Flag = "H"
	}
}

func linesOf(raw []byte) ([]Line, error) {
	var ls []Line
	if err := json.Unmarshal(raw, &ls); err != nil {
		return nil, fmt.Errorf("result lines: %w", err)
	}
	return ls, nil
}

type resultBody struct {
	Version int      `json:"version"` // the newest version the person saw; 0 for none
	Values  []string `json:"values"`
	Remark  string   `json:"remark"`
	Reason  string   `json:"reason"` // corrections only
}

func (b *resultBody) Validate(f validate.Fields) {
	if b.Version < 0 || b.Version > 98 {
		f.Add("version", "Reload and try again.")
	}
	if len(b.Values) == 0 || len(b.Values) > maxParams {
		f.Add("values", "Enter every value.")
	}
	f.Note("remark", &b.Remark, 300)
	f.Note("reason", &b.Reason, 200)
}

// fill puts the values on the lines, checking each against its kind.
func fill(lines []Line, values []string) ([]Line, validate.Fields) {
	bad := validate.Fields{}
	if len(values) != len(lines) {
		bad.Add("values", "The test changed meanwhile. Reload and enter again.")
		return nil, bad
	}
	for i, raw := range values {
		v := strings.TrimSpace(raw)
		k := fmt.Sprintf("values.%d", i)
		switch {
		case v == "":
			bad.Add(k, "Enter a value.")
		case lines[i].Kind == "number" && !numberRE.MatchString(v):
			bad.Add(k, "Enter a number, such as 13.5.")
		case len([]rune(v)) > 60:
			bad.Add(k, "At most 60 characters.")
		}
		lines[i].Value = v
		judge(&lines[i])
	}
	return lines, bad
}

type versionOut struct {
	ID         uuid.UUID  `json:"id"`
	Version    int16      `json:"version"`
	Lines      []Line     `json:"lines"`
	Remark     string     `json:"remark"`
	Reason     string     `json:"reason"`
	Abnormal   bool       `json:"abnormal"`
	Critical   bool       `json:"critical"`
	EnteredBy  string     `json:"enteredBy"`
	EnteredAt  time.Time  `json:"enteredAt"`
	VerifiedBy string     `json:"verifiedBy"`
	VerifiedAt *time.Time `json:"verifiedAt"`
}

func versionsOf(ctx context.Context, tx pgx.Tx, rows []labdb.LabResult) ([]versionOut, error) {
	var uids []uuid.UUID
	for _, r := range rows {
		uids = append(uids, r.EnteredBy)
		if r.VerifiedBy != nil {
			uids = append(uids, *r.VerifiedBy)
		}
	}
	names, err := hospitalauth.NamesOf(ctx, tx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]versionOut, 0, len(rows))
	for _, r := range rows {
		ls, err := linesOf(r.Lines)
		if err != nil {
			return nil, err
		}
		v := versionOut{r.ID, r.Version, ls, r.Remark, r.Reason, r.Abnormal, r.Critical, names[r.EnteredBy], r.EnteredAt, "", r.VerifiedAt}
		if r.VerifiedBy != nil {
			v.VerifiedBy = names[*r.VerifiedBy]
		}
		out = append(out, v)
	}
	return out, nil
}

// entry is the lines to fill for an item: the test's report lines with this patient's ranges.
func entry(ctx context.Context, tx pgx.Tx, q *labdb.Queries, x labdb.LabOrderItem, o labdb.LabOrder, now time.Time) ([]Line, patients.Summary, error) {
	t, err := q.Test(ctx, x.TestID)
	if err != nil {
		return nil, patients.Summary{}, fmt.Errorf("test: %w", err)
	}
	ps, err := paramsOf(t.Parameters)
	if err != nil {
		return nil, patients.Summary{}, err
	}
	pt, err := patients.Get(ctx, tx, o.PatientID, now)
	if err != nil {
		return nil, pt, err
	}
	at := now
	if x.SampleID != nil {
		if sm, err := q.SamplesByID(ctx, []uuid.UUID{*x.SampleID}); err == nil && len(sm) == 1 {
			at = sm[0].CollectedAt
		}
	}
	return template(ps, pt.Sex, ageAt(pt.Born, at)), pt, nil
}

// handleResult: one test with its lines to fill and every saved version, newest first. Audited.
func (s *Service) handleResult(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	var out map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := s.readItem(ctx, q, r, "lab:read")
		if err != nil {
			return err
		}
		o, err := q.Order(ctx, x.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		lines, _, err := entry(ctx, tx, q, x, o, now)
		if err != nil {
			return err
		}
		rows, err := q.ResultsOf(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("results: %w", err)
		}
		vs, err := versionsOf(ctx, tx, rows)
		if err != nil {
			return err
		}
		items, err := view(ctx, tx, q, []labdb.LabOrderItem{x}, now)
		if err != nil {
			return err
		}
		out = map[string]any{"item": items[0], "lines": lines, "versions": vs,
			"canEnter": p.CanAt("lab:result", &x.BranchID), "canVerify": p.CanAt("lab:verify", &x.BranchID)}
		return s.record(ctx, tx, r, "lab.result_viewed", "lab_item", x.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// readItem reads a test the person may see at its branch, without locking it.
func (s *Service) readItem(ctx context.Context, q *labdb.Queries, r *http.Request, perm string) (labdb.LabOrderItem, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return labdb.LabOrderItem{}, errNoItem
	}
	x, err := q.Item(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &x.BranchID) {
		return x, errNoItem
	}
	if err != nil {
		return x, fmt.Errorf("item: %w", err)
	}
	return x, nil
}

// alert is a critical value to tell the ordering doctor about once the transaction is saved.
type alert struct {
	doctor  uuid.UUID
	contact hospitalauth.Contact
	data    map[string]string
}

// critical prepares the doctor's alert for the first critical line of a result, if the order names one of the hospital's doctors.
func critical(ctx context.Context, tx pgx.Tx, o labdb.LabOrder, x labdb.LabOrderItem, pt patients.Summary, lines []Line) (*alert, error) {
	if o.DoctorID == nil {
		return nil, nil
	}
	i := slices.IndexFunc(lines, func(l Line) bool { return l.Flag == "LL" || l.Flag == "HH" })
	if i < 0 {
		return nil, nil
	}
	c, err := hospitalauth.ContactOf(ctx, tx, *o.DoctorID)
	if err != nil {
		return nil, err
	}
	l := lines[i]
	return &alert{*o.DoctorID, c, map[string]string{"doctor": c.Name, "patient": pt.Name, "mrn": pt.MRN, "test": x.Name, "line": l.Name,
		"value": strings.TrimSpace(l.Value + " " + l.Unit), "flag": map[string]string{"LL": "critically low", "HH": "critically high"}[l.Flag],
		"order": o.Number, "hospital": tenant.From(ctx).Name}}, nil
}

func (s *Service) sendAlert(ctx context.Context, a *alert) {
	if a == nil {
		return
	}
	s.Bell.Ring(ctx, tenant.From(ctx).ID, []uuid.UUID{a.doctor}, personal.Notice{Kind: "lab_critical", Params: map[string]string{"order": a.data["order"]}, Link: "/lab"})
	if s.Messages == nil {
		return
	}
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: "alert", Template: "lab_critical", Phone: a.contact.Phone, Email: a.contact.Email, Data: a.data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.WarnContext(ctx, "critical lab alert not queued", "err", err)
	}
}

// handleEnter saves results as a new version for verification. A critical value alerts the
// ordering doctor at once (user's choice, 2026-12-14), before verification.
func (s *Service) handleEnter(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b resultBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var a *alert
	var saved labdb.LabResult
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:result")
		if err != nil {
			return err
		}
		if x.Status != "processing" && x.Status != "review" {
			return errMoved
		}
		o, err := q.Order(ctx, x.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		saved, a, err = s.saveResult(ctx, tx, q, x, o, b, now, false)
		if err != nil {
			return err
		}
		if x.Status == "processing" {
			if _, err := q.MoveItem(ctx, labdb.MoveItemParams{ID: x.ID, Status: "review", UpdatedAt: now}); err != nil {
				return fmt.Errorf("to review: %w", err)
			}
		}
		return s.record(ctx, tx, r, "lab.result_entered", "lab_item", x.ID, map[string]string{"version": strconv.Itoa(int(saved.Version)),
			"critical": strconv.FormatBool(saved.Critical)})
	})
	if err != nil {
		return err
	}
	s.sendAlert(ctx, a)
	httpx.Write(w, http.StatusOK, map[string]any{"version": saved.Version, "abnormal": saved.Abnormal, "critical": saved.Critical, "alerted": a != nil})
	return nil
}

// saveResult adds the next version of an item's results; verified ones (corrections) are verified at once.
func (s *Service) saveResult(ctx context.Context, tx pgx.Tx, q *labdb.Queries, x labdb.LabOrderItem, o labdb.LabOrder, b resultBody, now time.Time, verified bool) (labdb.LabResult, *alert, error) {
	rows, err := q.ResultsOf(ctx, x.ID)
	if err != nil {
		return labdb.LabResult{}, nil, fmt.Errorf("results: %w", err)
	}
	if len(rows) != b.Version || len(rows) > 0 && int(rows[0].Version) != b.Version {
		return labdb.LabResult{}, nil, errStale
	}
	lines, pt, err := entry(ctx, tx, q, x, o, now)
	if err != nil {
		return labdb.LabResult{}, nil, err
	}
	lines, bad := fill(lines, b.Values)
	if len(bad) > 0 {
		return labdb.LabResult{}, nil, httpx.Invalid(bad)
	}
	raw, err := json.Marshal(lines)
	if err != nil {
		return labdb.LabResult{}, nil, fmt.Errorf("lines: %w", err)
	}
	abnormal := slices.ContainsFunc(lines, func(l Line) bool { return l.Flag != "" })
	crit := slices.ContainsFunc(lines, func(l Line) bool { return l.Flag == "LL" || l.Flag == "HH" })
	by := hospitalauth.From(ctx).User.ID
	params := labdb.AddResultParams{ItemID: x.ID, Version: int16(b.Version + 1), Lines: raw, Remark: b.Remark, Reason: b.Reason, //nolint:gosec // checked: ≤ 98
		Abnormal: abnormal, Critical: crit, EnteredBy: by, EnteredAt: now}
	if verified {
		params.VerifiedBy, params.VerifiedAt = &by, &now
	}
	saved, err := q.AddResult(ctx, params)
	if err != nil {
		return saved, nil, fmt.Errorf("add result: %w", err)
	}
	if !crit {
		return saved, nil, nil
	}
	a, err := critical(ctx, tx, o, x, pt, lines)
	return saved, a, err
}

type verifyBody struct {
	Version int `json:"version"`
}

func (b *verifyBody) Validate(f validate.Fields) {
	if b.Version < 1 || b.Version > 99 {
		f.Add("version", "Reload and try again.")
	}
}

// handleVerify releases the newest version. When every test of the order is done, the patient's
// report message goes once.
func (s *Service) handleVerify(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b verifyBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var report *sent
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:verify")
		if err != nil {
			return err
		}
		if x.Status != "review" {
			return errMoved
		}
		rows, err := q.ResultsOf(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("results: %w", err)
		}
		if len(rows) == 0 {
			return errNotEntered
		}
		if int(rows[0].Version) != b.Version || rows[0].VerifiedAt != nil {
			return errStale
		}
		by := hospitalauth.From(ctx).User.ID
		if _, err := q.VerifyResult(ctx, labdb.VerifyResultParams{ID: rows[0].ID, VerifiedBy: &by, VerifiedAt: &now}); err != nil {
			return fmt.Errorf("verify: %w", err)
		}
		if _, err := q.MoveItem(ctx, labdb.MoveItemParams{ID: x.ID, Status: "released", UpdatedAt: now}); err != nil {
			return fmt.Errorf("release: %w", err)
		}
		if report, err = s.reportDue(ctx, tx, q, x.OrderID, now); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "lab.released", "lab_item", x.ID, map[string]string{"version": strconv.Itoa(b.Version)})
	})
	if err != nil {
		return err
	}
	s.deliver(ctx, report)
	httpx.Write(w, http.StatusOK, map[string]any{"sent": report != nil})
	return nil
}

// handleCorrect replaces a released report with a new, verified version and a reason. The old one stays.
func (s *Service) handleCorrect(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b resultBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if strings.TrimSpace(b.Reason) == "" {
		return httpx.Invalid(validate.Fields{"reason": "Say why the report is corrected."})
	}
	now := s.Now()
	var a *alert
	var saved labdb.LabResult
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:verify")
		if err != nil {
			return err
		}
		if x.Status != "released" {
			return errMoved
		}
		o, err := q.Order(ctx, x.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if saved, a, err = s.saveResult(ctx, tx, q, x, o, b, now, true); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "lab.corrected", "lab_item", x.ID, map[string]string{"version": strconv.Itoa(int(saved.Version))})
	})
	if err != nil {
		return err
	}
	s.sendAlert(ctx, a)
	httpx.Write(w, http.StatusOK, map[string]any{"version": saved.Version, "critical": saved.Critical, "alerted": a != nil})
	return nil
}
