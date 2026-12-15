package wards

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/wards/wardsdb"
)

// Bed is what the in-patient module knows of a bed and its ward.
type Bed struct {
	ID       uuid.UUID
	BranchID uuid.UUID
	WardID   uuid.UUID
	Code     string
	Status   string
	Usable   bool // bed and ward both in use
	WardName string
	WardKind string
	TariffID *uuid.UUID // price per bed-day
}

// ErrNoBed: no such bed at this hospital.
var ErrNoBed = errors.New("no such bed")

func bedOf(r wardsdb.LockBedInfoRow) Bed {
	return Bed{r.ID, r.BranchID, r.WardID, r.Code, r.Status, r.Active && r.WardActive, r.WardName, r.WardKind, r.TariffID}
}

// LockBed reads a bed and locks it until the caller's transaction ends.
func LockBed(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Bed, error) {
	r, err := wardsdb.New(tx).LockBedInfo(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bed{}, ErrNoBed
	}
	if err != nil {
		return Bed{}, fmt.Errorf("bed: %w", err)
	}
	return bedOf(r), nil
}

// BedsOf reads several beds, for lists.
func BedsOf(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Bed, error) {
	rows, err := wardsdb.New(tx).BedsInfo(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("beds: %w", err)
	}
	out := make(map[uuid.UUID]Bed, len(rows))
	for _, r := range rows {
		out[r.ID] = bedOf(wardsdb.LockBedInfoRow(r))
	}
	return out, nil
}

// SetStatus is for admissions only: occupied on admit or transfer in, cleaning when the patient leaves.
// The caller holds the bed's lock (LockBed).
func SetStatus(ctx context.Context, tx pgx.Tx, id uuid.UUID, status string) error {
	if err := wardsdb.New(tx).SetBedStatus(ctx, wardsdb.SetBedStatusParams{ID: id, Status: status}); err != nil {
		return fmt.Errorf("bed status: %w", err)
	}
	return nil
}
