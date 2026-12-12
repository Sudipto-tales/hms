package syscheck

import (
	"context"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/syscheck/syscheckdb"
)

// Job writes every run of a scheduled job down, so the Scheduler check can see it ran.
func Job(db *pgxpool.Pool, now func() time.Time, name string, h asynq.HandlerFunc) asynq.HandlerFunc {
	return func(ctx context.Context, t *asynq.Task) error {
		q := syscheckdb.New(db)
		id, err := q.StartJob(ctx, syscheckdb.StartJobParams{Job: name, StartedAt: now()})
		if err != nil {
			slog.ErrorContext(ctx, "job run not recorded", "job", name, "err", err)
		}
		runErr := h(ctx, t)
		if id != 0 {
			status, msg := "ok", (*string)(nil)
			if runErr != nil {
				status = "failed"
				m := clip(runErr.Error(), 500)
				msg = &m
			}
			if err := q.FinishJob(context.WithoutCancel(ctx), syscheckdb.FinishJobParams{ID: id, FinishedAt: ptr(now()), Status: status, Error: msg}); err != nil {
				slog.ErrorContext(ctx, "job run not recorded", "job", name, "err", err)
			}
		}
		return runErr
	}
}

func ptr[T any](v T) *T { return &v }
