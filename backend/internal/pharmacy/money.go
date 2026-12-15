package pharmacy

// LineIn is one line of a sale: MRP includes GST, as printed on the pack.
type LineIn struct {
	Qty        int64 // base units
	MrpE4      int64 // per base unit, 1/100 paise
	DiscountBP int64 // off the MRP
	GSTBp      int64
}

type LineOut struct {
	Gross, Discount, Amount, Taxable, Tax int64 // paise; Amount = Gross − Discount = Taxable + Tax
}

type Totals struct {
	Lines                                []LineOut
	Gross, Discount, Taxable, Tax, Round int64
	Total                                int64
}

func halfUp(n, d int64) int64 { return (n + d/2) / d }

// Line works out one line. GST is taken out of the discounted MRP, so the customer pays the
// printed price less the discount, never more.
func Line(l LineIn) LineOut {
	gross := halfUp(l.Qty*l.MrpE4, 100)
	disc := halfUp(gross*l.DiscountBP, 10000)
	amt := gross - disc
	taxable := halfUp(amt*10000, 10000+l.GSTBp)
	return LineOut{gross, disc, amt, taxable, amt - taxable}
}

// Compute totals a sale; with toRupee (the hospital's billing setting) the total rounds to the
// rupee, the difference shown as round-off.
func Compute(lines []LineIn, toRupee bool) Totals {
	t := Totals{Lines: make([]LineOut, len(lines))}
	for i, l := range lines {
		o := Line(l)
		t.Lines[i] = o
		t.Gross += o.Gross
		t.Discount += o.Discount
		t.Taxable += o.Taxable
		t.Tax += o.Tax
	}
	raw := t.Taxable + t.Tax
	t.Total = raw
	if toRupee {
		t.Total = halfUp(raw, 100) * 100
	}
	t.Round = t.Total - raw
	return t
}

// ReturnAmount is what returning qty of a sold line gives back: its share of the line's amount,
// with the last units taking whatever is left so a line never refunds more than it took.
func ReturnAmount(soldQty, soldAmount, returnedQty, returnedAmount, qty int64) int64 {
	if returnedQty+qty >= soldQty {
		return soldAmount - returnedAmount
	}
	return halfUp(soldAmount*qty, soldQty)
}

// Split gives CGST and SGST halves; the odd paisa goes to SGST (as billing does).
func Split(tax int64) (cgst, sgst int64) { return tax / 2, tax - tax/2 }
