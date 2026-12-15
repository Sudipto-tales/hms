package ipd

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBedDays(t *testing.T) {
	ward, icu := uuid.New(), uuid.New()
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, ist) }
	end := func(day, hour int) *time.Time { x := at(day, hour); return &x }
	date := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	type want struct {
		day  int
		ward uuid.UUID
	}
	for _, c := range []struct {
		name       string
		stays      []Stay
		upto       time.Time
		discharged bool
		want       []want
	}{
		{"still admitted: days before today", []Stay{{Ward: ward, From: at(10, 10)}}, date(13), false, []want{{10, ward}, {11, ward}, {12, ward}}},
		{"admitted today: nothing yet", []Stay{{Ward: ward, From: at(13, 9)}}, date(13), false, nil},
		{"late-night admission counts that day", []Stay{{Ward: ward, From: at(10, 23)}}, date(11), false, []want{{10, ward}}},
		{"same-day discharge is one day", []Stay{{Ward: ward, From: at(10, 9), To: end(10, 18)}}, date(10), true, []want{{10, ward}}},
		{"discharge day not charged", []Stay{{Ward: ward, From: at(10, 9), To: end(12, 11)}}, date(12), true, []want{{10, ward}, {11, ward}}},
		{"ward at midnight wins", []Stay{{Ward: ward, From: at(10, 9), To: end(11, 15)}, {Ward: icu, From: at(11, 15), To: end(13, 10)}}, date(13), true,
			[]want{{10, ward}, {11, icu}, {12, icu}}},
		{"in and out of ICU in a day", []Stay{{Ward: ward, From: at(10, 9), To: end(11, 2)}, {Ward: icu, From: at(11, 2), To: end(11, 20)}, {Ward: ward, From: at(11, 20)}},
			date(13), false, []want{{10, ward}, {11, ward}, {12, ward}}},
		{"midnight in UTC is not midnight in India", []Stay{{Ward: ward, From: time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)}}, date(12), false, []want{{11, ward}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := BedDays(c.stays, c.upto, c.discharged)
			if len(got) != len(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
			for i, w := range c.want {
				if !got[i].Day.Equal(date(w.day)) || got[i].Ward != w.ward {
					t.Fatalf("day %d: got %v, want %v", i, got[i], w)
				}
			}
		})
	}
	if BedDays(nil, date(13), true) != nil {
		t.Fatal("no stays, no days")
	}
	a := uuid.New()
	if again := dayRef(a, date(10)); dayRef(a, date(10)) != again || again == dayRef(a, date(11)) {
		t.Fatal("day refs must be stable and per day")
	}
}
