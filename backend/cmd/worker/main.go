// Command worker runs background jobs (Asynq on Redis). Job handlers are added in later steps.
package main

import (
	"log/slog"
	"os"

	"github.com/hibiken/asynq"

	"hms/internal/config"
)

func main() {
	cfg := config.Load()
	srv := asynq.NewServer(
		asynq.RedisClientOpt{Addr: cfg.RedisAddr},
		asynq.Config{Concurrency: 5, Queues: map[string]int{"critical": 6, "default": 3, "low": 1}},
	)
	mux := asynq.NewServeMux()
	// step 06+: mux.HandleFunc("tenant:provision", ...)

	slog.Info("worker starting", "redis", cfg.RedisAddr, "env", cfg.Env)
	if err := srv.Run(mux); err != nil {
		slog.Error("worker", "err", err)
		os.Exit(1)
	}
}
