// Package syscheck is the System Check (Doc 13): a registry of checks, run on a schedule by the
// worker and on demand by the API, with every result kept 30 days.
package syscheck

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/safe"
	"hms/internal/syscheck/syscheckdb"
)

type Status string

const (
	OK      Status = "ok"
	Warn    Status = "warn"
	Fail    Status = "fail"
	Unknown Status = "unknown" // the check itself couldn't run
)

var rank = map[Status]int{OK: 0, Unknown: 1, Warn: 2, Fail: 3}

// Worse is the more serious of two statuses.
func Worse(a, b Status) Status {
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// Result never holds patient data: ids, names of tables and hosts, and counts only.
type Result struct {
	Status        Status
	Value, Detail string
}

func Okay(value string) Result                  { return Result{OK, value, ""} }
func Bad(s Status, value, detail string) Result { return Result{s, value, detail} }

const (
	Critical = "critical"
	Warning  = "warning"
)

// Groups, in the page's order.
var Groups = []string{"core", "database", "safety", "backups", "server", "providers", "hospitals", "security"}

type Check struct {
	Key, Group, Name string
	Threshold        string // as people read it: "< 60 s old"
	Every            time.Duration
	Severity         string
	Runbook          string // what to do first when it fails
	// Core checks also run in the API when the page opens, so the page works with the worker or Redis down.
	Core bool
	Run  func(ctx context.Context) Result
}

const Timeout = 10 * time.Second

type Service struct {
	DB      *pgxpool.Pool // the console's own tables
	Now     func() time.Time
	Timeout time.Duration // per check; 0 is the usual 10 s
	// Tell emails the team members with these roles; Console is the console's address for links.
	Tell    func(ctx context.Context, roles []string, subject, text string) error
	Console string
	Names   func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)

	mu     sync.Mutex
	checks []Check
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{1,60}$`)

// Register adds checks. A bad definition is a programming error, so it panics at start-up.
func (s *Service) Register(cs ...Check) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range cs {
		switch {
		case !keyPattern.MatchString(c.Key):
			panic("syscheck: bad key " + c.Key)
		case !slices.Contains(Groups, c.Group):
			panic("syscheck: unknown group for " + c.Key)
		case c.Every < time.Minute || c.Every > 24*time.Hour:
			panic("syscheck: interval out of range for " + c.Key)
		case c.Severity != Critical && c.Severity != Warning:
			panic("syscheck: severity for " + c.Key)
		case c.Name == "" || c.Threshold == "" || c.Runbook == "" || c.Run == nil:
			panic("syscheck: incomplete " + c.Key)
		case slices.ContainsFunc(s.checks, func(o Check) bool { return o.Key == c.Key }):
			panic("syscheck: twice " + c.Key)
		}
		s.checks = append(s.checks, c)
	}
}

func (s *Service) Checks() []Check {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.checks)
}

func (s *Service) find(key string) (Check, bool) {
	i := slices.IndexFunc(s.Checks(), func(c Check) bool { return c.Key == key })
	if i < 0 {
		return Check{}, false
	}
	return s.Checks()[i], true
}

// Sync writes the definitions down; checks gone from the code are marked retired.
func (s *Service) Sync(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		q := syscheckdb.New(tx)
		var keys []string
		for _, c := range s.Checks() {
			keys = append(keys, c.Key)
			every := int32(c.Every / time.Second) //nolint:gosec // Register keeps it within a day
			if err := q.SyncCheckpoint(ctx, syscheckdb.SyncCheckpointParams{Key: c.Key, Grp: c.Group, Name: c.Name, Threshold: c.Threshold,
				EverySecs: every, Severity: c.Severity, Runbook: c.Runbook}); err != nil {
				return fmt.Errorf("sync %s: %w", c.Key, err)
			}
		}
		return q.RetireOthers(ctx, keys)
	})
}

type Outcome struct {
	Key    string
	At     time.Time
	Result Result
	Took   time.Duration
}

// run gives every check the same 10 s and turns a crash or an overrun into "unknown".
func (s *Service) run(ctx context.Context, c Check) (o Outcome) {
	o = Outcome{Key: c.Key, At: s.Now()}
	limit := cmp.Or(s.Timeout, Timeout)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan Result, 1)
	safe.Go("syscheck "+c.Key, func() {
		defer func() {
			if p := recover(); p != nil {
				done <- Bad(Unknown, "error", "the check crashed")
				panic(p) // safe.Go logs it
			}
		}()
		done <- c.Run(ctx)
	})
	select {
	case o.Result = <-done:
	case <-ctx.Done():
		o.Result = Bad(Unknown, "timed out", fmt.Sprintf("no answer within %s", limit))
	}
	o.Result.Value, o.Result.Detail = clip(o.Result.Value, 200), clip(o.Result.Detail, 500)
	o.Took = s.Now().Sub(o.At)
	return o
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// Run runs the given checks side by side.
func (s *Service) Run(ctx context.Context, cs []Check) []Outcome {
	out := make([]Outcome, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Add(1)
		safe.Go("syscheck run", func() {
			defer wg.Done()
			out[i] = s.run(ctx, c)
		})
	}
	wg.Wait()
	return out
}

// Save keeps the outcomes. A failure to save is logged, not returned: the results are still shown.
func (s *Service) Save(ctx context.Context, os []Outcome) error {
	q := syscheckdb.New(s.DB)
	var errs []error
	for _, o := range os {
		err := q.AddResult(ctx, syscheckdb.AddResultParams{Key: o.Key, At: o.At, Status: string(o.Result.Status), Value: o.Result.Value,
			Detail: o.Result.Detail, TookMs: int32(min(o.Took, time.Hour) / time.Millisecond)}) //nolint:gosec // capped at an hour
		if err != nil {
			errs = append(errs, fmt.Errorf("save %s: %w", o.Key, err))
		}
	}
	if err := s.alerts(ctx, os); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Due: checks whose last result is older than their interval (a little slack, so a 1-minute
// check doesn't skip every other tick).
func Due(cs []Check, last map[string]time.Time, now time.Time) []Check {
	var due []Check
	for _, c := range cs {
		at, ok := last[c.Key]
		if !ok || now.Sub(at) >= c.Every-10*time.Second {
			due = append(due, c)
		}
	}
	return due
}

// Tick is the worker's every-minute job: run what is due, keep the results, keep the partitions.
func (s *Service) Tick(ctx context.Context) error {
	latest, err := syscheckdb.New(s.DB).Latest(ctx)
	if err != nil {
		return fmt.Errorf("syscheck latest: %w", err)
	}
	last := map[string]time.Time{}
	for _, l := range latest {
		last[l.Key] = l.At
	}
	outs := s.Run(ctx, Due(s.Checks(), last, s.Now()))
	if err := s.Save(ctx, outs); err != nil {
		slog.ErrorContext(ctx, "syscheck results not saved", "err", err)
	}
	return nil
}

// Maintain: tomorrow's partitions, results older than 30 days dropped.
func (s *Service) Maintain(ctx context.Context) error {
	if _, err := syscheckdb.New(s.DB).Partitions(ctx); err != nil {
		return fmt.Errorf("syscheck partitions: %w", err)
	}
	return nil
}
