package subscription

import (
	"fmt"
	"strings"
	"time"
)

// SAC for the HMS service on its invoices (Doc 08 §7).
const SAC = "998314"

// gstRate is 18%, in basis points.
const gstRate = 1800

// stateCodes are the GST state codes; a GSTIN starts with one.
var stateCodes = map[string]string{
	"Jammu and Kashmir": "01", "Himachal Pradesh": "02", "Punjab": "03", "Chandigarh": "04", "Uttarakhand": "05",
	"Haryana": "06", "Delhi": "07", "Rajasthan": "08", "Uttar Pradesh": "09", "Bihar": "10", "Sikkim": "11",
	"Arunachal Pradesh": "12", "Nagaland": "13", "Manipur": "14", "Mizoram": "15", "Tripura": "16", "Meghalaya": "17",
	"Assam": "18", "West Bengal": "19", "Jharkhand": "20", "Odisha": "21", "Chhattisgarh": "22", "Madhya Pradesh": "23",
	"Gujarat": "24", "Dadra and Nagar Haveli and Daman and Diu": "26", "Maharashtra": "27", "Karnataka": "29",
	"Goa": "30", "Lakshadweep": "31", "Kerala": "32", "Tamil Nadu": "33", "Puducherry": "34",
	"Andaman and Nicobar Islands": "35", "Telangana": "36", "Andhra Pradesh": "37", "Ladakh": "38",
}

func stateOfCode(code string) string {
	for name, c := range stateCodes {
		if c == code {
			return name
		}
	}
	return ""
}

// placeOf is the buyer's GST state: from the GSTIN when there is one, since that is where it is registered.
func placeOf(gstin, state string) (code, name string) {
	if len(gstin) == 15 {
		if n := stateOfCode(gstin[:2]); n != "" {
			return gstin[:2], n
		}
	}
	return stateCodes[state], state
}

// Tax is an invoice's money, all in paise.
type Tax struct {
	Taxable, CGST, SGST, IGST, RoundOff, Total int64
}

// half rounds n×bp/10000 to the nearest paisa, halves up. Amounts are never negative here.
func half(n, bp int64) int64 { return (n*bp + 5000) / 10000 }

// taxOf: within one state CGST and SGST, 9% each; across states IGST 18%. The total is rounded to the rupee.
func taxOf(taxable int64, sameState bool) Tax {
	t := Tax{Taxable: taxable}
	if sameState {
		t.CGST, t.SGST = half(taxable, gstRate/2), half(taxable, gstRate/2)
	} else {
		t.IGST = half(taxable, gstRate)
	}
	exact := t.Taxable + t.CGST + t.SGST + t.IGST
	t.Total = (exact + 50) / 100 * 100
	t.RoundOff = t.Total - exact
	return t
}

var (
	ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve",
		"Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}
)

func below100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	return strings.TrimSpace(tens[n/10] + " " + ones[n%10])
}

func below1000(n int64) string {
	if n < 100 {
		return below100(n)
	}
	return strings.TrimSpace(ones[n/100] + " Hundred " + below100(n%100))
}

// words writes whole rupees the Indian way: lakh and crore.
func words(rupees int64) string {
	if rupees == 0 {
		return "Zero"
	}
	var parts []string
	if c := rupees / 10000000; c > 0 {
		parts = append(parts, words(c)+" Crore")
		rupees %= 10000000
	}
	for _, u := range []struct {
		size int64
		name string
	}{{100000, "Lakh"}, {1000, "Thousand"}} {
		if n := rupees / u.size; n > 0 {
			parts = append(parts, below100(n)+" "+u.name)
			rupees %= u.size
		}
	}
	if rupees > 0 {
		parts = append(parts, below1000(rupees))
	}
	return strings.Join(parts, " ")
}

func inWords(paise int64) string { return "Rupees " + words(paise/100) + " Only" }

// India is the only time zone in v1 (G13).
var india = time.FixedZone("IST", 5*3600+1800)

// fyOf is the Indian financial year, April to March: 26-27.
func fyOf(t time.Time) string {
	t = t.In(india)
	y := t.Year()
	if t.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%02d-%02d", y%100, (y+1)%100)
}

func number(prefix, fy string, seq int32) string { return fmt.Sprintf("%s/%s/%05d", prefix, fy, seq) }

// rupees formats paise as Rs. 1,23,456.78.
func rupees(paise int64) string {
	sign := ""
	if paise < 0 {
		sign, paise = "-", -paise
	}
	r := fmt.Sprint(paise / 100)
	if len(r) > 3 {
		head, tail := r[:len(r)-3], r[len(r)-3:]
		var groups []string
		for len(head) > 2 {
			groups = append([]string{head[len(head)-2:]}, groups...)
			head = head[:len(head)-2]
		}
		r = strings.Join(append([]string{head}, groups...), ",") + "," + tail
	}
	return fmt.Sprintf("%sRs. %s.%02d", sign, r, paise%100)
}
