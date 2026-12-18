// Package hr holds attendance, leave and shift rosters, for HR and for each employee's own pages
// (step 22a). Payroll reads a month's unpaid days from it through MonthOf.
package hr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/hr/hrdb"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var ist = time.FixedZone("IST", 5*3600+1800)

var (
	errNotFound  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This isn't in your list."}
	errNoPerson  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This employee isn't in your list."}
	errDecided   = &httpx.Error{Status: http.StatusConflict, Code: "already_decided", Message: "This was already decided. Reload the list."}
	errOwn       = &httpx.Error{Status: http.StatusForbidden, Code: "own_request", Message: "Someone else must decide your own request."}
	errWide      = &httpx.Error{Status: http.StatusForbidden, Code: "every_branch", Message: "These rules are for every branch: only someone who manages all branches can change them."}
	errBranch    = &httpx.Error{Status: http.StatusConflict, Code: "choose_branch", Message: "Choose a branch first."}
	errPayLocked = &httpx.Error{Status: http.StatusConflict, Code: "month_locked", Message: "The pay for this month is already worked out. HR can send the pay run back, or correct it in the next one."}
)

// Messages tells staff about decisions (notify.Service).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB       *db.DB
	Gate     access.Gate
	Messages Messages
	Bell     personal.Bell
	Now      func() time.Time
}

func Open(data *db.DB, gate access.Gate, messages Messages) *Service {
	return &Service{DB: data, Gate: gate, Messages: messages, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	me, see, approve, leave, shift := access.SignedIn(), access.Can("attendance:read"), access.Can("attendance:approve"), access.Can("leave:approve"), access.Can("shift:manage")
	a := r.Module("attendance", s.Gate)
	a.Handle(get, "/me/attendance", me, s.handleMine)
	a.Handle(post, "/me/attendance", me.Own(), s.handlePunch)
	a.Handle(post, "/me/corrections", me.Own(), s.handleAskCorrection)
	a.Handle(post, "/me/corrections/{id}/cancel", me.Own(), s.handleCancelCorrection)
	a.Handle(get, "/attendance", see, s.handleRegister)
	a.Handle(get, "/attendance/export", see, s.handleExport)
	a.Handle(post, "/attendance/mark", access.Can("attendance:record"), s.handleMark)
	a.Handle(put, "/attendance/day", approve, s.handleCorrect)
	a.Handle(get, "/attendance/corrections", approve, s.handleCorrections)
	a.Handle(post, "/attendance/corrections/{id}/decide", approve, s.handleDecideCorrection)
	a.Handle(get, "/attendance/rules", see, s.handleRules)
	a.Handle(put, "/attendance/rules", approve, s.handleSaveRules)
	a.Handle(get, "/me/leave", me, s.handleMyLeave)
	a.Handle(post, "/me/leave", me.Own(), s.handleApply)
	a.Handle(post, "/me/leave/{id}/cancel", me.Own(), s.handleCancelMine)
	a.Handle(get, "/leave", leave, s.handleLeaves)
	a.Handle(post, "/leave", leave, s.handleApplyFor)
	a.Handle(post, "/leave/{id}/decide", leave, s.handleDecideLeave)
	a.Handle(post, "/leave/{id}/cancel", leave, s.handleCancelLeave)
	a.Handle(get, "/leave/types", me, s.handleTypes)
	a.Handle(post, "/leave/types", leave, s.handleAddType)
	a.Handle(put, "/leave/types/{id}", leave, s.handleEditType)
	a.Handle(get, "/leave/balances/{id}", leave, s.handleBalances)
	a.Handle(put, "/leave/balances/{id}", leave, s.handleAdjust)
	h := r.Module("shifts", s.Gate)
	h.Handle(get, "/me/shifts", me, s.handleMyShifts)
	h.Handle(get, "/me/swaps/options", me, s.handleSwapOptions)
	h.Handle(post, "/me/swaps", me.Own(), s.handleAskSwap)
	h.Handle(post, "/me/swaps/{id}/answer", me.Own(), s.handleAnswerSwap)
	h.Handle(post, "/me/swaps/{id}/cancel", me.Own(), s.handleCancelSwap)
	h.Handle(get, "/roster", shift, s.handleRoster)
	h.Handle(put, "/roster/cell", shift, s.handlePlan)
	h.Handle(post, "/roster/copy", shift, s.handleCopy)
	h.Handle(post, "/roster/publish", shift, s.handlePublish)
	h.Handle(post, "/roster/swaps/{id}/decide", shift, s.handleDecideSwap)
	h.Handle(post, "/shifts", shift, s.handleAddShift)
	h.Handle(put, "/shifts/{id}", shift, s.handleEditShift)
}

// in runs f in the hospital's transaction, after its first use has filled in the standard rules.
func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *hrdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error {
		q := hrdb.New(tx)
		if _, err := s.rules(ctx, q); err != nil {
			return err
		}
		return f(tx, q)
	})
}

func half(days int16) *int16 { days *= 2; return &days }

// rules reads the hospital's, making the standard ones (Doc 22) the first time.
func (s *Service) rules(ctx context.Context, q *hrdb.Queries) (hrdb.AttendanceRule, error) {
	r, err := q.Rules(ctx)
	if !errors.Is(err, pgx.ErrNoRows) {
		return r, err
	}
	n, err := q.AddRules(ctx, dayOf(s.Now()))
	if err != nil {
		return r, fmt.Errorf("add rules: %w", err)
	}
	if n == 1 {
		three := int16(3)
		for _, t := range []hrdb.AddTypeParams{
			{Name: "Casual", Paid: true, YearlyHalves: half(12), MaxDays: &three, Note: "Max 3 days at a time", Active: true},
			{Name: "Sick", Paid: true, YearlyHalves: half(12), CarryHalves: 60, Note: "Certificate after 2 days", Active: true},
			{Name: "Earned", Paid: true, YearlyHalves: half(18), CarryHalves: 90, NoticeDays: 7, Note: "Apply 7 days ahead", Active: true},
			{Name: "Maternity", Paid: true, YearlyHalves: half(182), EveryDay: true, Note: "As per law", Active: true},
			{Name: "Unpaid", Note: "Taken off the pay", Active: true},
		} {
			if _, err := q.AddType(ctx, t); err != nil {
				return r, fmt.Errorf("leave type: %w", err)
			}
		}
		for _, x := range []hrdb.AddShiftParams{
			{Code: "M", Name: "Morning", Starts: 7 * 60, Ends: 15 * 60, Tone: "amber", Active: true},
			{Code: "E", Name: "Evening", Starts: 15 * 60, Ends: 23 * 60, Tone: "sky", Active: true},
			{Code: "N", Name: "Night", Starts: 23 * 60, Ends: 7 * 60, Tone: "violet", Active: true},
			{Code: "G", Name: "General", Starts: 9 * 60, Ends: 17 * 60, Tone: "teal", Active: true},
		} {
			if _, err := q.AddShift(ctx, x); err != nil {
				return r, fmt.Errorf("shift: %w", err)
			}
		}
	}
	return q.Rules(ctx)
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action string, kind string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// tell sends after the commit; a hospital without a channel for it simply doesn't send.
func (s *Service) tell(ctx context.Context, e hospitalauth.Employee, template string, data map[string]string) {
	link := "/me/attendance"
	if template == "leave_decided" {
		link = "/me/leave"
	}
	s.Bell.Ring(ctx, tenant.From(ctx).ID, []uuid.UUID{e.ID}, personal.Notice{Kind: template, Params: maps.Clone(data), Link: link})
	if e.Phone == "" && e.Email == "" {
		return
	}
	data["name"] = e.Name
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: "alert", Template: template, Phone: e.Phone, Email: e.Email, Data: data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.ErrorContext(ctx, "hr message not sent", "template", template, "err", err)
	}
}

// ---- people ----

type people []hospitalauth.Employee

func (p people) find(id uuid.UUID) (hospitalauth.Employee, bool) {
	i := slices.IndexFunc(p, func(e hospitalauth.Employee) bool { return e.ID == id })
	if i < 0 {
		return hospitalauth.Employee{}, false
	}
	return p[i], true
}

func (p people) name(id uuid.UUID) string { e, _ := p.find(id); return e.Name }

func (p people) ids() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(p))
	for _, e := range p {
		out = append(out, e.ID)
	}
	return out
}

// team is who works at the browser's branch and is under this person's permission there.
// People without a branch appear for whoever holds it everywhere.
func team(ctx context.Context, tx pgx.Tx, perm string) (people, error) {
	p := hospitalauth.From(ctx)
	all, err := hospitalauth.Employees(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := people{}
	for _, e := range all {
		here := p.Branch == nil || e.BranchID == nil || *e.BranchID == *p.Branch
		if e.Employed && here && p.CanAt(perm, e.BranchID) {
			out = append(out, e)
		}
	}
	return out, nil
}

// reach finds one employee the person may act on with perm, at whatever branch that is.
func reach(ctx context.Context, tx pgx.Tx, id uuid.UUID, perm string) (hospitalauth.Employee, error) {
	all, err := hospitalauth.Employees(ctx, tx)
	if err != nil {
		return hospitalauth.Employee{}, err
	}
	e, ok := people(all).find(id)
	if !ok || !hospitalauth.From(ctx).CanAt(perm, e.BranchID) {
		return e, errNoPerson
	}
	return e, nil
}

// notOwn: nobody decides about themselves, except an admin (a small hospital may have only one).
func notOwn(ctx context.Context, user uuid.UUID) error {
	if p := hospitalauth.From(ctx); p.User.ID == user && !p.Admin {
		return errOwn
	}
	return nil
}

// ---- days, times, input ----

func dayOf(t time.Time) time.Time {
	n := t.In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// at is minutes after a day's midnight in India.
func at(day time.Time, minutes int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, ist)
}

func monthOf(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func iso(day time.Time) string { return day.Format(time.DateOnly) }

func hhmm(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(ist).Format("15:04")
}

func clock(m int16) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// checkClock reads HH:MM as minutes.
func checkClock(f validate.Fields, field, s string) int {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		f.Add(field, "Enter a time, like 09:15.")
		return 0
	}
	return t.Hour()*60 + t.Minute()
}

func checkKey(f validate.Fields, s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		f.Add("key", "Reload the form and try again.")
	}
	return id
}

func checkReason(f validate.Fields, s *string) {
	f.Text("reason", s, 200)
	if _, bad := f["reason"]; !bad && len([]rune(*s)) < 3 {
		f.Add("reason", "Say why, in a few words.")
	}
}

type decideBody struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

func (b *decideBody) Validate(f validate.Fields) {
	f.Optional("note", &b.Note, 200)
}

func (b *decideBody) status() string {
	if b.Approve {
		return "approved"
	}
	return "rejected"
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (b *reasonBody) Validate(f validate.Fields) { checkReason(f, &b.Reason) }

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, errNotFound
	}
	return id, nil
}

func queryDay(r *http.Request, name string, fallback time.Time) (time.Time, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return fallback, nil
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil || d.Year() < 2000 || d.Year() > 2200 {
		return d, httpx.Invalid(validate.Fields{name: "Enter a date."})
	}
	return d, nil
}

func queryMonth(r *http.Request, fallback time.Time) (time.Time, error) {
	v := r.URL.Query().Get("month")
	if v == "" {
		return monthOf(fallback), nil
	}
	m, err := time.Parse("2006-01", v)
	if err != nil || m.Year() < 2000 || m.Year() > 2200 {
		return m, httpx.Invalid(validate.Fields{"month": "Choose a month."})
	}
	return m, nil
}

func uniqueOn(err error, name string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && strings.Contains(pe.ConstraintName, name)
}

// ---- months whose pay is worked out ----

// openMonths shares the HR lock and refuses when any month of from..to is locked.
func openMonths(ctx context.Context, q *hrdb.Queries, from, to time.Time) error {
	if err := q.ShareHR(ctx); err != nil {
		return fmt.Errorf("share: %w", err)
	}
	locked, err := q.LockedMonths(ctx, hrdb.LockedMonthsParams{FromMonth: monthOf(from), ToMonth: monthOf(to)})
	if err != nil {
		return fmt.Errorf("locks: %w", err)
	}
	if len(locked) > 0 {
		return errPayLocked
	}
	return nil
}

// LockMonth stops changes to what a month's pay was worked out from. Take it before reading MonthOf.
// tx is the caller's db.InTenant transaction.
func LockMonth(ctx context.Context, tx pgx.Tx, month time.Time) error {
	q := hrdb.New(tx)
	if err := q.HoldHR(ctx); err != nil {
		return fmt.Errorf("hold: %w", err)
	}
	if err := q.AddLock(ctx, month); err != nil {
		return fmt.Errorf("lock month: %w", err)
	}
	return nil
}

// UnlockMonth is for a pay run that was sent back.
func UnlockMonth(ctx context.Context, tx pgx.Tx, month time.Time) error {
	if err := hrdb.New(tx).DropLock(ctx, month); err != nil {
		return fmt.Errorf("unlock month: %w", err)
	}
	return nil
}
