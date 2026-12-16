package hr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/hr/hrdb"
	"hms/internal/settings"
)

// What a day turned out to be. The empty status is a day with nothing to say: still ahead, before
// the rules started, or someone who doesn't mark attendance.
const (
	Present = "present"
	Late    = "late"
	Half    = "half"
	Absent  = "absent"
	OnLeave = "leave"
	Off     = "off"
	Holiday = "holiday"
	Waiting = "waiting" // today, not in yet
)

// Day is one person's day. Unpaid counts half days: 2 is a whole day without pay.
type Day struct {
	Status string
	Unpaid int
	NoOut  bool // came in, never checked out
}

type leaveDay struct {
	halves int
	paid   bool
	name   string
}

type dayIn struct {
	day, now time.Time
	shift    *hrdb.ShiftTemplate // published
	off      bool                // published day off
	holiday  bool
	exempt   bool
	leave    *leaveDay // approved
	rec      *hrdb.AttendanceRecord
}

// hours are when the person's work starts and ends that day.
func hours(r hrdb.AttendanceRule, shift *hrdb.ShiftTemplate, day time.Time) (from, to time.Time) {
	a, b := int(r.DayStarts), int(r.DayEnds)
	if shift != nil {
		a, b = int(shift.Starts), int(shift.Ends)
	}
	if b <= a {
		b += 24 * 60
	}
	return at(day, a), at(day, b)
}

// judge decides a day. HR's mark beats the times, approved leave beats an empty day, and a
// published shift beats the weekly off and the holiday list.
func judge(r hrdb.AttendanceRule, d dayIn) Day {
	starts, ends := hours(r, d.shift, d.day)
	out := Day{}
	worked := -1 // halves; -1: nothing recorded
	if d.rec != nil {
		switch {
		case d.rec.Mark != nil:
			out.Status = *d.rec.Mark
		case d.rec.CheckOut != nil && d.rec.CheckOut.Sub(*d.rec.CheckIn) < time.Duration(r.HalfDayMinutes)*time.Minute:
			out.Status = Half
		case d.rec.CheckIn.After(starts.Add(time.Duration(r.GraceMinutes) * time.Minute)):
			out.Status = Late
		default:
			out.Status = Present
		}
		out.NoOut = d.rec.CheckIn != nil && d.rec.CheckOut == nil && d.now.After(ends)
		worked = map[string]int{Absent: 0, Half: 1}[out.Status]
		if out.Status == Present || out.Status == Late {
			worked = 2
		}
	}
	if d.leave != nil {
		free := 0
		if !d.leave.paid {
			free = d.leave.halves
		}
		if d.leave.halves == 2 {
			return Day{Status: OnLeave, Unpaid: free}
		}
		if worked >= 1 { // half leave, half work
			return Day{Status: Half, Unpaid: free, NoOut: out.NoOut}
		}
		if worked == 0 || d.now.After(ends) {
			return Day{Status: OnLeave, Unpaid: free + 1}
		}
		return Day{Status: OnLeave, Unpaid: free}
	}
	expected := d.shift != nil || !d.off && !d.holiday && !slices.Contains(r.WeekOff, int16(d.day.Weekday())) //nolint:gosec // 0–6
	if worked >= 0 {
		// Coming in on a day off is never less than a paid day off.
		if expected {
			out.Unpaid = 2 - worked
		}
		return out
	}
	switch {
	case !expected && d.holiday && !d.off:
		return Day{Status: Holiday}
	case !expected:
		return Day{Status: Off}
	case d.exempt || d.day.Before(r.StartsOn) || d.day.After(dayOf(d.now)):
		return Day{}
	case !d.now.After(ends):
		return Day{Status: Waiting}
	}
	return Day{Status: Absent, Unpaid: 2}
}

// ---- loading ----

type dayKey struct {
	user uuid.UUID
	day  time.Time
}

// span is everything known about some people from one day to another.
type span struct {
	rules    hrdb.AttendanceRule
	now      time.Time
	shifts   map[uuid.UUID]hrdb.ShiftTemplate
	roster   map[dayKey]hrdb.Roster
	leave    map[dayKey]hrdb.LeaveDaysRow // pending ones too
	records  map[dayKey]hrdb.AttendanceRecord
	holidays map[uuid.UUID][]time.Time
}

func load(ctx context.Context, tx pgx.Tx, q *hrdb.Queries, rules hrdb.AttendanceRule, ids []uuid.UUID, from, to, now time.Time) (*span, error) {
	s := &span{rules: rules, now: now, shifts: map[uuid.UUID]hrdb.ShiftTemplate{}, roster: map[dayKey]hrdb.Roster{}, leave: map[dayKey]hrdb.LeaveDaysRow{},
		records: map[dayKey]hrdb.AttendanceRecord{}}
	shifts, err := q.Shifts(ctx)
	if err != nil {
		return nil, fmt.Errorf("shifts: %w", err)
	}
	for _, x := range shifts {
		s.shifts[x.ID] = x
	}
	roster, err := q.Roster(ctx, hrdb.RosterParams{People: ids, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("roster: %w", err)
	}
	for _, x := range roster {
		s.roster[dayKey{x.UserID, x.Day}] = x
	}
	leaves, err := q.LeaveDays(ctx, hrdb.LeaveDaysParams{People: ids, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("leave days: %w", err)
	}
	for _, x := range leaves {
		s.leave[dayKey{x.UserID, x.Day}] = x
	}
	records, err := q.Records(ctx, hrdb.RecordsParams{People: ids, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("records: %w", err)
	}
	for _, x := range records {
		s.records[dayKey{x.UserID, x.Day}] = x
	}
	s.holidays, err = settings.Holidays(ctx, tx, from, to)
	return s, err
}

// told is the shift staff were told about: nil with off false means nothing was published.
func (s *span) told(user uuid.UUID, day time.Time) (shift *hrdb.ShiftTemplate, off bool) {
	x, ok := s.roster[dayKey{user, day}]
	if !ok {
		return nil, false
	}
	if x.PubShiftID != nil {
		t := s.shifts[*x.PubShiftID]
		return &t, false
	}
	return nil, x.PubOff
}

func (s *span) holiday(branch *uuid.UUID, day time.Time) bool {
	return branch != nil && slices.ContainsFunc(s.holidays[*branch], day.Equal)
}

// works tells if the person is expected that day, leave aside.
func (s *span) works(e hospitalauth.Employee, day time.Time) bool {
	shift, off := s.told(e.ID, day)
	return shift != nil || !off && !s.holiday(e.BranchID, day) && !slices.Contains(s.rules.WeekOff, int16(day.Weekday())) //nolint:gosec // 0–6
}

func (s *span) day(e hospitalauth.Employee, day time.Time) Day {
	if e.Joined != nil && day.Before(*e.Joined) {
		return Day{}
	}
	in := dayIn{day: day, now: s.now, holiday: s.holiday(e.BranchID, day), exempt: slices.Contains(s.rules.ExemptJobs, e.JobType)}
	in.shift, in.off = s.told(e.ID, day)
	if l, ok := s.leave[dayKey{e.ID, day}]; ok && l.Status == "approved" {
		in.leave = &leaveDay{int(l.Halves), l.Paid, l.Name}
	}
	if r, ok := s.records[dayKey{e.ID, day}]; ok {
		in.rec = &r
	}
	return judge(s.rules, in)
}

// Unpaid counts a person's half days without pay, with how they came about.
type Unpaid struct {
	Halves int // all of them
	Absent int // halves nobody explained
}

// MonthOf gives each person's half days without pay in from..to, both included: days not yet over
// count as paid. tx is the caller's db.InTenant transaction. A hospital that never used attendance has none.
func MonthOf(ctx context.Context, tx pgx.Tx, staff []hospitalauth.Employee, from, to, now time.Time) (map[uuid.UUID]Unpaid, error) {
	out, q := map[uuid.UUID]Unpaid{}, hrdb.New(tx)
	rules, err := q.Rules(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	} else if err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	s, err := load(ctx, tx, q, rules, people(staff).ids(), from, to, now)
	if err != nil {
		return nil, err
	}
	for _, e := range staff {
		var u Unpaid
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			x := s.day(e, d)
			u.Halves += x.Unpaid
			if x.Status == Absent {
				u.Absent += x.Unpaid
			}
		}
		out[e.ID] = u
	}
	return out, nil
}
