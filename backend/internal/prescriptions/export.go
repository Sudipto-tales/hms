package prescriptions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/prescriptions/prescriptionsdb"
)

// Rx is a prescription as other modules (pharmacy) see it.
type Rx = rxOut

var ErrNoRx = errors.New("no such prescription")

// Get reads one prescription; lock holds its row until the caller's transaction ends.
func Get(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool, now time.Time) (Rx, error) {
	q := prescriptionsdb.New(tx)
	read := q.Prescription
	if lock {
		read = q.LockPrescription
	}
	x, err := read(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rx{}, ErrNoRx
	}
	if err != nil {
		return Rx{}, fmt.Errorf("prescription: %w", err)
	}
	out, err := view(ctx, tx, q, []prescriptionsdb.Prescription{x}, now)
	if err != nil {
		return Rx{}, err
	}
	return out[0], nil
}

// Waiting lists a branch's prescriptions since a time that aren't dispensed yet.
func Waiting(ctx context.Context, tx pgx.Tx, branch uuid.UUID, since, now time.Time) ([]Rx, error) {
	q := prescriptionsdb.New(tx)
	rows, err := q.Waiting(ctx, prescriptionsdb.WaitingParams{BranchID: branch, Since: since})
	if err != nil {
		return nil, fmt.Errorf("waiting: %w", err)
	}
	return view(ctx, tx, q, rows, now)
}

// MarkSent and MarkDispensed move the status forward only (a trigger refuses going back).
func MarkSent(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return prescriptionsdb.New(tx).SetStatus(ctx, prescriptionsdb.SetStatusParams{ID: id, Status: "sent"})
}

func MarkDispensed(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return prescriptionsdb.New(tx).SetStatus(ctx, prescriptionsdb.SetStatusParams{ID: id, Status: "dispensed"})
}

// OfPatient lists a patient's prescriptions, newest first (the patient portal).
func OfPatient(ctx context.Context, tx pgx.Tx, patient uuid.UUID, now time.Time) ([]Rx, error) {
	q := prescriptionsdb.New(tx)
	rows, err := q.OfPatient(ctx, patient)
	if err != nil {
		return nil, fmt.Errorf("of patient: %w", err)
	}
	return view(ctx, tx, q, rows, now)
}

// PatientPage links to page n (from 0) of the patient's own scanned prescription, for a short while.
func (s *Service) PatientPage(ctx context.Context, tx pgx.Tx, id, patient uuid.UUID, n int16) (string, error) {
	q := prescriptionsdb.New(tx)
	x, err := q.Prescription(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && x.PatientID != patient {
		return "", errNoRx
	}
	if err != nil {
		return "", fmt.Errorf("prescription: %w", err)
	}
	p, err := q.Page(ctx, prescriptionsdb.PageParams{PrescriptionID: &x.ID, Position: &n})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNoPage
	}
	if err != nil {
		return "", fmt.Errorf("page: %w", err)
	}
	return s.Files.Link(ctx, p.FileKey)
}
