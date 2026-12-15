package pharmacy

import "testing"

func TestLine(t *testing.T) {
	cases := []struct {
		name string
		in   LineIn
		want LineOut
	}{
		{"10 tablets at ₹2.10, 12% GST", LineIn{10, 21000, 0, 1200}, LineOut{2100, 0, 2100, 1875, 225}},
		{"no GST", LineIn{3, 5000, 0, 0}, LineOut{150, 0, 150, 150, 0}},
		{"10% off", LineIn{1, 1000000, 1000, 500}, LineOut{10000, 1000, 9000, 8571, 429}},
		{"fraction of a paisa rounds half up", LineIn{1, 50, 0, 0}, LineOut{1, 0, 1, 1, 0}},
		{"full discount", LineIn{2, 10000, 10000, 1200}, LineOut{200, 200, 0, 0, 0}},
		{"18% GST", LineIn{7, 33333, 0, 1800}, LineOut{2333, 0, 2333, 1977, 356}},
	}
	for _, c := range cases {
		if got := Line(c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if got := Line(c.in); got.Amount != got.Taxable+got.Tax || got.Amount != got.Gross-got.Discount {
			t.Errorf("%s: parts don't add up: %+v", c.name, got)
		}
	}
}

func TestCompute(t *testing.T) {
	got := Compute([]LineIn{{10, 21000, 0, 1200}, {1, 4567, 0, 500}}, true)
	// 2100 + 46 = 2146 paise → ₹21.46 → ₹21, round −46
	if got.Taxable+got.Tax != 2146 || got.Total != 2100 || got.Round != -46 {
		t.Fatalf("%+v", got)
	}
	got = Compute([]LineIn{{1, 15000, 0, 0}}, true)
	if got.Total != 200 || got.Round != 50 {
		t.Fatalf("half rounds up: %+v", got)
	}
	if got := Compute([]LineIn{{1, 4567, 0, 500}}, false); got.Total != 46 || got.Round != 0 {
		t.Fatalf("no rounding: %+v", got)
	}
	if got := Compute(nil, true); got.Total != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestReturnAmount(t *testing.T) {
	// 3 units for 100 paise: 33, 33, then the last one takes 34.
	if a := ReturnAmount(3, 100, 0, 0, 1); a != 33 {
		t.Fatal(a)
	}
	if a := ReturnAmount(3, 100, 1, 33, 1); a != 33 {
		t.Fatal(a)
	}
	if a := ReturnAmount(3, 100, 2, 66, 1); a != 34 {
		t.Fatal(a)
	}
	if a := ReturnAmount(3, 100, 0, 0, 3); a != 100 {
		t.Fatal(a)
	}
}

func TestSplit(t *testing.T) {
	if c, s := Split(225); c != 112 || s != 113 {
		t.Fatal(c, s)
	}
}
