package appointments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	Visits   = []string{"opd", "followup"}
	Channels = []string{"desk", "phone", "walk_in"} // "online": BookOnline, from the patient portal

	errFinal    = &httpx.Error{Status: http.StatusConflict, Code: "wrong_status", Message: "This appointment has moved on. Reload to see where it is now."}
	errNotMoved = &httpx.Error{Status: http.StatusConflict, Code: "not_booked", Message: "Only an appointment that is still booked can move to another time."}
	errReplay   = &httpx.Error{Status: http.StatusConflict, Code: "already_sent", Message: "This booking was already sent. Reload the list."}
)

type patientOut struct {
	ID    uuid.UUID `json:"id"`
	MRN   string    `json:"mrn"`
	Name  string    `json:"name"`
	Sex   string    `json:"sex"`
	Age   *int      `json:"age"`
	Phone string    `json:"phone"` // last 4 digits
}

type apptOut struct {
	ID           uuid.UUID  `json:"id"`
	Patient      patientOut `json:"patient"`
	DoctorID     uuid.UUID  `json:"doctorId"`
	Doctor       string     `json:"doctor"`
	Specialty    string     `json:"specialty"`
	Room         string     `json:"room"`
	BranchID     uuid.UUID  `json:"branchId"`
	StartsAt     time.Time  `json:"startsAt"`
	EndsAt       time.Time  `json:"endsAt"`
	Day          string     `json:"day"`
	Visit        string     `json:"visit"`
	Channel      string     `json:"channel"`
	Status       string     `json:"status"`
	Token        *int32     `json:"token"`
	Notes        string     `json:"notes"`
	CancelReason string     `json:"cancelReason"`
	Remind       bool       `json:"remind"`
}

type doctorOut struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	Specialty    string     `json:"specialty"`
	Room         string     `json:"room"`
	DepartmentID *uuid.UUID `json:"departmentId"`
}

func last4(phone string) string {
	if len(phone) < 4 {
		return ""
	}
	return phone[len(phone)-4:]
}

// view turns rows into what screens show, reading the patients and doctors once.
func view(ctx context.Context, tx pgx.Tx, rows []appointmentsdb.Appointment, roster []doctors.Info, now time.Time) ([]apptOut, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, a := range rows {
		ids = append(ids, a.PatientID)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	people, err := patients.Many(ctx, tx, slices.Compact(ids), now)
	if err != nil {
		return nil, err
	}
	out := make([]apptOut, 0, len(rows))
	for _, a := range rows {
		p := people[a.PatientID]
		o := apptOut{ID: a.ID, Patient: patientOut{p.ID, p.MRN, p.Name, p.Sex, p.Age, last4(p.Phone)}, DoctorID: a.DoctorID,
			BranchID: a.BranchID, StartsAt: a.StartsAt, EndsAt: a.EndsAt, Day: a.Day.Format(time.DateOnly), Visit: a.Visit, Channel: a.Channel,
			Status: a.Status, Token: a.Token, Notes: a.Notes, CancelReason: a.CancelReason, Remind: a.Remind}
		if i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == a.DoctorID }); i >= 0 {
			o.Doctor, o.Specialty, o.Room = roster[i].Name, roster[i].Specialty, roster[i].Room
		}
		out = append(out, o)
	}
	return out, nil
}

func dateParam(r *http.Request, name string, def time.Time) (time.Time, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return d, httpx.Invalid(validate.Fields{name: "Use a date like 2026-12-15."})
	}
	return d, nil
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	today := dayOf(s.Now())
	from, err := dateParam(r, "from", today)
	if err != nil {
		return err
	}
	days := 1
	if v := r.URL.Query().Get("days"); v != "" {
		if days, err = strconv.Atoi(v); err != nil || days < 1 || days > 7 {
			return httpx.Invalid(validate.Fields{"days": "Show 1 to 7 days."})
		}
	}
	want, err := branchParam(r)
	if err != nil {
		return err
	}
	var body map[string]any
	err = s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		b, err := branch(ctx, tx, want, "appointment:read")
		if err != nil {
			return err
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := q.Between(ctx, appointmentsdb.BetweenParams{BranchID: b.ID, Since: startOf(from), Upto: startOf(from.AddDate(0, 0, days))})
		if err != nil {
			return fmt.Errorf("appointments: %w", err)
		}
		list, err := view(ctx, tx, rows, roster, s.Now())
		if err != nil {
			return err
		}
		docs := []doctorOut{}
		for _, d := range roster {
			if d.HomeBranch != nil && *d.HomeBranch == b.ID || slices.Contains(d.Branches, b.ID) {
				docs = append(docs, doctorOut{d.ID, d.Name, d.Specialty, d.Room, d.DepartmentID})
			}
		}
		body = map[string]any{"branch": b, "today": today.Format(time.DateOnly), "doctors": docs, "appointments": list,
			"can": map[string]bool{"book": p.CanAt("appointment:create", &b.ID), "cancel": p.CanAt("appointment:cancel", &b.ID), "run": p.CanAt("queue:run", &b.ID)}}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

type slotOut struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Branch uuid.UUID `json:"branchId"`
	Taken  bool      `json:"taken"`
}

// freeAt reads the doctor's slots on day with booked ones marked.
func (s *Service) slotsOf(ctx context.Context, tx pgx.Tx, q *appointmentsdb.Queries, doctor uuid.UUID, day time.Time) ([]slotOut, error) {
	slots, err := s.Doctors.Slots(ctx, tx, doctor, nil, day)
	if err != nil {
		return nil, err
	}
	taken, err := q.Taken(ctx, appointmentsdb.TakenParams{DoctorID: doctor, Since: startOf(day), Upto: startOf(day.AddDate(0, 0, 1))})
	if err != nil {
		return nil, fmt.Errorf("taken: %w", err)
	}
	out := make([]slotOut, 0, len(slots))
	for _, x := range slots {
		out = append(out, slotOut{x.Start, x.End, x.Branch, slices.ContainsFunc(taken, x.Start.Equal)})
	}
	return out, nil
}

func inRoster(ctx context.Context, tx pgx.Tx, id uuid.UUID) (doctors.Info, error) {
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return doctors.Info{}, err
	}
	i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == id })
	if i < 0 {
		return doctors.Info{}, errNoDoctor
	}
	return roster[i], nil
}

func (s *Service) handleSlots(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	doctor, err := uuid.Parse(r.URL.Query().Get("doctor"))
	if err != nil {
		return errNoDoctor
	}
	day, err := dateParam(r, "date", dayOf(s.Now()))
	if err != nil {
		return err
	}
	want, err := branchParam(r)
	if err != nil {
		return err
	}
	out := []slotOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		if _, err := inRoster(ctx, tx, doctor); err != nil {
			return err
		}
		all, err := s.slotsOf(ctx, tx, q, doctor, day)
		if err != nil {
			return err
		}
		for _, x := range all {
			if (want == nil || x.Branch == *want) && p.CanAt("appointment:create", &x.Branch) {
				out = append(out, x)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"slots": out})
	return nil
}

type bookBody struct {
	Key       string `json:"key"`
	PatientID string `json:"patientId"`
	DoctorID  string `json:"doctorId"`
	StartsAt  string `json:"startsAt"`
	Visit     string `json:"visit"`
	Channel   string `json:"channel"`
	Notes     string `json:"notes"`
	Notify    bool   `json:"notify"`

	key, patient, doctor uuid.UUID
	start                time.Time
}

func uuidField(f validate.Fields, name, v string, problem string) uuid.UUID {
	id, err := uuid.Parse(v)
	if err != nil {
		f.Add(name, problem)
	}
	return id
}

func startField(f validate.Fields, v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		f.Add("startsAt", "Pick a time slot.")
	}
	return t
}

func (b *bookBody) Validate(f validate.Fields) {
	b.key = uuidField(f, "key", b.Key, "Reload the form and try again.")
	b.patient = uuidField(f, "patientId", b.PatientID, "Choose the patient.")
	b.doctor = uuidField(f, "doctorId", b.DoctorID, "Choose a doctor.")
	b.start = startField(f, b.StartsAt)
	f.OneOf("visit", &b.Visit, Visits...)
	f.OneOf("channel", &b.Channel, Channels...)
	f.Optional("notes", &b.Notes, 300)
}

// sent is what a message needs after the transaction ends.
type sent struct {
	template string
	phone    string
	data     map[string]string
}

func (s *Service) message(template string, p patients.Summary, doctor string, start time.Time, hospital string) *sent {
	at := start.In(india)
	return &sent{template, p.Phone, map[string]string{"name": p.Name, "doctor": doctor, "date": at.Format("Mon, 2 Jan"),
		"time": at.Format("3:04 pm"), "hospital": hospital}}
}

// deliver sends m through the hospital's appointment channel; false when it couldn't be queued.
func (s *Service) deliver(ctx context.Context, t uuid.UUID, m *sent) bool {
	if m == nil || s.Messages == nil {
		return false
	}
	_, err := s.Messages.Send(ctx, t, notify.Message{Purpose: "appointment", Template: m.template, Phone: m.phone, Data: m.data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.WarnContext(ctx, "appointment message not queued", "template", m.template, "err", err)
	}
	return err == nil
}

type replayed struct{ a appointmentsdb.Appointment }

func (replayed) Error() string { return "replayed" }

func (s *Service) handleBook(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	var b bookBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	day := dayOf(b.start)
	var made appointmentsdb.Appointment
	var msg *sent
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		if err := lockDay(ctx, q, t.ID, b.doctor, day); err != nil {
			return err
		}
		if old, err := q.ByClientKey(ctx, b.key); err == nil {
			return replayed{old}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		pt, err := patients.Get(ctx, tx, b.patient, now)
		if errors.Is(err, patients.ErrNoPatient) {
			return errNoPatient
		} else if err != nil {
			return err
		}
		doc, err := inRoster(ctx, tx, b.doctor)
		if err != nil {
			return err
		}
		slots, err := s.Doctors.Slots(ctx, tx, b.doctor, nil, day)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(slots, func(x doctors.Slot) bool { return x.Start.Equal(b.start) })
		if i < 0 {
			return errSlotGone
		}
		slot := slots[i]
		if _, err := branch(ctx, tx, &slot.Branch, "appointment:create"); err != nil {
			return err
		}
		walkIn := b.Channel == "walk_in"
		if walkIn && !day.Equal(dayOf(now)) {
			return errNotToday
		}
		made, err = q.Book(ctx, appointmentsdb.BookParams{BranchID: slot.Branch, PatientID: pt.ID, DoctorID: doc.ID, StartsAt: slot.Start,
			EndsAt: slot.End, Day: day, Visit: b.Visit, Channel: b.Channel, Notes: b.Notes, Remind: b.Notify,
			Reminded: remindedFor(slot.Start, now), ClientKey: b.key, CreatedBy: &p.User.ID})
		switch {
		case unique(err, "one_booking_a_slot"):
			return errSlotTaken
		case unique(err, "appointments_tenant_id_client_key_key"):
			return errReplay
		case err != nil:
			return fmt.Errorf("book: %w", err)
		}
		if err := s.event(ctx, q, made, Booked, "", &p.User.ID); err != nil {
			return err
		}
		if walkIn {
			if made, err = s.move(ctx, tx, made, CheckedIn, "", &p.User.ID); err != nil {
				return err
			}
		}
		if b.Notify {
			msg = s.message(BookedTemplate, pt, doc.Name, made.StartsAt, t.Name)
		}
		return s.record(ctx, tx, r, "booked", made.ID, map[string]string{"channel": b.Channel, "visit": b.Visit})
	})
	var again replayed
	if errors.As(err, &again) {
		httpx.Write(w, http.StatusOK, map[string]any{"id": again.a.ID, "token": again.a.Token, "notified": false})
		return nil
	}
	if err != nil {
		return err
	}
	s.changed(ctx, t.ID, made.BranchID)
	httpx.Write(w, http.StatusCreated, map[string]any{"id": made.ID, "token": made.Token, "notified": s.deliver(ctx, t.ID, msg)})
	return nil
}

// move changes a's status, giving it a token at check-in. The caller holds the doctor's day lock
// for check-in and calls.
func (s *Service) move(ctx context.Context, tx pgx.Tx, a appointmentsdb.Appointment, to, reason string, by *uuid.UUID) (appointmentsdb.Appointment, error) {
	q := appointmentsdb.New(tx)
	if !CanMove(a.Status, to) {
		return a, errFinal
	}
	if to == CheckedIn {
		n, err := q.NextToken(ctx, appointmentsdb.NextTokenParams{DoctorID: a.DoctorID, Day: a.Day})
		if err != nil {
			return a, fmt.Errorf("next token: %w", err)
		}
		a.Token = &n
	}
	if to == Cancelled {
		a.CancelReason = reason
	}
	a.Status = to
	if err := q.SetStatus(ctx, appointmentsdb.SetStatusParams{ID: a.ID, Status: to, Token: a.Token, CancelReason: a.CancelReason}); err != nil {
		return a, fmt.Errorf("set status: %w", err)
	}
	if to == Completed {
		for _, f := range s.OnComplete {
			if err := f(ctx, tx, visitOf(a)); err != nil {
				return a, err
			}
		}
	}
	return a, s.event(ctx, q, a, to, reason, by)
}

// call sends a to the doctor; whoever was with that doctor is done.
func (s *Service) call(ctx context.Context, tx pgx.Tx, a appointmentsdb.Appointment, by *uuid.UUID) (appointmentsdb.Appointment, error) {
	q := appointmentsdb.New(tx)
	inside, err := q.WithDoctor(ctx, appointmentsdb.WithDoctorParams{DoctorID: a.DoctorID, Day: a.Day})
	if err != nil {
		return a, fmt.Errorf("with doctor: %w", err)
	}
	for _, x := range inside {
		if _, err := s.move(ctx, tx, x, Completed, "", by); err != nil {
			return a, err
		}
	}
	return s.move(ctx, tx, a, WithDoctor, "", by)
}

var stepAction = map[string]string{CheckedIn: "checked_in", NoShow: "no_show", WithDoctor: "called", Completed: "completed"}

func (s *Service) handleStep(to string) func(http.ResponseWriter, *http.Request) error {
	perm := map[string]string{CheckedIn: "appointment:create", NoShow: "appointment:create", WithDoctor: "queue:run", Completed: "queue:run"}[to]
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
		now := s.Now()
		var a appointmentsdb.Appointment
		err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
			var err error
			if a, err = appt(ctx, q, r, perm); err != nil {
				return err
			}
			if !CanMove(a.Status, to) {
				return errFinal
			}
			switch to {
			case CheckedIn, WithDoctor:
				if !a.Day.Equal(dayOf(now)) {
					return errNotToday
				}
				// Lock, then read again: another desk may have called or checked in meanwhile.
				if err := lockDay(ctx, q, t.ID, a.DoctorID, a.Day); err != nil {
					return err
				}
				if a, err = appt(ctx, q, r, perm); err != nil {
					return err
				}
			case NoShow:
				if a.StartsAt.After(now) {
					return errTooEarly
				}
			}
			if to == WithDoctor {
				a, err = s.call(ctx, tx, a, &p.User.ID)
			} else {
				a, err = s.move(ctx, tx, a, to, "", &p.User.ID)
			}
			if err != nil {
				return err
			}
			return s.record(ctx, tx, r, stepAction[to], a.ID, nil)
		})
		if err != nil {
			return err
		}
		s.changed(ctx, t.ID, a.BranchID)
		httpx.Write(w, http.StatusOK, map[string]any{"id": a.ID, "status": a.Status, "token": a.Token})
		return nil
	}
}

type callBody struct {
	DoctorID string `json:"doctorId"`
	BranchID string `json:"branchId"`

	doctor, branch uuid.UUID
}

func (b *callBody) Validate(f validate.Fields) {
	b.doctor = uuidField(f, "doctorId", b.DoctorID, "Choose a doctor.")
	b.branch = uuidField(f, "branchId", b.BranchID, "Choose the branch.")
}

func (s *Service) handleCallNext(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	var b callBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	today := dayOf(s.Now())
	var a appointmentsdb.Appointment
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		if _, err := branch(ctx, tx, &b.branch, "queue:run"); err != nil {
			return err
		}
		if _, err := inRoster(ctx, tx, b.doctor); err != nil {
			return err
		}
		if err := lockDay(ctx, q, t.ID, b.doctor, today); err != nil {
			return err
		}
		var err error
		a, err = q.NextWaiting(ctx, appointmentsdb.NextWaitingParams{DoctorID: b.doctor, Day: today, BranchID: b.branch})
		if errors.Is(err, pgx.ErrNoRows) {
			return errQueueEmpty
		} else if err != nil {
			return fmt.Errorf("next waiting: %w", err)
		}
		if a, err = s.call(ctx, tx, a, &p.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "called", a.ID, nil)
	})
	if err != nil {
		return err
	}
	s.changed(ctx, t.ID, a.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"id": a.ID, "status": a.Status, "token": a.Token})
	return nil
}

type moveBody struct {
	StartsAt string `json:"startsAt"`
	start    time.Time
}

func (b *moveBody) Validate(f validate.Fields) { b.start = startField(f, b.StartsAt) }

func (s *Service) handleMove(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	var b moveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now, day := s.Now(), dayOf(b.start)
	var a appointmentsdb.Appointment
	var msg *sent
	var was uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		var err error
		if a, err = appt(ctx, q, r, "appointment:create"); err != nil {
			return err
		}
		if a.Status != Booked {
			return errNotMoved
		}
		if err := lockDay(ctx, q, t.ID, a.DoctorID, day); err != nil {
			return err
		}
		slots, err := s.Doctors.Slots(ctx, tx, a.DoctorID, nil, day)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(slots, func(x doctors.Slot) bool { return x.Start.Equal(b.start) })
		if i < 0 {
			return errSlotGone
		}
		slot := slots[i]
		if _, err := branch(ctx, tx, &slot.Branch, "appointment:create"); err != nil {
			return err
		}
		from := a.StartsAt
		was = a.BranchID
		a.StartsAt, a.EndsAt, a.Day, a.BranchID = slot.Start, slot.End, day, slot.Branch
		err = q.Move(ctx, appointmentsdb.MoveParams{ID: a.ID, StartsAt: slot.Start, EndsAt: slot.End, Day: day, Reminded: remindedFor(slot.Start, now), BranchID: slot.Branch})
		switch {
		case unique(err, "one_booking_a_slot"):
			return errSlotTaken
		case err != nil:
			return fmt.Errorf("move: %w", err)
		}
		if err := s.event(ctx, q, a, Booked, "moved from "+from.In(india).Format("2 Jan 15:04"), &p.User.ID); err != nil {
			return err
		}
		if a.Remind {
			pt, err := patients.Get(ctx, tx, a.PatientID, now)
			if err != nil {
				return err
			}
			doc, err := inRoster(ctx, tx, a.DoctorID)
			if err != nil {
				return err
			}
			msg = s.message(MovedTemplate, pt, doc.Name, a.StartsAt, t.Name)
		}
		return s.record(ctx, tx, r, "moved", a.ID, map[string]string{"from": from.Format(time.RFC3339), "to": a.StartsAt.Format(time.RFC3339)})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, t.ID, a.BranchID)
	if was != a.BranchID {
		s.changed(ctx, t.ID, was)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"id": a.ID, "notified": s.deliver(ctx, t.ID, msg)})
	return nil
}

type cancelBody struct {
	Reason string `json:"reason"`
}

func (b *cancelBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	var b cancelBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var a appointmentsdb.Appointment
	var msg *sent
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		var err error
		if a, err = appt(ctx, q, r, "appointment:cancel"); err != nil {
			return err
		}
		if a, err = s.move(ctx, tx, a, Cancelled, b.Reason, &p.User.ID); err != nil {
			return err
		}
		if a.Remind && a.StartsAt.After(now) {
			pt, err := patients.Get(ctx, tx, a.PatientID, now)
			if err != nil {
				return err
			}
			doc, err := inRoster(ctx, tx, a.DoctorID)
			if err != nil {
				return err
			}
			msg = s.message(CancelledTemplate, pt, doc.Name, a.StartsAt, t.Name)
		}
		return s.record(ctx, tx, r, "cancelled", a.ID, nil)
	})
	if err != nil {
		return err
	}
	s.changed(ctx, t.ID, a.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"id": a.ID, "notified": s.deliver(ctx, t.ID, msg)})
	return nil
}

type eventOut struct {
	Status   string    `json:"status"`
	StartsAt time.Time `json:"startsAt"`
	Reason   string    `json:"reason"`
	By       string    `json:"by"` // empty: the nightly job
	At       time.Time `json:"at"`
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		id, ok := idParam(r)
		if !ok {
			return errNoAppt
		}
		a, err := q.Appointment(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt("appointment:read", &a.BranchID) {
			return errNoAppt
		} else if err != nil {
			return fmt.Errorf("appointment: %w", err)
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		one, err := view(ctx, tx, []appointmentsdb.Appointment{a}, roster, s.Now())
		if err != nil {
			return err
		}
		evs, err := q.Events(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("events: %w", err)
		}
		people, err := hospitalauth.People(ctx, tx)
		if err != nil {
			return err
		}
		out := make([]eventOut, 0, len(evs))
		for _, e := range evs {
			o := eventOut{Status: e.Status, StartsAt: e.StartsAt, Reason: e.Reason, At: e.At}
			if e.ByPortal {
				o.By = "Patient portal"
			}
			if e.ByUser != nil {
				if i := slices.IndexFunc(people, func(x hospitalauth.Person) bool { return x.ID == *e.ByUser }); i >= 0 {
					o.By = people[i].Name
				}
			}
			out = append(out, o)
		}
		body = map[string]any{"appointment": one[0], "events": out}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}
