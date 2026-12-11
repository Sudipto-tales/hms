// Command worker runs background jobs (Asynq on Redis).
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/hibiken/asynq"

	"hms/internal/audit"
	"hms/internal/config"
	"hms/internal/platform"
)

func main() {
	cfg := config.Load()
	deps, err := platform.Open(context.Background(), cfg)
	if err != nil {
		slog.Error("startup", "err", err)
		os.Exit(1)
	}
	redis := asynq.RedisClientOpt{Addr: cfg.RedisAddr}
	srv := asynq.NewServer(
		redis,
		asynq.Config{Concurrency: 5, Queues: map[string]int{"critical": 6, "default": 3, "low": 1}},
	)
	mux := asynq.NewServeMux()
	mux.HandleFunc(audit.TaskMaintain, audit.Maintain(deps.DB))

	// 20:30 UTC is 2 am in India.
	nightly := asynq.NewScheduler(redis, nil)
	if _, err := nightly.Register("30 20 * * *", asynq.NewTask(audit.TaskMaintain, nil)); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	if err := nightly.Start(); err != nil {
		slog.Error("schedule", "err", err)
		os.Exit(1)
	}
	defer nightly.Shutdown()

	slog.Info("worker starting", "redis", cfg.RedisAddr, "env", cfg.Env)
	if err := srv.Run(mux); err != nil {
		slog.Error("worker", "err", err)
		os.Exit(1)
	}
}
