package lab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing"
	"hms/internal/doctors"
	"hms/internal/encounters"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/patients"
	"hms/internal/validate"
)

const maxTests = 30

type orderBody struct {
	Key           string   `json:"key"`
	PatientID     string   `json:"patientId"`
	EncounterID   string   `json:"encounterId"`
	DoctorID      string   `json:"doctorId"`
	OutsideDoctor string   `json:"outsideDoctor"`
	Priority      string   `json:"priority"`
	Note          string   `json:"note"`
	Tests         []string `json:"tests"`

	key, patient      uuid.UUID
	encounter, doctor *uuid.UUID
	tests             []uuid.UUID
}

func parseID(f validate.Fields, field, v, problem string) *uuid.UUID {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(v))
	if err != nil {
		f.Add(field, problem)
		return nil
	}
	return &id
}

func (b *orderBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the form and try again."); k != nil {
		b.key = *k
	} else {
		f.Add("key", "Reload the form and try again.")
	}
	if p := parseID(f, "patientId", b.PatientID, "Choose a patient."); p != nil {
		b.patient = *p
	} else {
		f.Add("patientId", "Choose a patient.")
	}
	b.encounter = parseID(f, "encounterId", b.EncounterID, "Reload the consultation and try again.")
	b.doctor = parseID(f, "doctorId", b.DoctorID, "Choose a doctor from the list.")
	f.Optional("outsideDoctor", &b.OutsideDoctor, 80)
	if b.doctor != nil && b.OutsideDoctor != "" {
		f.Add("outsideDoctor", "Choose the hospital's doctor or type an outside one, not both.")
	}
	f.OneOf("priority", &b.Priority, "routine", "urgent")
	f.Note("note", &b.Note, 200)
	switch {
	case len(b.Tests) == 0:
		f.Add("tests", "Choose at least one test.")
	case len(b.Tests) > maxTests:
		f.Add("tests", fmt.Sprintf("At most %d tests in one order.", maxTests))
	}
	b.tests = nil
	for i, t := range b.Tests {
		id, err := uuid.Parse(strings.TrimSpace(t))
		switch {
		case err != nil:
			f.Add(fmt.Sprintf("tests.%d", i), "Choose the test from the list.")
		case slices.Contains(b.tests, id):
			f.Add(fmt.Sprintf("tests.%d", i), "This test is already in the order.")
		default:
			b.tests = append(b.tests, id)
		}
	}
}

// handleOrder places an order from a consultation (the consultation's doctor asks for it) or at the
// lab desk (a hospital doctor, an outside doctor, or the patient's own request). With Billing on,
// each test posts its charge at this branch's price.
func (s *Service) handleOrder(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b orderBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "lab:order")
	if err != nil {
		return err
	}
	bill := false
	if leave, off := s.Gate(r, "billing"); off == nil {
		defer leave()
		bill = true
	}
	now := s.Now()
	var made labdb.LabOrder
	status := http.StatusCreated
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		if old, err := q.OrderByKey(ctx, b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if _, err := patients.Get(ctx, tx, b.patient, now); errors.Is(err, patients.ErrNoPatient) {
			return errNoPatient
		} else if err != nil {
			return err
		}
		var visit *uuid.UUID
		if b.encounter != nil {
			e, err := encounters.Get(ctx, tx, *b.encounter)
			if err != nil {
				return err
			}
			if e.PatientID != b.patient {
				return errEncounter
			}
			b.doctor, b.OutsideDoctor, visit = &e.DoctorID, "", &e.AppointmentID
		} else if b.doctor != nil {
			roster, err := doctors.Roster(ctx, tx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(roster, func(d doctors.Info) bool { return d.ID == *b.doctor }) {
				return errNoDoctor
			}
		}
		tests, err := q.TestsByID(ctx, b.tests)
		if err != nil {
			return fmt.Errorf("tests: %w", err)
		}
		ordered := make([]labdb.LabTest, len(b.tests))
		for i, id := range b.tests {
			j := slices.IndexFunc(tests, func(t labdb.LabTest) bool { return t.ID == id })
			if j < 0 || !tests[j].Active {
				return httpx.Invalid(validate.Fields{fmt.Sprintf("tests.%d", i): "This test isn't offered now. Reload the list."})
			}
			ordered[i] = tests[j]
		}
		n, err := q.NextNumber(ctx, "order")
		if err != nil {
			return fmt.Errorf("next number: %w", err)
		}
		if made, err = q.AddOrder(ctx, labdb.AddOrderParams{Number: fmt.Sprintf("LAB-%06d", n), BranchID: branch, PatientID: b.patient, EncounterID: b.encounter,
			VisitID: visit, DoctorID: b.doctor, OutsideDoctor: b.OutsideDoctor, Priority: b.Priority, Note: b.Note, ClientKey: b.key, CreatedBy: p.User.ID, CreatedAt: now}); err != nil {
			return fmt.Errorf("add order: %w", err)
		}
		for i, t := range ordered {
			item, err := q.AddItem(ctx, labdb.AddItemParams{OrderID: made.ID, BranchID: branch, Position: int16(i), TestID: t.ID, //nolint:gosec // ≤ 30 tests
				Code: t.Code, Name: t.Name, Section: t.Section, Sample: t.Sample, UpdatedAt: now})
			if err != nil {
				return fmt.Errorf("add item: %w", err)
			}
			if !bill {
				continue
			}
			err = billing.Post(ctx, tx, billing.Posted{Source: "lab", Ref: item.ID, BranchID: branch, PatientID: b.patient, VisitID: visit, DoctorID: b.doctor,
				TariffID: t.TariffID, Qty: 1, At: now, AddedBy: &p.User.ID})
			if errors.Is(err, billing.ErrNoPrice) {
				return httpx.Invalid(validate.Fields{fmt.Sprintf("tests.%d", i): "This test has no active price. Check Settings › Service prices."})
			}
			if err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "lab.ordered", "lab_order", made.ID, map[string]string{"tests": strconv.Itoa(len(ordered)), "priority": b.Priority})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

type itemOut struct {
	ID           uuid.UUID        `json:"id"`
	OrderID      uuid.UUID        `json:"orderId"`
	Number       string           `json:"number"`
	Priority     string           `json:"priority"`
	Patient      patients.Summary `json:"patient"`
	EncounterID  *uuid.UUID       `json:"encounterId"`
	Code         string           `json:"code"`
	Name         string           `json:"name"`
	Section      string           `json:"section"`
	Sample       string           `json:"sample"`
	Status       string           `json:"status"`
	SampleNumber string           `json:"sampleNumber"`
	CollectedAt  *time.Time       `json:"collectedAt"`
	OrderedBy    string           `json:"orderedBy"` // "" : the patient's own request
	Outside      bool             `json:"outside"`
	Note         string           `json:"note"`
	OrderedAt    time.Time        `json:"orderedAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	CancelReason string           `json:"cancelReason"`
	Version      int16            `json:"version"` // newest saved results; 0 for none
	Verified     bool             `json:"verified"`
	Abnormal     bool             `json:"abnormal"`
	Critical     bool             `json:"critical"`
}

// view reads the orders, samples, patients and doctors of items in bulk.
func view(ctx context.Context, tx pgx.Tx, q *labdb.Queries, items []labdb.LabOrderItem, now time.Time) ([]itemOut, error) {
	out := make([]itemOut, 0, len(items))
	if len(items) == 0 {
		return out, nil
	}
	var oids, sids []uuid.UUID
	for _, x := range items {
		if !slices.Contains(oids, x.OrderID) {
			oids = append(oids, x.OrderID)
		}
		if x.SampleID != nil {
			sids = append(sids, *x.SampleID)
		}
	}
	orders, err := q.OrdersByID(ctx, oids)
	if err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	samples, err := q.SamplesByID(ctx, sids)
	if err != nil {
		return nil, fmt.Errorf("samples: %w", err)
	}
	var iids []uuid.UUID
	for _, x := range items {
		iids = append(iids, x.ID)
	}
	latest, err := q.LatestOf(ctx, iids)
	if err != nil {
		return nil, fmt.Errorf("results: %w", err)
	}
	var pids, uids []uuid.UUID
	for _, o := range orders {
		pids = append(pids, o.PatientID)
		if o.DoctorID != nil {
			uids = append(uids, *o.DoctorID)
		}
	}
	pts, err := patients.Many(ctx, tx, pids, now)
	if err != nil {
		return nil, err
	}
	names, err := hospitalauth.NamesOf(ctx, tx, uids)
	if err != nil {
		return nil, err
	}
	for _, x := range items {
		i := slices.IndexFunc(orders, func(o labdb.LabOrder) bool { return o.ID == x.OrderID })
		if i < 0 {
			continue
		}
		o := orders[i]
		v := itemOut{ID: x.ID, OrderID: o.ID, Number: o.Number, Priority: o.Priority, Patient: pts[o.PatientID], EncounterID: o.EncounterID, Code: x.Code, Name: x.Name,
			Section: x.Section, Sample: x.Sample, Status: x.Status, Note: o.Note, OrderedAt: o.CreatedAt, UpdatedAt: x.UpdatedAt, CancelReason: x.CancelReason}
		if o.DoctorID != nil {
			v.OrderedBy = names[*o.DoctorID]
		} else if o.OutsideDoctor != "" {
			v.OrderedBy, v.Outside = o.OutsideDoctor, true
		}
		if x.SampleID != nil {
			if j := slices.IndexFunc(samples, func(sm labdb.LabSample) bool { return sm.ID == *x.SampleID }); j >= 0 {
				v.SampleNumber, v.CollectedAt = samples[j].Number, &samples[j].CollectedAt
			}
		}
		if j := slices.IndexFunc(latest, func(r labdb.LabResult) bool { return r.ItemID == x.ID }); j >= 0 {
			r := latest[j]
			v.Version, v.Verified, v.Abnormal, v.Critical = r.Version, r.VerifiedAt != nil, r.Abnormal, r.Critical
		}
		out = append(out, v)
	}
	return out, nil
}

// handleWorklist: this branch's tests still in the lab, and those finished in the last few days.
func (s *Service) handleWorklist(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	branch, err := here(ctx, "lab:read")
	if err != nil {
		return err
	}
	now := s.Now()
	var out []itemOut
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		rows, err := q.Worklist(ctx, labdb.WorklistParams{BranchID: branch, Since: now.AddDate(0, 0, -recentDays)})
		if err != nil {
			return fmt.Errorf("worklist: %w", err)
		}
		out, err = view(ctx, tx, q, rows, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"items": out, "canWork": p.Can("lab:result"), "canOrder": p.Can("lab:order")})
	return nil
}

// handleOrders: one patient's (patient=) or one consultation's (encounter=) tests, at branches the person may see.
func (s *Service) handleOrders(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	v := r.URL.Query()
	now := s.Now()
	var out []itemOut
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		var orders []labdb.LabOrder
		var err error
		if id, e := uuid.Parse(v.Get("patient")); e == nil {
			orders, err = q.OrdersOfPatient(ctx, id)
		} else if id, e := uuid.Parse(v.Get("encounter")); e == nil {
			orders, err = q.OrdersOfEncounter(ctx, &id)
		} else {
			return httpx.Invalid(validate.Fields{"patient": "Choose a patient."})
		}
		if err != nil {
			return fmt.Errorf("orders: %w", err)
		}
		var ids []uuid.UUID
		for _, o := range orders {
			if p.CanAt("lab:read", &o.BranchID) {
				ids = append(ids, o.ID)
			}
		}
		items, err := q.ItemsOfOrders(ctx, ids)
		if err != nil {
			return fmt.Errorf("items: %w", err)
		}
		slices.SortStableFunc(items, func(a, b labdb.LabOrderItem) int {
			return slices.Index(ids, a.OrderID) - slices.Index(ids, b.OrderID)
		})
		out, err = view(ctx, tx, q, items, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

type doctorOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// handleDoctors: who can be named as asking for a test at the lab desk.
func (s *Service) handleDoctors(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []doctorOut{}
	err := s.in(ctx, func(tx pgx.Tx, _ *labdb.Queries) error {
		roster, err := doctors.Roster(ctx, tx)
		for _, d := range roster {
			out = append(out, doctorOut{d.ID, d.Name})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"doctors": out})
	return nil
}

// item reads a test for a change, holding its order so two people can't collect one tube twice.
func item(ctx context.Context, q *labdb.Queries, r *http.Request, perm string) (labdb.LabOrderItem, error) {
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
	if _, err := q.LockOrder(ctx, x.OrderID); err != nil {
		return x, fmt.Errorf("lock order: %w", err)
	}
	if x, err = q.LockItem(ctx, id); err != nil {
		return x, fmt.Errorf("lock item: %w", err)
	}
	return x, nil
}

type labelOut struct {
	Sample      string           `json:"sample"`
	Kind        string           `json:"kind"`
	Order       string           `json:"order"`
	Priority    string           `json:"priority"`
	Patient     patients.Summary `json:"patient"`
	Tests       []string         `json:"tests"`
	CollectedAt time.Time        `json:"collectedAt"`
}

// handleCollect takes the sample for a test: every test of the order that needs the same kind of
// sample goes in the same tube, under one barcode number.
func (s *Service) handleCollect(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	var label labelOut
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:result")
		if err != nil {
			return err
		}
		if x.Status != "ordered" {
			return errMoved
		}
		o, err := q.Order(ctx, x.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		sm, err := q.SampleOf(ctx, labdb.SampleOfParams{OrderID: o.ID, Sample: x.Sample})
		if errors.Is(err, pgx.ErrNoRows) {
			n, err := q.NextNumber(ctx, "sample")
			if err != nil {
				return fmt.Errorf("next sample: %w", err)
			}
			if sm, err = q.AddSample(ctx, labdb.AddSampleParams{Number: fmt.Sprintf("S%08d", n), OrderID: o.ID, Sample: x.Sample, CollectedBy: p.User.ID, CollectedAt: now}); err != nil {
				return fmt.Errorf("add sample: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("sample: %w", err)
		}
		done, err := q.Collect(ctx, labdb.CollectParams{SampleID: &sm.ID, At: now, OrderID: o.ID, Sample: x.Sample})
		if err != nil {
			return fmt.Errorf("collect: %w", err)
		}
		pt, err := patients.Get(ctx, tx, o.PatientID, now)
		if err != nil {
			return err
		}
		label = labelOut{Sample: sm.Number, Kind: sm.Sample, Order: o.Number, Priority: o.Priority, Patient: pt, CollectedAt: sm.CollectedAt}
		for _, d := range done {
			label.Tests = append(label.Tests, d.Code)
		}
		return s.record(ctx, tx, r, "lab.collected", "lab_sample", sm.ID, map[string]string{"tests": strconv.Itoa(len(done))})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, label)
	return nil
}

func (s *Service) handleStart(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:result")
		if err != nil {
			return err
		}
		if x.Status != "collected" {
			return errMoved
		}
		if _, err := q.Start(ctx, labdb.StartParams{ID: x.ID, StartedBy: &p.User.ID, StartedAt: ptr(s.Now())}); err != nil {
			return fmt.Errorf("start: %w", err)
		}
		return s.record(ctx, tx, r, "lab.started", "lab_item", x.ID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type cancelBody struct {
	Reason string `json:"reason"`
}

func (b *cancelBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

// handleCancel takes back a test before its sample is collected, with its unbilled charge.
func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b cancelBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		x, err := item(ctx, q, r, "lab:order")
		if err != nil {
			return err
		}
		if x.Status != "ordered" {
			return errMoved
		}
		if err := billing.Withdraw(ctx, tx, "lab", x.ID, b.Reason, p.User.ID); errors.Is(err, billing.ErrBilled) {
			return errBilled
		} else if err != nil {
			return err
		}
		if _, err := q.Cancel(ctx, labdb.CancelParams{ID: x.ID, CancelReason: b.Reason, CancelledBy: &p.User.ID, CancelledAt: ptr(s.Now())}); err != nil {
			return fmt.Errorf("cancel: %w", err)
		}
		return s.record(ctx, tx, r, "lab.cancelled", "lab_item", x.ID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func ptr[T any](v T) *T { return &v }
