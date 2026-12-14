package encounters

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments"
	"hms/internal/encounters/encountersdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients"
	"hms/internal/tenant"
	"hms/internal/validate"
)

type visitOut struct {
	AppointmentID uuid.UUID        `json:"appointmentId"`
	Patient       patients.Summary `json:"patient"`
	DoctorID      uuid.UUID        `json:"doctorId"`
	Doctor        string           `json:"doctor"`
	StartsAt      time.Time        `json:"startsAt"`
	Token         *int32           `json:"token"`
	Status        string           `json:"status"`
	Encounter     *encounterBrief  `json:"encounter"`
}

type encounterBrief struct {
	ID     uuid.UUID `json:"id"`
	Status string    `json:"status"`
}

// handleToday lists today's visits at the branch that reached the doctor: checked in, with the doctor or done.
func (s *Service) handleToday(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	if p.Branch == nil || !p.CanAt("encounter:read", p.Branch) {
		return errNoVisit
	}
	branch := *p.Branch
	mine := r.URL.Query().Get("mine") == "1"
	now := s.Now()
	var out []visitOut
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		all, err := appointments.VisitsOn(ctx, tx, branch, appointments.Today(now))
		if err != nil {
			return err
		}
		var vs []appointments.Visit
		for _, v := range all {
			if slices.Contains([]string{appointments.CheckedIn, appointments.WithDoctor, appointments.Completed}, v.Status) && (!mine || v.DoctorID == p.User.ID) {
				vs = append(vs, v)
			}
		}
		out, err = s.visits(ctx, tx, q, vs, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"visits": out, "me": p.User.ID, "canWrite": p.CanAt("encounter:write", &branch)})
	return nil
}

func (s *Service) visits(ctx context.Context, tx pgx.Tx, q *encountersdb.Queries, vs []appointments.Visit, now time.Time) ([]visitOut, error) {
	out := make([]visitOut, 0, len(vs))
	if len(vs) == 0 {
		return out, nil
	}
	var pids, uids, aids []uuid.UUID
	for _, v := range vs {
		pids, uids, aids = append(pids, v.PatientID), append(uids, v.DoctorID), append(aids, v.ID)
	}
	pts, err := patients.Many(ctx, tx, pids, now)
	if err != nil {
		return nil, err
	}
	names, err := hospitalauth.NamesOf(ctx, tx, uids)
	if err != nil {
		return nil, err
	}
	encs, err := q.ByAppointments(ctx, aids)
	if err != nil {
		return nil, fmt.Errorf("encounters: %w", err)
	}
	byAppt := map[uuid.UUID]encountersdb.Encounter{}
	for _, e := range encs {
		byAppt[e.AppointmentID] = e
	}
	for _, v := range vs {
		o := visitOut{AppointmentID: v.ID, Patient: pts[v.PatientID], DoctorID: v.DoctorID, Doctor: names[v.DoctorID], StartsAt: v.StartsAt, Token: v.Token, Status: v.Status}
		if e, ok := byAppt[v.ID]; ok {
			o.Encounter = &encounterBrief{e.ID, e.Status}
		}
		out = append(out, o)
	}
	return out, nil
}

type openBody struct {
	AppointmentID string `json:"appointmentId"`

	appt uuid.UUID
}

func (b *openBody) Validate(f validate.Fields) {
	id, err := uuid.Parse(b.AppointmentID)
	if err != nil {
		f.Add("appointmentId", "Choose a patient from the list.")
	}
	b.appt = id
}

// handleOpen starts the consultation of a visit, or returns the one already started.
func (s *Service) handleOpen(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b openBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var e encountersdb.Encounter
	created := false
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		v, err := appointments.GetVisit(ctx, tx, b.appt)
		if errors.Is(err, appointments.ErrNoVisit) || err == nil && !p.CanAt("encounter:write", &v.BranchID) {
			return errNoVisit
		}
		if err != nil {
			return err
		}
		if e, err = q.ByAppointment(ctx, v.ID); err == nil {
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by appointment: %w", err)
		}
		if v.DoctorID != p.User.ID {
			return errNotYours
		}
		if v.Status != appointments.WithDoctor && v.Status != appointments.Completed {
			return errNotCalled
		}
		// The visit row is locked, so no second consultation can start meanwhile.
		if e, err = q.Open(ctx, encountersdb.OpenParams{BranchID: v.BranchID, PatientID: v.PatientID, DoctorID: v.DoctorID, AppointmentID: v.ID}); err != nil {
			return fmt.Errorf("open: %w", err)
		}
		created = true
		return s.record(ctx, tx, r, "opened", e.ID, nil)
	})
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.Write(w, status, map[string]any{"id": e.ID})
	return nil
}

type addendumOut struct {
	Version int32     `json:"version"`
	Body    string    `json:"body"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

type pastOut struct {
	ID        uuid.UUID   `json:"id"`
	At        time.Time   `json:"at"`
	Doctor    string      `json:"doctor"`
	Status    string      `json:"status"`
	Diagnoses []Diagnosis `json:"diagnoses"`
}

type encounterOut struct {
	ID            uuid.UUID        `json:"id"`
	AppointmentID uuid.UUID        `json:"appointmentId"`
	BranchID      uuid.UUID        `json:"branchId"`
	Status        string           `json:"status"`
	Rev           int32            `json:"rev"`
	Version       int32            `json:"version"`
	Patient       patients.Summary `json:"patient"`
	Doctor        string           `json:"doctor"`
	Vitals        Vitals           `json:"vitals"`
	Notes         Notes            `json:"notes"`
	Diagnoses     []Diagnosis      `json:"diagnoses"`
	SignedAt      *time.Time       `json:"signedAt"`
	SignedBy      string           `json:"signedBy"`
	Addenda       []addendumOut    `json:"addenda"`
	Past          []pastOut        `json:"past"`
	CanEdit       bool             `json:"canEdit"`
	CanAddendum   bool             `json:"canAddendum"`
	CreatedAt     time.Time        `json:"createdAt"`
}

func diagnosesOf(ctx context.Context, q *encountersdb.Queries, ids []uuid.UUID) (map[uuid.UUID][]Diagnosis, error) {
	rows, err := q.Diagnoses(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("diagnoses: %w", err)
	}
	out := map[uuid.UUID][]Diagnosis{}
	for _, d := range rows {
		out[d.EncounterID] = append(out[d.EncounterID], Diagnosis{Code: d.Code, Title: d.Title, Kind: d.Kind})
	}
	return out, nil
}

// handleGet opens a consultation; every open is audited (Doc i16 Done when).
func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	var out encounterOut
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		e, err := load(ctx, q, r, "encounter:read", false)
		if err != nil {
			return err
		}
		pt, err := patients.Get(ctx, tx, e.PatientID, now)
		if err != nil {
			return err
		}
		addenda, err := q.Addenda(ctx, e.ID)
		if err != nil {
			return fmt.Errorf("addenda: %w", err)
		}
		past, err := q.OfPatient(ctx, e.PatientID)
		if err != nil {
			return fmt.Errorf("past: %w", err)
		}
		uids := []uuid.UUID{e.DoctorID}
		ids := []uuid.UUID{e.ID}
		if e.SignedBy != nil {
			uids = append(uids, *e.SignedBy)
		}
		for _, a := range addenda {
			uids = append(uids, a.ByUser)
		}
		for _, x := range past {
			uids, ids = append(uids, x.DoctorID), append(ids, x.ID)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, uids)
		if err != nil {
			return err
		}
		dx, err := diagnosesOf(ctx, q, ids)
		if err != nil {
			return err
		}
		out = encounterOut{ID: e.ID, AppointmentID: e.AppointmentID, BranchID: e.BranchID, Status: e.Status, Rev: e.Rev, Patient: pt, Doctor: names[e.DoctorID],
			Vitals: vitalsOut(e), Notes: Notes{e.Complaint, e.History, e.Exam, e.Plan}, Diagnoses: dx[e.ID], CreatedAt: e.CreatedAt,
			Addenda: []addendumOut{}, Past: []pastOut{}}
		if out.Diagnoses == nil {
			out.Diagnoses = []Diagnosis{}
		}
		if e.Status == Signed {
			out.Version = 1
			if len(addenda) > 0 {
				out.Version = addenda[len(addenda)-1].Version
			}
			at := e.SignedAt.Time
			out.SignedAt = &at
			if e.SignedBy != nil {
				out.SignedBy = names[*e.SignedBy]
			}
		}
		for _, a := range addenda {
			out.Addenda = append(out.Addenda, addendumOut{a.Version, a.Body, names[a.ByUser], a.CreatedAt})
		}
		for _, x := range past {
			if x.ID != e.ID {
				ds := dx[x.ID]
				if ds == nil {
					ds = []Diagnosis{}
				}
				out.Past = append(out.Past, pastOut{x.ID, x.CreatedAt, names[x.DoctorID], x.Status, ds})
			}
		}
		mine := p.User.ID == e.DoctorID && p.CanAt("encounter:write", &e.BranchID)
		out.CanEdit, out.CanAddendum = mine && e.Status == Open, mine && e.Status == Signed
		return s.record(ctx, tx, r, "viewed", e.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// handleList: one patient's consultations, newest first (the patient record's Visits tab).
func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	pid, err := uuid.Parse(r.URL.Query().Get("patient"))
	if err != nil {
		return httpx.Invalid(validate.Fields{"patient": "Choose a patient."})
	}
	out := []pastOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		rows, err := q.OfPatient(ctx, pid)
		if err != nil {
			return fmt.Errorf("of patient: %w", err)
		}
		var ids, uids []uuid.UUID
		for _, x := range rows {
			if p.CanAt("encounter:read", &x.BranchID) {
				ids, uids = append(ids, x.ID), append(uids, x.DoctorID)
			}
		}
		names, err := hospitalauth.NamesOf(ctx, tx, uids)
		if err != nil {
			return err
		}
		dx, err := diagnosesOf(ctx, q, ids)
		if err != nil {
			return err
		}
		for _, x := range rows {
			if slices.Contains(ids, x.ID) {
				ds := dx[x.ID]
				if ds == nil {
					ds = []Diagnosis{}
				}
				out = append(out, pastOut{x.ID, x.CreatedAt, names[x.DoctorID], x.Status, ds})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"encounters": out})
	return nil
}

func (s *Service) handleCodes(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	n := strings.ToLower(strings.Join(strings.Fields(r.URL.Query().Get("q")), " "))
	out := []Diagnosis{}
	if len([]rune(n)) < 2 || len(n) > 60 {
		httpx.Write(w, http.StatusOK, map[string]any{"codes": out})
		return nil
	}
	err := s.in(ctx, func(_ pgx.Tx, q *encountersdb.Queries) error {
		rows, err := q.SearchCodes(ctx, n)
		if err != nil {
			return fmt.Errorf("codes: %w", err)
		}
		for _, c := range rows {
			out = append(out, Diagnosis{Code: c.Code, Title: c.Title})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"codes": out})
	return nil
}

type saveBody struct {
	Rev       int32       `json:"rev"`
	Vitals    Vitals      `json:"vitals"`
	Notes     Notes       `json:"notes"`
	Diagnoses []Diagnosis `json:"diagnoses"`

	v vitals
}

func (b *saveBody) Validate(f validate.Fields) {
	if b.Rev < 1 {
		f.Add("rev", "Reload the consultation and try again.")
	}
	b.v = b.Vitals.check(f)
	b.Notes.check(f)
	checkDiagnoses(f, b.Diagnoses)
}

func (s *Service) save(ctx context.Context, q *encountersdb.Queries, e encountersdb.Encounter, b *saveBody) (int32, error) {
	codes := make([]string, len(b.Diagnoses))
	for i, d := range b.Diagnoses {
		codes[i] = d.Code
	}
	known, err := q.KnownCodes(ctx, codes)
	if err != nil {
		return 0, fmt.Errorf("known codes: %w", err)
	}
	for _, c := range codes {
		if !slices.Contains(known, c) {
			return 0, httpx.Invalid(validate.Fields{"diagnoses": c + " isn't in the ICD-10 list."})
		}
	}
	rev, err := q.SaveDraft(ctx, encountersdb.SaveDraftParams{ID: e.ID, BpSystolic: b.v.sys, BpDiastolic: b.v.dia, Pulse: b.v.pulse, TempF10: b.v.temp,
		Spo2: b.v.spo2, WeightKg10: b.v.weight, Complaint: b.Notes.Complaint, History: b.Notes.History, Exam: b.Notes.Exam, Plan: b.Notes.Plan})
	if err != nil {
		return 0, fmt.Errorf("save draft: %w", err)
	}
	if err := q.ClearDiagnoses(ctx, e.ID); err != nil {
		return 0, fmt.Errorf("clear diagnoses: %w", err)
	}
	for i, d := range b.Diagnoses {
		if err := q.AddDiagnosis(ctx, encountersdb.AddDiagnosisParams{EncounterID: e.ID, Code: d.Code, Kind: d.Kind, Position: int16(i)}); err != nil { //nolint:gosec // at most maxDiagnoses
			return 0, fmt.Errorf("add diagnosis: %w", err)
		}
	}
	return rev, nil
}

// handleSave stores the draft: vitals, notes and the whole diagnosis list.
func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b saveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var rev int32
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		e, err := load(ctx, q, r, "encounter:write", true)
		if err != nil {
			return err
		}
		if err := writable(ctx, e); err != nil {
			return err
		}
		if e.Rev != b.Rev {
			return errStale
		}
		rev, err = s.save(ctx, q, e, &b)
		return err
	})
	if frozen(err) {
		return errSigned
	}
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"rev": rev})
	return nil
}

// handleSign saves the last draft and signs it in one step; the visit is then complete.
func (s *Service) handleSign(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b saveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if len(b.Diagnoses) == 0 {
		return errNoDiagnosis
	}
	var e encountersdb.Encounter
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		var err error
		if e, err = load(ctx, q, r, "encounter:write", true); err != nil {
			return err
		}
		if err := writable(ctx, e); err != nil {
			return err
		}
		if e.Rev != b.Rev {
			return errStale
		}
		if _, err := s.save(ctx, q, e, &b); err != nil {
			return err
		}
		if err := q.Sign(ctx, encountersdb.SignParams{ID: e.ID, SignedBy: &p.User.ID}); err != nil {
			return fmt.Errorf("sign: %w", err)
		}
		if err := s.Appts.Finish(ctx, tx, e.AppointmentID, p.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "signed", e.ID, map[string]string{"diagnoses": fmt.Sprint(len(b.Diagnoses))})
	})
	if frozen(err) {
		return errSigned
	}
	if err != nil {
		return err
	}
	s.Appts.Changed(ctx, tenant.From(ctx).ID, e.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"version": 1})
	return nil
}

type addendumBody struct {
	Key  string `json:"key"`
	Body string `json:"body"`

	key uuid.UUID
}

func (b *addendumBody) Validate(f validate.Fields) {
	id, err := uuid.Parse(b.Key)
	if err != nil {
		f.Add("key", "Reload the page and try again.")
	}
	b.key = id
	f.Note("body", &b.Body, maxNote)
	if b.Body == "" {
		f.Add("body", "This is required.")
	}
}

// handleAddendum adds the next version to a signed consultation; a resend with the same key adds nothing.
func (s *Service) handleAddendum(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b addendumBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var version int32
	status := http.StatusCreated
	err := s.in(ctx, func(tx pgx.Tx, q *encountersdb.Queries) error {
		e, err := load(ctx, q, r, "encounter:write", true)
		if err != nil {
			return err
		}
		if old, err := q.AddendumByKey(ctx, b.key); err == nil && old.EncounterID == e.ID {
			version, status = old.Version, http.StatusOK
			return nil
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if e.Status != Signed {
			return errNotSigned
		}
		if p.User.ID != e.DoctorID {
			return errNotYours
		}
		a, err := q.AddAddendum(ctx, encountersdb.AddAddendumParams{EncounterID: e.ID, Body: b.Body, ByUser: p.User.ID, ClientKey: b.key})
		if err != nil {
			return fmt.Errorf("add addendum: %w", err)
		}
		version = a.Version
		return s.record(ctx, tx, r, "addendum", e.ID, map[string]string{"version": fmt.Sprint(a.Version)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"version": version})
	return nil
}
