// Package encounters is the doctor's consultation (step 16a): vitals, notes and ICD-10 diagnoses,
// drafted while open and frozen once signed. Later changes are addenda (versions 2, 3, …).
// Triggers in the database refuse any change to a signed consultation, whatever the caller.
package encounters

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/appointments"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/encounters/encountersdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const (
	Open   = "open"
	Signed = "signed"

	maxDiagnoses = 20
	maxNote      = 4000
)

var (
	errNoEncounter = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This consultation isn't in your list."}
	errNoVisit     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This appointment isn't in your list."}
	errNotYours    = &httpx.Error{Status: http.StatusForbidden, Code: "not_your_patient", Message: "Only the patient's doctor for this visit can write the consultation."}
	errNotCalled   = &httpx.Error{Status: http.StatusConflict, Code: "not_called", Message: "Call the patient in from the OPD queue first."}
	errSigned      = &httpx.Error{Status: http.StatusConflict, Code: "signed", Message: "This consultation is signed and can't change. Add an addendum instead."}
	errNotSigned   = &httpx.Error{Status: http.StatusConflict, Code: "not_signed", Message: "Sign the consultation first; until then, edit it directly."}
	errStale       = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "This consultation was saved elsewhere meanwhile. Reload and try again."}
	errNoDiagnosis = &httpx.Error{Status: http.StatusConflict, Code: "no_diagnosis", Message: "Add at least one ICD-10 diagnosis before signing."}
)

type Service struct {
	DB    *db.DB
	Gate  access.Gate
	Appts *appointments.Service
	Now   func() time.Time
}

func New(data *db.DB, gate access.Gate, appts *appointments.Service) *Service {
	return &Service{DB: data, Gate: gate, Appts: appts, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("emr", s.Gate)
	read, write := access.Can("encounter:read"), access.Can("encounter:write")
	in.Handle(http.MethodGet, "/encounters", read, s.handleList)
	in.Handle(http.MethodGet, "/encounters/today", read, s.handleToday)
	in.Handle(http.MethodGet, "/icd10", read, s.handleCodes)
	in.Handle(http.MethodPost, "/encounters", write, s.handleOpen)
	in.Handle(http.MethodGet, "/encounters/{id}", read, s.handleGet)
	in.Handle(http.MethodPut, "/encounters/{id}", write, s.handleSave)
	in.Handle(http.MethodPost, "/encounters/{id}/sign", write, s.handleSign)
	in.Handle(http.MethodPost, "/encounters/{id}/addenda", write, s.handleAddendum)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *encountersdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, encountersdb.New(tx)) })
}

// record never puts clinical details in the log: the target id says which consultation.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "encounter." + action,
		TargetType: "encounter", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// frozen: the database refused a change to a signed record.
func frozen(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "P0001"
}

// load reads a consultation the person may see with perm at its branch; lock for writing.
func load(ctx context.Context, q *encountersdb.Queries, r *http.Request, perm string, lock bool) (encountersdb.Encounter, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return encountersdb.Encounter{}, errNoEncounter
	}
	var e encountersdb.Encounter
	if lock {
		e, err = q.LockEncounter(ctx, id)
	} else {
		e, err = q.Encounter(ctx, id)
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &e.BranchID) {
		return e, errNoEncounter
	}
	if err != nil {
		return e, fmt.Errorf("encounter: %w", err)
	}
	return e, nil
}

// writable: the consultation's own doctor, while it is open.
func writable(ctx context.Context, e encountersdb.Encounter) error {
	if e.Status == Signed {
		return errSigned
	}
	if hospitalauth.From(ctx).User.ID != e.DoctorID {
		return errNotYours
	}
	return nil
}

// Vitals as typed, e.g. bp "120/80", temp "98.6"; empty means not taken.
type Vitals struct {
	BP     string `json:"bp"`
	Pulse  string `json:"pulse"`
	Temp   string `json:"temp"`
	SpO2   string `json:"spo2"`
	Weight string `json:"weight"`
}

type vitals struct {
	sys, dia, pulse, temp, spo2 *int16
	weight                      *int32
}

var bpPattern = regexp.MustCompile(`^([0-9]{2,3})\s*/\s*([0-9]{2,3})$`)

// small parses s as a whole number in [lo, hi], or s×10 when tenths is set ("98.6" → 986).
func small(f validate.Fields, field, s string, lo, hi float64, tenths bool, problem string) *float64 {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || v < lo || v > hi || !tenths && v != math.Trunc(v) {
		f.Add(field, problem)
		return nil
	}
	if tenths {
		v = math.Round(v * 10)
	}
	return &v
}

func i16(v *float64) *int16 {
	if v == nil {
		return nil
	}
	n := int16(*v)
	return &n
}

func (v *Vitals) check(f validate.Fields) vitals {
	var out vitals
	if bp := strings.TrimSpace(v.BP); bp != "" {
		m := bpPattern.FindStringSubmatch(bp)
		sys, _ := strconv.ParseInt(safeGroup(m, 1), 10, 16)
		dia, _ := strconv.ParseInt(safeGroup(m, 2), 10, 16)
		if m == nil || sys < 40 || sys > 300 || dia < 20 || dia > 200 || dia >= sys {
			f.Add("vitals.bp", "Write it as systolic/diastolic, e.g. 120/80.")
		} else {
			a, b := int16(sys), int16(dia)
			out.sys, out.dia = &a, &b
		}
	}
	out.pulse = i16(small(f, "vitals.pulse", v.Pulse, 20, 250, false, "Pulse is 20 to 250 beats a minute."))
	out.temp = i16(small(f, "vitals.temp", v.Temp, 85, 110, true, "Temperature is 85 to 110 °F."))
	out.spo2 = i16(small(f, "vitals.spo2", v.SpO2, 50, 100, false, "SpO₂ is 50 to 100 %."))
	if w := small(f, "vitals.weight", v.Weight, 0.5, 400, true, "Weight is 0.5 to 400 kg."); w != nil {
		n := int32(*w)
		out.weight = &n
	}
	return out
}

func safeGroup(m []string, i int) string {
	if i < len(m) {
		return m[i]
	}
	return ""
}

func vitalsOut(e encountersdb.Encounter) Vitals {
	var v Vitals
	if e.BpSystolic != nil && e.BpDiastolic != nil {
		v.BP = fmt.Sprintf("%d/%d", *e.BpSystolic, *e.BpDiastolic)
	}
	whole := func(n *int16) string {
		if n == nil {
			return ""
		}
		return strconv.Itoa(int(*n))
	}
	v.Pulse, v.SpO2 = whole(e.Pulse), whole(e.Spo2)
	if e.TempF10 != nil {
		v.Temp = strconv.FormatFloat(float64(*e.TempF10)/10, 'f', -1, 64)
	}
	if e.WeightKg10 != nil {
		v.Weight = strconv.FormatFloat(float64(*e.WeightKg10)/10, 'f', -1, 64)
	}
	return v
}

// Notes are the four sections of the demo's form.
type Notes struct {
	Complaint string `json:"complaint"`
	History   string `json:"history"`
	Exam      string `json:"exam"`
	Plan      string `json:"plan"`
}

func (n *Notes) check(f validate.Fields) {
	f.Note("notes.complaint", &n.Complaint, maxNote)
	f.Note("notes.history", &n.History, maxNote)
	f.Note("notes.exam", &n.Exam, maxNote)
	f.Note("notes.plan", &n.Plan, maxNote)
}

type Diagnosis struct {
	Code  string `json:"code"`
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind"`
}

func checkDiagnoses(f validate.Fields, ds []Diagnosis) {
	if len(ds) > maxDiagnoses {
		f.Add("diagnoses", fmt.Sprintf("At most %d diagnoses.", maxDiagnoses))
		return
	}
	seen := map[string]bool{}
	for i := range ds {
		d := &ds[i]
		d.Code = strings.ToUpper(strings.TrimSpace(d.Code))
		if d.Kind == "" {
			d.Kind = "provisional"
		}
		switch {
		case d.Code == "" || len(d.Code) > 8:
			f.Add("diagnoses", "Choose each diagnosis from the ICD-10 list.")
		case d.Kind != "provisional" && d.Kind != "final":
			f.Add("diagnoses", "A diagnosis is provisional or final.")
		case seen[d.Code]:
			f.Add("diagnoses", "Each diagnosis once.")
		}
		seen[d.Code] = true
	}
}

// Brief is what other modules may know about a consultation.
type Brief struct {
	ID, BranchID, PatientID, DoctorID uuid.UUID
	AppointmentID                     uuid.UUID
	Signed                            bool
}

// Get reads a consultation for another module; tx is the caller's db.InTenant transaction.
func Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Brief, error) {
	e, err := encountersdb.New(tx).Encounter(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Brief{}, errNoEncounter
	}
	if err != nil {
		return Brief{}, fmt.Errorf("encounter: %w", err)
	}
	return Brief{e.ID, e.BranchID, e.PatientID, e.DoctorID, e.AppointmentID, e.Status == "signed"}, nil
}

// DiagnosisOf gives each visit's diagnoses as one line, "Viral fever (A99), …", for bills that
// print them. Visits without a consultation are left out.
func DiagnosisOf(ctx context.Context, tx pgx.Tx, visits []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(visits) == 0 {
		return out, nil
	}
	q := encountersdb.New(tx)
	es, err := q.ByAppointments(ctx, visits)
	if err != nil {
		return nil, fmt.Errorf("encounters: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(es))
	for _, e := range es {
		ids = append(ids, e.ID)
	}
	ds, err := q.Diagnoses(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("diagnoses: %w", err)
	}
	for _, e := range es {
		var parts []string
		for _, d := range ds {
			if d.EncounterID == e.ID {
				parts = append(parts, d.Title+" ("+d.Code+")")
			}
		}
		if len(parts) > 0 {
			out[e.AppointmentID] = strings.Join(parts, ", ")
		}
	}
	return out, nil
}
