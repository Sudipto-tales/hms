package doctors

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/doctors/doctorsdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/settings"
	"hms/internal/tenant"
)

// India only for now (step 06: the time zone is fixed).
var india = time.FixedZone("IST", 5*3600+1800)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Now  func() time.Time
}

// Open also adds the "doctors" step to the hospital's setup checklist.
func Open(data *db.DB, gate access.Gate, set *settings.Service) *Service {
	s := &Service{DB: data, Gate: gate, Now: time.Now}
	set.Register(settings.Step{Key: "doctors", Title: "Doctors & schedules", Sub: "Specialty, registration no., weekly hours",
		Icon: "stethoscope", Nav: "/doctors", Module: "doctors", Required: true, Order: 50,
		Done: func(ctx context.Context, tx pgx.Tx, _ tenant.Tenant) (bool, error) {
			n, err := doctorsdb.New(tx).ScheduledDoctors(ctx)
			return n > 0, err
		}})
	return s
}

var (
	errNoDoctor  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This doctor isn't in your list."}
	errNoProfile = &httpx.Error{Status: http.StatusConflict, Code: "no_profile", Message: "Add the doctor's clinical details first."}
	errRegTaken  = &httpx.Error{Status: http.StatusConflict, Code: "reg_taken", Message: "Another doctor here has this registration number."}
	errNoBranch  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This branch isn't in your list."}
	errLeaveSame = &httpx.Error{Status: http.StatusConflict, Code: "leave_overlap", Message: "The doctor already has leave on some of these days."}
	errPast      = &httpx.Error{Status: http.StatusConflict, Code: "past", Message: "This is over and stays in the record."}
	errExcSame   = &httpx.Error{Status: http.StatusConflict, Code: "exception_exists", Message: "This day already has a change at this branch. Remove it first."}
	errNotFound  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "Not found."}
)

func overlapError(c *Clash, day string) error {
	msg := fmt.Sprintf("These hours overlap the doctor's %s–%s session", Clock(c.A.Starts), Clock(c.A.Ends))
	if day != "" {
		msg += " on " + day
	}
	return &httpx.Error{Status: http.StatusConflict, Code: "overlap", Message: msg + "."}
}

func (s *Service) today() time.Time {
	n := s.Now().In(india)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *doctorsdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, doctorsdb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, doctor uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "doctors." + action,
		TargetType: "doctor", TargetID: doctor.String(), Client: httpx.ClientOf(r), Details: details})
}

func minutes(t pgtype.Time) int { return int(t.Microseconds / 60_000_000) }

func clockTime(m int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(m) * 60_000_000, Valid: true}
}

func maxOf(n *int16) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}

func toSession(r doctorsdb.DoctorSchedule) Session {
	return Session{Branch: r.BranchID, Weekday: int(r.Weekday), Starts: minutes(r.Starts), Ends: minutes(r.Ends), Slot: int(r.SlotMinutes), Max: maxOf(r.MaxPatients)}
}

func toException(r doctorsdb.ScheduleException) Exception {
	x := Exception{Branch: r.BranchID, Day: r.Day, Off: r.Kind == "off"}
	if !x.Off && r.SlotMinutes != nil {
		x.Hours = Session{Branch: r.BranchID, Starts: minutes(r.Starts), Ends: minutes(r.Ends), Slot: int(*r.SlotMinutes), Max: maxOf(r.MaxPatients)}
	}
	return x
}

// rules gathers one doctor's rules for the days from..to.
func (s *Service) rules(ctx context.Context, tx pgx.Tx, q *doctorsdb.Queries, doctor uuid.UUID, from, to time.Time) (Rules, error) {
	var r Rules
	rows, err := q.SessionsOf(ctx, doctor)
	if err != nil {
		return r, fmt.Errorf("sessions: %w", err)
	}
	for _, x := range rows {
		r.Sessions = append(r.Sessions, toSession(x))
	}
	exc, err := q.ExceptionsFrom(ctx, doctorsdb.ExceptionsFromParams{UserID: doctor, Since: from})
	if err != nil {
		return r, fmt.Errorf("exceptions: %w", err)
	}
	for _, x := range exc {
		r.Exceptions = append(r.Exceptions, toException(x))
	}
	leaves, err := q.LeavesFrom(ctx, doctorsdb.LeavesFromParams{UserID: doctor, Since: from})
	if err != nil {
		return r, fmt.Errorf("leaves: %w", err)
	}
	for _, l := range leaves {
		r.Leaves = append(r.Leaves, Leave{l.FromDay, l.ToDay})
	}
	r.Holidays, err = settings.Holidays(ctx, tx, from, to)
	return r, err
}

// Slots lists a doctor's slots on day (a date) at branch, or at every branch when branch is nil.
// tx is the caller's db.InTenant transaction. Appointments (step 15) take out what is booked.
func (s *Service) Slots(ctx context.Context, tx pgx.Tx, doctor uuid.UUID, branch *uuid.UUID, day time.Time) ([]Slot, error) {
	r, err := s.rules(ctx, tx, doctorsdb.New(tx), doctor, day, day)
	if err != nil {
		return nil, err
	}
	out := Compute(r, day, india, s.Now())
	if branch != nil {
		out = slices.DeleteFunc(out, func(x Slot) bool { return x.Branch != *branch })
	}
	return out, nil
}

// Info is what other modules may know about a doctor with clinical details.
type Info struct {
	ID            uuid.UUID
	Name          string
	Specialty     string
	Room          string
	RegNo         string
	Qualification string
	FeePaise      int64 // a first visit, before any tax
	DepartmentID  *uuid.UUID
	HomeBranch    *uuid.UUID
	Branches      []uuid.UUID // where they have weekly sessions
}

// Roster lists the doctors who have clinical details; tx is the caller's db.InTenant transaction.
func Roster(ctx context.Context, tx pgx.Tx) ([]Info, error) {
	q := doctorsdb.New(tx)
	people, err := hospitalauth.Doctors(ctx, tx)
	if err != nil {
		return nil, err
	}
	profiles, err := q.Profiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("profiles: %w", err)
	}
	all, err := q.AllSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("sessions: %w", err)
	}
	out := []Info{}
	for _, d := range people {
		i := slices.IndexFunc(profiles, func(p doctorsdb.DoctorProfile) bool { return p.UserID == d.ID })
		if i < 0 {
			continue
		}
		in := Info{ID: d.ID, Name: d.Name, Specialty: profiles[i].Specialty, Room: profiles[i].Room, RegNo: profiles[i].RegNo, Qualification: profiles[i].Qualification, FeePaise: profiles[i].FeePaise, DepartmentID: d.DepartmentID, HomeBranch: d.BranchID, Branches: []uuid.UUID{}}
		for _, x := range all {
			if x.UserID == d.ID && !slices.Contains(in.Branches, x.BranchID) {
				in.Branches = append(in.Branches, x.BranchID)
			}
		}
		out = append(out, in)
	}
	return out, nil
}

// visible: a doctor is seen from their home branch and from every branch they work at.
func visible(p hospitalauth.Principal, perm string, d hospitalauth.Doctor, at []uuid.UUID) bool {
	if p.CanAt(perm, d.BranchID) {
		return true
	}
	return slices.ContainsFunc(at, func(b uuid.UUID) bool { return p.CanAt(perm, &b) })
}

// doctor loads a doctor the person may see with perm, or errNoDoctor.
func (s *Service) doctor(ctx context.Context, tx pgx.Tx, q *doctorsdb.Queries, id uuid.UUID, perm string) (hospitalauth.Doctor, []doctorsdb.DoctorSchedule, error) {
	d, err := hospitalauth.DoctorByID(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, nil, errNoDoctor
	}
	if err != nil {
		return d, nil, fmt.Errorf("doctor: %w", err)
	}
	rows, err := q.SessionsOf(ctx, id)
	if err != nil {
		return d, nil, fmt.Errorf("sessions: %w", err)
	}
	at := []uuid.UUID{}
	for _, r := range rows {
		at = append(at, r.BranchID)
	}
	if !visible(hospitalauth.From(ctx), perm, d, at) {
		return d, nil, errNoDoctor
	}
	return d, rows, nil
}

func (s *Service) branch(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(bs, func(b tenant.Branch) bool { return b.ID == id }) {
		return errNoBranch
	}
	return nil
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("doctors", s.Gate)
	read, manage := access.Can("doctor:read"), access.Can("schedule:manage")
	in.Handle(http.MethodGet, "/doctors", read, s.handleList)
	in.Handle(http.MethodGet, "/doctors/{id}", read, s.handleOne)
	in.Handle(http.MethodGet, "/doctors/{id}/slots", read, s.handleSlots)
	in.Handle(http.MethodPut, "/doctors/{id}/profile", access.Can("doctor:update"), s.handleProfile)
	in.Handle(http.MethodPut, "/doctors/{id}/schedule/{branch}", manage, s.handleSchedule)
	in.Handle(http.MethodPost, "/doctors/{id}/leaves", manage, s.handleAddLeave)
	in.Handle(http.MethodDelete, "/doctors/{id}/leaves/{leave}", manage, s.handleDropLeave)
	in.Handle(http.MethodPost, "/doctors/{id}/exceptions", manage, s.handleAddException)
	in.Handle(http.MethodDelete, "/doctors/{id}/exceptions/{exception}", manage, s.handleDropException)
}

func tenantBranches(ctx context.Context, tx pgx.Tx) ([]tenant.Branch, error) {
	return tenant.BranchesOf(ctx, tx, tenant.From(ctx))
}

func holidaysOn(ctx context.Context, tx pgx.Tx, day time.Time) (map[uuid.UUID][]time.Time, error) {
	return settings.Holidays(ctx, tx, day, day)
}

// ErrNoProfile: the person has no clinical details, so nothing to charge.
var ErrNoProfile = errors.New("no doctor profile")

// Fees is what a doctor's visit costs.
type Fees struct {
	Name         string
	Fee          int64 // paise
	Followup     int64 // paise, within FollowupDays of the last visit
	FollowupDays int
	DepartmentID *uuid.UUID
}

// FeesOf reads a doctor's fees; tx is the caller's db.InTenant transaction.
func FeesOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Fees, error) {
	roster, err := Roster(ctx, tx)
	if err != nil {
		return Fees{}, err
	}
	i := slices.IndexFunc(roster, func(d Info) bool { return d.ID == id })
	if i < 0 {
		return Fees{}, ErrNoProfile
	}
	p, err := doctorsdb.New(tx).Profile(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Fees{}, ErrNoProfile
	}
	if err != nil {
		return Fees{}, fmt.Errorf("profile: %w", err)
	}
	return Fees{roster[i].Name, p.FeePaise, p.FollowupPaise, int(p.FollowupDays), roster[i].DepartmentID}, nil
}
