package appointments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
	"hms/internal/hospitalauth"
	"hms/internal/patients"
	"hms/internal/tenant"
)

const (
	TaskRemind = "appointments:remind" // every 10 minutes
	TaskMissed = "appointments:missed" // just after midnight in India
)

// Jobs are the worker's side: reminders and the end-of-day no-show sweep, one hospital at a time.
type Jobs struct {
	Service  *Service
	Tenants  func(ctx context.Context) ([]tenant.Tenant, error)
	Switched func(ctx context.Context, t tenant.Tenant) (bool, error) // appointments module on
}

func (j *Jobs) each(ctx context.Context, f func(t tenant.Tenant) error) error {
	all, err := j.Tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range all {
		on, err := j.Switched(ctx, t)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !on {
			continue
		}
		if err := f(t); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Slug, err))
		}
	}
	return errors.Join(errs...)
}

// Remind sends the day-before and two-hours-before messages that are due. Each is marked sent
// before it is queued, so a run that overlaps another never sends one twice.
func (j *Jobs) Remind(ctx context.Context, _ *asynq.Task) error {
	s := j.Service
	return j.each(ctx, func(t tenant.Tenant) error {
		now := s.Now()
		var due []uuid.UUID
		err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
			var err error
			due, err = appointmentsdb.New(tx).Due(ctx, appointmentsdb.DueParams{Now: now, Upto: now.Add(24 * time.Hour), Soon: now.Add(2 * time.Hour)})
			return err
		})
		if err != nil {
			return fmt.Errorf("due: %w", err)
		}
		for _, id := range due {
			var msg *sent
			err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
				q := appointmentsdb.New(tx)
				a, err := q.LockAppointment(ctx, id)
				if err != nil {
					return fmt.Errorf("appointment: %w", err)
				}
				want := remindedFor(a.StartsAt, now)
				if a.Status != Booked || !a.Remind || !a.StartsAt.After(now) || a.Reminded >= want {
					return nil
				}
				if err := q.SetReminded(ctx, appointmentsdb.SetRemindedParams{ID: a.ID, Reminded: want}); err != nil {
					return fmt.Errorf("reminded: %w", err)
				}
				pt, err := patients.Get(ctx, tx, a.PatientID, now)
				if err != nil {
					return err
				}
				d, err := hospitalauth.DoctorByID(ctx, tx, a.DoctorID)
				if err != nil {
					return fmt.Errorf("doctor: %w", err)
				}
				msg = s.message(ReminderTemplate, pt, d.Name, a.StartsAt, t.Name)
				return nil
			})
			if err != nil {
				return err
			}
			s.deliver(ctx, t.ID, msg)
		}
		return nil
	})
}

// Missed marks every appointment still booked on an earlier day as a no-show.
func (j *Jobs) Missed(ctx context.Context, _ *asynq.Task) error {
	s := j.Service
	today := dayOf(s.Now())
	return j.each(ctx, func(t tenant.Tenant) error {
		var n int
		err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
			q := appointmentsdb.New(tx)
			rows, err := q.MissedBefore(ctx, today)
			if err != nil {
				return fmt.Errorf("missed: %w", err)
			}
			for _, r := range rows {
				if err := q.AddEvent(ctx, appointmentsdb.AddEventParams{AppointmentID: r.ID, Status: NoShow, StartsAt: r.StartsAt, Reason: "not checked in by the end of the day"}); err != nil {
					return fmt.Errorf("event: %w", err)
				}
			}
			n = len(rows)
			return nil
		})
		if n > 0 {
			slog.InfoContext(ctx, "appointments marked no-show", "hospital", t.Slug, "count", n)
		}
		return err
	})
}
