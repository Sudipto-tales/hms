// Package provision makes new hospitals: the console's wizard, and the background job that sets one up.
package provision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/provision/provisiondb"
	"hms/internal/tenant"
)

const (
	Task        = "tenant:provision"
	firstBranch = "Main"
	// One run of one hospital at a time, or the admin could get two invites. Longer than a run may take.
	lockFor = time.Minute
	runFor  = 45 * time.Second
)

// Steps, in order. Each is safe to repeat: the program may stop after doing one and before noting it.
var Steps = []string{"departments", "plan", "theme", "admin", "open"}

type Service struct {
	DB      *db.DB
	Redis   *redis.Client
	Tenants *tenant.Service
	Modules *modules.Service
	People  *hospitalauth.Service
	Enqueue func(ctx context.Context, tenant uuid.UUID) error

	between func(step string) error // tests stop a run here
}

type job struct {
	Tenant uuid.UUID `json:"tenant"`
}

// Queue gives the job to the worker.
func Queue(c *asynq.Client) func(context.Context, uuid.UUID) error {
	return func(ctx context.Context, id uuid.UUID) error {
		b, err := json.Marshal(job{id})
		if err != nil {
			return err
		}
		_, err = c.EnqueueContext(ctx, asynq.NewTask(Task, b), asynq.Queue("critical"), asynq.MaxRetry(3), asynq.Timeout(runFor))
		return err
	}
}

func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx, q *provisiondb.Queries) error) error {
	return s.DB.AsPlatform(ctx, func(tx pgx.Tx) error { return f(tx, provisiondb.New(tx)) })
}

// start saves the hospital and what is to be done, then hands over to the worker.
func (s *Service) start(ctx context.Context, b *hospitalBody, c httpx.Client) (t tenant.Tenant, err error) {
	category, err := s.Modules.Check(ctx, b.choice())
	if err != nil {
		return t, err
	}
	input, err := json.Marshal(b)
	if err != nil {
		return t, err
	}
	by := platformauth.From(ctx).User
	err = s.tx(ctx, func(tx pgx.Tx, q *provisiondb.Queries) error {
		if t, err = s.Tenants.Create(ctx, tx, b.Details, category, c); err != nil {
			return err
		}
		return q.Start(ctx, provisiondb.StartParams{TenantID: t.ID, Input: input, ByUser: by.ID, ByName: by.Name})
	})
	if err != nil {
		return t, err
	}
	s.handOver(context.WithoutCancel(ctx), t.ID)
	return t, nil
}

// handOver: the hospital is saved by now, so a failure here shows up on its page, with a retry button.
func (s *Service) handOver(ctx context.Context, id uuid.UUID) {
	if err := s.Enqueue(ctx, id); err != nil {
		slog.ErrorContext(ctx, "provisioning not queued", "tenant", id, "err", err)
		s.fail(ctx, id, "The setup could not be started. Please try again.")
	}
}

func (s *Service) fail(ctx context.Context, id uuid.UUID, problem string) {
	err := s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error {
		return q.Fail(ctx, provisiondb.FailParams{TenantID: id, Error: problem})
	})
	if err != nil {
		slog.ErrorContext(ctx, "provisioning failure not saved", "tenant", id, "err", err)
	}
}

// Handle is the worker's side. An error makes Asynq try again later.
func (s *Service) Handle(ctx context.Context, task *asynq.Task) error {
	var j job
	if err := json.Unmarshal(task.Payload(), &j); err != nil {
		return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
	}
	return s.run(ctx, j.Tenant)
}

func (s *Service) run(ctx context.Context, id uuid.UUID) error {
	key := "provision:" + id.String()
	mine, err := s.Redis.SetNX(ctx, key, 1, lockFor).Result()
	if err != nil {
		return err
	}
	if !mine {
		return errors.New("already running") // tried again later, in case that run dies
	}
	defer s.Redis.Del(context.WithoutCancel(ctx), key)

	var run provisiondb.ProvisioningRun
	err = s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error {
		if err := q.Working(ctx, id); err != nil {
			return err
		}
		run, err = q.Run(ctx, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("no run for %s: %w", id, asynq.SkipRetry)
	}
	if err != nil || run.Status == "done" {
		return err
	}
	if err := s.steps(ctx, run); err != nil {
		problem := "Something went wrong. Please try again."
		var known *httpx.Error
		if errors.As(err, &known) {
			problem = known.Message
		}
		s.fail(context.WithoutCancel(ctx), id, problem)
		return fmt.Errorf("provision %s: %w", id, err)
	}
	return nil
}

func (s *Service) steps(ctx context.Context, run provisiondb.ProvisioningRun) error {
	var b hospitalBody
	if err := json.Unmarshal(run.Input, &b); err != nil {
		return err
	}
	t, err := s.Tenants.Get(ctx, run.TenantID)
	if err != nil {
		return err
	}
	ctx = platformauth.Acting(ctx, run.ByUser, run.ByName)
	for _, step := range Steps {
		if slices.Contains(run.Done, step) {
			continue
		}
		if err := s.do(ctx, step, t, &b); err != nil {
			return fmt.Errorf("%s: %w", step, err)
		}
		if s.between != nil {
			if err := s.between(step); err != nil {
				return err
			}
		}
		err := s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error {
			return q.StepDone(ctx, provisiondb.StepDoneParams{TenantID: t.ID, Step: step})
		})
		if err != nil {
			return err
		}
	}
	return s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error { return q.Finish(ctx, t.ID) })
}

func (s *Service) do(ctx context.Context, step string, t tenant.Tenant, b *hospitalBody) error {
	switch step {
	case "departments":
		var seed struct{ Departments []string }
		err := s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error {
			content, err := q.Template(ctx, t.Category)
			if err != nil {
				return err
			}
			return json.Unmarshal(content, &seed)
		})
		if err != nil {
			return err
		}
		return s.Tenants.Seed(ctx, t, firstBranch, seed.Departments)
	case "plan":
		return s.Modules.Start(ctx, t, b.choice())
	case "theme":
		return s.Tenants.SaveLook(ctx, t, b.Look, httpx.Client{})
	case "admin":
		return s.People.FirstAdmin(ctx, t, b.AdminName, b.AdminEmail, b.AdminPhone)
	case "open":
		return s.Tenants.Opened(ctx, t)
	}
	return errors.New("unknown step")
}

func (s *Service) retry(ctx context.Context, id uuid.UUID) error {
	var n int64
	err := s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) (err error) {
		n, err = q.Again(ctx, id)
		return err
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return &httpx.Error{Status: http.StatusConflict, Code: "already_done", Message: "The setup is already running or finished."}
	}
	s.handOver(context.WithoutCancel(ctx), id)
	return nil
}

// FailedRuns: hospitals whose creation stopped with an error, for the System Check.
func (s *Service) FailedRuns(ctx context.Context) (ids []uuid.UUID, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *provisiondb.Queries) error {
		ids, err = q.FailedRuns(ctx)
		return err
	})
	return ids, err
}
