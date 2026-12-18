package reports

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"hms/internal/audit"
)

type heading struct {
	Hospital, Branch, By string
	At                   time.Time
}

var groups = map[string]string{"@pharmacy": "Medicines on patients' bills", "@counter": "Pharmacy counter", "@lab": "Laboratory", "@radiology": "Imaging", "@bed": "Beds",
	"@consultation": "Consultations", "@item_use": "Items used in care", "@tariff": "No department", "@rebill": "No department",
	"upi": "UPI", "cash": "Cash", "card": "Card", "other": "Other"}

func nameOf(key string) string { return cmp.Or(groups[key], key) }

// plain is rupees for a spreadsheet: a number it can add up.
func plain(paise int64) string {
	sign := ""
	if paise < 0 {
		sign, paise = "-", -paise
	}
	return fmt.Sprintf("%s%d.%02d", sign, paise/100, paise%100)
}

// rupees is for reading: Rs. 12,34,567.00. The PDF's core fonts have no rupee sign.
func rupees(paise int64) string {
	s := plain(paise)
	sign := ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		for len(head) > 2 {
			tail = head[len(head)-2:] + "," + tail
			head = head[:len(head)-2]
		}
		whole = head + "," + tail
	}
	return sign + "Rs. " + whole + "." + frac
}

func showDay(iso string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return d.Format("2 Jan 2006")
}

type section struct {
	title string
	head  []string
	money []bool // which columns are rupees
	rows  [][]any
}

func sections(r report) []section {
	sum := section{"Summary", []string{"Figure", "This period", "Before"}, []bool{false, true, true}, [][]any{
		{"Revenue (bills and counter sales, less reversals)", r.Now.Revenue, r.Before.Revenue},
		{"Of it, pharmacy counter", r.Now.Counter, r.Before.Counter},
		{"Credit notes and returns", r.Now.Reversed, r.Before.Reversed},
		{"Collected", r.Now.Taken, r.Before.Taken},
		{"Average bill", r.Now.Average, r.Before.Average},
		{"Patients owe now (" + fmt.Sprint(r.DueBills) + " bills)", r.Due, ""}}}
	if r.Stock != nil {
		sum.rows = append(sum.rows, []any{"Stock in hand now, at cost", r.Stock.Paise, ""})
	}
	seen := section{"Activity", []string{"Figure", "This period", "Before"}, []bool{false, false, false}, [][]any{
		{"OPD visits", fmt.Sprint(r.Now.Visits), fmt.Sprint(r.Before.Visits)}, {"Bills and counter sales", fmt.Sprint(r.Now.Bills), fmt.Sprint(r.Before.Bills)}}}
	trend := section{"Revenue and collections by " + r.Step, []string{"From", "To", "Revenue", "Collected"}, []bool{false, false, true, true}, nil}
	for _, b := range r.Series {
		trend.rows = append(trend.rows, []any{showDay(b.From), showDay(b.To), b.Revenue, b.Taken})
	}
	parts := func(title, first string, list []part) section {
		out := section{title, []string{first, "Count", "Amount"}, []bool{false, false, true}, nil}
		for _, p := range list {
			out.rows = append(out.rows, []any{nameOf(p.Name), fmt.Sprint(p.Count), p.Paise})
		}
		return out
	}
	docs := section{"Doctors", []string{"Doctor", "Specialty", "Patients seen", "Billed"}, []bool{false, false, false, true}, nil}
	for _, d := range r.Doctors {
		docs.rows = append(docs.rows, []any{d.Name, d.Specialty, fmt.Sprint(d.Seen), d.Paise})
	}
	return []section{sum, seen, trend, parts("Revenue by department", "Department", r.Departments), parts("Revenue by service", "Service", r.Services), docs, parts("Collections by payment mode", "Mode", r.Modes)}
}

func writeCSV(r report, h heading) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("\ufeff") // Excel reads names in Indian scripts only with it
	out := csv.NewWriter(&b)
	rows := [][]string{{h.Hospital, h.Branch}, {"Period", r.From, r.To}, {"Compared with", r.BeforeFrom, r.BeforeTo}, {"Made", h.At.Format("2006-01-02 15:04"), h.By}}
	for _, s := range sections(r) {
		rows = append(rows, []string{}, []string{s.title}, s.head)
		for _, row := range s.rows {
			line := make([]string, len(row))
			for i, v := range row {
				if n, ok := v.(int64); ok {
					line[i] = plain(n)
					continue
				}
				line[i] = audit.CSVCell(fmt.Sprint(v))
			}
			rows = append(rows, line)
		}
	}
	for i := range rows[:4] {
		for j := range rows[i] {
			rows[i][j] = audit.CSVCell(rows[i][j])
		}
	}
	if err := out.WriteAll(rows); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writePDF(r report, h heading) ([]byte, error) {
	const width = 180.0
	p := fpdf.New("P", "mm", "A4", "")
	p.SetCreationDate(h.At)
	p.SetModificationDate(h.At)
	p.SetTitle("Analytics "+r.From+" to "+r.To, true)
	p.SetMargins(15, 15, 15)
	p.SetAutoPageBreak(true, 18)
	tr := p.UnicodeTranslatorFromDescriptor("")
	p.AliasNbPages("{pages}")
	p.SetFooterFunc(func() {
		p.SetY(-12)
		p.SetFont("Helvetica", "", 8)
		p.SetTextColor(100, 116, 139)
		p.CellFormat(width/2, 5, tr("Made "+h.At.Format("2 Jan 2006, 3:04 pm")+" by "+h.By), "", 0, "L", false, 0, "")
		p.CellFormat(width/2, 5, fmt.Sprintf("Page %d of {pages}", p.PageNo()), "", 0, "R", false, 0, "")
		p.SetTextColor(15, 23, 42)
	})
	p.AddPage()
	p.SetFont("Helvetica", "B", 14)
	p.MultiCell(width, 7, tr(h.Hospital), "", "L", false)
	p.SetFont("Helvetica", "", 10)
	p.MultiCell(width, 5, tr(h.Branch+" · Analytics · "+showDay(r.From)+" to "+showDay(r.To)), "", "L", false)
	p.SetFont("Helvetica", "", 8.5)
	p.MultiCell(width, 5, tr("Compared with "+showDay(r.BeforeFrom)+" to "+showDay(r.BeforeTo)+". Amounts include tax. A credit note or return counts on its own day."), "", "L", false)
	for _, s := range sections(r) {
		if p.GetY() > 245 {
			p.AddPage()
		}
		p.Ln(5)
		p.SetFont("Helvetica", "B", 11)
		p.CellFormat(width, 7, tr(s.title), "", 1, "L", false, 0, "")
		if len(s.rows) == 0 {
			p.SetFont("Helvetica", "", 9)
			p.CellFormat(width, 6, "Nothing in this period.", "", 1, "L", false, 0, "")
			continue
		}
		rest := 36.0
		first := width - rest*float64(len(s.head)-1)
		head := func() {
			p.SetFillColor(240, 244, 248)
			p.SetFont("Helvetica", "B", 9)
			for i, c := range s.head {
				p.CellFormat(colWidth(i, first, rest), 6.5, tr(c), "TB", 0, side(i, s), true, 0, "")
			}
			p.Ln(-1)
			p.SetFont("Helvetica", "", 9)
		}
		head()
		for _, row := range s.rows {
			if p.GetY() > 272 {
				p.AddPage()
				head()
			}
			for i, v := range row {
				text := fmt.Sprint(v)
				if n, ok := v.(int64); ok {
					text = rupees(n)
				}
				p.CellFormat(colWidth(i, first, rest), 6, fit(p, tr(text), colWidth(i, first, rest)-2), "B", 0, side(i, s), false, 0, "")
			}
			p.Ln(-1)
		}
	}
	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func colWidth(i int, first, rest float64) float64 {
	if i == 0 {
		return first
	}
	return rest
}

func side(i int, s section) string {
	if s.money[i] || strings.Contains("Count Patients seen This period Before", s.head[i]) {
		return "R"
	}
	return "L"
}

// fit shortens text to one line; s is already in the font's one-byte encoding.
func fit(p *fpdf.Fpdf, s string, w float64) string {
	if p.GetStringWidth(s) <= w {
		return s
	}
	for len(s) > 0 && p.GetStringWidth(s+"...") > w {
		s = s[:len(s)-1]
	}
	return s + "..."
}
