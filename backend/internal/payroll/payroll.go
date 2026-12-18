// Package payroll works out a month's pay from salaries, attendance and the statutory rates, and
// keeps the payslips (step 22b). A run goes processed → approved → published; after that it never changes.
package payroll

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

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/crypto"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/payroll/payrolldb"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var ist = time.FixedZone("IST", 5*3600+1800)

const (
	permRead    = "payroll:read"
	permProcess = "payroll:process"
	permApprove = "payroll:approve"
	permPublish = "payslip:publish"
)

var (
	errNoPerson = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This employee isn't in your list."}
	errOwn      = &httpx.Error{Status: http.StatusForbidden, Code: "own_pay", Message: "Someone else must change your own pay."}
	errWide     = &httpx.Error{Status: http.StatusForbidden, Code: "every_branch", Message: "Payroll is for every branch: only someone who manages all branches can do this."}
	errSame     = &httpx.Error{Status: http.StatusForbidden, Code: "same_person", Message: "Someone other than the person who processed this run must approve it."}
	errMonth    = &httpx.Error{Status: http.StatusConflict, Code: "wrong_month", Message: "This month can't be run now. Reload the page."}
	errState    = &httpx.Error{Status: http.StatusConflict, Code: "run_moved", Message: "This pay run has moved on. Reload the page."}
	errChanged  = &httpx.Error{Status: http.StatusConflict, Code: "pay_changed", Message: "The figures changed since you opened the page. Check them again."}
	errNobody   = &httpx.Error{Status: http.StatusConflict, Code: "nobody_to_pay", Message: "Nobody has a salary for this month yet. Add salaries first."}
	errPaid     = &httpx.Error{Status: http.StatusConflict, Code: "month_paid", Message: "The pay for that month is already worked out. Choose a later month, or send the pay run back first."}
	errNoBank   = &httpx.Error{Status: http.StatusConflict, Code: "no_bank_accounts", Message: "Nobody in this pay run has a bank account saved."}
)

// Messages tells staff that a payslip is ready (notify.Service).
type Messages interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
}

type Service struct {
	DB       *db.DB
	Gate     access.Gate
	Messages Messages
	Bell     personal.Bell
	Box      *crypto.Box
	// Attendance tells if the hospital uses attendance now; without it nobody loses pay unless HR says so.
	Attendance func(ctx context.Context, t tenant.Tenant) (bool, error)
	Now        func() time.Time
}

func Open(data *db.DB, gate access.Gate, messages Messages, box *crypto.Box, attendance func(context.Context, tenant.Tenant) (bool, error)) *Service {
	return &Service{DB: data, Gate: gate, Messages: messages, Box: box, Attendance: attendance, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	see, run := access.Can(permRead), access.Can(permProcess)
	p := r.Module("payroll", s.Gate)
	p.Handle(get, "/payroll", see, s.handleMonth)
	p.Handle(put, "/payroll/lop", run, s.handleOverride)
	p.Handle(post, "/payroll/{month}/process", run, s.handleProcess)
	p.Handle(post, "/payroll/{month}/approve", access.Can(permApprove), s.handleApprove)
	p.Handle(post, "/payroll/{month}/publish", access.Can(permPublish).Again().Own(), s.handlePublish)
	p.Handle(post, "/payroll/{month}/back", run, s.handleBack)
	p.Handle(get, "/payroll/{month}/bank", run.Again().Own(), s.handleBank)
	p.Handle(get, "/payroll/settings", see, s.handleSettings)
	p.Handle(put, "/payroll/settings", run.Again().Own(), s.handleSaveSettings)
	p.Handle(get, "/salaries", see, s.handleSalaries)
	p.Handle(get, "/salaries/{id}", see, s.handleSalary)
	p.Handle(put, "/salaries/{id}", run.Again().Own(), s.handleSaveSalary)
	p.Handle(put, "/salaries/{id}/profile", run.Again().Own(), s.handleSaveProfile)
	p.Handle(get, "/me/payslips", access.SignedIn().Own(), s.handleMine)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *payrolldb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, payrolldb.New(tx)) })
}

// change is in, with payroll held: whoever comes second sees what the first one did.
func (s *Service) change(ctx context.Context, f func(tx pgx.Tx, q *payrolldb.Queries) error) error {
	return s.in(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		if err := q.HoldPay(ctx); err != nil {
			return fmt.Errorf("hold payroll: %w", err)
		}
		return f(tx, q)
	})
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind, id string, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: kind, TargetID: id, Client: httpx.ClientOf(r), Details: details})
}

// tell sends after the commit; a hospital without a channel for it simply doesn't send.
func (s *Service) tell(ctx context.Context, e hospitalauth.Employee, template string, data map[string]string) {
	s.Bell.Ring(ctx, tenant.From(ctx).ID, []uuid.UUID{e.ID}, personal.Notice{Kind: template, Params: maps.Clone(data), Link: "/me/payslips"})
	if e.Phone == "" && e.Email == "" {
		return
	}
	data["name"] = e.Name
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: "alert", Template: template, Phone: e.Phone, Email: e.Email, Data: data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.ErrorContext(ctx, "payroll message not sent", "template", template, "err", err)
	}
}

func everywhere(ctx context.Context, perm string) error {
	if !hospitalauth.From(ctx).Everywhere(perm) {
		return errWide
	}
	return nil
}

// reach finds an employee whose pay the person may see or change with perm.
func reach(ctx context.Context, tx pgx.Tx, id uuid.UUID, perm string) (hospitalauth.Employee, error) {
	all, err := hospitalauth.Employees(ctx, tx)
	if err != nil {
		return hospitalauth.Employee{}, err
	}
	i := slices.IndexFunc(all, func(e hospitalauth.Employee) bool { return e.ID == id })
	if i < 0 || !hospitalauth.From(ctx).CanAt(perm, all[i].BranchID) {
		return hospitalauth.Employee{}, errNoPerson
	}
	return all[i], nil
}

// notOwn: nobody sets their own pay, except an admin (a small hospital may have only one).
func notOwn(ctx context.Context, user uuid.UUID) error {
	if p := hospitalauth.From(ctx); p.User.ID == user && !p.Admin {
		return errOwn
	}
	return nil
}

func idParam(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, errNoPerson
	}
	return id, nil
}

// ---- months ----

func dayOf(t time.Time) time.Time {
	n := t.In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func monthOf(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC) }

const ym = "2006-01"

func readMonth(s string) (time.Time, error) {
	m, err := time.Parse(ym, strings.TrimSpace(s))
	if err != nil || m.Year() < 2000 || m.Year() > 2200 {
		return m, httpx.Invalid(validate.Fields{"month": "Choose a month."})
	}
	return m, nil
}

// yearOf is the financial year a month is in, named by the year it starts (April).
func yearOf(month time.Time) int {
	if month.Month() < time.April {
		return month.Year() - 1
	}
	return month.Year()
}

// backMonths: how far back a hospital's very first run may go.
const backMonths = 2

// next lists the months that can be worked on now: one run at a time, in order, never a future month.
func next(runs []payrolldb.PayrollRun, now time.Time) []time.Time {
	this, out := monthOf(dayOf(now)), []time.Time{}
	if len(runs) == 0 {
		for i := range backMonths + 1 {
			out = append(out, this.AddDate(0, -i, 0))
		}
		return out
	}
	m := runs[0].Month
	if runs[0].Status == "published" {
		m = m.AddDate(0, 1, 0)
	}
	if !m.After(this) {
		out = append(out, m)
	}
	return out
}

func findRun(runs []payrolldb.PayrollRun, month time.Time) *payrolldb.PayrollRun {
	for i := range runs {
		if runs[i].Month.Equal(month) {
			return &runs[i]
		}
	}
	return nil
}
