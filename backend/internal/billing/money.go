package billing

import (
	"fmt"
	"time"
)

// LineIn is one charge as it will be billed.
type LineIn struct {
	Qty      int64
	Rate     int64 // paise
	Discount int64 // paise, off this line before tax
	Exempt   bool
	TaxBP    int64 // basis points: 500 is 5%
}

// LineOut is a line's worked money.
type LineOut struct {
	Amount int64 // qty × rate − discount
	Tax    int64
}

// Totals is a bill's money. Tax is on each line, rounded half up to the paisa; the total rounds
// to the rupee when the hospital asks for it, with the difference shown as "Round off".
type Totals struct {
	Lines    []LineOut
	Subtotal int64 // qty × rate, before discounts
	Discount int64
	Tax      int64
	Round    int64
	Total    int64
	Title    string // tax_invoice, bill_of_supply or both
}

func halfUp(n, d int64) int64 { return (n + d/2) / d }

func Compute(lines []LineIn, toRupee bool) Totals {
	t := Totals{Lines: make([]LineOut, len(lines))}
	var taxed, free bool
	for i, l := range lines {
		gross := l.Qty * l.Rate
		amt := gross - l.Discount
		var tax int64
		if !l.Exempt && l.TaxBP > 0 {
			tax = halfUp(amt*l.TaxBP, 10000)
		}
		if l.Exempt {
			free = true
		} else {
			taxed = true
		}
		t.Lines[i] = LineOut{amt, tax}
		t.Subtotal += gross
		t.Discount += l.Discount
		t.Tax += tax
	}
	raw := t.Subtotal - t.Discount + t.Tax
	t.Total = raw
	if toRupee {
		t.Total = halfUp(raw, 100) * 100
	}
	t.Round = t.Total - raw
	switch {
	case taxed && free:
		t.Title = "both"
	case taxed:
		t.Title = "tax_invoice"
	default:
		t.Title = "bill_of_supply"
	}
	return t
}

// Split gives CGST and SGST halves of an intra-state tax; the odd paisa goes to SGST.
func Split(tax int64) (cgst, sgst int64) { return tax / 2, tax - tax/2 }

// FY is the financial year a day falls in, named by the year it starts: April 2026 to March 2027 is 2026.
func FY(day time.Time, startMonth int) int {
	if int(day.Month()) >= startMonth {
		return day.Year()
	}
	return day.Year() - 1
}

// FYLabel is how a number shows the year: 2026 with April start is "2627"; a calendar year is "2026".
func FYLabel(fy, startMonth int) string {
	if startMonth == 1 {
		return fmt.Sprint(fy)
	}
	return fmt.Sprintf("%02d%02d", fy%100, (fy+1)%100)
}
