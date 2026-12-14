// Package doctors holds doctors' clinical details, weekly sessions, leave and one-day exceptions,
// and works out the slots appointments book against (step 14).
package doctors

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Session is a stretch of a working day; Starts and Ends are minutes after midnight in the branch's time.
// Weekday 0 is Monday. Max nil means as many slots as fit.
type Session struct {
	Branch       uuid.UUID
	Weekday      int
	Starts, Ends int
	Slot         int
	Max          *int
}

// Exception replaces one date's weekly sessions at one branch: Off, or the hours it carries.
type Exception struct {
	Branch uuid.UUID
	Day    time.Time
	Off    bool
	Hours  Session
}

// Leave is whole days, both included, at every branch.
type Leave struct{ From, To time.Time }

type Rules struct {
	Sessions   []Session
	Exceptions []Exception
	Leaves     []Leave
	Holidays   map[uuid.UUID][]time.Time // closed days per branch
}

type Slot struct {
	Branch     uuid.UUID
	Start, End time.Time
}

func dayKey(t time.Time) string { return t.Format(time.DateOnly) }

// Weekday counts from Monday = 0.
func Weekday(day time.Time) int { return (int(day.Weekday()) + 6) % 7 }

func sameDay(a, b time.Time) bool { return dayKey(a) == dayKey(b) }

// OnLeave says whether day falls in any leave.
func (r Rules) OnLeave(day time.Time) bool {
	k := dayKey(day)
	return slices.ContainsFunc(r.Leaves, func(l Leave) bool { return dayKey(l.From) <= k && k <= dayKey(l.To) })
}

func (r Rules) holiday(branch uuid.UUID, day time.Time) bool {
	return slices.ContainsFunc(r.Holidays[branch], func(h time.Time) bool { return sameDay(h, day) })
}

// Planned is the day's sessions after exceptions, before leave and holidays: what the doctor would work.
func (r Rules) Planned(day time.Time) []Session {
	var out []Session
	replaced := map[uuid.UUID]bool{}
	for _, x := range r.Exceptions {
		if !sameDay(x.Day, day) {
			continue
		}
		replaced[x.Branch] = true
		if !x.Off {
			s := x.Hours
			s.Branch, s.Weekday = x.Branch, Weekday(day)
			out = append(out, s)
		}
	}
	wd := Weekday(day)
	for _, s := range r.Sessions {
		if s.Weekday == wd && !replaced[s.Branch] {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b Session) int { return a.Starts - b.Starts })
	return out
}

// Open is the day's sessions that take bookings: none on leave, none at a branch on its holiday.
func (r Rules) Open(day time.Time) []Session {
	if r.OnLeave(day) {
		return nil
	}
	return slices.DeleteFunc(r.Planned(day), func(s Session) bool { return r.holiday(s.Branch, day) })
}

// Compute lists the day's slots at every branch, in time order. Slots that started before now are
// left out. day is a date; loc is the hospital's time zone.
func Compute(r Rules, day time.Time, loc *time.Location, now time.Time) []Slot {
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	var out []Slot
	for _, s := range r.Open(day) {
		if s.Slot <= 0 {
			continue
		}
		n := (s.Ends - s.Starts) / s.Slot
		if s.Max != nil && *s.Max < n {
			n = *s.Max
		}
		for i := range n {
			start := midnight.Add(time.Duration(s.Starts+i*s.Slot) * time.Minute)
			if start.Before(now) {
				continue
			}
			out = append(out, Slot{s.Branch, start, start.Add(time.Duration(s.Slot) * time.Minute)})
		}
	}
	slices.SortFunc(out, func(a, b Slot) int { return a.Start.Compare(b.Start) })
	return out
}

// Clash is two sessions of one doctor that overlap.
type Clash struct{ A, B Session }

func (c Clash) Error() string {
	return fmt.Sprintf("sessions %s and %s overlap", Clock(c.A.Starts)+"–"+Clock(c.A.Ends), Clock(c.B.Starts)+"–"+Clock(c.B.Ends))
}

// Overlap finds the first pair of sessions on the same weekday that overlap, at any branch. Touching
// (one ends at 13:00, the next starts at 13:00) is fine.
func Overlap(sessions []Session) *Clash {
	s := slices.Clone(sessions)
	slices.SortFunc(s, func(a, b Session) int {
		if a.Weekday != b.Weekday {
			return a.Weekday - b.Weekday
		}
		return a.Starts - b.Starts
	})
	for i := 1; i < len(s); i++ {
		if s[i].Weekday == s[i-1].Weekday && s[i].Starts < s[i-1].Ends {
			return &Clash{s[i-1], s[i]}
		}
	}
	return nil
}

// Clock writes minutes after midnight as 09:05.
func Clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// ParseClock reads 09:05; ok is false for anything else, 24:00 included.
func ParseClock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}
