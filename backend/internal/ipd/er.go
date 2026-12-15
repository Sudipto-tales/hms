package ipd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/ipd/ipddb"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	arrivals = []string{"walk_in", "ambulance", "police", "referred"}
	outcomes = []string{"discharged", "referred", "lama", "died"}
	triageOf = map[int16]string{1: "P1 · Resuscitation", 2: "P2 · Emergent", 3: "P3 · Urgent", 4: "P4 · Less urgent", 5: "P5 · Non-urgent"}
)

type registerBody struct {
	Key       string `json:"key"`
	BranchID  string `json:"branchId"`
	PatientID string `json:"patientId"` // a registered patient, or else:
	Name      string `json:"name"`      // may be empty: "Unknown male (~30)"
	Sex       string `json:"sex"`
	Age       *int   `json:"age"`
	Arrival   string `json:"arrival"`
	Triage    int16  `json:"triage"`
	Complaint string `json:"complaint"`
	Vitals    string `json:"vitals"`
	MLC       bool   `json:"mlc"`

	key     uuid.UUID
	patient *uuid.UUID
}

func (b *registerBody) Validate(f validate.Fields) {
	parseID(f, "key", b.Key, "Missing request key.", &b.key)
	if b.PatientID != "" {
		var id uuid.UUID
		parseID(f, "patientId", b.PatientID, "Choose the patient again.", &id)
		b.patient = &id
	} else {
		f.Optional("name", &b.Name, 100)
		f.OneOf("sex", &b.Sex, "F", "M", "O")
		if b.Age != nil && (*b.Age < 0 || *b.Age > 120) {
			f.Add("age", "Enter an age from 0 to 120.")
		}
	}
	f.OneOf("arrival", &b.Arrival, arrivals...)
	if b.Triage < 1 || b.Triage > 5 {
		f.Add("triage", "Choose a triage level.")
	}
	f.Text("complaint", &b.Complaint, 200)
	if f["complaint"] == "" && len([]rune(b.Complaint)) < 2 {
		f.Add("complaint", "Enter the chief complaint.")
	}
	f.Optional("vitals", &b.Vitals, 120)
}

// alert is the on-call doctor's message for a P1/P2 patient, sent after the transaction is saved.
type alert struct {
	contact hospitalauth.Contact
	data    map[string]string
}

// oncallAlert prepares the alert when the branch has an on-call doctor.
func oncallAlert(ctx context.Context, tx pgx.Tx, q *ipddb.Queries, branch tenant.Branch, v ipddb.ErVisit, patient string) (*alert, error) {
	set, err := q.ERSettings(ctx, branch.ID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && set.OncallID == nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("er settings: %w", err)
	}
	c, err := hospitalauth.ContactOf(ctx, tx, *set.OncallID)
	if err != nil {
		return nil, err
	}
	return &alert{c, map[string]string{"doctor": c.Name, "patient": patient, "triage": triageOf[v.Triage], "complaint": v.Complaint,
		"vitals": v.Vitals, "number": v.Number, "branch": branch.Name, "hospital": tenant.From(ctx).Name}}, nil
}

func (s *Service) sendAlert(ctx context.Context, a *alert) {
	if a == nil || s.Messages == nil {
		return
	}
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: "alert", Template: "er_alert", Phone: a.contact.Phone, Email: a.contact.Email, Data: a.data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.WarnContext(ctx, "emergency alert not queued", "err", err)
	}
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b registerBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var v ipddb.ErVisit
	var al *alert
	var replay bool
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		if old, err := q.VisitByKey(ctx, b.key); err == nil {
			v, replay = old, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		br, err := branch(ctx, tx, b.BranchID, "emergency:manage")
		if err != nil {
			return err
		}
		var pt patients.Summary
		if b.patient != nil {
			if pt, err = patients.Get(ctx, tx, *b.patient, now); err != nil {
				return httpx.Invalid(validate.Fields{"patientId": "This patient isn't in your list."})
			}
		} else {
			pt, err = patients.AddTemporary(ctx, tx, patients.Temp{Name: b.Name, Sex: b.Sex, Age: b.Age, Branch: br.ID, Key: b.key, By: p.User.ID, Now: now})
			if err != nil {
				return err
			}
		}
		number, err := next(ctx, q, "ER")
		if err != nil {
			return err
		}
		v, err = q.AddVisit(ctx, ipddb.AddVisitParams{BranchID: br.ID, Number: number, PatientID: pt.ID, Arrival: b.Arrival, Triage: b.Triage,
			Complaint: b.Complaint, Vitals: b.Vitals, Mlc: b.MLC, ArrivedAt: now, ClientKey: b.key, CreatedBy: p.User.ID})
		if unique(err, "er_open_patient") {
			return errInER
		}
		if err != nil {
			return fmt.Errorf("add visit: %w", err)
		}
		if v.Triage <= 2 {
			if al, err = oncallAlert(ctx, tx, q, br, v, pt.Name); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "er.registered", "er_visit", v.ID, map[string]string{"number": number, "patient": pt.ID.String(),
			"triage": strconv.Itoa(int(v.Triage)), "mlc": strconv.FormatBool(b.MLC), "temporary": strconv.FormatBool(pt.Temporary)})
	})
	if err != nil {
		return err
	}
	if !replay {
		s.sendAlert(ctx, al)
		s.changed(ctx, "er", v.BranchID)
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": v.ID, "number": v.Number, "patientId": v.PatientID, "alerted": al != nil})
	return nil
}

func visit(ctx context.Context, q *ipddb.Queries, r *http.Request) (ipddb.ErVisit, error) {
	id, ok := idParam(r)
	if !ok {
		return ipddb.ErVisit{}, errNoVisit
	}
	v, err := q.LockVisit(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt("emergency:manage", &v.BranchID) {
		return v, errNoVisit
	}
	if err != nil {
		return v, fmt.Errorf("visit: %w", err)
	}
	return v, nil
}

type assignBody struct {
	BayID    string `json:"bayId"`
	DoctorID string `json:"doctorId"`
	bay, doc uuid.UUID
}

func (b *assignBody) Validate(f validate.Fields) {
	parseID(f, "bayId", b.BayID, "Choose a free bay.", &b.bay)
	parseID(f, "doctorId", b.DoctorID, "Choose the doctor.", &b.doc)
}

func (s *Service) handleAssign(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b assignBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var v ipddb.ErVisit
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if v, err = visit(ctx, q, r); err != nil {
			return err
		}
		if v.ClosedAt != nil {
			return errClosed
		}
		if v.BayID != nil && *v.BayID == b.bay && v.DoctorID != nil && *v.DoctorID == b.doc {
			return nil
		}
		bay, err := q.LockBay(ctx, b.bay)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (bay.BranchID != v.BranchID || !bay.Active) {
			return httpx.Invalid(validate.Fields{"bayId": "Choose a bay of this emergency department."})
		}
		if err != nil {
			return fmt.Errorf("bay: %w", err)
		}
		doc, err := isDoctor(ctx, tx, b.doc)
		if err != nil {
			return httpx.Invalid(validate.Fields{"doctorId": "Choose one of the hospital's doctors."})
		}
		status := "treating"
		if v.Triage == 1 {
			status = "resus"
		}
		now := s.Now()
		err = q.Assign(ctx, ipddb.AssignParams{ID: v.ID, BayID: &bay.ID, DoctorID: &doc.ID, Status: status, SeenAt: &now})
		if unique(err, "er_bay_taken") {
			return errBayTaken
		}
		if err != nil {
			return fmt.Errorf("assign: %w", err)
		}
		return s.record(ctx, tx, r, "er.assigned", "er_visit", v.ID, map[string]string{"bay": bay.Name, "doctor": doc.Name})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "er", v.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

type triageBody struct {
	Triage int16  `json:"triage"`
	Vitals string `json:"vitals"`
}

func (b *triageBody) Validate(f validate.Fields) {
	if b.Triage < 1 || b.Triage > 5 {
		f.Add("triage", "Choose a triage level.")
	}
	f.Optional("vitals", &b.Vitals, 120)
}

// handleRetriage changes the level; becoming P1/P2 alerts the on-call doctor.
func (s *Service) handleRetriage(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b triageBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var v ipddb.ErVisit
	var al *alert
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if v, err = visit(ctx, q, r); err != nil {
			return err
		}
		if v.ClosedAt != nil {
			return errClosed
		}
		if v.Triage == b.Triage && v.Vitals == b.Vitals {
			return nil
		}
		status := v.Status
		if status != "waiting" {
			status = "treating"
			if b.Triage == 1 {
				status = "resus"
			}
		}
		if err := q.Retriage(ctx, ipddb.RetriageParams{ID: v.ID, Triage: b.Triage, Vitals: b.Vitals, Status: status}); err != nil {
			return fmt.Errorf("retriage: %w", err)
		}
		if b.Triage <= 2 && v.Triage > 2 {
			br, err := branch(ctx, tx, v.BranchID.String(), "emergency:manage")
			if err != nil {
				return err
			}
			pt, err := patients.Get(ctx, tx, v.PatientID, s.Now())
			if err != nil {
				return err
			}
			v.Triage = b.Triage
			if al, err = oncallAlert(ctx, tx, q, br, v, pt.Name); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "er.retriaged", "er_visit", v.ID, map[string]string{"from": strconv.Itoa(int(v.Triage)), "to": strconv.Itoa(int(b.Triage))})
	})
	if err != nil {
		return err
	}
	s.sendAlert(ctx, al)
	s.changed(ctx, "er", v.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true, "alerted": al != nil})
	return nil
}

type closeBody struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

func (b *closeBody) Validate(f validate.Fields) {
	f.OneOf("outcome", &b.Outcome, outcomes...)
	f.Optional("note", &b.Note, 300)
	if b.Outcome != "discharged" && f["note"] == "" && f["outcome"] == "" && len([]rune(b.Note)) < 3 {
		f.Add("note", map[string]string{"referred": "Say where they were referred.", "lama": "Record what they were told.", "died": "Record the time and cause."}[b.Outcome])
	}
}

// handleClose ends an emergency visit without admission (admitting closes it from the admission).
func (s *Service) handleClose(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b closeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var v ipddb.ErVisit
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if v, err = visit(ctx, q, r); err != nil {
			return err
		}
		if v.ClosedAt != nil {
			if v.Status == b.Outcome {
				return nil
			}
			return errClosed
		}
		now := s.Now()
		if err := q.CloseVisit(ctx, ipddb.CloseVisitParams{ID: v.ID, Status: b.Outcome, OutcomeNote: b.Note, ClosedAt: &now}); err != nil {
			return fmt.Errorf("close: %w", err)
		}
		return s.record(ctx, tx, r, "er.closed", "er_visit", v.ID, map[string]string{"outcome": b.Outcome})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "er", v.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

type visitOut struct {
	ID        uuid.UUID        `json:"id"`
	Number    string           `json:"number"`
	Patient   patients.Summary `json:"patient"`
	Arrival   string           `json:"arrival"`
	Triage    int16            `json:"triage"`
	Complaint string           `json:"complaint"`
	Vitals    string           `json:"vitals"`
	MLC       bool             `json:"mlc"`
	Status    string           `json:"status"`
	BayID     *uuid.UUID       `json:"bayId"`
	Bay       string           `json:"bay"`
	DoctorID  *uuid.UUID       `json:"doctorId"`
	Doctor    string           `json:"doctor"`
	Note      string           `json:"note"`
	ArrivedAt time.Time        `json:"arrivedAt"`
	ClosedAt  *time.Time       `json:"closedAt"`
}

func (s *Service) handleBoard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	now := s.Now()
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		br, err := branch(ctx, tx, r.URL.Query().Get("branch"), "emergency:manage")
		if err != nil {
			return err
		}
		active, err := q.ActiveVisits(ctx, br.ID)
		if err != nil {
			return fmt.Errorf("active: %w", err)
		}
		midnight := time.Date(now.In(ist).Year(), now.In(ist).Month(), now.In(ist).Day(), 0, 0, 0, 0, ist)
		closed, err := q.ClosedSince(ctx, ipddb.ClosedSinceParams{BranchID: br.ID, ClosedAt: &midnight})
		if err != nil {
			return fmt.Errorf("closed: %w", err)
		}
		seen, err := q.SeenSince(ctx, ipddb.SeenSinceParams{BranchID: br.ID, ArrivedAt: midnight})
		if err != nil {
			return fmt.Errorf("seen: %w", err)
		}
		bays, err := q.Bays(ctx, br.ID)
		if err != nil {
			return fmt.Errorf("bays: %w", err)
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		all := append(slices.Clone(active), closed...)
		ids := make([]uuid.UUID, len(all))
		for i, v := range all {
			ids[i] = v.PatientID
		}
		pts, err := patients.Many(ctx, tx, ids, now)
		if err != nil {
			return err
		}
		docName := func(id *uuid.UUID) string {
			if id == nil {
				return ""
			}
			if i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == *id }); i >= 0 {
				return roster[i].Name
			}
			return ""
		}
		bayName := func(id *uuid.UUID) string {
			if id == nil {
				return ""
			}
			if i := slices.IndexFunc(bays, func(b ipddb.ErBay) bool { return b.ID == *id }); i >= 0 {
				return bays[i].Name
			}
			return ""
		}
		view := func(list []ipddb.ErVisit) []visitOut {
			out := make([]visitOut, len(list))
			for i, v := range list {
				out[i] = visitOut{v.ID, v.Number, pts[v.PatientID], v.Arrival, v.Triage, v.Complaint, v.Vitals, v.Mlc, v.Status, v.BayID, bayName(v.BayID),
					v.DoctorID, docName(v.DoctorID), v.OutcomeNote, v.ArrivedAt, v.ClosedAt}
			}
			return out
		}
		var wait time.Duration
		for _, x := range seen {
			wait += x.SeenAt.Sub(x.ArrivedAt)
		}
		var avg *int
		if len(seen) > 0 {
			avg = ptr(int((wait / time.Duration(len(seen))).Round(time.Minute).Minutes()))
		}
		docs := make([]map[string]any, 0, len(roster))
		for _, d := range roster {
			docs = append(docs, map[string]any{"id": d.ID, "name": d.Name, "specialty": d.Specialty})
		}
		var oncall *uuid.UUID
		if set, err := q.ERSettings(ctx, br.ID); err == nil {
			oncall = set.OncallID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("er settings: %w", err)
		}
		bayList := make([]map[string]any, len(bays))
		for i, b := range bays {
			bayList[i] = map[string]any{"id": b.ID, "name": b.Name, "active": b.Active}
		}
		p := hospitalauth.From(ctx)
		body = map[string]any{"branch": br, "active": view(active), "closed": view(closed), "bays": bayList, "doctors": docs,
			"oncallId": oncall, "oncall": docName(oncall), "doorToDoctorMin": avg,
			"canAdmit": p.CanAt("bed:manage", &br.ID), "canRegister": p.CanAt("patient:read", &br.ID), "canMerge": p.Can("patient:merge")}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

type oncallBody struct {
	BranchID string `json:"branchId"`
	DoctorID string `json:"doctorId"` // "" for none
	doc      *uuid.UUID
}

func (b *oncallBody) Validate(f validate.Fields) {
	if b.DoctorID != "" {
		var id uuid.UUID
		parseID(f, "doctorId", b.DoctorID, "Choose one of the hospital's doctors.", &id)
		b.doc = &id
	}
}

func (s *Service) handleOnCall(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b oncallBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		br, err := branch(ctx, tx, b.BranchID, "emergency:manage")
		if err != nil {
			return err
		}
		name := ""
		if b.doc != nil {
			d, err := isDoctor(ctx, tx, *b.doc)
			if err != nil {
				return err
			}
			name = d.Name
		}
		if err := q.SetOnCall(ctx, ipddb.SetOnCallParams{BranchID: br.ID, OncallID: b.doc, UpdatedBy: p.User.ID, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("on call: %w", err)
		}
		return s.record(ctx, tx, r, "er.oncall_set", "branch", br.ID, map[string]string{"doctor": name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

type bayBody struct {
	BranchID string `json:"branchId"`
	Name     string `json:"name"`
}

func (b *bayBody) Validate(f validate.Fields) { f.Text("name", &b.Name, 20) }

func (s *Service) handleAddBay(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b bayBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var id uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		br, err := branch(ctx, tx, b.BranchID, "emergency:manage")
		if err != nil {
			return err
		}
		bays, err := q.Bays(ctx, br.ID)
		if err != nil {
			return fmt.Errorf("bays: %w", err)
		}
		if len(bays) >= 100 {
			return httpx.Invalid(validate.Fields{"name": "A branch can have at most 100 bays."})
		}
		id, err = q.AddBay(ctx, ipddb.AddBayParams{BranchID: br.ID, Name: b.Name})
		if unique(err, "") {
			return errBayName
		}
		if err != nil {
			return fmt.Errorf("add bay: %w", err)
		}
		return s.record(ctx, tx, r, "er.bay_added", "er_bay", id, map[string]string{"name": b.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

type bayActiveBody struct {
	Active *bool `json:"active"`
}

func (b *bayActiveBody) Validate(f validate.Fields) {
	if b.Active == nil {
		f.Add("active", "Say whether the bay is in use.")
	}
}

func (s *Service) handleBayActive(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b bayActiveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, ok := idParam(r)
	if !ok {
		return errNoBranch
	}
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		bay, err := q.LockBay(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt("emergency:manage", &bay.BranchID) {
			return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This bay isn't in your list."}
		}
		if err != nil {
			return fmt.Errorf("bay: %w", err)
		}
		if bay.Active == *b.Active {
			return nil
		}
		if !*b.Active {
			active, err := q.ActiveVisits(ctx, bay.BranchID)
			if err != nil {
				return fmt.Errorf("active: %w", err)
			}
			if slices.ContainsFunc(active, func(v ipddb.ErVisit) bool { return v.BayID != nil && *v.BayID == bay.ID }) {
				return errBayTaken
			}
		}
		if err := q.SetBayActive(ctx, ipddb.SetBayActiveParams{ID: bay.ID, Active: *b.Active}); err != nil {
			return fmt.Errorf("bay active: %w", err)
		}
		return s.record(ctx, tx, r, "er.bay_active", "er_bay", bay.ID, map[string]string{"active": strconv.FormatBool(*b.Active)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}
