// Package ipd is in-patient care and the emergency department (step 21): admissions with their bed
// stays and transfers, bed-days posted to the patient's charges, signed discharge summaries, and the
// emergency board with triage, bays and the on-call doctor's alert. Beds belong to wards (21a): only
// an admission sets one occupied, through wards.SetStatus.
package ipd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/ipd/ipddb"
	"hms/internal/live"
	"hms/internal/notify"
	"hms/internal/tenant"
)

var ist = time.FixedZone("IST", 5*3600+1800)

var (
	errNoBranch    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This branch isn't in your list."}
	errNoAdmission = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This admission isn't in your list."}
	errNoVisit     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This emergency visit isn't in your list."}
	errBedTaken    = &httpx.Error{Status: http.StatusConflict, Code: "bed_taken", Message: "This bed isn't free any more. Choose another."}
	errInBed       = &httpx.Error{Status: http.StatusConflict, Code: "already_admitted", Message: "This patient is already admitted."}
	errDischarged  = &httpx.Error{Status: http.StatusConflict, Code: "discharged", Message: "This patient was already discharged."}
	errStale       = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone else changed this meanwhile. Reload and try again."}
	errNeedSummary = &httpx.Error{Status: http.StatusConflict, Code: "needs_summary", Message: "Sign the discharge summary first."}
	errClosed      = &httpx.Error{Status: http.StatusConflict, Code: "closed", Message: "This emergency visit is already closed."}
	errBayTaken    = &httpx.Error{Status: http.StatusConflict, Code: "bay_taken", Message: "Another patient is in this bay. Choose another."}
	errInER        = &httpx.Error{Status: http.StatusConflict, Code: "already_in_er", Message: "This patient already has an open emergency visit."}
	errBayName     = &httpx.Error{Status: http.StatusConflict, Code: "bay_exists", Message: "This branch already has a bay with this name."}
)

// Messages sends through the hospital's own channels (step 07).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB        *db.DB
	Gate      access.Gate
	Messages  Messages
	Redis     *redis.Client
	Now       func() time.Time
	StreamFor time.Duration
}

func Open(data *db.DB, gate access.Gate, msgs Messages, rdb *redis.Client) *Service {
	return &Service{DB: data, Gate: gate, Messages: msgs, Redis: rdb, Now: time.Now, StreamFor: 25 * time.Second}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	beds, sign := access.Can("bed:manage"), access.Can("discharge:sign")
	in := r.Module("ipd", s.Gate)
	in.Handle(http.MethodGet, "/beds/stream", beds, s.handleStream("beds", "bed:manage"))
	in.Handle(http.MethodGet, "/admissions", beds, s.handleAdmissions)
	in.Handle(http.MethodPost, "/admissions", beds, s.handleAdmit)
	in.Handle(http.MethodGet, "/admissions/{id}", beds, s.handleAdmission)
	in.Handle(http.MethodPost, "/admissions/{id}/transfer", beds, s.handleTransfer)
	in.Handle(http.MethodPost, "/admissions/{id}/advise", beds, s.handleAdvise)
	in.Handle(http.MethodPost, "/admissions/{id}/summary", sign, s.handleSummary)
	in.Handle(http.MethodPost, "/admissions/{id}/discharge", beds, s.handleDischarge)
	er := r.Module("emergency", s.Gate)
	run := access.Can("emergency:manage")
	er.Handle(http.MethodGet, "/er", run, s.handleBoard)
	er.Handle(http.MethodGet, "/er/stream", run, s.handleStream("er", "emergency:manage"))
	er.Handle(http.MethodPost, "/er", run, s.handleRegister)
	er.Handle(http.MethodPost, "/er/{id}/assign", run, s.handleAssign)
	er.Handle(http.MethodPost, "/er/{id}/triage", run, s.handleRetriage)
	er.Handle(http.MethodPost, "/er/{id}/close", run, s.handleClose)
	er.Handle(http.MethodPut, "/er/oncall", run, s.handleOnCall)
	er.Handle(http.MethodPost, "/er/bays", run, s.handleAddBay)
	er.Handle(http.MethodPut, "/er/bays/{id}", run, s.handleBayActive)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *ipddb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, ipddb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func (s *Service) changed(ctx context.Context, kind string, branch uuid.UUID) {
	live.Publish(ctx, s.Redis, live.Topic(kind, tenant.From(ctx).ID, branch))
}

func (s *Service) handleStream(kind, perm string) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		var b tenant.Branch
		err := s.in(ctx, func(tx pgx.Tx, _ *ipddb.Queries) error {
			var err error
			b, err = branch(ctx, tx, r.URL.Query().Get("branch"), perm)
			return err
		})
		if err != nil {
			return err
		}
		return live.Stream(w, r, s.Redis, live.Topic(kind, tenant.From(ctx).ID, b.ID), s.StreamFor)
	}
}

func unique(err error, index string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && (index == "" || pe.ConstraintName == index)
}

func idParam(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	return id, err == nil
}

// branch picks the given id, else the browser's branch, else the main one; it must be active and allow perm.
func branch(ctx context.Context, tx pgx.Tx, want, perm string) (tenant.Branch, error) {
	p := hospitalauth.From(ctx)
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return tenant.Branch{}, err
	}
	pick := p.Branch
	if want != "" {
		id, err := uuid.Parse(want)
		if err != nil {
			return tenant.Branch{}, errNoBranch
		}
		pick = &id
	}
	i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return pick != nil && b.ID == *pick || pick == nil && b.Main })
	if i < 0 || !bs[i].Active || !p.CanAt(perm, &bs[i].ID) {
		return tenant.Branch{}, errNoBranch
	}
	return bs[i], nil
}

func next(ctx context.Context, q *ipddb.Queries, kind string) (string, error) {
	n, err := q.NextNo(ctx, kind)
	if err != nil {
		return "", fmt.Errorf("next %s: %w", kind, err)
	}
	return fmt.Sprintf("%s-%06d", kind, n), nil
}

// dayOf is the calendar day in India of a moment, as midnight UTC (a date).
func dayOf(t time.Time) time.Time {
	l := t.In(ist)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

// Stay is one bed an admission used.
type Stay struct {
	Ward uuid.UUID
	Bed  uuid.UUID
	From time.Time
	To   *time.Time
}

// BedDay is one calendar day billed, at the ward the patient was in at that day's midnight.
type BedDay struct {
	Day  time.Time // date
	Ward uuid.UUID
}

// BedDays applies the midnight census: each day from admission up to (not including) upto is billed
// at the ward of the bed held at the end of that day. A discharge on the day of admission still
// counts one day. stays are in order.
func BedDays(stays []Stay, upto time.Time, discharged bool) []BedDay {
	if len(stays) == 0 {
		return nil
	}
	first := dayOf(stays[0].From)
	var out []BedDay
	for d := first; d.Before(upto); d = d.AddDate(0, 0, 1) {
		end := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, ist).AddDate(0, 0, 1).Add(-time.Nanosecond)
		for i := len(stays) - 1; i >= 0; i-- {
			st := stays[i]
			if !st.From.After(end) && (st.To == nil || st.To.After(end)) {
				out = append(out, BedDay{d, st.Ward})
				break
			}
		}
	}
	if discharged && len(out) == 0 {
		out = append(out, BedDay{first, stays[len(stays)-1].Ward})
	}
	return out
}
