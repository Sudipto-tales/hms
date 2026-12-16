package payroll

import "time"

// Band is one step of a slab table: it reaches up to UpTo (0: no end). Rate is in basis points.
type Band struct {
	UpTo int64 `json:"upTo"`
	Rate int64 `json:"rate"`
}

// Step is one step of a fixed-amount table (professional tax).
type Step struct {
	UpTo   int64 `json:"upTo"`
	Amount int64 `json:"amount"`
}

// Rates are the statutory settings. All money is in paise, all rates in basis points.
type Rates struct {
	PFOn         bool   `json:"pfOn"`
	PFEmployee   int64  `json:"pfEmployee"`
	PFEmployer   int64  `json:"pfEmployer"`
	PFCap        int64  `json:"pfCap"` // PF is on basic up to this
	ESIOn        bool   `json:"esiOn"`
	ESIEmployee  int64  `json:"esiEmployee"`
	ESIEmployer  int64  `json:"esiEmployer"`
	ESICap       int64  `json:"esiCap"` // covered while the full monthly gross is at most this
	PTOn         bool   `json:"ptOn"`
	PT           []Step `json:"pt"`
	TDSOn        bool   `json:"tdsOn"`
	TDS          []Band `json:"tds"`
	StdDeduction int64  `json:"stdDeduction"`
	RebateUpTo   int64  `json:"rebateUpTo"` // no tax while taxable income is at most this
	Surcharge    []Band `json:"surcharge"`
	Cess         int64  `json:"cess"`
}

// Pay is what one month is worked out from. LopHalves: unpaid half days.
type Pay struct {
	Basic, HRA, Special int64
	LopHalves           int
	PF, ESI             bool
	// Earlier months of this financial year, from published payslips.
	PaidGross, PaidTDS int64
	// Months of pay left in the financial year, this one too; 0: to March. Fewer for someone who leaves.
	Months int64
}

// Slip is one month's result. Gross is before loss of pay; Net is what reaches the bank.
type Slip struct {
	Gross, LOP, Earned              int64
	PF, ESI, PT, TDS, Net           int64
	EmployerPF, EmployerESI, Annual int64
}

const rupee = 100

func nearest(paise int64) int64 { return (paise + rupee/2) / rupee * rupee }
func up(paise int64) int64      { return (paise + rupee - 1) / rupee * rupee }

// of takes basis points of an amount, keeping a fraction of a paisa from being lost before rounding.
func of(amount, bp int64, round func(int64) int64) int64 {
	whole := amount * bp
	out := whole / 10000
	if whole%10000 > 0 {
		out++
	}
	if round != nil {
		return round(out)
	}
	return out
}

func slabTax(income int64, bands []Band) int64 {
	var tax, from int64
	for _, b := range bands {
		top := income
		if b.UpTo > 0 && b.UpTo < income {
			top = b.UpTo
		}
		if top > from {
			tax += (top - from) * b.Rate / 10000
		}
		if b.UpTo == 0 || b.UpTo >= income {
			break
		}
		from = b.UpTo
	}
	return tax
}

// AnnualTax is a year's income tax on salary: slabs, rebate and surcharge with their marginal relief, cess.
func AnnualTax(gross int64, r Rates) int64 {
	income := max(gross-r.StdDeduction, 0)
	if income <= r.RebateUpTo {
		return 0
	}
	// Just over a limit, the extra tax is never more than the extra income.
	tax := min(slabTax(income, r.TDS), income-r.RebateUpTo)
	var limit, rate, below int64
	for _, b := range r.Surcharge {
		if b.UpTo > 0 && income > b.UpTo {
			limit = b.UpTo
			continue
		}
		rate = b.Rate
		break
	}
	if rate > 0 {
		for _, b := range r.Surcharge {
			if b.UpTo == limit {
				below = b.Rate
			}
		}
		atLimit := slabTax(limit, r.TDS)
		atLimit += atLimit * below / 10000
		tax = min(tax+tax*rate/10000, atLimit+income-limit)
	}
	return nearest(tax + tax*r.Cess/10000)
}

// MonthsLeft counts this month and those after it in the financial year (April to March).
func MonthsLeft(m time.Month) int64 { return int64((15-int(m))%12) + 1 }

// Calculate works out one month. days: how many days the month has.
func Calculate(p Pay, r Rates, month time.Month, days int) Slip {
	var s Slip
	s.Gross = p.Basic + p.HRA + p.Special
	all := int64(days) * 2
	worked := max(all-int64(p.LopHalves), 0)
	part := func(full int64) int64 { return nearest(full * worked / all) }
	basic := part(p.Basic)
	s.Earned = basic + part(p.HRA) + part(p.Special)
	s.LOP = s.Gross - s.Earned
	left := s.Earned
	take := func(n int64) int64 { n = min(n, left); left -= n; return n }
	if r.PFOn && p.PF {
		wage := min(basic, r.PFCap)
		s.PF = take(of(wage, r.PFEmployee, nearest))
		s.EmployerPF = of(wage, r.PFEmployer, nearest)
	}
	if r.ESIOn && p.ESI && s.Gross <= r.ESICap {
		s.ESI = take(of(s.Earned, r.ESIEmployee, up))
		s.EmployerESI = of(s.Earned, r.ESIEmployer, up)
	}
	if r.PTOn && s.Earned > 0 {
		for _, b := range r.PT {
			if b.UpTo == 0 || s.Earned <= b.UpTo {
				s.PT = take(b.Amount)
				break
			}
		}
	}
	if r.TDSOn {
		n := MonthsLeft(month)
		if p.Months > 0 {
			n = min(n, p.Months)
		}
		s.Annual = p.PaidGross + s.Earned + s.Gross*(n-1)
		s.TDS = take(nearest(max(AnnualTax(s.Annual, r)-p.PaidTDS, 0) / n))
	}
	s.Net = left
	return s
}

const lakh = 100000 * rupee

// Defaults: PF, ESI, West Bengal professional tax and the new income-tax regime.
// An accountant must confirm them before the first real run.
func Defaults() Rates {
	return Rates{
		PFOn: true, PFEmployee: 1200, PFEmployer: 1200, PFCap: 15000 * rupee,
		ESIOn: true, ESIEmployee: 75, ESIEmployer: 325, ESICap: 21000 * rupee,
		PTOn: true, PT: []Step{{10000 * rupee, 0}, {15000 * rupee, 110 * rupee}, {25000 * rupee, 130 * rupee}, {40000 * rupee, 150 * rupee}, {0, 200 * rupee}},
		TDSOn: true, TDS: []Band{{4 * lakh, 0}, {8 * lakh, 500}, {12 * lakh, 1000}, {16 * lakh, 1500}, {20 * lakh, 2000}, {24 * lakh, 2500}, {0, 3000}},
		StdDeduction: 75000 * rupee, RebateUpTo: 12 * lakh, Cess: 400,
		Surcharge: []Band{{50 * lakh, 0}, {100 * lakh, 1000}, {200 * lakh, 1500}, {0, 2500}},
	}
}
