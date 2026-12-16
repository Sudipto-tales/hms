package doctors

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/doctors/doctorsdb"
)

// GiveLeave puts leave approved by HR into a doctor's schedule, so no slots open on those days. Nil
// when there is nothing to do: not a doctor with a schedule, or leave is already there. tx is the
// caller's db.InTenant transaction.
func GiveLeave(ctx context.Context, tx pgx.Tx, user uuid.UUID, from, to time.Time, by uuid.UUID) (*uuid.UUID, error) {
	q := doctorsdb.New(tx)
	if _, err := q.LockProfile(ctx, user); errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	clash, err := q.LeaveClash(ctx, doctorsdb.LeaveClashParams{UserID: user, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("leave clash: %w", err)
	}
	if clash {
		return nil, nil
	}
	id, err := q.AddLeave(ctx, doctorsdb.AddLeaveParams{UserID: user, FromDay: from, ToDay: to, Reason: "Approved by HR", CreatedBy: by})
	if err != nil {
		return nil, fmt.Errorf("add leave: %w", err)
	}
	return &id, nil
}

// TakeBackLeave removes what GiveLeave added; it may be gone already.
func TakeBackLeave(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if err := doctorsdb.New(tx).DropLeave(ctx, id); err != nil {
		return fmt.Errorf("drop leave: %w", err)
	}
	return nil
}
