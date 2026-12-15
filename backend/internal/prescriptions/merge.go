package prescriptions

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/prescriptions/prescriptionsdb"
)

// MovePatient moves this module's records to the real patient when an emergency record is merged.
func MovePatient(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (int64, error) {
	q := prescriptionsdb.New(tx)
	var n int64
	for _, move := range []func() (int64, error){func() (int64, error) {
		return q.MovePrescriptions(ctx, prescriptionsdb.MovePrescriptionsParams{FromID: from, IntoID: into})
	}} {
		m, err := move()
		if err != nil {
			return n, fmt.Errorf("move: %w", err)
		}
		n += m
	}
	return n, nil
}
