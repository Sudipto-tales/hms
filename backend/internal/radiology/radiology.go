// Package radiology is imaging (step 19c): orders from a consultation or the desk, the scan and its
// images, and the radiologist's signed report, shared with the patient by a 30-day link.
package radiology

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
	"hms/internal/billing"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/doctors"
	"hms/internal/encounters"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/personal"
	"hms/internal/radiology/radiologydb"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// recentDays: reported and cancelled studies stay on the worklist this long.
const recentDays = 3

var (
	Modalities = []string{"xray", "ct", "mri", "usg", "other"}
	rooms      = map[string]string{"xray": "X-Ray room", "ct": "CT suite", "mri": "MRI bay", "usg": "USG room", "other": ""}
)

var (
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
	errNoOrder   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This study isn't in your list."}
	errNoPatient = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errNoDoctor  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This doctor isn't in your list."}
	errEncounter = &httpx.Error{Status: http.StatusConflict, Code: "wrong_encounter", Message: "This consultation is for another patient."}
	errMoved     = &httpx.Error{Status: http.StatusConflict, Code: "moved_on", Message: "Someone else moved this study on meanwhile. Reload the list."}
	errBilled    = &httpx.Error{Status: http.StatusConflict, Code: "already_billed", Message: "This study is already on a bill. Cancel it from Billing with a credit note."}
)

// Messages is how reports and critical alerts go out (notify.Service).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB       *db.DB
	Gate     access.Gate
	Messages Messages
	Bell     personal.Bell
	Box      *crypto.Box
	Tenants  *tenant.Service
	Files    *files.Store
	Room     func(ctx context.Context, tx pgx.Tx, t tenant.Tenant, size int64) error // storage left (usage.Room)
	Now      func() time.Time
}

func Open(data *db.DB, gate access.Gate, messages Messages, box *crypto.Box, tenants *tenant.Service) *Service {
	return &Service{DB: data, Gate: gate, Messages: messages, Box: box, Tenants: tenants, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("radiology", s.Gate)
	order, read, work, sign := access.Can("rad:order"), access.Can("rad:read"), access.Can("rad:work"), access.Can("rad:report")
	in.Handle(http.MethodGet, "/radiology/form", order, s.handleForm)
	in.Handle(http.MethodPost, "/radiology/orders", order, s.handleOrder)
	in.Handle(http.MethodGet, "/radiology/orders", read, s.handleOrders)
	in.Handle(http.MethodGet, "/radiology/worklist", read, s.handleWorklist)
	in.Handle(http.MethodGet, "/radiology/orders/{id}", read, s.handleStudy)
	in.Handle(http.MethodPost, "/radiology/orders/{id}/start", work, s.handleMove("scheduled", "scanning"))
	in.Handle(http.MethodPost, "/radiology/orders/{id}/done", work, s.handleMove("scanning", "awaiting_report"))
	in.Handle(http.MethodPost, "/radiology/orders/{id}/cancel", order, s.handleCancel)
	in.Handle(http.MethodPost, "/radiology/orders/{id}/images", work, s.handleImage)
	in.Handle(http.MethodGet, "/radiology/images/{id}", read, s.handleImageLink)
	in.Handle(http.MethodPost, "/radiology/orders/{id}/report", sign, s.handleSign)
	in.Handle(http.MethodGet, "/radiology/orders/{id}/report", read, s.handleReport)
	in.Handle(http.MethodPost, "/radiology/report", access.Public(), s.handlePublicReport)
	in.Handle(http.MethodGet, "/radiology/critical", read, s.handleCriticals)
	in.Handle(http.MethodPost, "/radiology/reports/{id}/ack", order, s.handleAck)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *radiologydb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, radiologydb.New(tx)) })
}

// record never puts findings in the log: the target says which study.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: "rad_order", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func here(ctx context.Context, perm string) (uuid.UUID, error) {
	p := hospitalauth.From(ctx)
	if p.Branch == nil || !p.CanAt(perm, p.Branch) {
		return uuid.Nil, errNoBranch
	}
	return *p.Branch, nil
}

type serviceOut struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	PricePaise int64     `json:"pricePaise"`
}

type doctorOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// handleForm: the active price-list services (Billing on) and the hospital's doctors, for the order form.
func (s *Service) handleForm(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	leave, off := s.Gate(r, "billing")
	if off == nil {
		defer leave()
	}
	services, docs := []serviceOut{}, []doctorOut{}
	err := s.in(ctx, func(tx pgx.Tx, _ *radiologydb.Queries) error {
		b := uuid.Nil
		if p := hospitalauth.From(ctx).Branch; p != nil {
			b = *p
		}
		ps, err := settings.PricesAt(ctx, tx, b)
		if err != nil {
			return err
		}
		for _, p := range ps {
			if p.Active {
				services = append(services, serviceOut{p.ID, p.Code, p.Name, p.PricePaise})
			}
		}
		roster, err := doctors.Roster(ctx, tx)
		for _, d := range roster {
			docs = append(docs, doctorOut{d.ID, d.Name})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"services": services, "doctors": docs, "billing": off == nil, "modalities": Modalities, "rooms": rooms})
	return nil
}

type orderBody struct {
	Key           string `json:"key"`
	PatientID     string `json:"patientId"`
	EncounterID   string `json:"encounterId"`
	DoctorID      string `json:"doctorId"`
	OutsideDoctor string `json:"outsideDoctor"`
	Modality      string `json:"modality"`
	Study         string `json:"study"`
	TariffID      string `json:"tariffId"`
	Contrast      bool   `json:"contrast"`
	Priority      string `json:"priority"`
	SlotAt        string `json:"slotAt"`
	Room          string `json:"room"`
	Note          string `json:"note"`

	key, patient              uuid.UUID
	encounter, doctor, tariff *uuid.UUID
	slot                      time.Time
}

func parseID(f validate.Fields, field, v, problem string, required bool) *uuid.UUID {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			f.Add(field, problem)
		}
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		f.Add(field, problem)
		return nil
	}
	return &id
}

func (b *orderBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the form and try again.", true); k != nil {
		b.key = *k
	}
	if p := parseID(f, "patientId", b.PatientID, "Choose a patient.", true); p != nil {
		b.patient = *p
	}
	b.encounter = parseID(f, "encounterId", b.EncounterID, "Reload the consultation and try again.", false)
	b.doctor = parseID(f, "doctorId", b.DoctorID, "Choose a doctor from the list.", false)
	b.tariff = parseID(f, "tariffId", b.TariffID, "Choose the service from the price list.", false)
	f.Optional("outsideDoctor", &b.OutsideDoctor, 80)
	if b.doctor != nil && b.OutsideDoctor != "" {
		f.Add("outsideDoctor", "Choose the hospital's doctor or type an outside one, not both.")
	}
	f.OneOf("modality", &b.Modality, Modalities...)
	f.Text("study", &b.Study, 80)
	f.OneOf("priority", &b.Priority, "routine", "urgent")
	f.Optional("room", &b.Room, 40)
	f.Note("note", &b.Note, 200)
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(b.SlotAt))
	if err != nil {
		f.Add("slotAt", "Choose the date and time of the scan.")
	}
	b.slot = t
}

// handleOrder books a study. From a consultation the consultation's doctor asks for it; at the desk, a
// hospital doctor, an outside doctor or the patient. With Billing on, it posts its charge at once.
func (s *Service) handleOrder(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b orderBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "rad:order")
	if err != nil {
		return err
	}
	bill := false
	if leave, off := s.Gate(r, "billing"); off == nil {
		defer leave()
		bill = true
	}
	now := s.Now()
	if b.slot.Before(now.Add(-24*time.Hour)) || b.slot.After(now.AddDate(0, 0, 90)) {
		return httpx.Invalid(validate.Fields{"slotAt": "Choose a time from today to 90 days ahead."})
	}
	if bill && b.tariff == nil {
		return httpx.Invalid(validate.Fields{"tariffId": "Choose the service it is billed as."})
	}
	if b.Room == "" {
		b.Room = rooms[b.Modality]
	}
	var made radiologydb.RadOrder
	status := http.StatusCreated
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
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
		if !bill {
			b.tariff = nil
		} else {
			ps, err := settings.PricesAt(ctx, tx, branch)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(ps, func(x settings.Price) bool { return x.ID == *b.tariff && x.Active }) {
				return httpx.Invalid(validate.Fields{"tariffId": "This service has no active price. Check Settings › Service prices."})
			}
		}
		n, err := q.NextNumber(ctx)
		if err != nil {
			return fmt.Errorf("next number: %w", err)
		}
		made, err = q.AddOrder(ctx, radiologydb.AddOrderParams{Number: fmt.Sprintf("RAD-%06d", n), BranchID: branch, PatientID: b.patient, EncounterID: b.encounter,
			VisitID: visit, DoctorID: b.doctor, OutsideDoctor: b.OutsideDoctor, Modality: b.Modality, Study: b.Study, TariffID: b.tariff, Contrast: b.Contrast,
			Priority: b.Priority, SlotAt: b.slot, Room: b.Room, Note: b.Note, ClientKey: b.key, CreatedBy: p.User.ID, CreatedAt: now})
		if err != nil {
			return fmt.Errorf("add order: %w", err)
		}
		if bill {
			err = billing.Post(ctx, tx, billing.Posted{Source: "radiology", Ref: made.ID, BranchID: branch, PatientID: b.patient, VisitID: visit, DoctorID: b.doctor,
				TariffID: *b.tariff, Qty: 1, At: now, AddedBy: &p.User.ID})
			if errors.Is(err, billing.ErrNoPrice) {
				return httpx.Invalid(validate.Fields{"tariffId": "This service has no active price. Check Settings › Service prices."})
			}
			if err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "radiology.ordered", made.ID, map[string]string{"modality": b.Modality, "priority": b.Priority})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

type orderOut struct {
	ID           uuid.UUID        `json:"id"`
	Number       string           `json:"number"`
	Patient      patients.Summary `json:"patient"`
	EncounterID  *uuid.UUID       `json:"encounterId"`
	Modality     string           `json:"modality"`
	Study        string           `json:"study"`
	Contrast     bool             `json:"contrast"`
	Priority     string           `json:"priority"`
	SlotAt       time.Time        `json:"slotAt"`
	Room         string           `json:"room"`
	Note         string           `json:"note"`
	Status       string           `json:"status"`
	OrderedBy    string           `json:"orderedBy"`
	Outside      bool             `json:"outside"`
	CancelReason string           `json:"cancelReason"`
	OrderedAt    time.Time        `json:"orderedAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	Critical     bool             `json:"critical"` // the newest signed report
	Version      int16            `json:"version"`
}

func view(ctx context.Context, tx pgx.Tx, q *radiologydb.Queries, orders []radiologydb.RadOrder, now time.Time) ([]orderOut, error) {
	out := make([]orderOut, 0, len(orders))
	if len(orders) == 0 {
		return out, nil
	}
	var pids, uids, oids []uuid.UUID
	for _, o := range orders {
		pids, oids = append(pids, o.PatientID), append(oids, o.ID)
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
	latest, err := q.LatestReports(ctx, oids)
	if err != nil {
		return nil, fmt.Errorf("reports: %w", err)
	}
	for _, o := range orders {
		v := orderOut{ID: o.ID, Number: o.Number, Patient: pts[o.PatientID], EncounterID: o.EncounterID, Modality: o.Modality, Study: o.Study, Contrast: o.Contrast,
			Priority: o.Priority, SlotAt: o.SlotAt, Room: o.Room, Note: o.Note, Status: o.Status, CancelReason: o.CancelReason, OrderedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
		if o.DoctorID != nil {
			v.OrderedBy = names[*o.DoctorID]
		} else if o.OutsideDoctor != "" {
			v.OrderedBy, v.Outside = o.OutsideDoctor, true
		}
		if i := slices.IndexFunc(latest, func(r radiologydb.RadReport) bool { return r.OrderID == o.ID }); i >= 0 {
			v.Critical, v.Version = latest[i].Critical, latest[i].Version
		}
		out = append(out, v)
	}
	return out, nil
}

// handleWorklist: this branch's studies not yet reported, and those finished in the last few days.
func (s *Service) handleWorklist(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	branch, err := here(ctx, "rad:read")
	if err != nil {
		return err
	}
	now := s.Now()
	var out []orderOut
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		rows, err := q.Worklist(ctx, radiologydb.WorklistParams{BranchID: branch, Since: now.AddDate(0, 0, -recentDays)})
		if err != nil {
			return fmt.Errorf("worklist: %w", err)
		}
		out, err = view(ctx, tx, q, rows, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"orders": out, "canWork": p.Can("rad:work"), "canReport": p.Can("rad:report"), "canOrder": p.Can("rad:order")})
	return nil
}

// handleOrders: one patient's (patient=) or one consultation's (encounter=) studies, at branches the person may see.
func (s *Service) handleOrders(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	v := r.URL.Query()
	now := s.Now()
	var out []orderOut
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		var rows []radiologydb.RadOrder
		var err error
		if id, e := uuid.Parse(v.Get("patient")); e == nil {
			rows, err = q.OrdersOfPatient(ctx, id)
		} else if id, e := uuid.Parse(v.Get("encounter")); e == nil {
			rows, err = q.OrdersOfEncounter(ctx, &id)
		} else {
			return httpx.Invalid(validate.Fields{"patient": "Choose a patient."})
		}
		if err != nil {
			return fmt.Errorf("orders: %w", err)
		}
		rows = slices.DeleteFunc(rows, func(o radiologydb.RadOrder) bool { return !p.CanAt("rad:read", &o.BranchID) })
		out, err = view(ctx, tx, q, rows, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"orders": out})
	return nil
}

// study reads an order the person may see with perm at its branch; lock holds it for a change.
func study(ctx context.Context, q *radiologydb.Queries, r *http.Request, perm string, lock bool) (radiologydb.RadOrder, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return radiologydb.RadOrder{}, errNoOrder
	}
	o, err := q.Order(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &o.BranchID) {
		return o, errNoOrder
	}
	if err != nil {
		return o, fmt.Errorf("order: %w", err)
	}
	if lock {
		if o, err = q.LockOrder(ctx, id); err != nil {
			return o, fmt.Errorf("lock: %w", err)
		}
	}
	return o, nil
}

func (s *Service) handleMove(from, to string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
			o, err := study(ctx, q, r, "rad:work", true)
			if err != nil {
				return err
			}
			if o.Status != from {
				return errMoved
			}
			if _, err := q.Move(ctx, radiologydb.MoveParams{ID: o.ID, Status: to, UpdatedAt: s.Now()}); err != nil {
				return fmt.Errorf("move: %w", err)
			}
			return s.record(ctx, tx, r, "radiology."+to, o.ID, nil)
		})
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

type cancelBody struct {
	Reason string `json:"reason"`
}

func (b *cancelBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

// handleCancel takes back a study before the scan, with its unbilled charge.
func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b cancelBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		o, err := study(ctx, q, r, "rad:order", true)
		if err != nil {
			return err
		}
		if o.Status != "scheduled" {
			return errMoved
		}
		if err := billing.Withdraw(ctx, tx, "radiology", o.ID, b.Reason, p.User.ID); errors.Is(err, billing.ErrBilled) {
			return errBilled
		} else if err != nil {
			return err
		}
		if _, err := q.Cancel(ctx, radiologydb.CancelParams{ID: o.ID, CancelReason: b.Reason, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("cancel: %w", err)
		}
		return s.record(ctx, tx, r, "radiology.cancelled", o.ID, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
