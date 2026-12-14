// Package prescriptions keeps what a doctor prescribes (step 16b): typed from the item list
// (free text when a medicine isn't listed or Inventory is off), or a photo or scan of the paper.
// An issued prescription never changes; the database refuses it.
package prescriptions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/doctors"
	"hms/internal/encounters"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients"
	"hms/internal/prescriptions/prescriptionsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const (
	maxLines = 30
	maxPages = 10
	pageSize = 10 << 20
	listDays = 7
)

var (
	errNoRx      = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This prescription isn't in your list."}
	errNoPatient = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
	errNotDoctor = &httpx.Error{Status: http.StatusForbidden, Code: "not_a_doctor", Message: "Only a doctor with clinical details can sign a prescription."}
	errNoDoctor  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This doctor isn't in your list."}
	errNoPage    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This page isn't in the prescription."}
	errEncounter = &httpx.Error{Status: http.StatusConflict, Code: "wrong_encounter", Message: "This consultation is for another patient."}
)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Now  func() time.Time

	Files *files.Store
	Room  func(ctx context.Context, tx pgx.Tx, t tenant.Tenant, size int64) error // storage left (usage.Room)
}

func Open(data *db.DB, gate access.Gate) *Service {
	return &Service{DB: data, Gate: gate, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("prescriptions", s.Gate)
	read, write, upload := access.Can("prescription:read"), access.Can("prescription:write"), access.Can("prescription:upload")
	in.Handle(http.MethodGet, "/prescriptions", read, s.handleList)
	in.Handle(http.MethodGet, "/prescriptions/drugs", write, s.handleDrugs)
	in.Handle(http.MethodGet, "/prescriptions/doctors", upload, s.handleDoctors)
	in.Handle(http.MethodPost, "/prescriptions", write, s.handleWrite)
	in.Handle(http.MethodPost, "/prescriptions/pages", upload, s.handlePage)
	in.Handle(http.MethodPost, "/prescriptions/scans", upload, s.handleScan)
	in.Handle(http.MethodGet, "/prescriptions/{id}", read, s.handleGet)
	in.Handle(http.MethodGet, "/prescriptions/{id}/pages/{n}", read, s.handleOpenPage)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *prescriptionsdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, prescriptionsdb.New(tx)) })
}

// record never puts medicines or diagnoses in the log: the target id says which prescription.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "prescription." + action,
		TargetType: "prescription", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// here is the branch the person works at now, which must allow perm.
func here(ctx context.Context, perm string) (uuid.UUID, error) {
	p := hospitalauth.From(ctx)
	if p.Branch == nil {
		return uuid.Nil, errNoBranch
	}
	if !p.CanAt(perm, p.Branch) {
		return uuid.Nil, errNoBranch
	}
	return *p.Branch, nil
}

// Line is one medicine as the doctor wrote it.
type Line struct {
	ItemID    string `json:"itemId"`
	Drug      string `json:"drug"`
	Frequency string `json:"frequency"`
	Duration  string `json:"duration"`
	Note      string `json:"note"`

	item *uuid.UUID
}

func checkLines(f validate.Fields, ls []Line) {
	if len(ls) == 0 {
		f.Add("lines", "Add at least one medicine.")
		return
	}
	if len(ls) > maxLines {
		f.Add("lines", fmt.Sprintf("At most %d medicines.", maxLines))
		return
	}
	for i := range ls {
		l := &ls[i]
		k := fmt.Sprintf("lines.%d.", i)
		l.item = nil
		if l.ItemID = strings.TrimSpace(l.ItemID); l.ItemID != "" {
			if id, err := uuid.Parse(l.ItemID); err == nil {
				l.item = &id
			} else {
				f.Add(k+"drug", "Choose the medicine from the list.")
			}
		}
		f.Text(k+"drug", &l.Drug, 160)
		f.Text(k+"frequency", &l.Frequency, 40)
		f.Text(k+"duration", &l.Duration, 40)
		f.Optional(k+"note", &l.Note, 120)
	}
}

func uuidOf(f validate.Fields, field, v, problem string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(v))
	if err != nil {
		f.Add(field, problem)
	}
	return id
}

func optionalUUID(f validate.Fields, field, v, problem string) *uuid.UUID {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	id := uuidOf(f, field, v, problem)
	return &id
}

// number takes the hospital's next RX number.
func number(ctx context.Context, q *prescriptionsdb.Queries) (string, error) {
	n, err := q.NextNumber(ctx)
	if err != nil {
		return "", fmt.Errorf("next number: %w", err)
	}
	return fmt.Sprintf("RX-%06d", n), nil
}

type rxOut struct {
	ID          uuid.UUID        `json:"id"`
	Number      string           `json:"number"`
	BranchID    uuid.UUID        `json:"branchId"`
	Kind        string           `json:"kind"`
	Status      string           `json:"status"`
	Patient     patients.Summary `json:"patient"`
	EncounterID *uuid.UUID       `json:"encounterId"`
	Doctor      string           `json:"doctor"`
	DoctorRegNo string           `json:"doctorRegNo"`
	DoctorQual  string           `json:"doctorQualification"`
	Outside     bool             `json:"outside"`
	Diagnosis   string           `json:"diagnosis"`
	Advice      string           `json:"advice"`
	Lines       []Line           `json:"lines"`
	Pages       int              `json:"pages"`
	PageTypes   []string         `json:"pageTypes"`
	CreatedAt   time.Time        `json:"createdAt"`
}

// view builds what screens see for rows, reading lines, pages, patients and doctors in bulk.
func view(ctx context.Context, tx pgx.Tx, q *prescriptionsdb.Queries, rows []prescriptionsdb.Prescription, now time.Time) ([]rxOut, error) {
	out := make([]rxOut, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	var ids, pids []uuid.UUID
	for _, x := range rows {
		ids, pids = append(ids, x.ID), append(pids, x.PatientID)
	}
	lines, err := q.Lines(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("lines: %w", err)
	}
	pages, err := q.Pages(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("pages: %w", err)
	}
	pts, err := patients.Many(ctx, tx, pids, now)
	if err != nil {
		return nil, err
	}
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return nil, err
	}
	var uids []uuid.UUID
	for _, x := range rows {
		if x.DoctorID != nil {
			uids = append(uids, *x.DoctorID)
		}
	}
	names, err := hospitalauth.NamesOf(ctx, tx, uids)
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		o := rxOut{ID: x.ID, Number: x.Number, BranchID: x.BranchID, Kind: x.Kind, Status: x.Status, Patient: pts[x.PatientID], EncounterID: x.EncounterID,
			Diagnosis: x.Diagnosis, Advice: x.Advice, Lines: []Line{}, PageTypes: []string{}, CreatedAt: x.CreatedAt}
		if x.DoctorID != nil {
			o.Doctor = names[*x.DoctorID]
			if i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == *x.DoctorID }); i >= 0 {
				o.DoctorRegNo, o.DoctorQual = roster[i].RegNo, roster[i].Qualification
			}
		} else {
			o.Doctor, o.Outside = x.OutsideDoctor, true
		}
		for _, l := range lines {
			if l.PrescriptionID == x.ID {
				item := ""
				if l.ItemID != nil {
					item = l.ItemID.String()
				}
				o.Lines = append(o.Lines, Line{ItemID: item, Drug: l.Drug, Frequency: l.Frequency, Duration: l.Duration, Note: l.Note})
			}
		}
		for _, p := range pages {
			if p.PrescriptionID != nil && *p.PrescriptionID == x.ID {
				o.Pages++
				o.PageTypes = append(o.PageTypes, p.Mime)
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// encounterFor checks a consultation belongs to the patient; nil when none is given.
func encounterFor(ctx context.Context, tx pgx.Tx, id *uuid.UUID, patient uuid.UUID) error {
	if id == nil {
		return nil
	}
	e, err := encounters.Get(ctx, tx, *id)
	if err != nil {
		return err
	}
	if e.PatientID != patient {
		return errEncounter
	}
	return nil
}

func patientOf(ctx context.Context, tx pgx.Tx, id uuid.UUID, now time.Time) (patients.Summary, error) {
	p, err := patients.Get(ctx, tx, id, now)
	if errors.Is(err, patients.ErrNoPatient) {
		return p, errNoPatient
	}
	return p, err
}

func pageParam(r *http.Request) (int16, bool) {
	switch n := chi.URLParam(r, "n"); {
	case len(n) == 1 && n[0] >= '1' && n[0] <= '9':
		return int16(n[0] - '1'), true
	case n == "10":
		return 9, true
	}
	return 0, false
}
