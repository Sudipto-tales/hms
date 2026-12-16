package payroll

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/hr"
	"hms/internal/httpx"
	"hms/internal/payroll/payrolldb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// line is one person in a month's run: worked out live before processing, read from the payslip after.
type line struct {
	UserID      uuid.UUID  `json:"userId"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	JobType     string     `json:"jobType"`
	BranchID    *uuid.UUID `json:"branchId"`
	Days        int        `json:"days"`
	LopHalves   int        `json:"lopHalves"`
	Absent      int        `json:"absentHalves"` // unexplained absence, as attendance has it
	Counted     int        `json:"countedHalves"`
	Reason      string     `json:"reason"` // HR's own count, and why
	Basic       int64      `json:"basic"`
	HRA         int64      `json:"hra"`
	Special     int64      `json:"special"`
	Gross       int64      `json:"gross"`
	LOP         int64      `json:"lop"`
	Earned      int64      `json:"earned"`
	PF          int64      `json:"pf"`
	ESI         int64      `json:"esi"`
	PT          int64      `json:"pt"`
	TDS         int64      `json:"tds"`
	Net         int64      `json:"net"`
	EmployerPF  int64      `json:"employerPf"`
	EmployerESI int64      `json:"employerEsi"`
	PAN         string     `json:"pan"`
	UAN         string     `json:"uan"`
	ESINo       string     `json:"esiNo"`
	BankName    string     `json:"bankName"`
	Last4       string     `json:"last4"`

	ifsc    string
	account []byte
	key     string
}

// skip is someone the run leaves out, and why.
type skip struct {
	UserID   uuid.UUID  `json:"userId"`
	Code     string     `json:"code"`
	Name     string     `json:"name"`
	BranchID *uuid.UUID `json:"branchId"`
	Why      string     `json:"why"` // no_salary, no_last_day
}

func (s *Service) rates(ctx context.Context, q *payrolldb.Queries) (Rates, payrolldb.StatutorySetting, error) {
	row, err := q.Settings(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return Defaults(), row, nil
	} else if err != nil {
		return Rates{}, row, fmt.Errorf("settings: %w", err)
	}
	var r Rates
	if err := json.Unmarshal(row.Rates, &r); err != nil {
		return r, row, fmt.Errorf("rates: %w", err)
	}
	return r, row, nil
}

// workOut calculates a month for everyone, from what is known now.
func (s *Service) workOut(ctx context.Context, tx pgx.Tx, q *payrolldb.Queries, month time.Time) ([]line, []skip, error) {
	end := month.AddDate(0, 1, -1)
	fail := func(what string, err error) ([]line, []skip, error) { return nil, nil, fmt.Errorf("%s: %w", what, err) }
	rates, _, err := s.rates(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	staff, err := hospitalauth.Employees(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	salaryRows, err := q.SalariesAt(ctx, month)
	if err != nil {
		return fail("salaries", err)
	}
	salaries := map[uuid.UUID]payrolldb.SalaryStructure{}
	for _, x := range salaryRows {
		salaries[x.UserID] = x
	}
	profileRows, err := q.Profiles(ctx)
	if err != nil {
		return fail("profiles", err)
	}
	profiles := map[uuid.UUID]payrolldb.PayProfile{}
	for _, x := range profileRows {
		profiles[x.UserID] = x
	}
	overrideRows, err := q.Overrides(ctx, month)
	if err != nil {
		return fail("overrides", err)
	}
	overrides := map[uuid.UUID]payrolldb.PayOverride{}
	for _, x := range overrideRows {
		overrides[x.UserID] = x
	}
	fy := yearOf(month)
	paidRows, err := q.PaidSince(ctx, payrolldb.PaidSinceParams{Since: time.Date(fy, time.April, 1, 0, 0, 0, 0, time.UTC), Before: month})
	if err != nil {
		return fail("paid", err)
	}
	paid := map[uuid.UUID]payrolldb.PaidSinceRow{}
	for _, x := range paidRows {
		paid[x.UserID] = x
	}
	before, err := q.Slips(ctx, month.AddDate(0, -1, 0))
	if err != nil {
		return fail("last month", err)
	}
	lastMonth := map[uuid.UUID]bool{}
	for _, x := range before {
		lastMonth[x.UserID] = true
	}
	runs, err := q.Runs(ctx)
	if err != nil {
		return fail("runs", err)
	}

	type job struct {
		e           hospitalauth.Employee
		first, last time.Time
	}
	jobs, skipped := []job{}, []skip{}
	for _, e := range staff {
		leaves := profiles[e.ID].LastDay
		if e.Joined != nil && e.Joined.After(end) || leaves != nil && leaves.Before(month) {
			continue
		}
		_, has := salaries[e.ID]
		j := job{e, month, end}
		if e.Joined != nil && e.Joined.After(month) {
			j.first = *e.Joined
		}
		if leaves != nil && leaves.Before(end) {
			j.last = *leaves
		}
		switch {
		case !has && e.Employed:
			skipped = append(skipped, skip{e.ID, e.Code, e.Name, e.BranchID, "no_salary"})
		case !has:
		case !e.Employed && leaves == nil:
			// They left, but nobody said when: without a date they'd be paid for too long or not at all.
			if lastMonth[e.ID] || len(runs) == 0 {
				skipped = append(skipped, skip{e.ID, e.Code, e.Name, e.BranchID, "no_last_day"})
			}
		default:
			jobs = append(jobs, j)
		}
	}

	unpaid := map[uuid.UUID]hr.Unpaid{}
	on, err := s.Attendance(ctx, tenant.From(ctx))
	if err != nil {
		return fail("attendance module", err)
	}
	if on {
		full := []hospitalauth.Employee{}
		for _, j := range jobs {
			if j.last.Equal(end) {
				full = append(full, j.e)
				continue
			}
			one, err := hr.MonthOf(ctx, tx, []hospitalauth.Employee{j.e}, month, j.last, s.Now())
			if err != nil {
				return nil, nil, err
			}
			unpaid[j.e.ID] = one[j.e.ID]
		}
		all, err := hr.MonthOf(ctx, tx, full, month, end, s.Now())
		if err != nil {
			return nil, nil, err
		}
		for id, u := range all {
			unpaid[id] = u
		}
	}

	out := []line{}
	for _, j := range jobs {
		pay, p, u := salaries[j.e.ID], profiles[j.e.ID], unpaid[j.e.ID]
		// Days before joining and after leaving aren't paid either.
		outside := int(j.first.Sub(month).Hours()/24) + int(end.Sub(j.last).Hours()/24)
		l := line{UserID: j.e.ID, Code: j.e.Code, Name: j.e.Name, JobType: j.e.JobType, BranchID: j.e.BranchID, Days: end.Day(),
			Absent: u.Absent, Counted: min(u.Halves+2*outside, 2*end.Day()), Basic: pay.Basic, HRA: pay.Hra, Special: pay.Special,
			PAN: p.Pan, UAN: p.Uan, ESINo: p.EsiNo, BankName: p.BankName, Last4: p.Last4, ifsc: p.Ifsc, account: p.Account, key: p.AccountKey}
		l.LopHalves = l.Counted
		if o, has := overrides[j.e.ID]; has {
			l.LopHalves, l.Reason = min(int(o.Halves), 2*l.Days), o.Reason
		}
		in := Pay{Basic: l.Basic, HRA: l.HRA, Special: l.Special, LopHalves: l.LopHalves, PF: pay.Pf, ESI: pay.Esi, PaidGross: paid[j.e.ID].Earned, PaidTDS: paid[j.e.ID].Tds}
		if p.OpeningFy == int32(fy) { //nolint:gosec // a year
			in.PaidGross += p.OpeningGross
			in.PaidTDS += p.OpeningTds
		}
		if p.LastDay != nil {
			in.Months = int64(p.LastDay.Year()-month.Year())*12 + int64(p.LastDay.Month()) - int64(month.Month()) + 1
		}
		c := Calculate(in, rates, month.Month(), l.Days)
		l.Gross, l.LOP, l.Earned, l.PF, l.ESI, l.PT, l.TDS, l.Net, l.EmployerPF, l.EmployerESI = c.Gross, c.LOP, c.Earned, c.PF, c.ESI, c.PT, c.TDS, c.Net, c.EmployerPF, c.EmployerESI
		out = append(out, l)
	}
	return out, skipped, nil
}

func fromSlip(x payrolldb.Payslip) line {
	return line{UserID: x.UserID, Code: x.Code, Name: x.Name, JobType: x.JobType, BranchID: x.BranchID, Days: int(x.Days), LopHalves: int(x.LopHalves), Counted: int(x.LopHalves),
		Basic: x.Basic, HRA: x.Hra, Special: x.Special, Gross: x.Gross, LOP: x.Lop, Earned: x.Earned, PF: x.Pf, ESI: x.Esi, PT: x.Pt, TDS: x.Tds, Net: x.Net,
		EmployerPF: x.EmployerPf, EmployerESI: x.EmployerEsi, PAN: x.Pan, UAN: x.Uan, ESINo: x.EsiNo, BankName: x.BankName, Last4: x.Last4, ifsc: x.Ifsc, account: x.Account, key: x.AccountKey}
}

type step struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

type runView struct {
	Month  string `json:"month"`
	Status string `json:"status"`
}

type monthView struct {
	Month      string    `json:"month"`
	Status     string    `json:"status"` // draft, processed, approved, published, closed (can't be run)
	Runs       []runView `json:"runs"`
	Next       []string  `json:"next"`
	Processed  *step     `json:"processed"`
	Approved   *step     `json:"approved"`
	Published  *step     `json:"published"`
	SameBy     bool      `json:"sameBy"` // processed by the person asking
	Everywhere []string  `json:"everywhere"`
	Attendance bool      `json:"attendance"`
	ReviewedBy string    `json:"reviewedBy"`
	Lines      []line    `json:"lines"`
	Skipped    []skip    `json:"skipped"`
}

func (s *Service) handleMonth(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := monthView{Runs: []runView{}, Next: []string{}, Everywhere: []string{}, Lines: []line{}, Skipped: []skip{}}
	err := s.in(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		runs, err := q.Runs(ctx)
		if err != nil {
			return fmt.Errorf("runs: %w", err)
		}
		open := next(runs, s.Now())
		month := monthOf(dayOf(s.Now()))
		if len(open) > 0 {
			month = open[0]
		} else if len(runs) > 0 {
			month = runs[0].Month
		}
		if v := r.URL.Query().Get("month"); v != "" {
			if month, err = readMonth(v); err != nil {
				return err
			}
		}
		for _, x := range runs {
			out.Runs = append(out.Runs, runView{x.Month.Format(ym), x.Status})
		}
		for _, m := range open {
			out.Next = append(out.Next, m.Format(ym))
		}
		for _, perm := range []string{permProcess, permApprove, permPublish} {
			if p.Everywhere(perm) {
				out.Everywhere = append(out.Everywhere, perm)
			}
		}
		if out.Attendance, err = s.Attendance(ctx, tenant.From(ctx)); err != nil {
			return err
		}
		_, set, err := s.rates(ctx, q)
		if err != nil {
			return err
		}
		out.Month, out.Status, out.ReviewedBy = month.Format(ym), "closed", set.ReviewedBy
		run, lines, skipped := findRun(runs, month), []line{}, []skip{}
		switch {
		case run != nil:
			out.Status, out.SameBy = run.Status, run.ProcessedBy == p.User.ID
			if err := s.steps(ctx, tx, *run, &out); err != nil {
				return err
			}
			rows, err := q.Slips(ctx, month)
			if err != nil {
				return fmt.Errorf("slips: %w", err)
			}
			for _, x := range rows {
				lines = append(lines, fromSlip(x))
			}
		case has(open, month):
			out.Status = "draft"
			if lines, skipped, err = s.workOut(ctx, tx, q, month); err != nil {
				return err
			}
		}
		for _, l := range lines {
			if p.CanAt(permRead, l.BranchID) {
				out.Lines = append(out.Lines, l)
			}
		}
		for _, x := range skipped {
			if p.CanAt(permRead, x.BranchID) {
				out.Skipped = append(out.Skipped, x)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) steps(ctx context.Context, tx pgx.Tx, run payrolldb.PayrollRun, out *monthView) error {
	ids := []uuid.UUID{run.ProcessedBy}
	for _, id := range []*uuid.UUID{run.ApprovedBy, run.PublishedBy} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	names, err := hospitalauth.NamesOf(ctx, tx, ids)
	if err != nil {
		return err
	}
	out.Processed = &step{names[run.ProcessedBy], run.ProcessedAt}
	if run.ApprovedBy != nil && run.ApprovedAt != nil {
		out.Approved = &step{names[*run.ApprovedBy], *run.ApprovedAt}
	}
	if run.PublishedBy != nil && run.PublishedAt != nil {
		out.Published = &step{names[*run.PublishedBy], *run.PublishedAt}
	}
	return nil
}

func has(months []time.Time, m time.Time) bool {
	for _, x := range months {
		if x.Equal(m) {
			return true
		}
	}
	return false
}

// runOf reads the month in the URL and its run; nil: not processed.
func runOf(ctx context.Context, r *http.Request, q *payrolldb.Queries) (time.Time, []payrolldb.PayrollRun, *payrolldb.PayrollRun, error) {
	month, err := readMonth(chi.URLParam(r, "month"))
	if err != nil {
		return month, nil, nil, err
	}
	runs, err := q.Runs(ctx)
	if err != nil {
		return month, nil, nil, fmt.Errorf("runs: %w", err)
	}
	return month, runs, findRun(runs, month), nil
}

// processBody is what the person saw when they pressed the button.
type processBody struct {
	People int   `json:"people"`
	Net    int64 `json:"net"`
}

func (b *processBody) Validate(f validate.Fields) {
	if b.People < 0 || b.Net < 0 {
		f.Add("net", "Reload the page and try again.")
	}
}

func (s *Service) handleProcess(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), processBody{}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := everywhere(ctx, permProcess); err != nil {
		return err
	}
	err := s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		month, runs, run, err := runOf(ctx, r, q)
		if err != nil {
			return err
		}
		if run != nil {
			return errState
		}
		if !has(next(runs, s.Now()), month) {
			return errMonth
		}
		// Attendance stands still first, so nothing moves between reading it and storing the pay.
		if err := hr.LockMonth(ctx, tx, month); err != nil {
			return err
		}
		lines, _, err := s.workOut(ctx, tx, q, month)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return errNobody
		}
		var net int64
		for _, l := range lines {
			net += l.Net
		}
		if net != b.Net || len(lines) != b.People {
			return errChanged
		}
		me := hospitalauth.From(ctx).User.ID
		if err := q.AddRun(ctx, payrolldb.AddRunParams{Month: month, ProcessedBy: me, ProcessedAt: s.Now()}); err != nil {
			return fmt.Errorf("add run: %w", err)
		}
		for _, l := range lines {
			if err := q.AddSlip(ctx, payrolldb.AddSlipParams{Month: month, UserID: l.UserID, Code: l.Code, Name: l.Name, JobType: l.JobType, BranchID: l.BranchID,
				Days: int32(l.Days), LopHalves: int32(l.LopHalves), //nolint:gosec // at most 62
				Basic: l.Basic, Hra: l.HRA, Special: l.Special, Gross: l.Gross, Lop: l.LOP, Earned: l.Earned, Pf: l.PF, Esi: l.ESI, Pt: l.PT, Tds: l.TDS, Net: l.Net,
				EmployerPf: l.EmployerPF, EmployerEsi: l.EmployerESI, Pan: l.PAN, Uan: l.UAN, EsiNo: l.ESINo, BankName: l.BankName, Ifsc: l.ifsc, Account: l.account, AccountKey: l.key, Last4: l.Last4}); err != nil {
				return fmt.Errorf("add slip: %w", err)
			}
		}
		return s.record(ctx, tx, r, "payroll.processed", "payroll", month.Format(ym), map[string]string{"month": month.Format(ym), "people": strconv.Itoa(len(lines))})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleApprove(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	if err := everywhere(ctx, permApprove); err != nil {
		return err
	}
	err := s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		month, _, run, err := runOf(ctx, r, q)
		if err != nil {
			return err
		}
		if run == nil || run.Status != "processed" {
			return errState
		}
		if run.ProcessedBy == p.User.ID && !p.Admin {
			return errSame
		}
		if _, err := q.ApproveRun(ctx, payrolldb.ApproveRunParams{Month: month, Who: p.User.ID, At: s.Now()}); err != nil {
			return fmt.Errorf("approve: %w", err)
		}
		return s.record(ctx, tx, r, "payroll.approved", "payroll", month.Format(ym), map[string]string{"month": month.Format(ym)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handlePublish(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	if err := everywhere(ctx, permPublish); err != nil {
		return err
	}
	var told []hospitalauth.Employee
	var name string
	err := s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		month, _, run, err := runOf(ctx, r, q)
		if err != nil {
			return err
		}
		if run == nil || run.Status != "approved" {
			return errState
		}
		if _, err := q.PublishRun(ctx, payrolldb.PublishRunParams{Month: month, Who: p.User.ID, At: s.Now()}); err != nil {
			return fmt.Errorf("publish: %w", err)
		}
		slips, err := q.Slips(ctx, month)
		if err != nil {
			return fmt.Errorf("slips: %w", err)
		}
		staff, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		paid := map[uuid.UUID]bool{}
		for _, x := range slips {
			paid[x.UserID] = true
		}
		told, name = nil, month.Format("January 2006")
		for _, e := range staff {
			if paid[e.ID] {
				told = append(told, e)
			}
		}
		return s.record(ctx, tx, r, "payroll.published", "payroll", month.Format(ym), map[string]string{"month": month.Format(ym), "people": strconv.Itoa(len(slips))})
	})
	if err != nil {
		return err
	}
	for _, e := range told {
		s.tell(ctx, e, "payslip_ready", map[string]string{"month": name})
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (b *reasonBody) Validate(f validate.Fields) { checkReason(f, &b.Reason) }

func checkReason(f validate.Fields, s *string) {
	f.Text("reason", s, 200)
	if _, bad := f["reason"]; !bad && len([]rune(*s)) < 3 {
		f.Add("reason", "Say why, in a few words.")
	}
}

// handleBack drops an unpublished run so that it can be corrected and worked out again.
func (s *Service) handleBack(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), reasonBody{}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := everywhere(ctx, permProcess); err != nil {
		return err
	}
	err := s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		month, _, run, err := runOf(ctx, r, q)
		if err != nil {
			return err
		}
		if run == nil || run.Status == "published" {
			return errState
		}
		if err := q.DropSlips(ctx, month); err != nil {
			return fmt.Errorf("drop slips: %w", err)
		}
		if err := q.DropRun(ctx, month); err != nil {
			return fmt.Errorf("drop run: %w", err)
		}
		if err := hr.UnlockMonth(ctx, tx, month); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "payroll.sent_back", "payroll", month.Format(ym), map[string]string{"month": month.Format(ym), "was": run.Status, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type overrideBody struct {
	Month  string    `json:"month"`
	UserID uuid.UUID `json:"userId"`
	Halves *int      `json:"halves"` // null: back to what attendance says
	Reason string    `json:"reason"`

	month time.Time
}

func (b *overrideBody) Validate(f validate.Fields) {
	m, err := readMonth(b.Month)
	if b.month = m; err != nil {
		f.Add("month", "Choose a month.")
		return
	}
	if b.Halves == nil {
		return
	}
	if limit := 2 * m.AddDate(0, 1, -1).Day(); *b.Halves < 0 || *b.Halves > limit {
		f.Add("halves", fmt.Sprintf("Enter 0 to %d days.", limit/2))
	}
	checkReason(f, &b.Reason)
}

func (s *Service) handleOverride(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), overrideBody{}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		e, err := reach(ctx, tx, b.UserID, permProcess)
		if err != nil {
			return err
		}
		if err := notOwn(ctx, e.ID); err != nil {
			return err
		}
		runs, err := q.Runs(ctx)
		if err != nil {
			return fmt.Errorf("runs: %w", err)
		}
		if findRun(runs, b.month) != nil || !has(next(runs, s.Now()), b.month) {
			return errState
		}
		d := map[string]string{"month": b.month.Format(ym), "person": e.Code}
		if b.Halves == nil {
			if n, err := q.DropOverride(ctx, payrolldb.DropOverrideParams{Month: b.month, UserID: e.ID}); err != nil {
				return fmt.Errorf("drop override: %w", err)
			} else if n == 0 {
				return nil
			}
			return s.record(ctx, tx, r, "payroll.unpaid_days_reset", "user", e.ID.String(), d)
		}
		if err := q.SetOverride(ctx, payrolldb.SetOverrideParams{Month: b.month, UserID: e.ID, Halves: int32(*b.Halves), Reason: b.Reason, SetBy: hospitalauth.From(ctx).User.ID, SetAt: s.Now()}); err != nil { //nolint:gosec // at most 62
			return fmt.Errorf("set override: %w", err)
		}
		d["days"], d["reason"] = strconv.FormatFloat(float64(*b.Halves)/2, 'f', -1, 64), b.Reason
		return s.record(ctx, tx, r, "payroll.unpaid_days_set", "user", e.ID.String(), d)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- bank file ----

func owner(t, user uuid.UUID) string { return "pay:" + t.String() + ":" + user.String() }

// safeCell stops a spreadsheet from running a cell as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handleBank is the NEFT list for the hospital's bank. People without an account aren't in it; the page names them.
func (s *Service) handleBank(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	if err := everywhere(ctx, permProcess); err != nil {
		return err
	}
	var rows [][]string
	var file string
	err := s.in(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		month, _, run, err := runOf(ctx, r, q)
		if err != nil {
			return err
		}
		if run == nil || run.Status == "processed" {
			return errState
		}
		slips, err := q.Slips(ctx, month)
		if err != nil {
			return fmt.Errorf("slips: %w", err)
		}
		file = month.Format(ym)
		rows = [][]string{{"Name", "Account number", "IFSC", "Amount", "Employee code", "Narration"}}
		for _, x := range slips {
			if x.Account == nil || x.Net == 0 {
				continue
			}
			account, err := s.Box.Open(x.Account, x.AccountKey, owner(t.ID, x.UserID))
			if err != nil {
				return fmt.Errorf("open account: %w", err)
			}
			rows = append(rows, []string{safeCell(x.Name), string(account), x.Ifsc, fmt.Sprintf("%d.%02d", x.Net/100, x.Net%100), x.Code, "Salary " + month.Format("Jan 2006")})
		}
		if len(rows) == 1 {
			return errNoBank
		}
		return s.record(ctx, tx, r, "payroll.bank_file", "payroll", file, map[string]string{"month": file, "people": strconv.Itoa(len(rows) - 1)})
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="salaries-%s.csv"`, file))
	w.Header().Set("Cache-Control", "no-store")
	return csv.NewWriter(w).WriteAll(rows)
}

// ---- my payslips ----

type mySlip struct {
	Month string `json:"month"`
	line
}

func (s *Service) handleMine(w http.ResponseWriter, r *http.Request) error {
	ctx, out := r.Context(), []mySlip{}
	err := s.in(ctx, func(_ pgx.Tx, q *payrolldb.Queries) error {
		rows, err := q.MySlips(ctx, hospitalauth.From(ctx).User.ID)
		if err != nil {
			return fmt.Errorf("my slips: %w", err)
		}
		for _, x := range rows {
			out = append(out, mySlip{x.Payslip.Month.Format(ym), fromSlip(x.Payslip)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.Write(w, http.StatusOK, map[string]any{"slips": out})
	return nil
}
