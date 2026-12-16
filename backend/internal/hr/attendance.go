package hr

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/hr/hrdb"
	"hms/internal/httpx"
	"hms/internal/validate"
)

const (
	// A correction may go back this far, for staff; HR may go back a year.
	correctBack = 31
	// The office marks who came without a login for this many past days.
	markBack = 7
	// A check-in is forgotten, not open, after this long.
	longestShift = 20 * time.Hour
)

var (
	errNotIn   = &httpx.Error{Status: http.StatusConflict, Code: "not_checked_in", Message: "You haven't checked in. If you forgot, request a correction."}
	errOnLeave = &httpx.Error{Status: http.StatusConflict, Code: "on_leave", Message: "You're on leave today. Cancel the leave first if you came in."}
	errMarked  = &httpx.Error{Status: http.StatusConflict, Code: "already_marked", Message: "HR has already marked this day. Request a correction if it's wrong."}
	errSameDay = &httpx.Error{Status: http.StatusConflict, Code: "correction_waiting", Message: "A correction for this day is already waiting. Cancel it first."}
)

type shiftOut struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	Starts string    `json:"starts"`
	Ends   string    `json:"ends"`
	Tone   string    `json:"tone"`
	Active bool      `json:"active"`
}

func shiftOf(x hrdb.ShiftTemplate) shiftOut {
	return shiftOut{x.ID, x.Code, x.Name, clock(x.Starts), clock(x.Ends), x.Tone, x.Active}
}

type dayOut struct {
	Day       string    `json:"day"`
	Status    string    `json:"status"`
	In        string    `json:"in"` // HH:MM
	Out       string    `json:"out"`
	NoOut     bool      `json:"noOut"`
	Source    string    `json:"source"`
	Mark      string    `json:"mark"` // set by HR
	Corrected bool      `json:"corrected"`
	Leave     string    `json:"leave"` // the leave type
	Shift     *shiftOut `json:"shift"`
}

func (s *span) out(e hospitalauth.Employee, day time.Time) dayOut {
	d := s.day(e, day)
	o := dayOut{Day: iso(day), Status: d.Status, NoOut: d.NoOut}
	if x, _ := s.told(e.ID, day); x != nil {
		v := shiftOf(*x)
		o.Shift = &v
	}
	if r, ok := s.records[dayKey{e.ID, day}]; ok {
		o.In, o.Out, o.Source, o.Corrected = hhmm(r.CheckIn), hhmm(r.CheckOut), r.Source, r.Corrected
		if r.Mark != nil {
			o.Mark = *r.Mark
		}
	}
	if l, ok := s.leave[dayKey{e.ID, day}]; ok && l.Status == "approved" {
		o.Leave = l.Name
	}
	return o
}

type correctionOut struct {
	ID     uuid.UUID `json:"id"`
	UserID uuid.UUID `json:"userId"`
	Name   string    `json:"name"`
	Day    string    `json:"day"`
	In     string    `json:"in"`
	Out    string    `json:"out"`
	Mark   string    `json:"mark"`
	WasIn  string    `json:"wasIn"`
	WasOut string    `json:"wasOut"`
	Reason string    `json:"reason"`
	Status string    `json:"status"`
	Note   string    `json:"note"`
	By     string    `json:"by"` // who decided
	At     time.Time `json:"at"`
}

func correctionOf(c hrdb.AttendanceCorrection, staff people) correctionOut {
	o := correctionOut{ID: c.ID, UserID: c.UserID, Name: staff.name(c.UserID), Day: iso(c.Day), In: hhmm(c.CheckIn), Out: hhmm(c.CheckOut),
		WasIn: hhmm(c.WasIn), WasOut: hhmm(c.WasOut), Reason: c.Reason, Status: c.Status, Note: c.Note, At: c.AskedAt}
	if c.Mark != nil {
		o.Mark = *c.Mark
	}
	if c.DecidedBy != nil {
		o.By = staff.name(*c.DecidedBy)
	}
	return o
}

// ---- my attendance ----

// me is the signed-in person's own staff record.
func me(ctx context.Context, tx pgx.Tx) (hospitalauth.Employee, people, error) {
	all, err := hospitalauth.Employees(ctx, tx)
	if err != nil {
		return hospitalauth.Employee{}, nil, err
	}
	e, ok := people(all).find(hospitalauth.From(ctx).User.ID)
	if !ok {
		return e, nil, errNoPerson
	}
	return e, all, nil
}

func (s *Service) handleMine(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	month, err := queryMonth(r, dayOf(now))
	if err != nil {
		return err
	}
	var out struct {
		Today       dayOut          `json:"today"`
		Open        bool            `json:"open"` // checked in, not out: possibly since last evening
		Since       *time.Time      `json:"since"`
		Days        []dayOut        `json:"days"`
		Corrections []correctionOut `json:"corrections"`
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, all, err := me(ctx, tx)
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		today := s.workday(ctx, tx, q, rules, e, now)
		t, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, today, today, now)
		if err != nil {
			return err
		}
		out.Today = t.out(e, today)
		if open, err := q.OpenRecord(ctx, hrdb.OpenRecordParams{UserID: e.ID, Since: back(now, longestShift)}); err == nil && open.CheckOut == nil {
			out.Open, out.Since = true, open.CheckIn
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("open record: %w", err)
		}
		last := month.AddDate(0, 1, -1)
		m, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, month, last, now)
		if err != nil {
			return err
		}
		for d := month; !d.After(last); d = d.AddDate(0, 0, 1) {
			out.Days = append(out.Days, m.out(e, d))
		}
		cs, err := q.Corrections(ctx, hrdb.CorrectionsParams{Person: &e.ID, Since: now.AddDate(0, 0, -60)})
		if err != nil {
			return fmt.Errorf("corrections: %w", err)
		}
		out.Corrections = []correctionOut{}
		for _, c := range cs {
			out.Corrections = append(out.Corrections, correctionOf(c, all))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func back(t time.Time, d time.Duration) *time.Time { t = t.Add(-d); return &t }

// workday is the day a check-in now belongs to: yesterday while a night shift of yesterday still
// runs and wasn't checked in, else today.
func (s *Service) workday(ctx context.Context, tx pgx.Tx, q *hrdb.Queries, rules hrdb.AttendanceRule, e hospitalauth.Employee, now time.Time) time.Time {
	today := dayOf(now)
	y := today.AddDate(0, 0, -1)
	sp, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, y, y, now)
	if err != nil {
		return today
	}
	shift, _ := sp.told(e.ID, y)
	if _, came := sp.records[dayKey{e.ID, y}]; shift == nil || came {
		return today
	}
	if _, ends := hours(rules, shift, y); dayOf(ends).Equal(today) && now.Before(ends) {
		return y
	}
	return today
}

type punchBody struct {
	Action string `json:"action"` // in · out: said, not guessed, so a double click can't check someone out
}

func (b *punchBody) Validate(f validate.Fields) { f.OneOf("action", &b.Action, "in", "out") }

func (s *Service) handlePunch(w http.ResponseWriter, r *http.Request) error {
	ctx, p, now := r.Context(), hospitalauth.From(r.Context()), s.Now()
	var b punchBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, _, err := me(ctx, tx)
		if err != nil {
			return err
		}
		if err := q.HoldPerson(ctx, e.ID); err != nil {
			return fmt.Errorf("hold: %w", err)
		}
		open, err := q.OpenRecord(ctx, hrdb.OpenRecordParams{UserID: e.ID, Since: back(now, longestShift)})
		found := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("open record: %w", err)
		}
		if b.Action == "out" {
			if !found {
				return errNotIn
			}
			if open.CheckOut != nil {
				return nil // again
			}
			if !now.After(*open.CheckIn) {
				now = open.CheckIn.Add(time.Second)
			}
			if err := q.CheckOut(ctx, hrdb.CheckOutParams{UserID: e.ID, Day: open.Day, CheckOut: &now}); err != nil {
				return fmt.Errorf("check out: %w", err)
			}
			return nil
		}
		if found && open.CheckOut == nil {
			return nil // again
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		day := s.workday(ctx, tx, q, rules, e, now)
		sp, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, day, day, now)
		if err != nil {
			return err
		}
		if l, ok := sp.leave[dayKey{e.ID, day}]; ok && l.Status == "approved" && l.Halves == 2 {
			return errOnLeave
		}
		branch := p.Branch
		if branch == nil {
			branch = e.BranchID
		}
		n, err := q.CheckIn(ctx, hrdb.CheckInParams{UserID: e.ID, Day: day, BranchID: branch, CheckIn: &now, Source: "app"})
		if err != nil {
			return fmt.Errorf("check in: %w", err)
		}
		if n == 0 {
			return errMarked
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- corrections ----

// times reads a check-in and an optional check-out; a check-out before the check-in is the next morning's.
func times(f validate.Fields, day time.Time, in, out string, now time.Time) (from, to *time.Time) {
	if f["day"] != "" {
		return nil, nil
	}
	if strings.TrimSpace(in) == "" {
		if strings.TrimSpace(out) != "" {
			f.Add("in", "Enter the check-in too.")
		}
		return nil, nil
	}
	a := checkClock(f, "in", in)
	start := at(day, a)
	from = &start
	if strings.TrimSpace(out) != "" {
		b := checkClock(f, "out", out)
		if b == a {
			f.Add("out", "Check-in and check-out can't be the same.")
		} else if b < a {
			b += 24 * 60
		}
		end := at(day, b)
		to = &end
	}
	if f["in"] == "" && start.After(now) {
		f.Add("in", "This time hasn't come yet.")
	}
	if f["out"] == "" && to != nil && to.After(now) {
		f.Add("out", "This time hasn't come yet.")
	}
	return from, to
}

type askBody struct {
	Day    string `json:"day"`
	In     string `json:"in"`
	Out    string `json:"out"`
	Reason string `json:"reason"`

	now      time.Time
	day      time.Time
	from, to *time.Time
}

func (b *askBody) Validate(f validate.Fields) {
	today := dayOf(b.now)
	b.day = f.Date("day", b.Day, time.UTC, today.AddDate(0, 0, -correctBack), today)
	if strings.TrimSpace(b.In) == "" {
		f.Add("in", "Enter when you came in.")
	}
	b.from, b.to = times(f, b.day, b.In, b.Out, b.now)
	checkReason(f, &b.Reason)
}

func (s *Service) handleAskCorrection(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	b := askBody{now: s.Now()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var id uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) (err error) {
		if err := openMonths(ctx, q, b.day, b.day); err != nil {
			return err
		}
		id, err = q.AddCorrection(ctx, hrdb.AddCorrectionParams{UserID: p.User.ID, Day: b.day, CheckIn: b.from, CheckOut: b.to, Reason: b.Reason,
			Status: "pending", AskedBy: p.User.ID, AskedAt: b.now})
		if uniqueOn(err, "one_pending_correction") {
			return errSameDay
		} else if err != nil {
			return fmt.Errorf("add correction: %w", err)
		}
		return s.record(ctx, tx, r, "attendance.correction_asked", "attendance", id, map[string]string{"day": b.Day})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

func (s *Service) handleCancelCorrection(w http.ResponseWriter, r *http.Request) error {
	ctx, p, now := r.Context(), hospitalauth.From(r.Context()), s.Now()
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(_ pgx.Tx, q *hrdb.Queries) error {
		c, err := q.Correction(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && c.UserID != p.User.ID {
			return errNotFound
		} else if err != nil {
			return fmt.Errorf("correction: %w", err)
		}
		if c.Status != "pending" {
			return errDecided
		}
		return q.DecideCorrection(ctx, hrdb.DecideCorrectionParams{ID: id, Status: "cancelled", DecidedBy: &p.User.ID, DecidedAt: &now})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleCorrections(w http.ResponseWriter, r *http.Request) error {
	ctx, out := r.Context(), []correctionOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		mine, err := team(ctx, tx, "attendance:approve")
		if err != nil {
			return err
		}
		all, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		cs, err := q.Corrections(ctx, hrdb.CorrectionsParams{Since: s.Now().AddDate(0, 0, -31)})
		if err != nil {
			return fmt.Errorf("corrections: %w", err)
		}
		for _, c := range cs {
			if _, ok := mine.find(c.UserID); ok && c.Status != "cancelled" {
				out = append(out, correctionOf(c, all))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"corrections": out})
	return nil
}

// apply writes a correction into the day's record and returns what was there.
func apply(ctx context.Context, q *hrdb.Queries, e hospitalauth.Employee, day time.Time, in, out *time.Time, mark *string) (was hrdb.AttendanceRecord, err error) {
	was, err = q.Record(ctx, hrdb.RecordParams{UserID: e.ID, Day: day})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return was, fmt.Errorf("record: %w", err)
	}
	if err := q.PutRecord(ctx, hrdb.PutRecordParams{UserID: e.ID, Day: day, BranchID: e.BranchID, CheckIn: in, CheckOut: out, Mark: mark}); err != nil {
		return was, fmt.Errorf("put record: %w", err)
	}
	return was, nil
}

func (s *Service) handleDecideCorrection(w http.ResponseWriter, r *http.Request) error {
	ctx, p, now := r.Context(), hospitalauth.From(r.Context()), s.Now()
	var b decideBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var who hospitalauth.Employee
	var day time.Time
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		c, err := q.Correction(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return fmt.Errorf("correction: %w", err)
		}
		if who, err = reach(ctx, tx, c.UserID, "attendance:approve"); err != nil {
			return err
		}
		if err := notOwn(ctx, c.UserID); err != nil {
			return err
		}
		if c.Status != "pending" {
			return errDecided
		}
		day = c.Day
		d := hrdb.DecideCorrectionParams{ID: id, Status: b.status(), DecidedBy: &p.User.ID, DecidedAt: &now, Note: b.Note}
		if b.Approve {
			if err := openMonths(ctx, q, c.Day, c.Day); err != nil {
				return err
			}
			was, err := apply(ctx, q, who, c.Day, c.CheckIn, c.CheckOut, c.Mark)
			if err != nil {
				return err
			}
			d.WasIn, d.WasOut, d.WasMark = was.CheckIn, was.CheckOut, was.Mark
		}
		if err := q.DecideCorrection(ctx, d); err != nil {
			return fmt.Errorf("decide: %w", err)
		}
		return s.record(ctx, tx, r, "attendance.correction_"+d.Status, "attendance", id, map[string]string{"employee": who.Code, "day": iso(c.Day)})
	})
	if err != nil {
		return err
	}
	s.tell(ctx, who, "correction_decided", map[string]string{"day": day.Format("2 Jan"), "status": b.status()})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- HR: the register ----

type rowOut struct {
	UserID     uuid.UUID  `json:"userId"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	JobType    string     `json:"jobType"`
	Department *uuid.UUID `json:"departmentId"`
	dayOut
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	day, err := queryDay(r, "day", dayOf(now))
	if err != nil {
		return err
	}
	out := []rowOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		staff, err := team(ctx, tx, "attendance:read")
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, staff.ids(), day, day, now)
		if err != nil {
			return err
		}
		for _, e := range staff {
			if e.Joined == nil || !day.Before(*e.Joined) {
				out = append(out, rowOut{UserID: e.ID, Code: e.Code, Name: e.Name, JobType: e.JobType, Department: e.DepartmentID, dayOut: sp.out(e, day)})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"day": iso(day), "rows": out})
	return nil
}

func days(halves int) string { return strconv.FormatFloat(float64(halves)/2, 'f', -1, 64) }

// safeCell stops a spreadsheet from running a cell as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// handleExport is a month: a row per person, a column per day, then the totals.
func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	month, err := queryMonth(r, dayOf(now))
	if err != nil {
		return err
	}
	last := month.AddDate(0, 1, -1)
	head := []string{"Code", "Employee"}
	for d := month; !d.After(last); d = d.AddDate(0, 0, 1) {
		head = append(head, strconv.Itoa(d.Day()))
	}
	counted := []string{Present, Late, Half, OnLeave, Absent}
	head = append(head, "Present", "Late", "Half days", "Leave", "Absent", "Unpaid days")
	letter := map[string]string{Present: "P", Late: "P*", Half: "H", OnLeave: "L", Absent: "A", Off: "O", Holiday: "HO"}
	rows := [][]string{head}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		staff, err := team(ctx, tx, "attendance:read")
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, staff.ids(), month, last, now)
		if err != nil {
			return err
		}
		for _, e := range staff {
			row, n, unpaid := []string{e.Code, safeCell(e.Name)}, map[string]int{}, 0
			for d := month; !d.After(last); d = d.AddDate(0, 0, 1) {
				x := sp.day(e, d)
				row = append(row, letter[x.Status])
				n[x.Status]++
				unpaid += x.Unpaid
			}
			for _, k := range counted {
				row = append(row, strconv.Itoa(n[k]))
			}
			rows = append(rows, append(row, days(unpaid)))
		}
		return s.record(ctx, tx, r, "attendance.exported", "attendance", hospitalauth.From(ctx).User.ID, map[string]string{"month": month.Format("2006-01"), "rows": strconv.Itoa(len(staff))})
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="attendance-%s.csv"`, month.Format("2006-01")))
	w.Header().Set("Cache-Control", "no-store")
	return csv.NewWriter(w).WriteAll(rows)
}

type markBody struct {
	Day    string      `json:"day"`
	In     string      `json:"in"`
	People []uuid.UUID `json:"people"`

	now  time.Time
	day  time.Time
	from *time.Time
}

func (b *markBody) Validate(f validate.Fields) {
	today := dayOf(b.now)
	b.day = f.Date("day", b.Day, time.UTC, today.AddDate(0, 0, -markBack), today)
	if strings.TrimSpace(b.In) == "" {
		f.Add("in", "Enter when they came in.")
	}
	b.from, _ = times(f, b.day, b.In, "", b.now)
	if len(b.People) == 0 || len(b.People) > 500 {
		f.Add("people", "Tick at least one person.")
	}
}

// handleMark checks in people who can't do it themselves. Someone already in or marked is left alone.
func (s *Service) handleMark(w http.ResponseWriter, r *http.Request) error {
	ctx, b, n := r.Context(), markBody{now: s.Now()}, 0
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		// Marking today never changes pay already worked out: a day not over counts as paid.
		if b.day.Before(dayOf(b.now)) {
			if err := openMonths(ctx, q, b.day, b.day); err != nil {
				return err
			}
		}
		staff, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, b.People, b.day, b.day, b.now)
		if err != nil {
			return err
		}
		for _, id := range b.People {
			e, ok := people(staff).find(id)
			if !ok || !e.Employed || !hospitalauth.From(ctx).CanAt("attendance:record", e.BranchID) {
				return errNoPerson
			}
			if l, ok := sp.leave[dayKey{id, b.day}]; ok && l.Status == "approved" && l.Halves == 2 {
				return httpx.Invalid(validate.Fields{"people": e.Name + " is on leave this day."})
			}
			in, err := q.CheckIn(ctx, hrdb.CheckInParams{UserID: id, Day: b.day, BranchID: e.BranchID, CheckIn: b.from, Source: "manual"})
			if err != nil {
				return fmt.Errorf("mark: %w", err)
			}
			if in == 1 {
				n++
				if err := s.record(ctx, tx, r, "attendance.marked", "attendance", id, map[string]string{"employee": e.Code, "day": b.Day, "in": b.In}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"marked": n})
	return nil
}

type correctBody struct {
	UserID uuid.UUID `json:"userId"`
	Day    string    `json:"day"`
	Status string    `json:"status"` // auto: the times decide
	In     string    `json:"in"`
	Out    string    `json:"out"`
	Reason string    `json:"reason"`

	now      time.Time
	day      time.Time
	from, to *time.Time
	mark     *string
}

func (b *correctBody) Validate(f validate.Fields) {
	today := dayOf(b.now)
	b.day = f.Date("day", b.Day, time.UTC, today.AddDate(-1, 0, 0), today)
	f.OneOf("status", &b.Status, "auto", Present, Half, Absent)
	b.from, b.to = times(f, b.day, b.In, b.Out, b.now)
	if b.Status != "auto" {
		b.mark = &b.Status
	} else if f["in"] == "" && b.from == nil {
		f.Add("in", "Enter when they came in, or choose a status.")
	}
	checkReason(f, &b.Reason)
}

// handleCorrect is HR changing a day itself; it is kept as an approved correction.
func (s *Service) handleCorrect(w http.ResponseWriter, r *http.Request) error {
	ctx, p, b := r.Context(), hospitalauth.From(r.Context()), correctBody{now: s.Now()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, err := reach(ctx, tx, b.UserID, "attendance:approve")
		if err != nil {
			return err
		}
		if err := notOwn(ctx, e.ID); err != nil {
			return err
		}
		if err := openMonths(ctx, q, b.day, b.day); err != nil {
			return err
		}
		was, err := apply(ctx, q, e, b.day, b.from, b.to, b.mark)
		if err != nil {
			return err
		}
		id, err := q.AddCorrection(ctx, hrdb.AddCorrectionParams{UserID: e.ID, Day: b.day, CheckIn: b.from, CheckOut: b.to, Mark: b.mark, Reason: b.Reason,
			Status: "approved", AskedBy: p.User.ID, AskedAt: b.now, DecidedBy: &p.User.ID, DecidedAt: &b.now, WasIn: was.CheckIn, WasOut: was.CheckOut, WasMark: was.Mark})
		if err != nil {
			return fmt.Errorf("add correction: %w", err)
		}
		return s.record(ctx, tx, r, "attendance.corrected", "attendance", id, map[string]string{"employee": e.Code, "day": b.Day, "status": b.Status, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- rules ----

type rulesBody struct {
	Grace    int      `json:"graceMinutes"`
	HalfDay  int      `json:"halfDayMinutes"`
	Starts   string   `json:"starts"`
	Ends     string   `json:"ends"`
	WeekOff  []int    `json:"weekOff"` // 0 is Sunday
	Exempt   []string `json:"exemptJobs"`
	StartsOn string   `json:"startsOn"`

	from, to int
	day      time.Time
	off      []int16
}

func (b *rulesBody) Validate(f validate.Fields) {
	if b.Grace < 0 || b.Grace > 120 {
		f.Add("graceMinutes", "Enter 0 to 120 minutes.")
	}
	if b.HalfDay < 30 || b.HalfDay > 600 {
		f.Add("halfDayMinutes", "Enter 30 to 600 minutes.")
	}
	b.from, b.to = checkClock(f, "starts", b.Starts), checkClock(f, "ends", b.Ends)
	if f["starts"] == "" && f["ends"] == "" && b.from == b.to {
		f.Add("ends", "The day can't end when it starts.")
	}
	b.off = []int16{}
	for _, d := range b.WeekOff {
		if d < 0 || d > 6 || slices.Contains(b.off, int16(d)) {
			f.Add("weekOff", "Choose each day once.")
			break
		}
		b.off = append(b.off, int16(d))
	}
	if len(b.WeekOff) > 6 {
		f.Add("weekOff", "Leave at least one working day.")
	}
	seen := []string{}
	for _, j := range b.Exempt {
		if _, ok := hospitalauth.JobTypes[j]; !ok || slices.Contains(seen, j) {
			f.Add("exemptJobs", "Choose from the list.")
			break
		}
		seen = append(seen, j)
	}
	b.Exempt = seen
	b.day = f.Date("startsOn", b.StartsOn, time.UTC, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC))
}

func (s *Service) handleRules(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var out struct {
		rulesBody
		CanEdit bool `json:"canEdit"`
	}
	err := s.in(ctx, func(_ pgx.Tx, q *hrdb.Queries) error {
		x, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		out.rulesBody = rulesBody{Grace: int(x.GraceMinutes), HalfDay: int(x.HalfDayMinutes), Starts: clock(x.DayStarts), Ends: clock(x.DayEnds), WeekOff: []int{},
			Exempt: x.ExemptJobs, StartsOn: iso(x.StartsOn)}
		for _, d := range x.WeekOff {
			out.WeekOff = append(out.WeekOff, int(d))
		}
		return nil
	})
	if err != nil {
		return err
	}
	out.CanEdit = hospitalauth.From(ctx).Everywhere("attendance:approve")
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleSaveRules(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b rulesBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.Everywhere("attendance:approve") {
		return errWide
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		if err := q.ShareHR(ctx); err != nil {
			return fmt.Errorf("share: %w", err)
		}
		if err := q.SetRules(ctx, hrdb.SetRulesParams{GraceMinutes: int16(b.Grace), HalfDayMinutes: int16(b.HalfDay), DayStarts: int16(b.from), DayEnds: int16(b.to), //nolint:gosec // checked above
			WeekOff: b.off, ExemptJobs: b.Exempt, StartsOn: b.day}); err != nil {
			return fmt.Errorf("set rules: %w", err)
		}
		return s.record(ctx, tx, r, "attendance.rules_changed", "attendance", p.User.ID, map[string]string{"grace": strconv.Itoa(b.Grace), "halfDay": strconv.Itoa(b.HalfDay),
			"hours": b.Starts + "–" + b.Ends, "startsOn": b.StartsOn})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
