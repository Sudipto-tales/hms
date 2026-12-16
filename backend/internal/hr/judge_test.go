package hr

import (
	"testing"
	"time"

	"hms/internal/hospitalauth"
	"hms/internal/hr/hrdb"
)

var standard = hrdb.AttendanceRule{GraceMinutes: 15, HalfDayMinutes: 270, DayStarts: 540, DayEnds: 1020, WeekOff: []int16{0}, StartsOn: date(2026, 6, 1)}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func rec(day time.Time, in, out string, mark string) *hrdb.AttendanceRecord {
	r := &hrdb.AttendanceRecord{}
	read := func(s string) *time.Time {
		t, _ := time.Parse("15:04", s)
		v := at(day, t.Hour()*60+t.Minute())
		return &v
	}
	if in != "" {
		r.CheckIn = read(in)
	}
	if out != "" {
		if r.CheckOut = read(out); r.CheckIn != nil && r.CheckOut.Before(*r.CheckIn) {
			v := r.CheckOut.Add(24 * time.Hour)
			r.CheckOut = &v
		}
	}
	if mark != "" {
		r.Mark = &mark
	}
	return r
}

func TestJudge(t *testing.T) {
	mon, sun := date(2026, 6, 15), date(2026, 6, 14)
	later := at(date(2026, 6, 20), 0)
	night := &hrdb.ShiftTemplate{Starts: 1380, Ends: 420}
	paid, unpaid := &leaveDay{2, true, "Casual"}, &leaveDay{2, false, "Unpaid"}
	halfPaid, halfUnpaid := &leaveDay{1, true, "Casual"}, &leaveDay{1, false, "Unpaid"}
	for name, c := range map[string]struct {
		in   dayIn
		want Day
	}{
		"on time":                      {dayIn{day: mon, rec: rec(mon, "09:15", "17:00", "")}, Day{Status: Present}},
		"one minute over the grace":    {dayIn{day: mon, rec: rec(mon, "09:16", "17:00", "")}, Day{Status: Late}},
		"4 h 29 is half":               {dayIn{day: mon, rec: rec(mon, "09:00", "13:29", "")}, Day{Status: Half, Unpaid: 1}},
		"4 h 30 is whole":              {dayIn{day: mon, rec: rec(mon, "09:00", "13:30", "")}, Day{Status: Present}},
		"forgot to check out":          {dayIn{day: mon, rec: rec(mon, "09:00", "", "")}, Day{Status: Present, NoOut: true}},
		"HR says absent":               {dayIn{day: mon, rec: rec(mon, "09:00", "17:00", Absent)}, Day{Status: Absent, Unpaid: 2}},
		"HR says present, no times":    {dayIn{day: mon, rec: rec(mon, "", "", Present)}, Day{Status: Present}},
		"nothing recorded":             {dayIn{day: mon}, Day{Status: Absent, Unpaid: 2}},
		"doesn't mark attendance":      {dayIn{day: mon, exempt: true}, Day{}},
		"before the rules":             {dayIn{day: date(2026, 5, 29)}, Day{}},
		"Sunday":                       {dayIn{day: sun}, Day{Status: Off}},
		"Sunday, came anyway, briefly": {dayIn{day: sun, rec: rec(sun, "10:00", "12:00", "")}, Day{Status: Half}},
		"Sunday on the roster":         {dayIn{day: sun, shift: night}, Day{Status: Absent, Unpaid: 2}},
		"night shift over midnight":    {dayIn{day: mon, shift: night, rec: rec(mon, "23:05", "07:00", "")}, Day{Status: Present}},
		"rostered off on a weekday":    {dayIn{day: mon, off: true}, Day{Status: Off}},
		"holiday":                      {dayIn{day: mon, holiday: true}, Day{Status: Holiday}},
		"holiday on the roster":        {dayIn{day: mon, holiday: true, shift: night}, Day{Status: Absent, Unpaid: 2}},
		"paid leave":                   {dayIn{day: mon, leave: paid}, Day{Status: OnLeave}},
		"unpaid leave":                 {dayIn{day: mon, leave: unpaid}, Day{Status: OnLeave, Unpaid: 2}},
		"half leave, half work":        {dayIn{day: mon, leave: halfPaid, rec: rec(mon, "13:00", "17:00", "")}, Day{Status: Half}},
		"unpaid half, half work":       {dayIn{day: mon, leave: halfUnpaid, rec: rec(mon, "13:00", "17:00", "")}, Day{Status: Half, Unpaid: 1}},
		"half leave, never came":       {dayIn{day: mon, leave: halfPaid}, Day{Status: OnLeave, Unpaid: 1}},
		"today, not in yet":            {dayIn{day: mon, now: at(mon, 600)}, Day{Status: Waiting}},
		"today, the day is over":       {dayIn{day: mon, now: at(mon, 1021)}, Day{Status: Absent, Unpaid: 2}},
		"tomorrow":                     {dayIn{day: mon, now: at(sun, 600)}, Day{}},
		"unpaid leave still ahead":     {dayIn{day: mon, now: at(sun, 600), leave: unpaid}, Day{Status: OnLeave, Unpaid: 2}},
	} {
		if c.in.now.IsZero() {
			c.in.now = later
		}
		if got := judge(standard, c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

func TestGrant(t *testing.T) {
	n := int16(24)
	casual := hrdb.LeaveType{YearlyHalves: &n}
	joined := func(y int, m time.Month) hospitalauth.Employee {
		d := date(y, m, 10)
		return hospitalauth.Employee{Joined: &d}
	}
	for _, c := range []struct {
		e    hospitalauth.Employee
		want int
	}{{hospitalauth.Employee{}, 24}, {joined(2025, 12), 24}, {joined(2026, 1), 24}, {joined(2026, 7), 12}, {joined(2026, 12), 2}, {joined(2027, 1), 0}} {
		if got := grant(casual, c.e, 2026); got != c.want {
			t.Errorf("joined %v: %d, want %d", c.e.Joined, got, c.want)
		}
	}
	if mondayOf(date(2026, 6, 14)) != date(2026, 6, 8) || mondayOf(date(2026, 6, 15)) != date(2026, 6, 15) {
		t.Error("the week starts on Monday")
	}
}
