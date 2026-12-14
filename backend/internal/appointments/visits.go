package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
)

// Visit is an appointment as consultations (step 16) and billing (17) see it.
type Visit struct {
	ID        uuid.UUID
	BranchID  uuid.UUID
	PatientID uuid.UUID
	DoctorID  uuid.UUID
	StartsAt  time.Time
	Day       time.Time
	Status    string
	Token     *int32
}

// ErrNoVisit: no such appointment in this hospital.
var ErrNoVisit = errNoAppt

func visitOf(a appointmentsdb.Appointment) Visit {
	return Visit{ID: a.ID, BranchID: a.BranchID, PatientID: a.PatientID, DoctorID: a.DoctorID, StartsAt: a.StartsAt, Day: a.Day, Status: a.Status, Token: a.Token}
}

// GetVisit reads one appointment, locked, inside the caller's tenant transaction.
func GetVisit(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Visit, error) {
	a, err := appointmentsdb.New(tx).LockAppointment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Visit{}, ErrNoVisit
	}
	if err != nil {
		return Visit{}, fmt.Errorf("appointment: %w", err)
	}
	return visitOf(a), nil
}

// VisitsOn lists one branch's appointments on day (midnight UTC, as Visit.Day), by start time.
func VisitsOn(ctx context.Context, tx pgx.Tx, branch uuid.UUID, day time.Time) ([]Visit, error) {
	rows, err := appointmentsdb.New(tx).OfDay(ctx, appointmentsdb.OfDayParams{BranchID: branch, Day: day})
	if err != nil {
		return nil, fmt.Errorf("appointments of day: %w", err)
	}
	out := make([]Visit, len(rows))
	for i, a := range rows {
		out[i] = visitOf(a)
	}
	return out, nil
}

// Today is now's date in India, as Visit.Day keeps it.
func Today(now time.Time) time.Time { return dayOf(now) }

// Finish completes a visit that is with the doctor (signing its consultation does this). Other
// statuses are left alone. Call Changed after the transaction commits.
func (s *Service) Finish(ctx context.Context, tx pgx.Tx, id, by uuid.UUID) error {
	q := appointmentsdb.New(tx)
	a, err := q.LockAppointment(ctx, id)
	if err != nil {
		return fmt.Errorf("appointment: %w", err)
	}
	if a.Status != WithDoctor {
		return nil
	}
	_, err = s.move(ctx, tx, a, Completed, "", &by)
	return err
}

// Changed tells open queue screens of branch to reload.
func (s *Service) Changed(ctx context.Context, t, branch uuid.UUID) { s.changed(ctx, t, branch) }
