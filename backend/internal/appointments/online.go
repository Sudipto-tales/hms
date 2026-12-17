package appointments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
	"hms/internal/doctors"
	"hms/internal/httpx"
	"hms/internal/patients"
	"hms/internal/tenant"
)

// What a patient may do on the portal (step 23). The portal has already checked that the patient is
// theirs; every function here takes that patient and touches no one else's appointment.

const (
	// OnlineDays is how far ahead a patient may book.
	OnlineDays = 60
	// maxOnline keeps one person from filling a doctor's day.
	maxOnline = 3

	onlineCancel = "Cancelled by the patient on the portal"
)

var (
	errTooMany  = &httpx.Error{Status: http.StatusConflict, Code: "too_many_bookings", Message: "You already have 3 visits booked online. Cancel one, or call the hospital to book more."}
	errSameDay  = &httpx.Error{Status: http.StatusConflict, Code: "already_booked", Message: "There is already a visit with this doctor on that day. Change its time instead."}
	errTooFar   = &httpx.Error{Status: http.StatusConflict, Code: "too_far", Message: "You can book up to 60 days ahead."}
	errTooLate  = &httpx.Error{Status: http.StatusConflict, Code: "too_late", Message: "This visit can't be changed any more. Please call the hospital."}
	errOnlineNo = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This appointment isn't in your list."}
)

// OnlineVisit leaves out what is the hospital's own: desk notes, who booked, cancel reasons.
type OnlineVisit struct {
	ID        uuid.UUID `json:"id"`
	DoctorID  uuid.UUID `json:"doctorId"`
	Doctor    string    `json:"doctor"`
	Specialty string    `json:"specialty"`
	Branch    string    `json:"branch"`
	StartsAt  time.Time `json:"startsAt"`
	Status    string    `json:"status"`
	Token     *int32    `json:"token"`
	CanChange bool      `json:"canChange"`
}

// After is what to do once the caller's transaction is saved: refresh screens, send the message.
// Nil: nothing changed (a repeated request).
type After func(ctx context.Context)

func online(ctx context.Context, tx pgx.Tx, rows []appointmentsdb.Appointment, now time.Time) ([]OnlineVisit, error) {
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return nil, err
	}
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]OnlineVisit, 0, len(rows))
	for _, a := range rows {
		v := OnlineVisit{ID: a.ID, DoctorID: a.DoctorID, StartsAt: a.StartsAt, Status: a.Status, Token: a.Token, CanChange: a.Status == Booked && a.StartsAt.After(now)}
		if i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == a.DoctorID }); i >= 0 {
			v.Doctor, v.Specialty = roster[i].Name, roster[i].Specialty
		}
		if i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return b.ID == a.BranchID }); i >= 0 {
			v.Branch = bs[i].Name
		}
		out = append(out, v)
	}
	return out, nil
}

// OfPatient lists a patient's appointments, newest first.
func OfPatient(ctx context.Context, tx pgx.Tx, patient uuid.UUID, now time.Time) ([]OnlineVisit, error) {
	rows, err := appointmentsdb.New(tx).OfPatient(ctx, patient)
	if err != nil {
		return nil, fmt.Errorf("of patient: %w", err)
	}
	return online(ctx, tx, rows, now)
}

// OnlineSlot is a free time; taken ones are never shown to patients.
type OnlineSlot struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Branch string    `json:"branch"`
}

// OnlineSlots lists a doctor's free times on day at the branches that are open.
func (s *Service) OnlineSlots(ctx context.Context, tx pgx.Tx, doctor uuid.UUID, day time.Time) ([]OnlineSlot, error) {
	out := []OnlineSlot{}
	if day.After(dayOf(s.Now()).AddDate(0, 0, OnlineDays)) {
		return out, nil
	}
	if _, err := inRoster(ctx, tx, doctor); err != nil {
		return nil, err
	}
	all, err := s.slotsOf(ctx, tx, appointmentsdb.New(tx), doctor, day)
	if err != nil {
		return nil, err
	}
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		if i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return b.ID == x.Branch && b.Active }); i >= 0 && !x.Taken {
			out = append(out, OnlineSlot{x.Start, x.End, bs[i].Name})
		}
	}
	return out, nil
}

// onlineSlot finds the doctor's slot that starts at start, at a branch that is open.
func (s *Service) onlineSlot(ctx context.Context, tx pgx.Tx, doctor uuid.UUID, start time.Time) (doctors.Slot, error) {
	day := dayOf(start)
	if day.After(dayOf(s.Now()).AddDate(0, 0, OnlineDays)) {
		return doctors.Slot{}, errTooFar
	}
	slots, err := s.Doctors.Slots(ctx, tx, doctor, nil, day)
	if err != nil {
		return doctors.Slot{}, err
	}
	i := slices.IndexFunc(slots, func(x doctors.Slot) bool { return x.Start.Equal(start) })
	if i < 0 {
		return doctors.Slot{}, errSlotGone
	}
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return doctors.Slot{}, err
	}
	if !slices.ContainsFunc(bs, func(b tenant.Branch) bool { return b.ID == slots[i].Branch && b.Active }) {
		return doctors.Slot{}, errSlotGone
	}
	return slots[i], nil
}

// Online is a booking made on the portal.
type Online struct {
	Key, Patient, Doctor, Account uuid.UUID
	Start                         time.Time
	Notes                         string
}

// sameDoctorDay refuses a second visit to one doctor on one day; except is the visit being moved.
func sameDoctorDay(rows []appointmentsdb.Appointment, doctor uuid.UUID, day time.Time, except uuid.UUID) error {
	if slices.ContainsFunc(rows, func(a appointmentsdb.Appointment) bool {
		return a.ID != except && a.DoctorID == doctor && a.Day.Equal(day)
	}) {
		return errSameDay
	}
	return nil
}

// BookOnline books a free slot. The same key again gives the same booking.
func (s *Service) BookOnline(ctx context.Context, tx pgx.Tx, o Online) (uuid.UUID, After, error) {
	t, q, now := tenant.From(ctx), appointmentsdb.New(tx), s.Now()
	// The patient first, then the doctor's day: two forms at once can't both be "the third".
	if err := q.LockDoctorDay(ctx, t.ID.String()+"/online/"+o.Patient.String()); err != nil {
		return uuid.Nil, nil, fmt.Errorf("lock patient: %w", err)
	}
	if err := lockDay(ctx, q, t.ID, o.Doctor, dayOf(o.Start)); err != nil {
		return uuid.Nil, nil, err
	}
	if old, err := q.ByClientKey(ctx, o.Key); err == nil {
		if old.PatientID != o.Patient || old.PortalAccount == nil || *old.PortalAccount != o.Account {
			return uuid.Nil, nil, errReplay
		}
		return old.ID, nil, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil, fmt.Errorf("by key: %w", err)
	}
	pt, err := patients.Get(ctx, tx, o.Patient, now)
	if err != nil {
		return uuid.Nil, nil, err
	}
	doc, err := inRoster(ctx, tx, o.Doctor)
	if err != nil {
		return uuid.Nil, nil, err
	}
	slot, err := s.onlineSlot(ctx, tx, o.Doctor, o.Start)
	if err != nil {
		return uuid.Nil, nil, err
	}
	open, err := q.Upcoming(ctx, appointmentsdb.UpcomingParams{PatientID: pt.ID, Now: now})
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("upcoming: %w", err)
	}
	day := dayOf(slot.Start)
	if err := sameDoctorDay(open, doc.ID, day, uuid.Nil); err != nil {
		return uuid.Nil, nil, err
	}
	mine := 0
	for _, a := range open {
		if a.Channel == "online" {
			mine++
		}
	}
	if mine >= maxOnline {
		return uuid.Nil, nil, errTooMany
	}
	made, err := q.BookOnline(ctx, appointmentsdb.BookOnlineParams{BranchID: slot.Branch, PatientID: pt.ID, DoctorID: doc.ID, StartsAt: slot.Start, EndsAt: slot.End,
		Day: day, Notes: o.Notes, Reminded: remindedFor(slot.Start, now), ClientKey: o.Key, PortalAccount: &o.Account})
	switch {
	case unique(err, "one_booking_a_slot"):
		return uuid.Nil, nil, errSlotTaken
	case err != nil:
		return uuid.Nil, nil, fmt.Errorf("book online: %w", err)
	}
	if err := onlineEvent(ctx, q, made, ""); err != nil {
		return uuid.Nil, nil, err
	}
	return made.ID, s.after(t, s.message(BookedTemplate, pt, doc.Name, made.StartsAt, t.Name), made.BranchID), nil
}

func onlineEvent(ctx context.Context, q *appointmentsdb.Queries, a appointmentsdb.Appointment, reason string) error {
	if err := q.AddOnlineEvent(ctx, appointmentsdb.AddOnlineEventParams{AppointmentID: a.ID, Status: a.Status, StartsAt: a.StartsAt, Reason: reason}); err != nil {
		return fmt.Errorf("event: %w", err)
	}
	return nil
}

func (s *Service) after(t tenant.Tenant, m *sent, branches ...uuid.UUID) After {
	return func(ctx context.Context) {
		for _, b := range branches {
			s.changed(ctx, t.ID, b)
		}
		s.deliver(ctx, t.ID, m)
	}
}

// ownVisit locks the patient's appointment; anybody else's isn't there.
func ownVisit(ctx context.Context, q *appointmentsdb.Queries, id, patient uuid.UUID, now time.Time) (appointmentsdb.Appointment, error) {
	a, err := q.LockAppointment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && a.PatientID != patient {
		return appointmentsdb.Appointment{}, errOnlineNo
	}
	if err != nil {
		return a, fmt.Errorf("appointment: %w", err)
	}
	if a.Status != Booked || !a.StartsAt.After(now) {
		return a, errTooLate
	}
	return a, nil
}

// MoveOnline gives the patient's booked visit another free slot of the same doctor.
func (s *Service) MoveOnline(ctx context.Context, tx pgx.Tx, id, patient uuid.UUID, start time.Time) (After, error) {
	t, q, now := tenant.From(ctx), appointmentsdb.New(tx), s.Now()
	a, err := ownVisit(ctx, q, id, patient, now)
	if err != nil {
		return nil, err
	}
	if a.StartsAt.Equal(start) {
		return nil, nil
	}
	if err := lockDay(ctx, q, t.ID, a.DoctorID, dayOf(start)); err != nil {
		return nil, err
	}
	slot, err := s.onlineSlot(ctx, tx, a.DoctorID, start)
	if err != nil {
		return nil, err
	}
	open, err := q.Upcoming(ctx, appointmentsdb.UpcomingParams{PatientID: patient, Now: now})
	if err != nil {
		return nil, fmt.Errorf("upcoming: %w", err)
	}
	if err := sameDoctorDay(open, a.DoctorID, dayOf(slot.Start), a.ID); err != nil {
		return nil, err
	}
	from, was := a.StartsAt, a.BranchID
	a.StartsAt, a.EndsAt, a.Day, a.BranchID = slot.Start, slot.End, dayOf(slot.Start), slot.Branch
	err = q.Move(ctx, appointmentsdb.MoveParams{ID: a.ID, StartsAt: a.StartsAt, EndsAt: a.EndsAt, Day: a.Day, Reminded: remindedFor(a.StartsAt, now), BranchID: a.BranchID})
	switch {
	case unique(err, "one_booking_a_slot"):
		return nil, errSlotTaken
	case err != nil:
		return nil, fmt.Errorf("move: %w", err)
	}
	if err := onlineEvent(ctx, q, a, "moved from "+from.In(india).Format("2 Jan 15:04")); err != nil {
		return nil, err
	}
	pt, doc, err := whoAndDoctor(ctx, tx, a, now)
	if err != nil {
		return nil, err
	}
	return s.after(t, s.message(MovedTemplate, pt, doc, a.StartsAt, t.Name), a.BranchID, was), nil
}

// CancelOnline frees the slot of the patient's booked visit.
func (s *Service) CancelOnline(ctx context.Context, tx pgx.Tx, id, patient uuid.UUID) (After, error) {
	t, q, now := tenant.From(ctx), appointmentsdb.New(tx), s.Now()
	a, err := ownVisit(ctx, q, id, patient, now)
	if err != nil {
		return nil, err
	}
	a.Status = Cancelled
	if err := q.SetStatus(ctx, appointmentsdb.SetStatusParams{ID: a.ID, Status: a.Status, Token: a.Token, CancelReason: onlineCancel}); err != nil {
		return nil, fmt.Errorf("cancel: %w", err)
	}
	if err := onlineEvent(ctx, q, a, onlineCancel); err != nil {
		return nil, err
	}
	pt, doc, err := whoAndDoctor(ctx, tx, a, now)
	if err != nil {
		return nil, err
	}
	return s.after(t, s.message(CancelledTemplate, pt, doc, a.StartsAt, t.Name), a.BranchID), nil
}

// whoAndDoctor names both for the message. A doctor who has left is still named in the old booking's.
func whoAndDoctor(ctx context.Context, tx pgx.Tx, a appointmentsdb.Appointment, now time.Time) (patients.Summary, string, error) {
	pt, err := patients.Get(ctx, tx, a.PatientID, now)
	if err != nil {
		return pt, "", err
	}
	doc, err := inRoster(ctx, tx, a.DoctorID)
	if errors.Is(err, errNoDoctor) {
		return pt, "the doctor", nil
	}
	return pt, doc.Name, err
}
