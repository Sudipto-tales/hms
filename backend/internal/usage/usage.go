// Package usage measures what each hospital uses (Doc 14 §5): files against its plan's storage,
// an estimate of its database rows, feature use per module per day, people and branches.
// Counts only: never what was done or by whom.
package usage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/db"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/usage/usagedb"
)

const (
	TaskDaily = "usage:daily"
	gb        = int64(1) << 30
	warnAt    = 90 // percent of the storage limit
	keepDays  = 3  // Redis counters wait this long for the daily save
)

// India for now (decision 06): a day is a day in the hospital's time zone.
var zone = time.FixedZone("IST", 5*3600+1800)

func dayOf(at time.Time) time.Time {
	y, m, d := at.In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type Service struct {
	DB      *db.DB
	Redis   *redis.Client
	Modules *modules.Service
	Tenants *tenant.Service
	People  *hospitalauth.Service
	Now     func() time.Time
}

var errNoPlan = &httpx.Error{Status: http.StatusPaymentRequired, Code: "no_plan", Message: "This hospital has no plan yet. Please contact HMS support."}

var errFull = &httpx.Error{Status: http.StatusPaymentRequired, Code: "storage_full",
	Message: "Your hospital's file storage is full. Upgrade your plan or buy more storage to upload more."}

func counterKey(day time.Time, tenant uuid.UUID) string {
	return "usage:" + day.Format(time.DateOnly) + ":" + tenant.String()
}

// Count adds one action to a module's count for today. A Redis failure only loses the count.
func (s *Service) Count(ctx context.Context, tenantID uuid.UUID, module string) {
	now := s.Now()
	key := counterKey(dayOf(now), tenantID)
	_, err := s.Redis.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HIncrBy(ctx, key, module, 1)
		p.HSet(ctx, key, module+"@", now.UnixMilli())
		p.Expire(ctx, key, keepDays*24*time.Hour)
		return nil
	})
	if err != nil {
		slog.Warn("usage not counted", "module", module, "err", err)
	}
}

type counted struct {
	actions int64
	last    time.Time
}

// counts reads one day's Redis counters for a hospital.
func (s *Service) counts(ctx context.Context, day time.Time, tenantID uuid.UUID) (map[string]counted, error) {
	raw, err := s.Redis.HGetAll(ctx, counterKey(day, tenantID)).Result()
	if err != nil {
		return nil, fmt.Errorf("usage counters: %w", err)
	}
	out := map[string]counted{}
	for k, v := range raw {
		if strings.HasSuffix(k, "@") {
			continue
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		ms, _ := strconv.ParseInt(raw[k+"@"], 10, 64)
		out[k] = counted{n, time.UnixMilli(ms)}
	}
	return out, nil
}

// Room says whether a hospital may store size more bytes (G12: blocked at 100%). Call it in the
// transaction that records the file, so two uploads at once can't both take the last space.
func (s *Service) Room(ctx context.Context, tx pgx.Tx, t tenant.Tenant, size int64) error {
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return err
	}
	if st.Plan == "" {
		return errNoPlan
	}
	if st.Limits.StorageGB == nil {
		return nil
	}
	if err := usagedb.New(tx).OneAtATime(ctx, "storage:"+t.ID.String()); err != nil {
		return fmt.Errorf("storage room: %w", err)
	}
	used, err := files.Used(ctx, tx, t.ID)
	if err != nil {
		return err
	}
	if used+size > int64(*st.Limits.StorageGB)*gb {
		return errFull
	}
	return nil
}

// Daily saves yesterday's counters and a snapshot of each hospital. Repeating it changes nothing.
func (s *Service) Daily(ctx context.Context) error {
	yesterday := dayOf(s.Now()).AddDate(0, 0, -1)
	all, err := s.Tenants.All(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range all {
		errs = append(errs, s.saveDay(ctx, t.ID, yesterday))
	}
	return errors.Join(errs...)
}

func (s *Service) saveDay(ctx context.Context, tenantID uuid.UUID, day time.Time) error {
	counts, err := s.counts(ctx, day, tenantID)
	if err != nil {
		return err
	}
	err = s.DB.AsPlatform(ctx, func(tx pgx.Tx) error {
		q := usagedb.New(tx)
		d := pgtype.Date{Time: day, Valid: true}
		for module, c := range counts {
			if err := q.SaveDay(ctx, usagedb.SaveDayParams{TenantID: tenantID, Day: d, Module: module, Actions: c.actions, LastAt: c.last}); err != nil {
				return err
			}
		}
		used, err := files.Used(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		est, err := q.EstimateDB(ctx, tenantID)
		if err != nil {
			return err
		}
		return q.SaveSnapshot(ctx, usagedb.SaveSnapshotParams{TenantID: tenantID, Day: d, FilesBytes: used, DbBytes: est})
	})
	if err != nil {
		return fmt.Errorf("usage of %s: %w", tenantID, err)
	}
	return nil
}

func (s *Service) Handle(ctx context.Context, _ *asynq.Task) error { return s.Daily(ctx) }

// Report is the console's Usage tab.
type Report struct {
	Storage  Storage                `json:"storage"`
	Database *Database              `json:"database"` // null until the first nightly run
	Logins   Meter                  `json:"logins"`
	Branches Meter                  `json:"branches"`
	Active30 int64                  `json:"active30"`
	Roles    []hospitalauth.RoleUse `json:"roles"`
	Features []Feature              `json:"features"`
}

type Storage struct {
	UsedBytes  int64  `json:"usedBytes"`
	LimitBytes *int64 `json:"limitBytes"` // null: unlimited, or no plan
	Percent    int    `json:"percent"`
	Warn       bool   `json:"warn"` // at 90% or more
	Full       bool   `json:"full"`
}

type Database struct {
	Bytes int64     `json:"bytes"`
	On    time.Time `json:"on"`
}

type Meter struct {
	Used  int64  `json:"used"`
	Limit *int32 `json:"limit"`
}

type Feature struct {
	Module string    `json:"module"`
	Name   string    `json:"name"`
	Days30 int64     `json:"days30"` // the last 30 days, today included
	Today  int64     `json:"today"`
	LastAt time.Time `json:"lastAt"`
}

// StorageOf is the storage meter alone, for pages that show only it.
func (s *Service) StorageOf(ctx context.Context, t tenant.Tenant) (out Storage, err error) {
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return out, err
	}
	err = s.DB.AsPlatform(ctx, func(tx pgx.Tx) (err error) {
		out.UsedBytes, err = files.Used(ctx, tx, t.ID)
		return err
	})
	if err != nil || st.Limits.StorageGB == nil {
		return out, err
	}
	limit := int64(*st.Limits.StorageGB) * gb
	out.LimitBytes = &limit
	if limit > 0 {
		out.Percent = int(min(out.UsedBytes*100/limit, 999))
	}
	out.Warn, out.Full = out.Percent >= warnAt, out.UsedBytes >= limit
	return out, nil
}

func (s *Service) Of(ctx context.Context, t tenant.Tenant) (out Report, err error) {
	if out.Storage, err = s.StorageOf(ctx, t); err != nil {
		return out, err
	}
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return out, err
	}
	out.Logins.Limit, out.Branches.Limit = st.Limits.Users, st.Limits.Branches
	if out.Logins.Used, err = s.People.Logins(ctx, t.ID); err != nil {
		return out, err
	}
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return out, err
	}
	out.Branches.Used = buyer.Branches
	if out.Roles, out.Active30, err = s.People.Use(ctx, t.ID, s.Now().AddDate(0, 0, -30)); err != nil {
		return out, err
	}
	today := dayOf(s.Now())
	counts, err := s.counts(ctx, today, t.ID)
	if err != nil {
		return out, err
	}
	byModule := map[string]*Feature{}
	err = s.DB.AsPlatform(ctx, func(tx pgx.Tx) error {
		q := usagedb.New(tx)
		rows, err := q.Features(ctx, usagedb.FeaturesParams{TenantID: t.ID, Since: pgtype.Date{Time: today.AddDate(0, 0, -29), Valid: true}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			byModule[r.Module] = &Feature{Module: r.Module, Days30: r.Actions, LastAt: r.LastAt}
		}
		snap, err := q.LastSnapshot(ctx, t.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		out.Database = &Database{snap.DbBytes, snap.Day.Time}
		return nil
	})
	if err != nil {
		return out, err
	}
	// Today isn't saved yet: it comes from Redis.
	for module, c := range counts {
		f := byModule[module]
		if f == nil {
			f = &Feature{Module: module}
			byModule[module] = f
		}
		f.Today = c.actions
		f.Days30 += c.actions
		if c.last.After(f.LastAt) {
			f.LastAt = c.last
		}
	}
	out.Features = []Feature{}
	for _, m := range modules.Catalogue {
		if f := byModule[m.Key]; f != nil {
			f.Name = m.Name
			out.Features = append(out.Features, *f)
		}
	}
	return out, nil
}

func (s *Service) ConsoleRoutes(r *access.Router) {
	r.Handle(http.MethodGet, "/tenants/{id}/usage", access.Can(platformauth.PermView), s.handleUsage)
}

func (s *Service) handleUsage(w http.ResponseWriter, r *http.Request) error {
	id, err := tenant.IDOf(r)
	if err != nil {
		return err
	}
	t, err := s.Tenants.Get(r.Context(), id)
	if err != nil {
		return err
	}
	out, err := s.Of(r.Context(), t)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}
