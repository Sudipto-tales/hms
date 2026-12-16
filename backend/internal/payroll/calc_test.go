package payroll

import (
	"encoding/csv"
	"os"
	"strconv"
	"testing"
	"time"
)

// sample.csv is worked out by a separate script from the rules, for an accountant to review.
func TestSampleSheet(t *testing.T) {
	f, err := os.Open("sample.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 11 {
		t.Fatal(len(rows), err)
	}
	for _, r := range rows[1:] {
		n := func(i int) int64 {
			v, err := strconv.ParseFloat(r[i], 64)
			if err != nil {
				t.Fatal(r[0], err)
			}
			return int64(v * 100)
		}
		whole := func(i int) int { return int(n(i) / 100) }
		got := Calculate(Pay{Basic: n(1), HRA: n(2), Special: n(3), LopHalves: int(n(4) / 50), PF: n(7) > 0, ESI: n(8) > 0, PaidGross: n(9), PaidTDS: n(10)},
			Defaults(), time.Month(whole(5)), whole(6))
		want := Slip{Gross: n(11), LOP: n(12), Earned: n(11) - n(12), PF: n(13), ESI: n(14), PT: n(15), TDS: n(16), Net: n(17), EmployerPF: n(18), EmployerESI: n(19), Annual: n(20)}
		if got != want {
			t.Errorf("%s\n got %+v\nwant %+v", r[0], got, want)
		}
	}
}

func TestAnnualTaxEdges(t *testing.T) {
	r := Defaults()
	for _, c := range []struct{ gross, want int64 }{
		{0, 0}, {1275000, 0},
		{1275010, 10},       // 10 over the rebate limit: 10 tax, plus cess, to the nearest rupee
		{1675000, 124800},   // 16 lakh taxable: 1,20,000 + 4%
		{2475000, 312000},   // 24 lakh: 3,00,000 + 4%
		{5075000, 1123200},  // 50 lakh: 10,80,000 + 4%, no surcharge yet
		{5076000, 1124240},  // 1,000 over: surcharge held to the extra income
		{10075000, 2951520}, // 1 crore: 25,80,000 + 10% + 4%
	} {
		if got := AnnualTax(c.gross*100, r); got != c.want*100 {
			t.Errorf("%d: got %d want %d", c.gross, got/100, c.want)
		}
	}
}

func TestMonthEdges(t *testing.T) {
	for m, want := range map[time.Month]int64{time.April: 12, time.December: 4, time.January: 3, time.March: 1} {
		if got := MonthsLeft(m); got != want {
			t.Errorf("%s: %d", m, got)
		}
	}
	r := Defaults()
	none := Calculate(Pay{Basic: 1000000, LopHalves: 99, PF: true, ESI: true}, r, time.April, 30)
	if none.Net != 0 || none.PF != 0 || none.ESI != 0 || none.PT != 0 || none.LOP != none.Gross {
		t.Errorf("unpaid month: %+v", none)
	}
	if s := Calculate(Pay{Basic: 20000000, PaidGross: 220000000}, r, time.March, 31); s.TDS > s.Earned || s.Net < 0 {
		t.Errorf("late tax: %+v", s)
	}
	// Someone's last month settles the year's tax at once, instead of spreading it to March.
	stay, leave := Pay{Basic: 20000000, PaidGross: 60000000}, Pay{Basic: 20000000, PaidGross: 60000000, Months: 1}
	if a, b := Calculate(stay, r, time.July, 31), Calculate(leave, r, time.July, 31); b.Annual != 80000000 || b.TDS != 0 || a.TDS == 0 {
		t.Errorf("leaver: %+v %+v", a, b)
	}
	r.PFOn, r.ESIOn, r.PTOn, r.TDSOn = false, false, false, false
	if s := Calculate(Pay{Basic: 1500000, PF: true, ESI: true}, r, time.May, 31); s.Net != 1500000 {
		t.Errorf("all off: %+v", s)
	}
}
