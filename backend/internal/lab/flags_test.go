package lab

import (
	"testing"
	"time"
)

var hb = Param{Name: "Haemoglobin", Unit: "g/dL", Kind: "number", Ranges: []Range{
	{AgeTo: "30d", Low: "14", High: "22"},
	{AgeFrom: "30d", AgeTo: "12y", Low: "11", High: "14"},
	{Sex: "M", AgeFrom: "12y", Low: "13", High: "17", CritLow: "7", CritHigh: "20"},
	{Sex: "F", AgeFrom: "12y", Low: "12", High: "15", CritLow: "7", CritHigh: "20"},
}}

func days(n float64) *float64 { return &n }

// Reference ranges by age and sex: the first that fits wins; an unknown age only fits a range without age limits.
func TestRangeBands(t *testing.T) {
	for name, c := range map[string]struct {
		sex string
		age *float64
		ref string
	}{
		"newborn boy, 10 days":       {"M", days(10), "14–22"},
		"exactly 30 days":            {"F", days(30), "11–14"},
		"child, 5 years":             {"F", days(5 * 365.25), "11–14"},
		"man, 40":                    {"M", days(40 * 365.25), "13–17"},
		"woman, 40":                  {"F", days(40 * 365.25), "12–15"},
		"12th birthday, female":      {"F", days(12 * 365.25), "12–15"},
		"other sex adult: no range":  {"O", days(40 * 365.25), ""},
		"unknown age: no range":      {"M", nil, ""},
		"day before 12th birthday M": {"M", days(12*365.25 - 1), "11–14"},
	} {
		if got := template([]Param{hb}, c.sex, c.age)[0].Ref; got != c.ref {
			t.Errorf("%s: %q, want %q", name, got, c.ref)
		}
	}
	any := Param{Name: "Platelets", Kind: "number", Ranges: []Range{{Low: "150"}, {High: "1"}}}
	if l := template([]Param{any}, "", nil)[0]; l.Ref != "≥ 150" {
		t.Error(l)
	}
	txt := Param{Name: "Sugar", Kind: "text", Normal: "Negative"}
	if l := template([]Param{txt}, "M", nil)[0]; l.Ref != "Negative" || l.Kind != "text" {
		t.Error(l)
	}
}

func TestFlags(t *testing.T) {
	man := template([]Param{hb}, "M", days(40*365.25))[0]
	woman := template([]Param{hb}, "F", days(40*365.25))[0]
	for _, c := range []struct {
		line  Line
		value string
		flag  string
	}{
		{man, "12.5", "L"}, {woman, "12.5", ""}, {man, "13", ""}, {man, "17", ""}, {man, "17.1", "H"},
		{man, "6.9", "LL"}, {man, "7", "L"}, {man, "20.5", "HH"}, {man, "abc", ""},
		{Line{Kind: "text", Normal: "Negative"}, "negative ", ""}, {Line{Kind: "text", Normal: "Negative"}, "Positive (++)", "A"},
		{Line{Kind: "text"}, "Clear", ""},
		{Line{Kind: "number"}, "999", ""}, // no range fitted: never flagged
	} {
		l := c.line
		l.Value = c.value
		judge(&l)
		if l.Flag != c.flag {
			t.Errorf("%+v %q: %q, want %q", c.line, c.value, l.Flag, c.flag)
		}
	}
}

func TestFill(t *testing.T) {
	ls := template([]Param{hb, {Name: "Sugar", Kind: "text", Normal: "Negative"}}, "M", days(40*365.25))
	if _, bad := fill(ls, []string{"13"}); bad["values"] == "" {
		t.Error("count", bad)
	}
	if _, bad := fill(template([]Param{hb, {Name: "Sugar", Kind: "text"}}, "M", nil), []string{"x", ""}); bad["values.0"] == "" || bad["values.1"] == "" {
		t.Error(bad)
	}
	got, bad := fill(ls, []string{" 6.5 ", "Trace"})
	if len(bad) > 0 || got[0].Value != "6.5" || got[0].Flag != "LL" || got[1].Flag != "A" {
		t.Error(got, bad)
	}
}

func TestAgeAt(t *testing.T) {
	born := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if d := ageAt(&born, born.AddDate(0, 0, 13)); d == nil || int(*d) != 13 {
		t.Error(d)
	}
	if ageAt(nil, born) != nil {
		t.Error("no birth date")
	}
}
