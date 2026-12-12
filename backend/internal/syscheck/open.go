package syscheck

import (
	"context"
	"net/http"
	"time"

	"github.com/hibiken/asynq"

	"hms/internal/config"
	"hms/internal/files"
	"hms/internal/mailer"
	"hms/internal/platform"
	"hms/internal/platformauth"
	"hms/migrations"
)

const (
	TaskTick     = "syscheck:tick"
	TaskMaintain = "syscheck:maintain"
)

// Open builds the registry with every core check. Modules add theirs with Register.
func Open(cfg config.Config, deps *platform.Deps, store *files.Store, team *platformauth.Service) *API {
	s := &Service{DB: deps.DB, Now: time.Now, Tell: team.Tell, Console: cfg.ConsoleURL, Names: team.Names}
	s.Register(Probes{
		Admin: deps.Data, Redis: deps.Redis, Queue: asynq.NewInspectorFromRedisClient(deps.Redis), SQL: deps.DB, Ping: deps.Data.Ping,
		Files: store, Team: team, Logins: team.FailedSignIns,
		Mail:   mailer.SMTP{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.SMTPFrom, RequireTLS: !cfg.Local()},
		HTTP:   &http.Client{Timeout: 5 * time.Second},
		APIURL: cfg.APIURL, Domain: cfg.BaseDomain, Disk: "/", Proc: "/proc", Budget: cfg.DBBudgetBytes, Expected: migrations.Latest(), Now: time.Now,
	}.Checks()...)
	return &API{Service: s, Redis: deps.Redis}
}

func (s *Service) HandleTick(ctx context.Context, _ *asynq.Task) error     { return s.Tick(ctx) }
func (s *Service) HandleMaintain(ctx context.Context, _ *asynq.Task) error { return s.Maintain(ctx) }
