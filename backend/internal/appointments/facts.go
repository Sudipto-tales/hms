package appointments

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
	"hms/internal/facts"
)

// Facts gives each day's OPD visits from..to (both included) for the reports module; branch nil: every branch.
func Facts(ctx context.Context, tx pgx.Tx, branch *uuid.UUID, from, to time.Time) ([]facts.Fact, error) {
	rows, err := appointmentsdb.New(tx).Facts(ctx, appointmentsdb.FactsParams{Branch: branch, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("visit facts: %w", err)
	}
	out := make([]facts.Fact, 0, len(rows))
	for _, r := range rows {
		out = append(out, facts.Fact{Branch: r.BranchID, Day: r.Day, Kind: r.Kind, Key: r.Key, Count: r.Count})
	}
	return out, nil
}
