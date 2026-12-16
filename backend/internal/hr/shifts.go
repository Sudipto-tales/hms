package hr

import (
	"context"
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
	"hms/internal/hr/hrdb"
	"hms/internal/httpx"
	"hms/internal/validate"
)

// ahead is how far staff see their published shifts.
const ahead = 28

var (
	errCodeTaken  = &httpx.Error{Status: http.StatusConflict, Code: "code_taken", Message: "There is already a shift with this code."}
	errShiftUsed  = &httpx.Error{Status: http.StatusConflict, Code: "shift_used", Message: "This shift is on a published roster: its times can't change. Switch it off and add a new one."}
	errSwapMoved  = &httpx.Error{Status: http.StatusConflict, Code: "roster_changed", Message: "The roster changed after this was asked. Ask again."}
	errSwapTwice  = &httpx.Error{Status: http.StatusConflict, Code: "swap_waiting", Message: "You already asked to swap this day. Cancel that first."}
	errSwapClosed = &httpx.Error{Status: http.StatusConflict, Code: "already_decided", Message: "This swap was already decided. Reload the page."}
	errSwapLate   = &httpx.Error{Status: http.StatusConflict, Code: "too_late", Message: "This day has passed."}
)

// ---- shift types ----

type shiftBody struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	Tone   string `json:"tone"`
	Active bool   `json:"active"`

	from, to int
}

var shiftCode = regexp.MustCompile(`^[A-Z0-9]{1,3}$`)

func (b *shiftBody) Validate(f validate.Fields) {
	if b.Code = strings.ToUpper(strings.TrimSpace(b.Code)); !shiftCode.MatchString(b.Code) {
		f.Add("code", "Use 1 to 3 letters or digits.")
	}
	f.Text("name", &b.Name, 40)
	b.from, b.to = checkClock(f, "starts", b.Starts), checkClock(f, "ends", b.Ends)
	if f["starts"] == "" && f["ends"] == "" && b.from == b.to {
		f.Add("ends", "A shift can't end when it starts.")
	}
	f.OneOf("tone", &b.Tone, "teal", "sky", "emerald", "amber", "violet", "rose")
}

func (s *Service) handleAddShift(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b shiftBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !hospitalauth.From(ctx).Everywhere("shift:manage") {
		return errWide
	}
	var id uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) (err error) {
		id, err = q.AddShift(ctx, hrdb.AddShiftParams{Code: b.Code, Name: b.Name, Starts: int16(b.from), Ends: int16(b.to), Tone: b.Tone, Active: b.Active}) //nolint:gosec // minutes of a day
		if uniqueOn(err, "code") {
			return errCodeTaken
		} else if err != nil {
			return fmt.Errorf("add shift: %w", err)
		}
		return s.record(ctx, tx, r, "shifts.added", "shift", id, map[string]string{"code": b.Code, "name": b.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

func (s *Service) handleEditShift(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b shiftBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if !hospitalauth.From(ctx).Everywhere("shift:manage") {
		return errWide
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		all, err := q.Shifts(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(x hrdb.ShiftTemplate) bool { return x.ID == id })
		if i < 0 {
			return errNotFound
		}
		// Past days are judged by the shift's times, so a used shift keeps them.
		if int(all[i].Starts) != b.from || int(all[i].Ends) != b.to {
			used, err := q.ShiftPlanned(ctx, id)
			if err != nil {
				return fmt.Errorf("planned: %w", err)
			}
			if used {
				return errShiftUsed
			}
		}
		_, err = q.EditShift(ctx, hrdb.EditShiftParams{ID: id, Code: b.Code, Name: b.Name, Starts: int16(b.from), Ends: int16(b.to), Tone: b.Tone, Active: b.Active}) //nolint:gosec // minutes of a day
		if uniqueOn(err, "code") {
			return errCodeTaken
		} else if err != nil {
			return fmt.Errorf("edit shift: %w", err)
		}
		return s.record(ctx, tx, r, "shifts.changed", "shift", id, map[string]string{"code": b.Code, "name": b.Name})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- the week ----

func mondayOf(day time.Time) time.Time { return day.AddDate(0, 0, -(int(day.Weekday())+6)%7) }

// cell is how a planned day travels: a shift's id, "off", or empty for nothing planned.
func cell(shift *uuid.UUID, off bool) string {
	if shift != nil {
		return shift.String()
	}
	if off {
		return "off"
	}
	return ""
}

type cellOut struct {
	Plan  string `json:"plan"`
	Told  string `json:"told"` // what was published
	Leave string `json:"leave"`
}

type rosterRow struct {
	UserID  uuid.UUID `json:"userId"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	JobType string    `json:"jobType"`
	Cells   []cellOut `json:"cells"`
}

type swapOut struct {
	ID        uuid.UUID `json:"id"`
	Day       string    `json:"day"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	FromShift string    `json:"fromShift"` // the shift's name; empty: day off
	ToShift   string    `json:"toShift"`
	Reason    string    `json:"reason"`
	Status    string    `json:"status"`
	Mine      bool      `json:"mine"` // asked by the person looking
}

func (s *Service) swapsOf(ctx context.Context, q *hrdb.Queries, ids []uuid.UUID, all people, since time.Time) ([]swapOut, error) {
	xs, err := q.Swaps(ctx, hrdb.SwapsParams{Since: since, People: ids})
	if err != nil {
		return nil, fmt.Errorf("swaps: %w", err)
	}
	shifts, err := q.Shifts(ctx)
	if err != nil {
		return nil, fmt.Errorf("shifts: %w", err)
	}
	name := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return shifts[slices.IndexFunc(shifts, func(x hrdb.ShiftTemplate) bool { return x.ID == *id })].Name
	}
	out, me := []swapOut{}, hospitalauth.From(ctx).User.ID
	for _, x := range xs {
		out = append(out, swapOut{x.ID, iso(x.Day), all.name(x.FromUser), all.name(x.ToUser), name(x.FromShift), name(x.ToShift), x.Reason, x.Status, x.FromUser == me})
	}
	return out, nil
}

func (s *Service) handleRoster(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	day, err := queryDay(r, "week", dayOf(now))
	if err != nil {
		return err
	}
	monday := mondayOf(day)
	var out struct {
		Monday    string      `json:"monday"`
		Shifts    []shiftOut  `json:"shifts"`
		Holidays  []string    `json:"holidays"`
		Rows      []rosterRow `json:"rows"`
		Swaps     []swapOut   `json:"swaps"` // waiting for a decision
		Changed   int         `json:"changed"`
		CanShifts bool        `json:"canShifts"`
	}
	out.Monday, out.Shifts, out.Holidays, out.Rows, out.Swaps = iso(monday), []shiftOut{}, []string{}, []rosterRow{}, []swapOut{}
	out.CanShifts = hospitalauth.From(ctx).Everywhere("shift:manage")
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		staff, err := team(ctx, tx, "shift:manage")
		if err != nil {
			return err
		}
		all, err := hospitalauth.Employees(ctx, tx)
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		sp, err := load(ctx, tx, q, rules, staff.ids(), monday, monday.AddDate(0, 0, 6), now)
		if err != nil {
			return err
		}
		shifts, err := q.Shifts(ctx)
		if err != nil {
			return err
		}
		for _, x := range shifts {
			out.Shifts = append(out.Shifts, shiftOf(x))
		}
		for i := range 7 {
			if d := monday.AddDate(0, 0, i); sp.holiday(hospitalauth.From(ctx).Branch, d) {
				out.Holidays = append(out.Holidays, iso(d))
			}
		}
		for _, e := range staff {
			row := rosterRow{UserID: e.ID, Code: e.Code, Name: e.Name, JobType: e.JobType}
			for i := range 7 {
				d := monday.AddDate(0, 0, i)
				x := sp.roster[dayKey{e.ID, d}]
				c := cellOut{Plan: cell(x.ShiftID, x.Off), Told: cell(x.PubShiftID, x.PubOff)}
				if l, ok := sp.leave[dayKey{e.ID, d}]; ok && l.Status == "approved" {
					c.Leave = l.Name
				}
				if c.Plan != c.Told {
					out.Changed++
				}
				row.Cells = append(row.Cells, c)
			}
			out.Rows = append(out.Rows, row)
		}
		swaps, err := s.swapsOf(ctx, q, staff.ids(), all, dayOf(now))
		for _, x := range swaps {
			if x.Status == "agreed" {
				out.Swaps = append(out.Swaps, x)
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type planBody struct {
	UserID uuid.UUID `json:"userId"`
	Day    string    `json:"day"`
	Plan   string    `json:"plan"`

	today time.Time
	day   time.Time
	shift *uuid.UUID
}

func (b *planBody) Validate(f validate.Fields) {
	b.day = f.Date("day", b.Day, time.UTC, b.today.AddDate(0, 0, -correctBack), b.today.AddDate(1, 0, 0))
	if b.Plan != "" && b.Plan != "off" {
		id, err := uuid.Parse(b.Plan)
		if err != nil {
			f.Add("plan", "Choose a shift from the list.")
		}
		b.shift = &id
	}
}

// handlePlan changes one day of the plan. Staff see it once the week is published.
func (s *Service) handlePlan(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), planBody{today: dayOf(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, err := reach(ctx, tx, b.UserID, "shift:manage")
		if err != nil {
			return err
		}
		if b.shift != nil {
			all, err := q.Shifts(ctx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(all, func(x hrdb.ShiftTemplate) bool { return x.ID == *b.shift && x.Active }) {
				return httpx.Invalid(validate.Fields{"plan": "Choose a shift from the list."})
			}
		}
		if err := q.Plan(ctx, hrdb.PlanParams{UserID: e.ID, Day: b.day, ShiftID: b.shift, Off: b.Plan == "off"}); err != nil {
			return fmt.Errorf("plan: %w", err)
		}
		return nil // audited when published: until then nobody is told
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type weekBody struct {
	Week string `json:"week"`

	today  time.Time
	monday time.Time
}

func (b *weekBody) Validate(f validate.Fields) {
	d := f.Date("week", b.Week, time.UTC, b.today.AddDate(0, 0, -correctBack-6), b.today.AddDate(1, 0, 0))
	b.monday = mondayOf(d)
}

// handleCopy fills this week's empty days from last week.
func (s *Service) handleCopy(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), weekBody{today: dayOf(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var n int64
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		staff, err := team(ctx, tx, "shift:manage")
		if err != nil {
			return err
		}
		n, err = q.CopyWeek(ctx, hrdb.CopyWeekParams{People: staff.ids(), FromDay: b.monday.AddDate(0, 0, -7), ToDay: b.monday.AddDate(0, 0, -1)})
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"filled": n})
	return nil
}

// handlePublish shows the week to staff and tells those whose days changed.
func (s *Service) handlePublish(w http.ResponseWriter, r *http.Request) error {
	ctx, b := r.Context(), weekBody{today: dayOf(s.Now())}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var changed people
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		p := hospitalauth.From(ctx)
		if p.Branch == nil {
			return errBranch
		}
		staff, err := team(ctx, tx, "shift:manage")
		if err != nil {
			return err
		}
		from, last := b.monday, b.monday.AddDate(0, 0, 6)
		// A published shift decides if a past day was an absence.
		if b.monday.Before(b.today) {
			err := openMonths(ctx, q, from, from)
			if errors.Is(err, errPayLocked) && monthOf(last).After(from) { // the week's other month is still open
				from = monthOf(last)
				err = openMonths(ctx, q, from, from)
			}
			if err != nil {
				return err
			}
		}
		ids, err := q.Publish(ctx, hrdb.PublishParams{People: staff.ids(), FromDay: from, ToDay: last})
		if err != nil {
			return fmt.Errorf("publish: %w", err)
		}
		for _, e := range staff {
			if slices.Contains(ids, e.ID) {
				changed = append(changed, e)
			}
		}
		return s.record(ctx, tx, r, "shifts.roster_published", "roster", *p.Branch, map[string]string{"week": iso(b.monday), "people": strconv.Itoa(len(changed))})
	})
	if err != nil {
		return err
	}
	for _, e := range changed {
		s.tell(ctx, e, "roster_published", map[string]string{"week": b.monday.Format("2 Jan")})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"people": len(changed)})
	return nil
}

// ---- my shifts, and swaps ----

func (s *Service) handleMyShifts(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	today := dayOf(now)
	type day struct {
		Day   string    `json:"day"`
		Shift *shiftOut `json:"shift"` // null: day off
		Leave string    `json:"leave"`
	}
	days, swaps := []day{}, []swapOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, all, err := me(ctx, tx)
		if err != nil {
			return err
		}
		rules, err := q.Rules(ctx)
		if err != nil {
			return err
		}
		last := today.AddDate(0, 0, ahead-1)
		sp, err := load(ctx, tx, q, rules, []uuid.UUID{e.ID}, today, last, now)
		if err != nil {
			return err
		}
		for d := today; !d.After(last); d = d.AddDate(0, 0, 1) {
			shift, off := sp.told(e.ID, d)
			if shift == nil && !off {
				continue
			}
			x := sp.out(e, d)
			days = append(days, day{x.Day, x.Shift, x.Leave})
		}
		swaps, err = s.swapsOf(ctx, q, []uuid.UUID{e.ID}, all, today)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"days": days, "swaps": swaps})
	return nil
}

// colleagues are those a person may swap with that day: same branch and job, another published day.
func colleagues(sp *span, e hospitalauth.Employee, all people, day time.Time) people {
	out := people{}
	mine, ok := sp.roster[dayKey{e.ID, day}]
	if !ok || mine.PubShiftID == nil && !mine.PubOff {
		return out
	}
	for _, c := range all {
		x, ok := sp.roster[dayKey{c.ID, day}]
		same := c.ID != e.ID && c.Employed && c.JobType == e.JobType && c.BranchID != nil && e.BranchID != nil && *c.BranchID == *e.BranchID
		if !ok || !same || cell(x.PubShiftID, x.PubOff) == "" || cell(x.PubShiftID, x.PubOff) == cell(mine.PubShiftID, mine.PubOff) {
			continue
		}
		if _, away := sp.leave[dayKey{c.ID, day}]; !away {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) swapDay(ctx context.Context, tx pgx.Tx, q *hrdb.Queries, day time.Time) (hospitalauth.Employee, people, *span, error) {
	e, all, err := me(ctx, tx)
	if err != nil {
		return e, nil, nil, err
	}
	rules, err := q.Rules(ctx)
	if err != nil {
		return e, nil, nil, err
	}
	sp, err := load(ctx, tx, q, rules, all.ids(), day, day, s.Now())
	return e, all, sp, err
}

func (s *Service) handleSwapOptions(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	day, err := queryDay(r, "day", dayOf(s.Now()))
	if err != nil {
		return err
	}
	type option struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		Shift string    `json:"shift"` // empty: day off
	}
	out := []option{}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		e, all, sp, err := s.swapDay(ctx, tx, q, day)
		if err != nil {
			return err
		}
		for _, c := range colleagues(sp, e, all, day) {
			o := option{ID: c.ID, Name: c.Name}
			if x, _ := sp.told(c.ID, day); x != nil {
				o.Shift = x.Name
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"people": out})
	return nil
}

type swapBody struct {
	Key    string    `json:"key"`
	Day    string    `json:"day"`
	With   uuid.UUID `json:"with"`
	Reason string    `json:"reason"`

	key   uuid.UUID
	today time.Time
	day   time.Time
}

func (b *swapBody) Validate(f validate.Fields) {
	b.key = checkKey(f, b.Key)
	b.day = f.Date("day", b.Day, time.UTC, b.today, b.today.AddDate(0, 0, ahead))
	if b.With == uuid.Nil {
		f.Add("with", "Choose who to swap with.")
	}
	f.Optional("reason", &b.Reason, 200)
}

func (s *Service) handleAskSwap(w http.ResponseWriter, r *http.Request) error {
	ctx, b, status := r.Context(), swapBody{today: dayOf(s.Now())}, http.StatusCreated
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var id uuid.UUID
	var e, with hospitalauth.Employee
	err := s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		var all people
		var sp *span
		var err error
		if e, all, sp, err = s.swapDay(ctx, tx, q, b.day); err != nil {
			return err
		}
		if old, err := q.SwapByKey(ctx, b.key); err == nil && old.FromUser == e.ID {
			status, id = http.StatusOK, old.ID
			return nil
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		var ok bool
		if with, ok = colleagues(sp, e, all, b.day).find(b.With); !ok {
			return httpx.Invalid(validate.Fields{"with": "Choose a colleague from the list."})
		}
		id, err = q.AddSwap(ctx, hrdb.AddSwapParams{Day: b.day, FromUser: e.ID, ToUser: with.ID, FromShift: sp.roster[dayKey{e.ID, b.day}].PubShiftID,
			ToShift: sp.roster[dayKey{with.ID, b.day}].PubShiftID, Reason: b.Reason, AskedAt: s.Now(), ClientKey: b.key})
		if uniqueOn(err, "one_open_swap") || uniqueOn(err, "client_key") {
			return errSwapTwice
		} else if err != nil {
			return fmt.Errorf("add swap: %w", err)
		}
		return s.record(ctx, tx, r, "shifts.swap_asked", "swap", id, map[string]string{"day": b.Day, "with": with.Code})
	})
	if err != nil {
		return err
	}
	if status == http.StatusCreated {
		s.tell(ctx, with, "swap_asked", map[string]string{"from": e.Name, "day": b.day.Format("2 Jan")})
	}
	httpx.Write(w, status, map[string]any{"id": id})
	return nil
}

// openSwap locks a swap still waiting in one of these states.
func openSwap(ctx context.Context, q *hrdb.Queries, id uuid.UUID, mine func(hrdb.ShiftSwap) bool, states ...string) (hrdb.ShiftSwap, error) {
	x, err := q.Swap(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !mine(x) {
		return x, errNotFound
	} else if err != nil {
		return x, fmt.Errorf("swap: %w", err)
	}
	if !slices.Contains(states, x.Status) {
		return x, errSwapClosed
	}
	return x, nil
}

type answerBody struct {
	Agree bool `json:"agree"`
}

func (*answerBody) Validate(validate.Fields) {}

func (s *Service) handleAnswerSwap(w http.ResponseWriter, r *http.Request) error {
	ctx, me, now := r.Context(), hospitalauth.From(r.Context()).User.ID, s.Now()
	var b answerBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		if _, err := openSwap(ctx, q, id, func(x hrdb.ShiftSwap) bool { return x.ToUser == me }, "asked"); err != nil {
			return err
		}
		set := hrdb.SetSwapParams{ID: id, Status: "agreed"}
		if !b.Agree {
			set = hrdb.SetSwapParams{ID: id, Status: "declined", DecidedBy: &me, DecidedAt: &now}
		}
		if err := q.SetSwap(ctx, set); err != nil {
			return fmt.Errorf("set swap: %w", err)
		}
		return s.record(ctx, tx, r, "shifts.swap_"+set.Status, "swap", id, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleCancelSwap(w http.ResponseWriter, r *http.Request) error {
	ctx, me, now := r.Context(), hospitalauth.From(r.Context()).User.ID, s.Now()
	id, err := idParam(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(_ pgx.Tx, q *hrdb.Queries) error {
		if _, err := openSwap(ctx, q, id, func(x hrdb.ShiftSwap) bool { return x.FromUser == me }, "asked", "agreed"); err != nil {
			return err
		}
		return q.SetSwap(ctx, hrdb.SetSwapParams{ID: id, Status: "cancelled", DecidedBy: &me, DecidedAt: &now})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func same(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// handleDecideSwap: an approved swap changes the published roster at once.
func (s *Service) handleDecideSwap(w http.ResponseWriter, r *http.Request) error {
	ctx, p, now := r.Context(), hospitalauth.From(r.Context()), s.Now()
	var b decideBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var pair people
	var day time.Time
	err = s.in(ctx, func(tx pgx.Tx, q *hrdb.Queries) error {
		x, err := openSwap(ctx, q, id, func(hrdb.ShiftSwap) bool { return true }, "agreed", "asked", "approved", "rejected", "declined", "cancelled")
		if err != nil {
			return err
		}
		day = x.Day
		for _, u := range []uuid.UUID{x.FromUser, x.ToUser} {
			e, err := reach(ctx, tx, u, "shift:manage")
			if errors.Is(err, errNoPerson) {
				return errNotFound
			} else if err != nil {
				return err
			}
			if err := notOwn(ctx, u); err != nil {
				return err
			}
			pair = append(pair, e)
		}
		if x.Status != "agreed" {
			return errSwapClosed
		}
		if b.Approve {
			if x.Day.Before(dayOf(now)) {
				return errSwapLate
			}
			rows, err := q.LockRoster(ctx, hrdb.LockRosterParams{People: pair.ids(), Day: x.Day})
			if err != nil {
				return fmt.Errorf("lock roster: %w", err)
			}
			is := func(user uuid.UUID, shift *uuid.UUID) bool {
				return slices.ContainsFunc(rows, func(c hrdb.Roster) bool {
					return c.UserID == user && same(c.PubShiftID, shift) && c.PubOff == (shift == nil)
				})
			}
			if !is(x.FromUser, x.FromShift) || !is(x.ToUser, x.ToShift) {
				return errSwapMoved
			}
			for _, c := range []hrdb.SetBothParams{{UserID: x.FromUser, Day: x.Day, ShiftID: x.ToShift, Off: x.ToShift == nil},
				{UserID: x.ToUser, Day: x.Day, ShiftID: x.FromShift, Off: x.FromShift == nil}} {
				if err := q.SetBoth(ctx, c); err != nil {
					return fmt.Errorf("swap days: %w", err)
				}
			}
		}
		if err := q.SetSwap(ctx, hrdb.SetSwapParams{ID: id, Status: b.status(), DecidedBy: &p.User.ID, DecidedAt: &now}); err != nil {
			return fmt.Errorf("set swap: %w", err)
		}
		return s.record(ctx, tx, r, "shifts.swap_"+b.status(), "swap", id, map[string]string{"day": iso(x.Day), "from": pair[0].Code, "to": pair[1].Code})
	})
	if err != nil {
		return err
	}
	for _, e := range pair {
		s.tell(ctx, e, "swap_decided", map[string]string{"day": day.Format("2 Jan"), "status": b.status()})
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
