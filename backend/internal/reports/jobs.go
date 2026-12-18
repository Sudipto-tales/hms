package reports

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"hms/internal/db"
	"hms/internal/facts"
	"hms/internal/reports/reportsdb"
	"hms/internal/tenant"
)

// TaskDaily adds yesterday to every hospital's daily totals.
const TaskDaily = "reports:daily"

// again is how many finished days each night rebuilds: a visit may be completed after midnight.
const again = 3

type Jobs struct {
	DB      *db.DB
	Tenants func(context.Context) ([]tenant.Tenant, error)
	Now     func() time.Time
}

// Daily builds also for hospitals without the reports module: the day it is switched on, the past is there.
func (j *Jobs) Daily(ctx context.Context, _ *asynq.Task) error {
	all, err := j.Tenants(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range all {
		if err := j.Build(ctx, t); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Slug, err))
		}
	}
	return errors.Join(errs...)
}

// Build brings one hospital's totals up to yesterday; the first time it starts from the first bill.
func (j *Jobs) Build(ctx context.Context, t tenant.Tenant) error {
	to := dayOf(j.Now()).AddDate(0, 0, -1)
	return j.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		q := reportsdb.New(tx)
		if err := q.HoldBuild(ctx); err != nil {
			return fmt.Errorf("hold: %w", err)
		}
		from := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		st, err := q.State(ctx)
		if err == nil {
			from = st.BuiltTo.AddDate(0, 0, 1-again)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("state: %w", err)
		}
		if from.After(to) {
			return nil
		}
		got, err := collect(ctx, tx, nil, from, to)
		if err != nil {
			return err
		}
		if err := q.DropFrom(ctx, from); err != nil {
			return fmt.Errorf("drop: %w", err)
		}
		if err := q.AddDays(ctx, columns(merged(got))); err != nil {
			return fmt.Errorf("add: %w", err)
		}
		if err := q.SetState(ctx, reportsdb.SetStateParams{BuiltTo: to, BuiltAt: j.Now()}); err != nil {
			return fmt.Errorf("set state: %w", err)
		}
		return nil
	})
}

func columns(all []facts.Fact) (p reportsdb.AddDaysParams) {
	for _, f := range all {
		p.Branches, p.Days, p.Kinds, p.Keys = append(p.Branches, f.Branch), append(p.Days, f.Day), append(p.Kinds, f.Kind), append(p.Keys, f.Key)
		p.Paise, p.Counts = append(p.Paise, f.Paise), append(p.Counts, f.Count)
	}
	return p
}
