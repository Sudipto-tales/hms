package ipd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"hms/internal/ipd/ipddb"
	"hms/internal/tenant"
)

// TaskBedDays posts the bed-days of every admitted patient, just after midnight in India.
const TaskBedDays = "ipd:bed_days"

type Jobs struct {
	Service  *Service
	Tenants  func(ctx context.Context) ([]tenant.Tenant, error)
	Switched func(ctx context.Context, t tenant.Tenant) (bool, error) // ipd module on
}

// BedDays adds yesterday's (and any missed) bed-days; a run again the same night adds nothing.
func (j *Jobs) BedDays(ctx context.Context, _ *asynq.Task) error {
	all, err := j.Tenants(ctx)
	if err != nil {
		return err
	}
	s, upto := j.Service, dayOf(j.Service.Now())
	var errs []error
	for _, t := range all {
		on, err := j.Switched(ctx, t)
		if err != nil || !on {
			errs = append(errs, err)
			continue
		}
		err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
			q := ipddb.New(tx)
			open, err := q.AllOpen(ctx)
			if err != nil {
				return fmt.Errorf("open: %w", err)
			}
			for _, a := range open {
				missing, err := s.postDays(ctx, tx, q, a, upto, false)
				if err != nil {
					return fmt.Errorf("%s: %w", a.Number, err)
				}
				if len(missing) > 0 {
					slog.WarnContext(ctx, "bed-days not charged: ward has no price", "tenant", t.Slug, "admission", a.Number, "wards", len(missing))
				}
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Slug, err))
		}
	}
	return errors.Join(errs...)
}
