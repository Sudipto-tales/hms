// Package appointments books patients into doctors' slots and runs the day's OPD queue (step 15).
// Slots come from doctors.Slots; a unique index makes double booking impossible.
package appointments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/appointments/appointmentsdb"
	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/tenant"
)

// India only for now (step 06: the time zone is fixed).
var india = time.FixedZone("IST", 5*3600+1800)

const (
	Booked     = "booked"
	CheckedIn  = "checked_in"
	WithDoctor = "with_doctor"
	Completed  = "completed"
	NoShow     = "no_show"
	Cancelled  = "cancelled"
)

// Templates the hospital adds under Channels; {{name}}, {{doctor}}, {{date}}, {{time}}, {{hospital}} fill them.
const (
	BookedTemplate    = "appointment_booked"
	ReminderTemplate  = "appointment_reminder"
	MovedTemplate     = "appointment_moved"
	CancelledTemplate = "appointment_cancelled"
)

var (
	errNoAppt     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This appointment isn't in your list."}
	errNoDoctor   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This doctor isn't in your list."}
	errNoBranch   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This branch isn't in your list."}
	errNoPatient  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errSlotGone   = &httpx.Error{Status: http.StatusConflict, Code: "slot_unavailable", Message: "The doctor doesn't see patients at this time. Pick another slot."}
	errSlotTaken  = &httpx.Error{Status: http.StatusConflict, Code: "slot_taken", Message: "Someone just booked this slot. Pick another one."}
	errQueueEmpty = &httpx.Error{Status: http.StatusConflict, Code: "queue_empty", Message: "Nobody is waiting for this doctor."}
	errNotToday   = &httpx.Error{Status: http.StatusConflict, Code: "not_today", Message: "Patients check in on the day of the appointment."}
	errTooEarly   = &httpx.Error{Status: http.StatusConflict, Code: "too_early", Message: "The appointment time hasn't come yet."}
	errNoDisplay  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This display link isn't valid. Open a new one from the OPD queue."}
)

// Messages sends through the hospital's own channels (step 07).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB       *db.DB
	Gate     access.Gate
	Doctors  *doctors.Service
	Messages Messages
	Redis    *redis.Client
	Box      *crypto.Box
	Now      func() time.Time
	// Streams end before the router's 30 s timeout; the browser reconnects at once and reads the
	// list again, so nothing is missed between two streams.
	StreamFor time.Duration
	// OnComplete runs in the transaction that completes a visit (billing posts its fee).
	OnComplete []func(ctx context.Context, tx pgx.Tx, v Visit) error
}

func Open(data *db.DB, gate access.Gate, docs *doctors.Service, msgs Messages, rdb *redis.Client, box *crypto.Box) *Service {
	return &Service{DB: data, Gate: gate, Doctors: docs, Messages: msgs, Redis: rdb, Box: box, Now: time.Now, StreamFor: 25 * time.Second}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("appointments", s.Gate)
	read, book, cancel, run := access.Can("appointment:read"), access.Can("appointment:create"), access.Can("appointment:cancel"), access.Can("queue:run")
	in.Handle(http.MethodGet, "/appointments", read, s.handleList)
	in.Handle(http.MethodGet, "/appointments/slots", book, s.handleSlots)
	in.Handle(http.MethodGet, "/appointments/stream", read, s.handleStream)
	in.Handle(http.MethodGet, "/appointments/display-link", run, s.handleDisplayLink)
	in.Handle(http.MethodPost, "/appointments", book, s.handleBook)
	in.Handle(http.MethodPost, "/appointments/call-next", run, s.handleCallNext)
	in.Handle(http.MethodGet, "/appointments/{id}", read, s.handleGet)
	in.Handle(http.MethodPut, "/appointments/{id}/time", book, s.handleMove)
	in.Handle(http.MethodPost, "/appointments/{id}/cancel", cancel, s.handleCancel)
	in.Handle(http.MethodPost, "/appointments/{id}/check-in", book, s.handleStep(CheckedIn))
	in.Handle(http.MethodPost, "/appointments/{id}/no-show", book, s.handleStep(NoShow))
	in.Handle(http.MethodPost, "/appointments/{id}/call", run, s.handleStep(WithDoctor))
	in.Handle(http.MethodPost, "/appointments/{id}/complete", run, s.handleStep(Completed))
	in.Handle(http.MethodGet, "/display/{token}", access.Public(), s.handleDisplay)
	in.Handle(http.MethodGet, "/display/{token}/stream", access.Public(), s.handleDisplayStream)
}

// next says which status each one may move to.
var next = map[string][]string{
	Booked:     {CheckedIn, NoShow, Cancelled},
	CheckedIn:  {WithDoctor, Cancelled},
	WithDoctor: {Completed},
}

// CanMove is the state machine: completed, no-show and cancelled are final.
func CanMove(from, to string) bool { return slices.Contains(next[from], to) }

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *appointmentsdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, appointmentsdb.New(tx)) })
}

// record never puts patient details in the log: the target id says which appointment.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "appointment." + action,
		TargetType: "appointment", TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func (s *Service) event(ctx context.Context, q *appointmentsdb.Queries, a appointmentsdb.Appointment, status, reason string, by *uuid.UUID) error {
	if err := q.AddEvent(ctx, appointmentsdb.AddEventParams{AppointmentID: a.ID, Status: status, StartsAt: a.StartsAt, Reason: reason, ByUser: by}); err != nil {
		return fmt.Errorf("event: %w", err)
	}
	return nil
}

// dayOf is t's date in India, as midnight UTC (how doctors and Postgres dates are kept).
func dayOf(t time.Time) time.Time {
	n := t.In(india)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// startOf is the first instant of day in India.
func startOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, india)
}

// remindedFor marks reminders that are already too late to send when a booking is made or moved:
// a booking within 24 h needs no day-before reminder, one within 2 h needs none at all.
func remindedFor(start, now time.Time) int16 {
	switch left := start.Sub(now); {
	case left <= 2*time.Hour:
		return 2
	case left <= 24*time.Hour:
		return 1
	}
	return 0
}

func unique(err error, constraint string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == constraint
}

func idParam(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	return id, err == nil
}

// appt loads an appointment the person may act on with perm at its branch, locked, or errNoAppt.
func appt(ctx context.Context, q *appointmentsdb.Queries, r *http.Request, perm string) (appointmentsdb.Appointment, error) {
	id, ok := idParam(r)
	if !ok {
		return appointmentsdb.Appointment{}, errNoAppt
	}
	a, err := q.LockAppointment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &a.BranchID) {
		return a, errNoAppt
	}
	if err != nil {
		return a, fmt.Errorf("appointment: %w", err)
	}
	return a, nil
}

// lockDay serialises token numbers and calls for one doctor's day.
func lockDay(ctx context.Context, q *appointmentsdb.Queries, t, doctor uuid.UUID, day time.Time) error {
	if err := q.LockDoctorDay(ctx, t.String()+"/"+doctor.String()+"/"+day.Format(time.DateOnly)); err != nil {
		return fmt.Errorf("lock day: %w", err)
	}
	return nil
}

// branch picks ?branch=, else the browser's branch, else the main one; it must exist and allow perm.
func branch(ctx context.Context, tx pgx.Tx, want *uuid.UUID, perm string) (tenant.Branch, error) {
	p := hospitalauth.From(ctx)
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return tenant.Branch{}, err
	}
	if want == nil {
		want = p.Branch
	}
	i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return want != nil && b.ID == *want || want == nil && b.Main })
	if i < 0 || !bs[i].Active || !p.CanAt(perm, &bs[i].ID) {
		return tenant.Branch{}, errNoBranch
	}
	return bs[i], nil
}

func branchParam(r *http.Request) (*uuid.UUID, error) {
	q := r.URL.Query().Get("branch")
	if q == "" {
		return nil, nil
	}
	id, err := uuid.Parse(q)
	if err != nil {
		return nil, errNoBranch
	}
	return &id, nil
}
