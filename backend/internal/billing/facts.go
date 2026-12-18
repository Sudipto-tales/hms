package billing

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing/billingdb"
	"hms/internal/facts"
)

func midnight(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, ist)
}

// Facts gives each day's billing from..to (both included) for the reports module; branch nil: every branch.
func Facts(ctx context.Context, tx pgx.Tx, branch *uuid.UUID, from, to time.Time) ([]facts.Fact, error) {
	q := billingdb.New(tx)
	start, end := midnight(from), midnight(to.AddDate(0, 0, 1))
	money, err := q.FactMoney(ctx, billingdb.FactMoneyParams{Branch: branch, FromAt: start, ToAt: end, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("billing facts: %w", err)
	}
	lines, err := q.FactLines(ctx, billingdb.FactLinesParams{Branch: branch, FromAt: start, ToAt: end, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("bill line facts: %w", err)
	}
	out := make([]facts.Fact, 0, len(money)+len(lines))
	for _, m := range money {
		out = append(out, facts.Fact{Branch: m.BranchID, Day: m.Day, Kind: m.Kind, Key: m.Key, Paise: m.Paise, Count: m.Count})
	}
	for _, l := range lines {
		key := l.Key
		switch {
		case l.Kind == facts.DoctorPaid && key == "":
			continue
		case l.Kind == facts.Department && key == "", l.Kind == facts.Service && l.Source == "pharmacy":
			key = "@" + l.Source // medicines are one service: their names belong in the pharmacy's own report
		}
		out = append(out, facts.Fact{Branch: l.BranchID, Day: l.Day, Kind: l.Kind, Key: key, Paise: l.Paise, Count: l.Count})
	}
	return out, nil
}

// Owing is what a branch's patients still owe on their bills.
func Owing(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (paise, bills int64, err error) {
	r, err := billingdb.New(tx).AllOwed(ctx, branch)
	if err != nil {
		return 0, 0, fmt.Errorf("owed: %w", err)
	}
	return r.Paise, r.Bills, nil
}
