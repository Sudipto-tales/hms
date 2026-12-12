// Package deploys is the simple Deployments page (26a): what runs now and what ran before.
// Each API and worker start writes itself down; the full pipeline view comes with step 26.
package deploys

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/access"
	"hms/internal/config"
	"hms/internal/db"
	"hms/internal/deploys/deploysdb"
	"hms/internal/httpx"
	"hms/internal/platformauth"
	"hms/migrations"
)

type Service struct {
	DB   *pgxpool.Pool // the console's own tables
	Data *db.DB        // the schema version
	Cfg  config.Config
	Now  func() time.Time
}

// Record: this process started. A failure is returned for the caller to log; it never stops a start.
func (s *Service) Record(ctx context.Context, service string) error {
	c, err := s.Data.Catalog(ctx, time.Second)
	if err != nil {
		return fmt.Errorf("deployment: %w", err)
	}
	host, _ := os.Hostname()
	err = deploysdb.New(s.DB).Record(ctx, deploysdb.RecordParams{Service: service, Version: s.Cfg.Version, Commit: s.Cfg.Commit, Env: s.Cfg.Env,
		SchemaVersion: c.SchemaVersion, Migration: migrations.LatestName(), Host: host, DeployedBy: cmp.Or(s.Cfg.DeployedBy, "unknown"), StartedAt: s.Now()})
	if err != nil {
		return fmt.Errorf("deployment: %w", err)
	}
	return nil
}

func (s *Service) ConsoleRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/deployments", access.Can(platformauth.PermDeploy), s.handle)
}

type service struct {
	Version   string    `json:"version"`
	Commit    string    `json:"commit"`
	Host      string    `json:"host"`
	StartedAt time.Time `json:"startedAt"`
	By        string    `json:"by"`
}

type release struct {
	Version   string    `json:"version"`
	Commit    string    `json:"commit"`
	Env       string    `json:"env"`
	FirstAt   time.Time `json:"firstAt"`
	LastAt    time.Time `json:"lastAt"`
	By        string    `json:"by"`
	Migration string    `json:"migration"`
	Starts    int       `json:"starts"`
	Status    string    `json:"status"` // live, previous (the rollback target), old
}

func (s *Service) handle(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	q := deploysdb.New(s.DB)
	latest, err := q.Latest(ctx)
	if err != nil {
		return err
	}
	live := map[string]*service{"api": nil, "worker": nil}
	for _, d := range latest {
		live[d.Service] = &service{d.Version, d.Commit, d.Host, d.StartedAt, d.DeployedBy}
	}
	rows, err := q.Releases(ctx)
	if err != nil {
		return err
	}
	out := make([]release, 0, len(rows))
	for i, x := range rows {
		out = append(out, release{x.Version, x.Commit, x.Env, x.FirstAt, x.LastAt, x.DeployedBy, x.Migration, int(x.Starts), statusAt(i)})
	}
	c, err := s.Data.Catalog(ctx, time.Second)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{
		"live": live, "releases": out, "env": s.Cfg.Env,
		"schema": map[string]any{"version": c.SchemaVersion, "dirty": c.Dirty, "expected": migrations.Latest(), "name": migrations.LatestName()},
	})
	return nil
}

func statusAt(i int) string {
	switch i {
	case 0:
		return "live"
	case 1:
		return "previous"
	}
	return "old"
}
