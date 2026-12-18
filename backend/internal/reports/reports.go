// Package reports is hospital analytics (step 24b). It owns daily totals and nothing else: every
// figure comes from the module whose ledger it is, through that module's Facts.
package reports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/appointments"
	"hms/internal/audit"
	"hms/internal/billing"
	"hms/internal/db"
	"hms/internal/doctors"
	"hms/internal/facts"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/pharmacy"
	"hms/internal/reports/reportsdb"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const perm = "report:finance"

var ist = time.FixedZone("IST", 5*3600+1800)

var (
	errNoBranch  = &httpx.Error{Status: http.StatusConflict, Code: "no_branch", Message: "Choose the branch you work at first."}
	errForbidden = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "Your role doesn't allow this at this branch."}
)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	// Stock tells if the hospital uses inventory now.
	Stock func(context.Context, tenant.Tenant) (bool, error)
	Now   func() time.Time
}

func Open(data *db.DB, gate access.Gate, stock func(context.Context, tenant.Tenant) (bool, error)) *Service {
	return &Service{DB: data, Gate: gate, Stock: stock, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("reports", s.Gate)
	in.Handle(http.MethodGet, "/analytics", access.Can(perm), s.handleReport)
	in.Handle(http.MethodGet, "/analytics/export", access.Can(perm), s.handleExport)
}

// collect asks every module for its days; tx is the caller's db.InTenant transaction.
func collect(ctx context.Context, tx pgx.Tx, branch *uuid.UUID, from, to time.Time) ([]facts.Fact, error) {
	var out []facts.Fact
	for _, ask := range []func(context.Context, pgx.Tx, *uuid.UUID, time.Time, time.Time) ([]facts.Fact, error){billing.Facts, pharmacy.Facts, appointments.Facts} {
		got, err := ask(ctx, tx, branch, from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// merged adds up facts of the same branch, day, kind and key: billing and the pharmacy both take cash.
func merged(all []facts.Fact) []facts.Fact {
	type key struct {
		branch    uuid.UUID
		day       string
		kind, key string
	}
	at, out := map[key]int{}, []facts.Fact{}
	for _, f := range all {
		k := key{f.Branch, f.Day.Format(time.DateOnly), f.Kind, f.Key}
		if i, ok := at[k]; ok {
			out[i].Paise += f.Paise
			out[i].Count += f.Count
			continue
		}
		at[k] = len(out)
		out = append(out, f)
	}
	return out
}

// read gives a branch's facts from..to: finished days from the nightly totals, the rest from the ledgers.
func read(ctx context.Context, tx pgx.Tx, branch uuid.UUID, from, to time.Time) ([]facts.Fact, error) {
	q := reportsdb.New(tx)
	st, err := q.State(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("state: %w", err)
	}
	var out []facts.Fact
	live := from
	if err == nil && !st.BuiltTo.Before(from) {
		upto := st.BuiltTo
		if upto.After(to) {
			upto = to
		}
		rows, err := q.Days(ctx, reportsdb.DaysParams{BranchID: branch, FromDay: from, ToDay: upto})
		if err != nil {
			return nil, fmt.Errorf("days: %w", err)
		}
		for _, r := range rows {
			out = append(out, facts.Fact{Branch: branch, Day: r.Day, Kind: r.Kind, Key: r.Key, Paise: r.Paise, Count: r.Count})
		}
		live = upto.AddDate(0, 0, 1)
	}
	if live.After(to) {
		return out, nil
	}
	today, err := collect(ctx, tx, &branch, live, to)
	return append(out, today...), err
}

type span struct{ From, To time.Time }

// periods gives the days a report covers and the same stretch before it, to compare with.
func periods(period string, today time.Time, fyStart int) (now, before span) {
	y, m, _ := today.Date()
	first := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }
	months := 1
	start := first(y, m)
	switch period {
	case "last_month":
		start = first(y, m-1)
		return span{start, first(y, m).AddDate(0, 0, -1)}, span{first(y, m-2), start.AddDate(0, 0, -1)}
	case "quarter":
		into := (int(m) - fyStart + 12) % 12 % 3
		start, months = first(y, m-time.Month(into)), 3
	case "year":
		if int(m) < fyStart {
			y--
		}
		start, months = first(y, time.Month(fyStart)), 12
	}
	prev := first(start.Year(), start.Month()-time.Month(months))
	// The same month and day one period back, so a year compares with a year whatever February does.
	back := first(today.Year(), today.Month()-time.Month(months))
	end := back.AddDate(0, 0, today.Day()-1)
	if last := back.AddDate(0, 1, -1); end.After(last) {
		end = last
	}
	return span{start, today}, span{prev, end}
}

type totals struct {
	Revenue  int64 `json:"revenuePaise"` // bills and counter sales, less credit notes and returns
	Counter  int64 `json:"counterPaise"` // the pharmacy counter's part of it
	Taken    int64 `json:"takenPaise"`
	Bills    int64 `json:"bills"` // bills and counter sales that still stand
	Average  int64 `json:"averagePaise"`
	Visits   int64 `json:"visits"`
	Reversed int64 `json:"reversedPaise"` // credit notes and returns
}

type bucket struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Revenue int64  `json:"revenuePaise"`
	Taken   int64  `json:"takenPaise"`
}

type part struct {
	Name  string `json:"name"` // "@…": a group the page has its own words for
	Paise int64  `json:"paise"`
	Count int64  `json:"count"`
}

type doctor struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Specialty string    `json:"specialty"`
	Seen      int64     `json:"seen"`
	Paise     int64     `json:"paise"`
}

type stock struct {
	Paise int64 `json:"paise"`
	Items int64 `json:"items"`
}

type report struct {
	Period      string   `json:"period"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	BeforeFrom  string   `json:"beforeFrom"`
	BeforeTo    string   `json:"beforeTo"`
	Now         totals   `json:"now"`
	Before      totals   `json:"before"`
	Due         int64    `json:"duePaise"`
	DueBills    int64    `json:"dueBills"`
	Stock       *stock   `json:"stock"` // nil: no inventory, or not this person's to see
	Step        string   `json:"step"`  // day, week, month: what one bucket is
	Series      []bucket `json:"series"`
	Departments []part   `json:"departments"`
	Services    []part   `json:"services"`
	Doctors     []doctor `json:"doctors"`
	Modes       []part   `json:"modes"`
}

func add(t *totals, f facts.Fact) {
	switch f.Kind {
	case facts.Billed:
		t.Revenue += f.Paise
		t.Bills += f.Count
	case facts.Credited:
		t.Revenue -= f.Paise
		t.Reversed += f.Paise
		t.Bills -= f.Count
	case facts.Sold:
		t.Revenue += f.Paise
		t.Counter += f.Paise
		t.Bills += f.Count
	case facts.Returned:
		t.Revenue -= f.Paise
		t.Counter -= f.Paise
		t.Reversed += f.Paise
	case facts.Taken:
		t.Taken += f.Paise
	case facts.Visits:
		t.Visits += f.Count
	}
	if t.Average = 0; t.Bills > 0 {
		t.Average = t.Revenue / t.Bills
	}
}

// buckets splits the span into days, weeks from its first day, or months.
func buckets(step string, in span) []bucket {
	var out []bucket
	for at := in.From; !at.After(in.To); {
		next := at.AddDate(0, 0, 1)
		switch step {
		case "week":
			next = at.AddDate(0, 0, 7)
		case "month":
			next = at.AddDate(0, 1, 0)
		}
		end := next.AddDate(0, 0, -1)
		if end.After(in.To) {
			end = in.To
		}
		out = append(out, bucket{From: at.Format(time.DateOnly), To: end.Format(time.DateOnly)})
		at = next
	}
	return out
}

func partsOf(sums map[string]*part) []part {
	out := []part{}
	for _, p := range sums {
		if p.Paise != 0 || p.Count != 0 {
			out = append(out, *p)
		}
	}
	slices.SortFunc(out, func(a, b part) int { return cmp.Or(cmp.Compare(b.Paise, a.Paise), cmp.Compare(a.Name, b.Name)) })
	return out
}

func build(period string, now, before span, current, earlier []facts.Fact) report {
	step := map[string]string{"quarter": "week", "year": "month"}[period]
	if step == "" {
		step = "day"
	}
	out := report{Period: period, From: now.From.Format(time.DateOnly), To: now.To.Format(time.DateOnly), BeforeFrom: before.From.Format(time.DateOnly), BeforeTo: before.To.Format(time.DateOnly),
		Step: step, Series: buckets(step, now), Doctors: []doctor{}}
	sums := map[string]map[string]*part{facts.Department: {}, facts.Service: {}, facts.Taken: {}, facts.DoctorSeen: {}, facts.DoctorPaid: {}}
	for _, f := range current {
		add(&out.Now, f)
		day := f.Day.Format(time.DateOnly)
		i := slices.IndexFunc(out.Series, func(b bucket) bool { return day >= b.From && day <= b.To })
		if i >= 0 {
			var one totals
			add(&one, f)
			out.Series[i].Revenue += one.Revenue
			out.Series[i].Taken += one.Taken
		}
		if group, ok := sums[f.Kind]; ok {
			p := group[f.Key]
			if p == nil {
				p = &part{Name: f.Key}
				group[f.Key] = p
			}
			p.Paise += f.Paise
			p.Count += f.Count
		}
	}
	for _, f := range earlier {
		add(&out.Before, f)
	}
	out.Departments, out.Services, out.Modes = partsOf(sums[facts.Department]), partsOf(sums[facts.Service]), partsOf(sums[facts.Taken])
	people := map[string]*doctor{}
	who := func(key string) *doctor {
		id, err := uuid.Parse(key)
		if err != nil {
			return &doctor{}
		}
		if people[key] == nil {
			people[key] = &doctor{ID: id}
		}
		return people[key]
	}
	for key, p := range sums[facts.DoctorSeen] {
		who(key).Seen = p.Count
	}
	for key, p := range sums[facts.DoctorPaid] {
		who(key).Paise = p.Paise
	}
	for _, d := range people {
		if d.Seen != 0 || d.Paise != 0 {
			out.Doctors = append(out.Doctors, *d)
		}
	}
	return out
}

func (s *Service) report(r *http.Request) (out report, err error) {
	ctx := r.Context()
	period := cmp.Or(r.URL.Query().Get("period"), "month")
	if !slices.Contains([]string{"month", "last_month", "quarter", "year"}, period) {
		return out, httpx.Invalid(validate.Fields{"period": "Choose this month, last month, this quarter or this year."})
	}
	p := hospitalauth.From(ctx)
	if p.Branch == nil {
		return out, errNoBranch
	}
	if !p.CanAt(perm, p.Branch) {
		return out, errForbidden
	}
	t := tenant.From(ctx)
	stocked := p.CanAt("stock:view", p.Branch)
	if stocked {
		if stocked, err = s.Stock(ctx, t); err != nil {
			return out, fmt.Errorf("inventory on: %w", err)
		}
	}
	err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		out, err = s.make(ctx, tx, period, *p.Branch, stocked)
		return err
	})
	return out, err
}

func (s *Service) make(ctx context.Context, tx pgx.Tx, period string, branch uuid.UUID, stocked bool) (out report, err error) {
	bills, err := settings.BillingOf(ctx, tx)
	if err != nil {
		return out, err
	}
	now, before := periods(period, dayOf(s.Now()), cmp.Or(bills.FYStart, 4))
	current, err := read(ctx, tx, branch, now.From, now.To)
	if err != nil {
		return out, err
	}
	earlier, err := read(ctx, tx, branch, before.From, before.To)
	if err != nil {
		return out, err
	}
	out = build(period, now, before, current, earlier)
	if out.Due, out.DueBills, err = billing.Owing(ctx, tx, branch); err != nil {
		return out, err
	}
	if stocked {
		out.Stock = &stock{}
		if out.Stock.Paise, out.Stock.Items, err = inventory.WorthAt(ctx, tx, branch); err != nil {
			return out, err
		}
	}
	return out, named(ctx, tx, out.Doctors)
}

func named(ctx context.Context, tx pgx.Tx, all []doctor) error {
	ids := make([]uuid.UUID, len(all))
	for i, d := range all {
		ids[i] = d.ID
	}
	names, err := hospitalauth.NamesOf(ctx, tx, ids)
	if err != nil {
		return err
	}
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return err
	}
	for i := range all {
		all[i].Name = names[all[i].ID]
		if at := slices.IndexFunc(roster, func(x doctors.Info) bool { return x.ID == all[i].ID }); at >= 0 {
			all[i].Specialty = roster[at].Specialty
		}
	}
	slices.SortFunc(all, func(a, b doctor) int {
		return cmp.Or(cmp.Compare(b.Paise, a.Paise), cmp.Compare(b.Seen, a.Seen), cmp.Compare(a.Name, b.Name))
	})
	return nil
}

func dayOf(now time.Time) time.Time {
	y, m, d := now.In(ist).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) handleReport(w http.ResponseWriter, r *http.Request) error {
	out, err := s.report(r)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "pdf" {
		return httpx.Invalid(validate.Fields{"format": "Choose CSV or PDF."})
	}
	rep, err := s.report(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	t, p := tenant.From(ctx), hospitalauth.From(ctx)
	var head heading
	err = s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		letter, err := settings.LetterheadOf(ctx, tx)
		if err != nil {
			return err
		}
		all, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		branch := ""
		for _, b := range all {
			if b.ID == *p.Branch {
				branch = b.Name
			}
		}
		head = heading{Hospital: cmp.Or(letter.LegalName, t.Name), Branch: branch, By: p.User.Name, At: s.Now().In(ist)}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "report.exported", TargetType: "branch", TargetID: p.Branch.String(),
			Client: httpx.ClientOf(r), Details: map[string]string{"format": format, "from": rep.From, "to": rep.To}})
	})
	if err != nil {
		return err
	}
	render, kind := writeCSV, "text/csv; charset=utf-8"
	if format == "pdf" {
		render, kind = writePDF, "application/pdf"
	}
	body, err := render(rep, head)
	if err != nil {
		return fmt.Errorf("render %s: %w", format, err)
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="analytics-%s-to-%s.%s"`, rep.From, rep.To, format))
	w.Header().Set("Cache-Control", "no-store")
	_, err = w.Write(body)
	return err
}
