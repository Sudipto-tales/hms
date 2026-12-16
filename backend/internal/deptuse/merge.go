package deptuse

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/deptuse/deptusedb"
)

// MovePatient moves this module's records to the real patient when an emergency record is merged.
func MovePatient(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (int64, error) {
	n, err := deptusedb.New(tx).MoveUsages(ctx, deptusedb.MoveUsagesParams{FromID: &from, IntoID: &into})
	if err != nil {
		return 0, fmt.Errorf("move usages: %w", err)
	}
	return n, nil
}
