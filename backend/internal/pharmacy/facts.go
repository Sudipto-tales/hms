package pharmacy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/facts"
	"hms/internal/pharmacy/pharmacydb"
)

// Facts gives each day's counter sales from..to (both included) for the reports module; branch nil: every branch.
func Facts(ctx context.Context, tx pgx.Tx, branch *uuid.UUID, from, to time.Time) ([]facts.Fact, error) {
	at := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, ist) }
	rows, err := pharmacydb.New(tx).Facts(ctx, pharmacydb.FactsParams{Branch: branch, FromAt: at(from), ToAt: at(to.AddDate(0, 0, 1))})
	if err != nil {
		return nil, fmt.Errorf("pharmacy facts: %w", err)
	}
	var out []facts.Fact
	for _, r := range rows {
		f := facts.Fact{Branch: r.BranchID, Day: r.Day.Time, Kind: r.Kind, Key: r.Key, Paise: r.Paise, Count: r.Count}
		out = append(out, f)
		if f.Kind == facts.Returned {
			f.Paise, f.Count = -f.Paise, -f.Count
		}
		if f.Kind != facts.Taken {
			f.Kind, f.Key = facts.Department, facts.GroupCounter
			out = append(out, f)
			f.Kind = facts.Service
			out = append(out, f)
		}
	}
	return out, nil
}
