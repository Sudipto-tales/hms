package hr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/hr/hrdb"
	"hms/internal/httpx"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errLeaveTwice = &httpx.Error{Status: http.StatusConflict, Code: "leave_overlap", Message: "There is already a request on one of these days."}
	errStarted    = &httpx.Error{Status: http.StatusConflict, Code: "leave_started", Message: "This leave has started. Ask HR to cancel it."}
	errTypeTaken  = &httpx.Error{Status: http.StatusConflict, Code: "name_taken", Message: "There is already a leave type with this name."}
	errTypeUsed   = &httpx.Error{Status: http.StatusConflict, Code: "type_used", Message: "People have already taken this leave: paid or unpaid can't change. Switch it off and add a new type."}
)

// ---- types ----

type typeOut struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Paid       bool      `json:"paid"`
	YearlyDays *float64  `json:"yearlyDays"` // null: no limit
	CarryDays  float64   `json:"carryDays"`
	MaxDays    *int16    `json:"maxDays"`
	NoticeDays int16     `json:"noticeDays"`
	EveryDay   bool      `json:"everyDay"`
	Note       string    `json:"note"`
	Active     bool      `json:"active"`
}

func typeOf(t hrdb.LeaveType) typeOut {
	o := typeOut{ID: t.ID, Name: t.Name, Paid: t.Paid, CarryDays: float64(t.CarryHalves) / 2, MaxDays: t.MaxDays, NoticeDays: t.NoticeDays, EveryDay: t.EveryDay, Note: t.Note, Active: t.Active}
	if t.YearlyHalves != nil {
		d := float64(*t.YearlyHalves) / 2
		o.YearlyDays = &d
	}
	return o
}

func (s *Service) handleTypes(w http.ResponseWriter, r *http.Request) error {
	ctx, out := r.Context(), []typeOut{}
	err := s.in(ctx, func(_ pgx.Tx, q *hrdb.Queries) error {
		ts, err := q.Types(ctx)
		for _, t := range ts {
			out = append(out, typeOf(t))
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"types": out, "canEdit": hospitalauth.From(ctx).Everywhere("leave:approve")})
	return nil
}

type typeBody struct {
	Name       string   `json:"name"`
	Paid       bool     `json:"paid"`
	YearlyDays *float64 `json:"yearlyDays"`
	CarryDays  float64  `json:"carryDays"`
	MaxDays    *int     `json:"maxDays"`
	NoticeDays int      `json:"noticeDays"`
	EveryDay   bool     `json:"everyDay"`
	Note       string   `json:"note"`
	Active     bool     `json:"active"`

	yearly, most *int16
	carry        int16
}

// halvesOf reads days in steps of a half.
func halvesOf(f validate.Fields, field string, d, least float64) int16 {
	h := d * 2
	if h != float64(int(h)) || d < least || d > 366 {
		f.Add(field, "Enter days, in halves at most: 12 or 12.5.")
		return 0
	}
	return int16(h)
}

func (b *typeBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 40)
	f.Optional("note", &b.Note, 120)
	if b.YearlyDays != nil {
		h := halvesOf(f, "yearlyDays", *b.YearlyDays, 0)
		b.yearly = &h
	} else if b.Paid {
		f.Add("yearlyDays", "Paid leave needs a yearly limit.")
	}
	b.carry = halvesOf(f, "carryDays", b.CarryDays, 0)
	if b.MaxDays != nil {
		if *b.MaxDays < 1 || *b.MaxDays > 366 {
			f.Add("maxDays", "Enter 1 to 366, or leave it empty.")
		}
		m := int16(*b.MaxDays) //nolint:gosec // checked above
		b.most = &m
	}
	if b.NoticeDays < 0 || b.NoticeDays > 90 {
		f.Add("noticeDays", "Enter 0 to 90 days.")
	}
}

func (s *Service) handleAddType(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b typeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !hospitalauth.From(ctx).Everywhere("leave:approve") {
		return errWide
	}
	var id uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) (err error) {
		id, err = q.AddType(ctx, hrdb.AddTypeParams{Name: b.Name, Paid: b.Paid, YearlyHalves: b.yearly, CarryHalves: b.carry, MaxDays: b.most, NoticeDays: int16(b.NoticeDays), //nolint:gosec // ≤ 90
			EveryDay: b.EveryDay, Note: b.Note, Active: b.Active})
		if uniqueOn(err, "name") {
			return errTypeTaken
		} else if err != nil {
			return fmt.Errorf("add type: %w", err)
		}
		return s.record(ctx, tx, r, "leave.type_added", "leave_type", id, map[string]string{"name": b.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

func (s *Service) handleEditType(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b typeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if !hospitalauth.From(ctx).Everywhere("leave:approve") {
		return errWide
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		ts, err := q.Types(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ts, func(t hrdb.LeaveType) bool { return t.ID == id })
		if i < 0 {
			return errNotFound
		}
		if ts[i].Paid != b.Paid {
			used, err := q.TypeUsed(ctx, id)
			if err != nil {
				return fmt.Errorf("type used: %w", err)
			}
			if used {
				return errTypeUsed
			}
		}
		_, err = q.EditType(ctx, hrdb.EditTypeParams{ID: id, Name: b.Name, Paid: b.Paid, YearlyHalves: b.yearly, CarryHalves: b.carry, MaxDays: b.most, NoticeDays: int16(b.NoticeDays), //nolint:gosec // ≤ 90
			EveryDay: b.EveryDay, Note: b.Note, Active: b.Active})
		if uniqueOn(err, "name") {
			return errTypeTaken
		} else if err != nil {
			return fmt.Errorf("edit type: %w", err)
		}
		return s.record(ctx, tx, r, "leave.type_changed", "leave_type", id, map[string]string{"name": b.Name})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- balances ----

type balance struct {
	carried, adjusted, taken, waiting int // halves
}

// grant is the yearly halves a person gets: someone who joins mid-year gets the rest of the year's share.
func grant(t hrdb.LeaveType, e hospitalauth.Employee, year int) int {
	if t.YearlyHalves == nil {
		return 0
	}
	full := int(*t.YearlyHalves)
	if e.Joined == nil || t.EveryDay || e.Joined.Year() < year {
		return full
	}
	if e.Joined.Year() > year {
		return 0
	}
	months := 13 - int(e.Joined.Month())
	return (full*months + 11) / 12
}

func yearEnds(year int) (from, to time.Time) {
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
}

// balances gives each type's numbers for a year, carrying over from the year before the first time
// the year is looked at. A year still ahead is worked out but not kept: this one isn't over.
func (s *Service) balances(ctx context.Context, q *hrdb.Queries, rules hrdb.AttendanceRule, e hospitalauth.Employee, types []hrdb.LeaveType, year int) (map[uuid.UUID]balance, error) {
	out := map[uuid.UUID]balance{}
	rows, err := q.Balances(ctx, hrdb.BalancesParams{UserID: e.ID, Year: int16(year)}) //nolint:gosec // a year
	if err != nil {
		return nil, fmt.Errorf("balances: %w", err)
	}
	for _, r := range rows {
		out[r.TypeID] = balance{carried: int(r.CarriedHalves), adjusted: int(r.AdjustedHalves)}
	}
	var before map[uuid.UUID]balance
	for _, t := range types {
		if _, ok := out[t.ID]; ok {
			continue
		}
		b := balance{}
		if t.CarryHalves > 0 && t.YearlyHalves != nil && year > rules.StartsOn.Year() && (e.Joined == nil || e.Joined.Year() < year) {
			if before == nil {
				if before, err = s.balances(ctx, q, rules, e, types, year-1); err != nil {
					return nil, err
				}
			}
			p := before[t.ID]
			b.carried = min(int(t.CarryHalves), max(grant(t, e, year-1)+p.carried+p.adjusted-p.taken, 0))
		}
		if year <= dayOf(s.Now()).Year() {
			if err := q.AddBalance(ctx, hrdb.AddBalanceParams{UserID: e.ID, TypeID: t.ID, Year: int16(year), CarriedHalves: int16(b.carried)}); err != nil { //nolint:gosec // ≤ carry_halves
				return nil, fmt.Errorf("add balance: %w", err)
			}
		}
		out[t.ID] = b
	}
	from, to := yearEnds(year)
	taken, err := q.Taken(ctx, hrdb.TakenParams{UserID: e.ID, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("taken: %w", err)
	}
	for _, t := range taken {
		b := out[t.TypeID]
		if t.Status == "approved" {
			b.taken += int(t.Halves)
		} else {
			b.waiting += int(t.Halves)
		}
		out[t.TypeID] = b
	}
	return out, nil
}

type balanceOut struct {
	TypeID   uuid.UUID `json:"typeId"`
	Name     string    `json:"name"`
	Paid     bool      `json:"paid"`
	Limited  bool      `json:"limited"`
	Total    float64   `json:"total"` // the year's days, with what was carried over and adjusted
	Carried  float64   `json:"carried"`
	Adjusted float64   `json:"adjusted"`
	Taken    float64   `json:"taken"`
	Waiting  float64   `json:"waiting"`
	Left     float64   `json:"left"`
}

func balancesOut(bs map[uuid.UUID]balance, types []hrdb.LeaveType, e hospitalauth.Employee, year int) []balanceOut {
	out := []balanceOut{}
	for _, t := range types {
		b := bs[t.ID]
		if !t.Active && b.taken+b.waiting == 0 {
			continue
		}
		d := func(h int) float64 { return float64(h) / 2 }
		total := grant(t, e, year) + b.carried + b.adjusted
		out = append(out, balanceOut{t.ID, t.Name, t.Paid, t.YearlyHalves != nil, d(total), d(b.carried), d(b.adjusted), d(b.taken), d(b.waiting), d(total - b.taken - b.waiting)})
	}
	return out
}

type yearOut struct {
	Year     int          `json:"year"`
	Balances []balanceOut `json:"balances"`
}

func (s *Service) yearOf(ctx context.Context, q *hrdb.Queries, e hospitalauth.Employee) (yearOut, error) {
	o := yearOut{Year: dayOf(s.Now()).Year()}
	rules, err := q.Rules(ctx)
	if err != nil {
		return o, err
	}
	types, err := q.Types(ctx)
	if err != nil {
		return o, fmt.Errorf("types: %w", err)
	}
	bs, err := s.balances(ctx, q, rules, e, types, o.Year)
	if err != nil {
		return o, err
	}
	o.Balances = balancesOut(bs, types, e, o.Year)
	return o, nil
}

func (s *Service) handleBalances(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := idParam(r)
	if err != nil {
		return errNoPerson
	}
	var out yearOut
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, err := reach(ctx, tx, id, "leave:approve")
		if err != nil {
			return err
		}
		out, err = s.yearOf(ctx, q, e)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type adjustBody struct {
	TypeID uuid.UUID `json:"typeId"`
	Days   float64   `json:"days"` // + or −, on top of the year's days
	Reason string    `json:"reason"`

	halves int16
}

func (b *adjustBody) Validate(f validate.Fields) {
	if b.TypeID == uuid.Nil {
		f.Add("typeId", "Choose the leave type.")
	}
	b.halves = halvesOf(f, "days", b.Days, -366)
	checkReason(f, &b.Reason)
}

// handleAdjust sets what a person has on top of the year's days, such as leave left from before HMS.
func (s *Service) handleAdjust(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b adjustBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return errNoPerson
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, err := reach(ctx, tx, id, "leave:approve")
		if err != nil {
			return err
		}
		if err := notOwn(ctx, e.ID); err != nil {
			return err
		}
		if err := q.HoldPerson(ctx, e.ID); err != nil {
			return fmt.Errorf("hold: %w", err)
		}
		y, err := s.yearOf(ctx, q, e)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(y.Balances, func(x balanceOut) bool { return x.TypeID == b.TypeID })
		if i < 0 || !y.Balances[i].Limited {
			return httpx.Invalid(validate.Fields{"typeId": "Choose a leave type with a yearly limit."})
		}
		if err := q.Adjust(ctx, hrdb.AdjustParams{UserID: e.ID, TypeID: b.TypeID, Year: int16(y.Year), AdjustedHalves: b.halves}); err != nil { //nolint:gosec // a year
			return fmt.Errorf("adjust: %w", err)
		}
		return s.record(ctx, tx, r, "leave.balance_adjusted", "user", e.ID, map[string]string{"employee": e.Code, "type": y.Balances[i].Name,
			"from": strconv.FormatFloat(y.Balances[i].Adjusted, 'f', -1, 64), "to": days(int(b.halves)), "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- requests ----

type clashOut struct {
	Day  string `json:"day"`
	Name string `json:"name"` // of the shift, or of the colleague
}

type leaveOut struct {
	ID      uuid.UUID `json:"id"`
	UserID  uuid.UUID `json:"userId"`
	Name    string    `json:"name"`
	Code    string    `json:"code"`
	JobType string    `json:"jobType"`
	TypeID  uuid.UUID `json:"typeId"`
	Type    string    `json:"type"`
	Paid    bool      `json:"paid"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Half    bool      `json:"half"`
	Days    float64   `json:"days"`
	Reason  string    `json:"reason"`
	Status  string    `json:"status"`
	Note    string    `json:"note"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	// For whoever decides a waiting request: the shifts it leaves empty, and colleagues of the same
	// job at the same branch who are away on the same days.
	Shifts []clashOut `json:"shifts"`
	Away   []clashOut `json:"away"`
}

func leaveOf(l hrdb.LeaveRequest, types []hrdb.LeaveType, all people) leaveOut {
	e, _ := all.find(l.UserID)
	o := leaveOut{ID: l.ID, UserID: l.UserID, Name: e.Name, Code: e.Code, JobType: e.JobType, TypeID: l.TypeID, From: iso(l.FromDay), To: iso(l.ToDay), Half: l.Half,
		Days: float64(l.Halves) / 2, Reason: l.Reason, Status: l.Status, Note: l.Note, At: l.AskedAt, Shifts: []clashOut{}, Away: []clashOut{}}
	for _, t := range types {
		if t.ID == l.TypeID {
			o.Type, o.Paid = t.Name, t.Paid
		}
	}
	if l.DecidedBy != nil {
		o.By = all.name(*l.DecidedBy)
	}
	return o
}

func (s *Service) handleMyLeave(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	var out struct {
		yearOut
		Requests []leaveOut `json:"requests"`
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, all, err := me(ctx, tx)
		if err != nil {
			return err
		}
		if out.yearOut, err = s.yearOf(ctx, q, e); err != nil {
			return err
		}
		types, err := q.Types(ctx)
		if err != nil {
			return err
		}
		ls, err := q.Leaves(ctx, hrdb.LeavesParams{Person: &e.ID, Since: dayOf(now).AddDate(-1, 0, 0)})
		if err != nil {
			return fmt.Errorf("leaves: %w", err)
		}
		out.Requests = []leaveOut{}
		for _, l := range ls {
			out.Requests = append(out.Requests, leaveOf(l, types, all))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleLeaves(w http.ResponseWriter, r *http.Request) error {
	ctx, now, out := r.Context(), s.Now(), []leaveOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		mine, err := team(ctx, tx, "leave:approve")
		if err != nil {
			return err
		}
		staff, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		types, err := q.Types(ctx)
		if err != nil {
			return err
		}
		ls, err := q.Leaves(ctx, hrdb.LeavesParams{Since: dayOf(now).AddDate(0, 0, -62)})
		if err != nil {
			return fmt.Errorf("leaves: %w", err)
		}
		var from, to time.Time
		for _, l := range ls {
			if l.Status == "pending" {
				if from.IsZero() || l.FromDay.Before(from) {
					from = l.FromDay
				}
				if l.ToDay.After(to) {
					to = l.ToDay
				}
			}
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, people(staff).ids(), from, to, now)
		if err != nil {
			return err
		}
		for _, l := range ls {
			e, ok := mine.find(l.UserID)
			if !ok || l.Status == "cancelled" {
				continue
			}
			o := leaveOf(l, types, staff)
			if l.Status == "pending" {
				sp.clashes(e, l, staff, &o)
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"requests": out})
	return nil
}

func (s *span) clashes(e hospitalauth.Employee, l hrdb.LeaveRequest, staff people, o *leaveOut) {
	for d := l.FromDay; !d.After(l.ToDay); d = d.AddDate(0, 0, 1) {
		if x, ok := s.roster[dayKey{e.ID, d}]; ok && x.ShiftID != nil { // the plan, published or not
			o.Shifts = append(o.Shifts, clashOut{iso(d), s.shifts[*x.ShiftID].Name})
		}
		for _, c := range staff {
			if c.ID == e.ID || c.JobType != e.JobType || c.BranchID == nil || e.BranchID == nil || *c.BranchID != *e.BranchID {
				continue
			}
			if x, ok := s.leave[dayKey{c.ID, d}]; ok && x.Status == "approved" {
				o.Away = append(o.Away, clashOut{iso(d), c.Name})
			}
		}
	}
}

type applyBody struct {
	Key    string    `json:"key"`
	TypeID uuid.UUID `json:"typeId"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Half   bool      `json:"half"`
	Reason string    `json:"reason"`

	key      uuid.UUID
	today    time.Time
	from, to time.Time
}

func (b *applyBody) Validate(f validate.Fields) {
	b.key = checkKey(f, b.Key)
	if b.TypeID == uuid.Nil {
		f.Add("typeId", "Choose the leave type.")
	}
	b.from = f.Date("from", b.From, time.UTC, b.today.AddDate(0, 0, -correctBack), b.today.AddDate(1, 0, 0))
	b.to = f.Date("to", b.To, time.UTC, b.today.AddDate(0, 0, -correctBack), b.today.AddDate(1, 6, 0))
	if f["from"] == "" && f["to"] == "" {
		if b.to.Before(b.from) {
			f.Add("to", "End on or after the first day.")
		} else if b.Half && !b.to.Equal(b.from) {
			f.Add("to", "A half day is one day.")
		}
	}
	checkReason(f, &b.Reason)
}

type applyForBody struct {
	applyBody
	UserID uuid.UUID `json:"userId"`
}

func (b *applyForBody) Validate(f validate.Fields) {
	b.applyBody.Validate(f)
	if b.UserID == uuid.Nil {
		f.Add("userId", "Choose the employee.")
	}
}

func (s *Service) handleApply(w http.ResponseWriter, r *http.Request) error {
	b := applyBody{today: dayOf(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.apply(w, r, b, uuid.Nil)
}

// handleApplyFor: HR enters a request for someone, often without a login. It is decided like any other.
func (s *Service) handleApplyFor(w http.ResponseWriter, r *http.Request) error {
	b := applyForBody{applyBody: applyBody{today: dayOf(s.Now())}}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.apply(w, r, b.applyBody, b.UserID)
}

// apply: on behalf of someone, the notice period doesn't hold.
func (s *Service) apply(w http.ResponseWriter, r *http.Request, b applyBody, behalf uuid.UUID) error {
	ctx, p, now := r.Context(), hospitalauth.From(r.Context()), s.Now()
	status := http.StatusCreated
	var made hrdb.LeaveRequest
	var deciders []uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		var e hospitalauth.Employee
		var err error
		if behalf == uuid.Nil {
			e, _, err = me(ctx, tx)
		} else {
			e, err = reach(ctx, tx, behalf, "leave:approve")
		}
		if err != nil {
			return err
		}
		if err := q.HoldPerson(ctx, e.ID); err != nil {
			return fmt.Errorf("hold: %w", err)
		}
		if old, err := q.LeaveByKey(ctx, b.key); err == nil && old.UserID == e.ID {
			status, made = http.StatusOK, old
			return nil
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if !e.Employed {
			return errNoPerson
		}
		types, err := q.Types(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(types, func(t hrdb.LeaveType) bool { return t.ID == b.TypeID && t.Active })
		if i < 0 {
			return httpx.Invalid(validate.Fields{"typeId": "Choose a leave type from the list."})
		}
		t := types[i]
		if e.Joined != nil && b.from.Before(*e.Joined) {
			return httpx.Invalid(validate.Fields{"from": "This is before the joining date."})
		}
		if first := b.today.AddDate(0, 0, int(t.NoticeDays)); behalf == uuid.Nil && t.NoticeDays > 0 && b.from.Before(first) {
			return httpx.Invalid(validate.Fields{"from": fmt.Sprintf("%s leave needs %d days' notice: from %s.", t.Name, t.NoticeDays, first.Format("2 Jan"))})
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, b.from, b.to, now)
		if err != nil {
			return err
		}
		each := int16(2)
		if b.Half {
			each = 1
		}
		var on []time.Time
		need := map[int]int{}
		for d := b.from; !d.After(b.to); d = d.AddDate(0, 0, 1) {
			if t.EveryDay || sp.works(e, d) {
				on = append(on, d)
				need[d.Year()] += int(each)
			}
		}
		halves := len(on) * int(each)
		if halves == 0 {
			return httpx.Invalid(validate.Fields{"from": "These are days off already."})
		}
		if t.MaxDays != nil && halves > 2*int(*t.MaxDays) {
			return httpx.Invalid(validate.Fields{"to": fmt.Sprintf("At most %d days of %s leave at a time.", *t.MaxDays, t.Name)})
		}
		if t.YearlyHalves != nil {
			for year, n := range need {
				bs, err := s.balances(ctx, q, rules, e, types, year)
				if err != nil {
					return err
				}
				x := bs[t.ID]
				if left := grant(t, e, year) + x.carried + x.adjusted - x.taken - x.waiting; n > left {
					return httpx.Invalid(validate.Fields{"typeId": fmt.Sprintf("Only %s days of %s leave are left in %d, and this takes %s.", days(max(left, 0)), t.Name, year, days(n))})
				}
			}
		}
		made, err = q.AddLeave(ctx, hrdb.AddLeaveParams{UserID: e.ID, TypeID: t.ID, FromDay: b.from, ToDay: b.to, Half: b.Half, Halves: int16(halves), Reason: b.Reason, //nolint:gosec // ≤ 2 × 18 months
			AskedBy: p.User.ID, AskedAt: now, ClientKey: b.key})
		if uniqueOn(err, "client_key") {
			return errLeaveTwice
		} else if err != nil {
			return fmt.Errorf("add leave: %w", err)
		}
		for _, d := range on {
			if err := q.AddLeaveDay(ctx, hrdb.AddLeaveDayParams{UserID: e.ID, Day: d, RequestID: made.ID, Halves: each}); uniqueOn(err, "leave_days_pkey") {
				return errLeaveTwice
			} else if err != nil {
				return fmt.Errorf("leave day: %w", err)
			}
		}
		if behalf == uuid.Nil && e.BranchID != nil {
			if deciders, err = hospitalauth.Holders(ctx, tx, "leave:approve", *e.BranchID); err != nil {
				return err
			}
			deciders = slices.DeleteFunc(deciders, func(id uuid.UUID) bool { return id == e.ID })
		}
		return s.record(ctx, tx, r, "leave.requested", "leave", made.ID, map[string]string{"employee": e.Code, "type": t.Name, "from": b.From, "to": b.To, "days": days(halves)})
	})
	if err != nil {
		return err
	}
	s.Bell.Ring(ctx, tenant.From(ctx).ID, deciders, personal.Notice{Kind: "leave_asked", Params: map[string]string{"name": p.User.Name, "from": b.from.Format("2 Jan"), "to": b.to.Format("2 Jan")}, Link: "/leave"})
	httpx.Write(w, status, map[string]any{"id": made.ID, "days": float64(made.Halves) / 2})
	return nil
}

// payHolds refuses a change to leave that would change pay already worked out. Paid leave on days
// still ahead doesn't: those days were counted as paid.
func (s *Service) payHolds(ctx context.Context, q *hrdb.Queries, l hrdb.LeaveRequest, paid bool) error {
	if paid && !l.FromDay.Before(dayOf(s.Now())) {
		return q.ShareHR(ctx)
	}
	return openMonths(ctx, q, l.FromDay, l.ToDay)
}

// heldLeave locks the person's leave, then reads the request.
func heldLeave(ctx context.Context, q *hrdb.Queries, id uuid.UUID) (hrdb.LeaveRequest, hrdb.LeaveType, error) {
	var t hrdb.LeaveType
	l, err := q.Leave(ctx, id)
	if err == nil {
		if err = q.HoldPerson(ctx, l.UserID); err == nil {
			l, err = q.Leave(ctx, id)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return l, t, errNotFound
	} else if err != nil {
		return l, t, fmt.Errorf("leave: %w", err)
	}
	types, err := q.Types(ctx)
	if err != nil {
		return l, t, fmt.Errorf("types: %w", err)
	}
	for _, x := range types {
		if x.ID == l.TypeID {
			t = x
		}
	}
	return l, t, nil
}

// drop ends a request and frees its days, in the doctor's schedule too.
func (s *Service) drop(ctx context.Context, tx pgx.Tx, q *hrdb.Queries, l hrdb.LeaveRequest, status, note string) error {
	now, by := s.Now(), hospitalauth.From(ctx).User.ID
	if err := q.DropLeaveDays(ctx, l.ID); err != nil {
		return fmt.Errorf("drop days: %w", err)
	}
	if l.DoctorLeaveID != nil {
		if err := doctors.TakeBackLeave(ctx, tx, *l.DoctorLeaveID); err != nil {
			return err
		}
	}
	if err := q.DecideLeave(ctx, hrdb.DecideLeaveParams{ID: l.ID, Status: status, DecidedBy: &by, DecidedAt: &now, Note: note}); err != nil {
		return fmt.Errorf("decide: %w", err)
	}
	return nil
}

func (s *Service) handleCancelMine(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		l, t, err := heldLeave(ctx, q, id)
		if err != nil {
			return err
		}
		if l.UserID != p.User.ID {
			return errNotFound
		}
		switch l.Status {
		case "pending":
		case "approved":
			if !l.FromDay.After(dayOf(s.Now())) {
				return errStarted
			}
			if err := s.payHolds(ctx, q, l, t.Paid); err != nil {
				return err
			}
		default:
			return errDecided
		}
		if err := s.drop(ctx, tx, q, l, "cancelled", ""); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "leave.cancelled", "leave", l.ID, map[string]string{"type": t.Name, "from": iso(l.FromDay), "to": iso(l.ToDay)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleDecideLeave(w http.ResponseWriter, r *http.Request) error {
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
	var l hrdb.LeaveRequest
	// A half day, or leave already in the schedule, is left to the desk.
	schedule := ""
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		var t hrdb.LeaveType
		var err error
		if l, t, err = heldLeave(ctx, q, id); err != nil {
			return err
		}
		if who, err = reach(ctx, tx, l.UserID, "leave:approve"); errors.Is(err, errNoPerson) {
			return errNotFound
		} else if err != nil {
			return err
		}
		if err := notOwn(ctx, l.UserID); err != nil {
			return err
		}
		if l.Status != "pending" {
			return errDecided
		}
		details := map[string]string{"employee": who.Code, "type": t.Name, "from": iso(l.FromDay), "to": iso(l.ToDay)}
		if !b.Approve {
			if err := s.drop(ctx, tx, q, l, "rejected", b.Note); err != nil {
				return err
			}
			return s.record(ctx, tx, r, "leave.rejected", "leave", l.ID, details)
		}
		if err := s.payHolds(ctx, q, l, t.Paid); err != nil {
			return err
		}
		var booked *uuid.UUID
		if who.JobType == "doctor" {
			if leave, off := s.Gate(r, "doctors"); off == nil {
				defer leave()
				schedule = "unchanged"
				if !l.Half && !l.ToDay.Before(dayOf(now)) {
					if booked, err = doctors.GiveLeave(ctx, tx, who.ID, l.FromDay, l.ToDay, p.User.ID); err != nil {
						return err
					}
				}
				if booked != nil {
					schedule = "blocked"
				}
			}
		}
		if err := q.DecideLeave(ctx, hrdb.DecideLeaveParams{ID: l.ID, Status: "approved", DecidedBy: &p.User.ID, DecidedAt: &now, Note: b.Note, DoctorLeaveID: booked}); err != nil {
			return fmt.Errorf("decide: %w", err)
		}
		return s.record(ctx, tx, r, "leave.approved", "leave", l.ID, details)
	})
	if err != nil {
		return err
	}
	s.tell(ctx, who, "leave_decided", map[string]string{"from": l.FromDay.Format("2 Jan"), "to": l.ToDay.Format("2 Jan"), "status": b.status()})
	httpx.Write(w, http.StatusOK, map[string]any{"schedule": schedule})
	return nil
}

func (s *Service) handleCancelLeave(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		l, t, err := heldLeave(ctx, q, id)
		if err != nil {
			return err
		}
		e, err := reach(ctx, tx, l.UserID, "leave:approve")
		if errors.Is(err, errNoPerson) {
			return errNotFound
		} else if err != nil {
			return err
		}
		if err := notOwn(ctx, l.UserID); err != nil {
			return err
		}
		if l.Status != "approved" {
			return errDecided
		}
		if err := s.payHolds(ctx, q, l, t.Paid); err != nil {
			return err
		}
		if err := s.drop(ctx, tx, q, l, "cancelled", b.Reason); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "leave.cancelled", "leave", l.ID, map[string]string{"employee": e.Code, "type": t.Name, "from": iso(l.FromDay), "to": iso(l.ToDay), "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
