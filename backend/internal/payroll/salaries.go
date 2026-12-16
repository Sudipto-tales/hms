package payroll

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/payroll/payrolldb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const crore = 100 * lakh

type salaryView struct {
	From      string    `json:"from"`
	Basic     int64     `json:"basic"`
	HRA       int64     `json:"hra"`
	Special   int64     `json:"special"`
	PF        bool      `json:"pf"`
	ESI       bool      `json:"esi"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func viewSalary(x payrolldb.SalaryStructure) salaryView {
	return salaryView{x.FromMonth.Format(ym), x.Basic, x.Hra, x.Special, x.Pf, x.Esi, x.UpdatedAt}
}

type personView struct {
	UserID   uuid.UUID   `json:"userId"`
	Code     string      `json:"code"`
	Name     string      `json:"name"`
	JobType  string      `json:"jobType"`
	BranchID *uuid.UUID  `json:"branchId"`
	Employed bool        `json:"employed"`
	Salary   *salaryView `json:"salary"` // this month's
	HasPAN   bool        `json:"hasPan"`
	Last4    string      `json:"last4"`
	LastDay  string      `json:"lastDay"`
}

func dayText(d *time.Time) string {
	if d == nil {
		return ""
	}
	return d.Format(time.DateOnly)
}

func (s *Service) handleSalaries(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := []personView{}
	err := s.in(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		staff, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		salaries, err := q.SalariesAt(ctx, monthOf(dayOf(s.Now())))
		if err != nil {
			return fmt.Errorf("salaries: %w", err)
		}
		profiles, err := q.Profiles(ctx)
		if err != nil {
			return fmt.Errorf("profiles: %w", err)
		}
		for _, e := range staff {
			if !p.CanAt(permRead, e.BranchID) {
				continue
			}
			v := personView{UserID: e.ID, Code: e.Code, Name: e.Name, JobType: e.JobType, BranchID: e.BranchID, Employed: e.Employed}
			if i := slices.IndexFunc(salaries, func(x payrolldb.SalaryStructure) bool { return x.UserID == e.ID }); i >= 0 {
				x := viewSalary(salaries[i])
				v.Salary = &x
			}
			if i := slices.IndexFunc(profiles, func(x payrolldb.PayProfile) bool { return x.UserID == e.ID }); i >= 0 {
				v.HasPAN, v.Last4, v.LastDay = profiles[i].Pan != "", profiles[i].Last4, dayText(profiles[i].LastDay)
			}
			if e.Employed || v.Salary != nil {
				out = append(out, v)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"people": out})
	return nil
}

type profileView struct {
	PAN          string `json:"pan"`
	UAN          string `json:"uan"`
	ESINo        string `json:"esiNo"`
	BankName     string `json:"bankName"`
	IFSC         string `json:"ifsc"`
	Last4        string `json:"last4"`
	LastDay      string `json:"lastDay"`
	OpeningGross int64  `json:"openingGross"`
	OpeningTDS   int64  `json:"openingTds"`
}

func (s *Service) handleSalary(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := idParam(r)
	if err != nil {
		return err
	}
	out := struct {
		Code     string       `json:"code"`
		Name     string       `json:"name"`
		Joined   string       `json:"joined"`
		Employed bool         `json:"employed"`
		From     string       `json:"from"` // the first month a salary can still change
		Year     int          `json:"year"` // the financial year the opening figures are for
		History  []salaryView `json:"history"`
		Profile  profileView  `json:"profile"`
	}{History: []salaryView{}}
	err = s.in(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		e, err := reach(ctx, tx, id, permRead)
		if err != nil {
			return err
		}
		runs, err := q.Runs(ctx)
		if err != nil {
			return fmt.Errorf("runs: %w", err)
		}
		rows, err := q.SalaryHistory(ctx, id)
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		for _, x := range rows {
			out.History = append(out.History, viewSalary(x))
		}
		p, err := q.Profile(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("profile: %w", err)
		}
		out.Code, out.Name, out.Joined, out.Employed = e.Code, e.Name, dayText(e.Joined), e.Employed
		out.Year = openYear(runs, s.Now())
		if len(runs) > 0 {
			out.From = runs[0].Month.AddDate(0, 1, 0).Format(ym)
		}
		out.Profile = profileView{PAN: p.Pan, UAN: p.Uan, ESINo: p.EsiNo, BankName: p.BankName, IFSC: p.Ifsc, Last4: p.Last4, LastDay: dayText(p.LastDay)}
		if int(p.OpeningFy) == out.Year {
			out.Profile.OpeningGross, out.Profile.OpeningTDS = p.OpeningGross, p.OpeningTds
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// openYear is the financial year of the month being worked on, which in April may still be March.
func openYear(runs []payrolldb.PayrollRun, now time.Time) int {
	if open := next(runs, now); len(open) > 0 {
		return yearOf(open[0])
	}
	return yearOf(monthOf(dayOf(now)))
}

type salaryBody struct {
	From    string `json:"from"`
	Basic   int64  `json:"basic"`
	HRA     int64  `json:"hra"`
	Special int64  `json:"special"`
	PF      bool   `json:"pf"`
	ESI     bool   `json:"esi"`

	from, now time.Time
}

func whole(f validate.Fields, field string, n int64, limit int64) {
	switch {
	case n < 0:
		f.Add(field, "Enter an amount, or 0.")
	case n > limit:
		f.Add(field, fmt.Sprintf("Enter at most ₹%d.", limit/100))
	case n%rupee != 0:
		f.Add(field, "Enter whole rupees.")
	}
}

func (b *salaryBody) Validate(f validate.Fields) {
	m, err := readMonth(b.From)
	this := monthOf(dayOf(b.now))
	if b.from = m; err != nil || m.Before(this.AddDate(-1, 0, 0)) || m.After(this.AddDate(1, 0, 0)) {
		f.Add("from", "Choose a month within a year of today.")
	}
	f.Paise("basic", b.Basic, crore)
	if f["basic"] == "" {
		whole(f, "basic", b.Basic, crore)
	}
	whole(f, "hra", b.HRA, crore)
	whole(f, "special", b.Special, crore)
}

func (s *Service) handleSaveSalary(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), salaryBody{now: s.Now()}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err = s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		e, err := reach(ctx, tx, id, permProcess)
		if err != nil {
			return err
		}
		if err := notOwn(ctx, id); err != nil {
			return err
		}
		runs, err := q.Runs(ctx)
		if err != nil {
			return fmt.Errorf("runs: %w", err)
		}
		if len(runs) > 0 && !b.from.After(runs[0].Month) {
			return errPaid
		}
		if err := q.SaveSalary(ctx, payrolldb.SaveSalaryParams{UserID: id, FromMonth: b.from, Basic: b.Basic, Hra: b.HRA, Special: b.Special, Pf: b.PF, Esi: b.ESI,
			UpdatedBy: hospitalauth.From(ctx).User.ID, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("save salary: %w", err)
		}
		return s.record(ctx, tx, r, "salary.saved", "user", id.String(), map[string]string{"person": e.Code, "from": b.from.Format(ym)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var (
	accountNo = regexp.MustCompile(`^[0-9]{9,18}$`)
	ifsc      = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	uan       = regexp.MustCompile(`^[0-9]{12}$`)
	esiNo     = regexp.MustCompile(`^[0-9]{10}$`)
)

type profileBody struct {
	PAN          string `json:"pan"`
	UAN          string `json:"uan"`
	ESINo        string `json:"esiNo"`
	BankName     string `json:"bankName"`
	IFSC         string `json:"ifsc"`
	Account      string `json:"account"` // blank keeps the saved one; with the bank and IFSC blank too, it goes
	LastDay      string `json:"lastDay"`
	OpeningGross int64  `json:"openingGross"`
	OpeningTDS   int64  `json:"openingTds"`

	now     time.Time
	lastDay *time.Time
}

func (b *profileBody) Validate(f validate.Fields) {
	if strings.TrimSpace(b.PAN) != "" {
		f.PAN("pan", &b.PAN)
	} else {
		b.PAN = ""
	}
	digits := func(field string, s *string, re *regexp.Regexp, problem string) {
		if *s = strings.ReplaceAll(strings.TrimSpace(*s), " ", ""); *s != "" && !re.MatchString(*s) {
			f.Add(field, problem)
		}
	}
	digits("uan", &b.UAN, uan, "A UAN has 12 digits.")
	digits("esiNo", &b.ESINo, esiNo, "An ESI number has 10 digits.")
	digits("account", &b.Account, accountNo, "Enter 9–18 digits.")
	f.Optional("bankName", &b.BankName, 100)
	b.IFSC = strings.ToUpper(strings.TrimSpace(b.IFSC))
	if b.IFSC != "" || b.BankName != "" || b.Account != "" {
		if !ifsc.MatchString(b.IFSC) {
			f.Add("ifsc", "Enter the 11-character IFSC, like HDFC0001234.")
		}
		if b.BankName == "" {
			f.Add("bankName", "Enter the bank's name.")
		}
	}
	if strings.TrimSpace(b.LastDay) != "" {
		d := f.Date("lastDay", b.LastDay, time.UTC, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), dayOf(b.now).AddDate(1, 0, 0))
		b.lastDay = &d
	}
	whole(f, "openingGross", b.OpeningGross, 100*crore)
	whole(f, "openingTds", b.OpeningTDS, 100*crore)
	if b.OpeningTDS > b.OpeningGross && f["openingTds"] == "" {
		f.Add("openingTds", "Tax can't be more than the pay.")
	}
}

func (s *Service) handleSaveProfile(w http.ResponseWriter, r *http.Request) error {
	ctx, t, b := r.Context(), tenant.From(r.Context()), profileBody{now: s.Now()}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err = s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		e, err := reach(ctx, tx, id, permProcess)
		if err != nil {
			return err
		}
		if err := notOwn(ctx, id); err != nil {
			return err
		}
		if b.lastDay != nil && e.Joined != nil && b.lastDay.Before(*e.Joined) {
			return httpx.Invalid(validate.Fields{"lastDay": "This is before they joined."})
		}
		old, err := q.Profile(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("profile: %w", err)
		}
		runs, err := q.Runs(ctx)
		if err != nil {
			return fmt.Errorf("runs: %w", err)
		}
		n := payrolldb.SaveProfileParams{UserID: id, Pan: b.PAN, Uan: b.UAN, EsiNo: b.ESINo, BankName: b.BankName, Ifsc: b.IFSC, LastDay: b.lastDay,
			OpeningFy: int32(openYear(runs, s.Now())), OpeningGross: b.OpeningGross, OpeningTds: b.OpeningTDS, UpdatedBy: hospitalauth.From(ctx).User.ID, UpdatedAt: s.Now()} //nolint:gosec // a year
		bank := "same"
		switch {
		case b.Account != "":
			if n.Account, n.AccountKey, err = s.Box.Seal([]byte(b.Account), owner(t.ID, id)); err != nil {
				return fmt.Errorf("seal account: %w", err)
			}
			n.Last4, bank = b.Account[len(b.Account)-4:], "changed"
		case b.IFSC == "":
			if old.Account != nil {
				bank = "removed"
			}
		case old.Account == nil:
			return httpx.Invalid(validate.Fields{"account": "Enter the account number."})
		default:
			n.Account, n.AccountKey, n.Last4 = old.Account, old.AccountKey, old.Last4
			if old.Ifsc != b.IFSC || old.BankName != b.BankName {
				bank = "changed"
			}
		}
		if err := q.SaveProfile(ctx, n); err != nil {
			return fmt.Errorf("save profile: %w", err)
		}
		d := map[string]string{"person": e.Code, "bank": bank}
		if b.lastDay != nil {
			d["lastDay"] = dayText(b.lastDay)
		}
		return s.record(ctx, tx, r, "salary.details_saved", "user", id.String(), d)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- statutory rates ----

func (s *Service) handleSettings(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return s.in(ctx, func(_ pgx.Tx, q *payrolldb.Queries) error {
		rates, row, err := s.rates(ctx, q)
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"rates": rates, "reviewedBy": row.ReviewedBy, "reviewedOn": dayText(row.ReviewedOn),
			"canEdit": hospitalauth.From(ctx).Everywhere(permProcess)})
		return nil
	})
}

type settingsBody struct {
	Rates      Rates  `json:"rates"`
	ReviewedBy string `json:"reviewedBy"`
	ReviewedOn string `json:"reviewedOn"`

	now time.Time
	on  *time.Time
}

func (b *settingsBody) Validate(f validate.Fields) {
	r := &b.Rates
	for field, n := range map[string]int64{"pfEmployee": r.PFEmployee, "pfEmployer": r.PFEmployer, "esiEmployee": r.ESIEmployee, "esiEmployer": r.ESIEmployer, "cess": r.Cess} {
		if n < 0 || n > 10000 {
			f.Add(field, "Enter 0 to 100%.")
		}
	}
	for field, n := range map[string]int64{"pfCap": r.PFCap, "esiCap": r.ESICap, "stdDeduction": r.StdDeduction, "rebateUpTo": r.RebateUpTo} {
		whole(f, field, n, 10*crore)
	}
	pt := make([][2]int64, 0, len(r.PT))
	for _, x := range r.PT {
		pt = append(pt, [2]int64{x.UpTo, x.Amount})
	}
	// The Constitution caps professional tax at ₹2,500 a year; a state may take more of it in one month.
	table(f, "pt", pt, 2500*rupee, "₹2500")
	bands := func(field string, all []Band) {
		rows := make([][2]int64, 0, len(all))
		for _, x := range all {
			rows = append(rows, [2]int64{x.UpTo, x.Rate})
		}
		table(f, field, rows, 10000, "100%")
	}
	bands("tds", r.TDS)
	bands("surcharge", r.Surcharge)
	f.Optional("reviewedBy", &b.ReviewedBy, 100)
	if strings.TrimSpace(b.ReviewedOn) == "" {
		if b.ReviewedBy != "" {
			f.Add("reviewedOn", "Enter when it was checked.")
		}
		return
	}
	if b.ReviewedBy == "" {
		f.Add("reviewedBy", "Enter who checked it.")
	}
	d := f.Date("reviewedOn", b.ReviewedOn, time.UTC, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), dayOf(b.now))
	b.on = &d
}

// table: limits that rise, and only the last row without one.
func table(f validate.Fields, field string, rows [][2]int64, most int64, mostText string) {
	if len(rows) == 0 || len(rows) > 12 {
		f.Add(field, "Enter 1 to 12 rows.")
		return
	}
	var before int64
	for i, x := range rows {
		at := "Row " + strconv.Itoa(i+1) + ": "
		last := i == len(rows)-1
		switch {
		case last && x[0] != 0:
			f.Add(field, "The last row must have no upper limit.")
		case !last && (x[0] <= before || x[0] > 1000*crore || x[0]%rupee != 0):
			f.Add(field, at+"the limit must be in whole rupees and above the row before it.")
		case x[1] < 0 || x[1] > most:
			f.Add(field, at+"enter 0 to "+mostText+".")
		}
		before = x[0]
	}
}

func (s *Service) handleSaveSettings(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), settingsBody{now: s.Now()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := everywhere(ctx, permProcess); err != nil {
		return err
	}
	raw, err := json.Marshal(b.Rates)
	if err != nil {
		return fmt.Errorf("rates: %w", err)
	}
	err = s.change(ctx, func(tx pgx.Tx, q *payrolldb.Queries) error {
		if err := q.SaveSettings(ctx, payrolldb.SaveSettingsParams{Rates: raw, ReviewedBy: b.ReviewedBy, ReviewedOn: b.on, UpdatedBy: hospitalauth.From(ctx).User.ID, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("save settings: %w", err)
		}
		return s.record(ctx, tx, r, "payroll.settings_saved", "payroll", "settings", map[string]string{"rates": string(raw), "reviewedBy": b.ReviewedBy})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
