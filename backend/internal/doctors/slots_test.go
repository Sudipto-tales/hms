package doctors

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	ist      = time.FixedZone("IST", 5*3600+1800)
	a, b     = uuid.New(), uuid.New()
	wed      = date("2027-01-06") // a Wednesday
	thu      = date("2027-01-07")
	longAgo  = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	ptr      = func(n int) *int { return &n }
	weekdays = func(branch uuid.UUID, from, to string, slot int) (out []Session) {
		f, _ := ParseClock(from)
		t, _ := ParseClock(to)
		for d := range 5 {
			out = append(out, Session{Branch: branch, Weekday: d, Starts: f, Ends: t, Slot: slot})
		}
		return out
	}
)

func date(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }

func TestCompute(t *testing.T) {
	arjun := weekdays(a, "10:00", "14:00", 15)
	twoPlaces := append(weekdays(a, "09:00", "13:00", 15), weekdays(b, "15:00", "17:00", 20)...)
	cases := []struct {
		name  string
		rules Rules
		day   time.Time
		now   time.Time
		want  map[uuid.UUID]int // slots per branch
		first string            // first slot, IST clock
	}{
		{"weekday, 15-min slots", Rules{Sessions: arjun}, wed, longAgo, map[uuid.UUID]int{a: 16}, "10:00"},
		{"weekend off", Rules{Sessions: arjun}, date("2027-01-09"), longAgo, map[uuid.UUID]int{}, ""},
		{"leave on the day", Rules{Sessions: arjun, Leaves: []Leave{{wed, wed}}}, wed, longAgo, map[uuid.UUID]int{}, ""},
		{"leave the day before only", Rules{Sessions: arjun, Leaves: []Leave{{date("2027-01-05"), date("2027-01-05")}}}, wed, longAgo, map[uuid.UUID]int{a: 16}, "10:00"},
		{"last day of a leave range", Rules{Sessions: arjun, Leaves: []Leave{{date("2027-01-01"), wed}}}, wed, longAgo, map[uuid.UUID]int{}, ""},
		{"day after a leave range", Rules{Sessions: arjun, Leaves: []Leave{{date("2027-01-01"), wed}}}, thu, longAgo, map[uuid.UUID]int{a: 16}, "10:00"},
		{"holiday at the branch", Rules{Sessions: arjun, Holidays: map[uuid.UUID][]time.Time{a: {wed}}}, wed, longAgo, map[uuid.UUID]int{}, ""},
		{"holiday at the other branch only", Rules{Sessions: twoPlaces, Holidays: map[uuid.UUID][]time.Time{b: {wed}}}, wed, longAgo, map[uuid.UUID]int{a: 16}, "09:00"},
		{"two branches, no overlap", Rules{Sessions: twoPlaces}, wed, longAgo, map[uuid.UUID]int{a: 16, b: 6}, "09:00"},
		{"exception: off at one branch", Rules{Sessions: twoPlaces, Exceptions: []Exception{{Branch: a, Day: wed, Off: true}}}, wed, longAgo, map[uuid.UUID]int{b: 6}, "15:00"},
		{"exception: new hours replace the day", Rules{Sessions: arjun, Exceptions: []Exception{{Branch: a, Day: wed, Hours: Session{Starts: 16 * 60, Ends: 17 * 60, Slot: 30}}}}, wed, longAgo, map[uuid.UUID]int{a: 2}, "16:00"},
		{"exception on another day changes nothing", Rules{Sessions: arjun, Exceptions: []Exception{{Branch: a, Day: thu, Off: true}}}, wed, longAgo, map[uuid.UUID]int{a: 16}, "10:00"},
		{"exception hours on a day off", Rules{Sessions: arjun, Exceptions: []Exception{{Branch: b, Day: date("2027-01-09"), Hours: Session{Starts: 600, Ends: 660, Slot: 20}}}}, date("2027-01-09"), longAgo, map[uuid.UUID]int{b: 3}, "10:00"},
		{"leave beats exception hours", Rules{Sessions: arjun, Leaves: []Leave{{wed, wed}}, Exceptions: []Exception{{Branch: a, Day: wed, Hours: Session{Starts: 600, Ends: 660, Slot: 20}}}}, wed, longAgo, map[uuid.UUID]int{}, ""},
		{"holiday beats exception hours", Rules{Sessions: arjun, Holidays: map[uuid.UUID][]time.Time{a: {wed}}, Exceptions: []Exception{{Branch: a, Day: wed, Hours: Session{Starts: 600, Ends: 660, Slot: 20}}}}, wed, longAgo, map[uuid.UUID]int{}, ""},
		{"max patients caps the slots", Rules{Sessions: []Session{{Branch: a, Weekday: 2, Starts: 600, Ends: 840, Slot: 15, Max: ptr(5)}}}, wed, longAgo, map[uuid.UUID]int{a: 5}, "10:00"},
		{"max above what fits", Rules{Sessions: []Session{{Branch: a, Weekday: 2, Starts: 600, Ends: 660, Slot: 15, Max: ptr(50)}}}, wed, longAgo, map[uuid.UUID]int{a: 4}, "10:00"},
		{"a slot that doesn't fit is dropped", Rules{Sessions: []Session{{Branch: a, Weekday: 2, Starts: 600, Ends: 650, Slot: 15}}}, wed, longAgo, map[uuid.UUID]int{a: 3}, "10:00"},
		{"morning and evening sessions", Rules{Sessions: []Session{{Branch: a, Weekday: 2, Starts: 600, Ends: 660, Slot: 30}, {Branch: a, Weekday: 2, Starts: 1080, Ends: 1140, Slot: 30}}}, wed, longAgo, map[uuid.UUID]int{a: 4}, "10:00"},
		{"today: started slots are gone", Rules{Sessions: arjun}, wed, time.Date(2027, 1, 6, 11, 10, 0, 0, ist), map[uuid.UUID]int{a: 11}, "11:15"},
		{"today: a slot starting now stays", Rules{Sessions: arjun}, wed, time.Date(2027, 1, 6, 11, 15, 0, 0, ist), map[uuid.UUID]int{a: 11}, "11:15"},
		{"today after hours", Rules{Sessions: arjun}, wed, time.Date(2027, 1, 6, 14, 0, 0, 0, ist), map[uuid.UUID]int{}, ""},
		{"now given in UTC", Rules{Sessions: arjun}, wed, time.Date(2027, 1, 6, 5, 40, 0, 0, time.UTC), map[uuid.UUID]int{a: 11}, "11:15"},
		{"no sessions", Rules{}, wed, longAgo, map[uuid.UUID]int{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Compute(c.rules, c.day, ist, c.now)
			per := map[uuid.UUID]int{}
			for i, s := range got {
				per[s.Branch]++
				if i > 0 && s.Start.Before(got[i-1].Start) {
					t.Fatal("not in time order")
				}
				if s.End.Sub(s.Start) <= 0 || !sameDay(s.Start.In(ist), c.day) {
					t.Fatalf("bad slot %v", s)
				}
			}
			if len(per) != len(c.want) {
				t.Fatalf("branches %v, want %v", per, c.want)
			}
			for br, n := range c.want {
				if per[br] != n {
					t.Fatalf("branch slots %v, want %v", per, c.want)
				}
			}
			if first := ""; len(got) > 0 {
				first = got[0].Start.In(ist).Format("15:04")
				if first != c.first {
					t.Fatalf("first %s, want %s", first, c.first)
				}
			} else if c.first != "" {
				t.Fatal("no slots")
			}
		})
	}
}

func TestSlotsAtTwoBranchesNeverOverlap(t *testing.T) {
	r := Rules{Sessions: append(weekdays(a, "09:00", "13:00", 15), weekdays(b, "13:00", "17:00", 20)...)}
	got := Compute(r, wed, ist, longAgo)
	for i := 1; i < len(got); i++ {
		if got[i].Start.Before(got[i-1].End) {
			t.Fatalf("%v overlaps %v", got[i-1], got[i])
		}
	}
}

func TestOverlap(t *testing.T) {
	s := func(br uuid.UUID, wd int, from, to string) Session {
		f, _ := ParseClock(from)
		e, _ := ParseClock(to)
		return Session{Branch: br, Weekday: wd, Starts: f, Ends: e, Slot: 15}
	}
	cases := []struct {
		name  string
		in    []Session
		clash bool
	}{
		{"none", nil, false},
		{"touching", []Session{s(a, 0, "09:00", "13:00"), s(b, 0, "13:00", "15:00")}, false},
		{"same branch overlap", []Session{s(a, 0, "09:00", "13:00"), s(a, 0, "12:00", "15:00")}, true},
		{"other branch overlap", []Session{s(a, 1, "09:00", "13:00"), s(b, 1, "12:59", "15:00")}, true},
		{"inside another", []Session{s(a, 2, "09:00", "18:00"), s(b, 2, "10:00", "11:00")}, true},
		{"same hours, other days", []Session{s(a, 0, "09:00", "13:00"), s(b, 1, "09:00", "13:00")}, false},
		{"unsorted input", []Session{s(b, 3, "12:00", "15:00"), s(a, 4, "09:00", "10:00"), s(a, 3, "09:00", "12:30")}, true},
	}
	for _, c := range cases {
		if got := Overlap(c.in); (got != nil) != c.clash {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]int{"00:00": 0, "09:05": 545, "23:59": 1439} {
		if got, ok := ParseClock(in); !ok || got != want || Clock(got) != in {
			t.Errorf("%s → %d %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "9:05", "24:00", "12:60", "12:00:00", "ab:cd", " 09:00"} {
		if _, ok := ParseClock(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestWeekday(t *testing.T) {
	if Weekday(date("2027-01-04")) != 0 || Weekday(wed) != 2 || Weekday(date("2027-01-10")) != 6 {
		t.Fatal("Monday must be 0")
	}
}
