package coldstore

import (
	"strings"
	"testing"
	"time"
)

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := []struct {
		in, want string
		n        int
	}{
		{"2026-01-31", "2026-02-28", 1},
		{"2028-01-31", "2028-02-29", 1}, // leap year
		{"2026-01-31", "2026-03-31", 2},
		{"2026-03-15", "2027-03-15", 12},
		{"2026-11-30", "2027-02-28", 3},
	}
	for _, c := range cases {
		if got := MustDate(c.in).AddMonths(c.n).String(); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.in, c.n, got, c.want)
		}
	}
}

func TestMonthsBetween(t *testing.T) {
	cases := []struct {
		in, out      string
		months, days int
	}{
		{"2026-03-01", "2026-03-01", 0, 0},
		{"2026-03-01", "2026-04-01", 1, 0},
		{"2026-03-01", "2026-03-31", 0, 30},
		{"2026-03-01", "2026-07-13", 4, 12},
		{"2026-01-31", "2026-02-28", 1, 0},
		{"2026-01-31", "2026-03-01", 1, 1},
		{"2026-03-10", "2026-03-09", 0, 0}, // backwards is nothing
		{"2026-02-20", "2026-11-19", 8, 30},
	}
	for _, c := range cases {
		m, d := MonthsBetween(MustDate(c.in), MustDate(c.out))
		if m != c.months || d != c.days {
			t.Errorf("%s→%s = %dm %dd, want %dm %dd", c.in, c.out, m, d, c.months, c.days)
		}
	}
}

func TestChargeableUnderEachRule(t *testing.T) {
	in := MustDate("2026-03-01")
	full := Terms{Rounding: RoundFullMonth, HalfMonthDays: 15}
	half := Terms{Rounding: RoundHalfMonth, HalfMonthDays: 15}
	days := Terms{Rounding: RoundDays, HalfMonthDays: 15}
	cases := []struct {
		name     string
		terms    Terms
		out      string
		num, den int64
		label    string
	}{
		{"full: exact months", full, "2026-06-01", 3, 1, "3 months"},
		{"full: two days over rounds up", full, "2026-06-03", 4, 1, "4 months"},
		{"half: 15 days is half", half, "2026-06-16", 7, 2, "3½ months"},
		{"half: 16 days is full", half, "2026-06-17", 4, 1, "4 months"},
		{"half: under a month", half, "2026-03-11", 1, 2, "½ month"},
		{"days: 12 of 30", days, "2026-06-13", 102, 30, "3 months 12/30"},
		{"days: exact", days, "2026-04-01", 1, 1, "1 month"},
	}
	for _, c := range cases {
		p, err := c.terms.Chargeable(in, MustDate(c.out))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.Num != c.num || p.Den != c.den || p.Label != c.label {
			t.Errorf("%s: got %d/%d %q, want %d/%d %q", c.name, p.Num, p.Den, p.Label, c.num, c.den, c.label)
		}
	}
}

func TestMinimumAndSeasonCap(t *testing.T) {
	in := MustDate("2026-03-01")
	terms := Terms{Rounding: RoundFullMonth, HalfMonthDays: 15, MinMonths: 2, MaxMonths: 8}

	p, _ := terms.Chargeable(in, in) // in and out the same day
	if p.Num != 2 || p.Den != 1 || !p.MinApplied {
		t.Errorf("same-day out should be the 2-month minimum, got %+v", p)
	}
	p, _ = terms.Chargeable(in, MustDate("2026-12-20"))
	if p.Num != 8 || !p.CapApplied {
		t.Errorf("9+ months should be capped at 8, got %+v", p)
	}

	// Flat season rent: min = max.
	flat := Terms{Rounding: RoundFullMonth, HalfMonthDays: 15, MinMonths: 9, MaxMonths: 9}
	for _, out := range []string{"2026-03-05", "2026-08-01", "2027-02-01"} {
		p, _ := flat.Chargeable(in, MustDate(out))
		if p.Num != 9 || p.Den != 1 {
			t.Errorf("flat season to %s: got %d/%d, want 9", out, p.Num, p.Den)
		}
	}
	if !strings.Contains(flat.Describe(), "flat 9 months") {
		t.Errorf("flat terms describe as %q", flat.Describe())
	}
}

func TestChargeableRefusesBadInput(t *testing.T) {
	terms := DefaultTerms()
	if _, err := terms.Chargeable(MustDate("2026-03-10"), MustDate("2026-03-09")); err == nil {
		t.Error("out before in should be refused")
	}
	if _, err := terms.Chargeable(Date{}, MustDate("2026-03-09")); err == nil {
		t.Error("a missing in date should be refused")
	}
	bad := []Terms{
		{Rounding: "weekly"},
		{Rounding: RoundHalfMonth, HalfMonthDays: 0},
		{Rounding: RoundFullMonth, MinMonths: -1},
		{Rounding: RoundFullMonth, MinMonths: 6, MaxMonths: 3},
		{Rounding: RoundFullMonth, MaxMonths: 40},
	}
	for _, b := range bad {
		if err := b.Validate(); err == nil {
			t.Errorf("terms %+v should not validate", b)
		}
	}
}

func TestRentForRoundsOnceOnTheTotal(t *testing.T) {
	// 333 bags at ₹10.01 a bag-month for 3 months 12/30: 333 × 1001 × 102/30
	// = 1,133,332.2 paise → ₹11,333.32.
	p := Period{Num: 102, Den: 30}
	if got := RentFor(333, 1001, p); got != 1133332 {
		t.Errorf("RentFor = %d paise, want 1133332", got)
	}
	// Half up: 1 bag × 1 paisa × ½ = 0.5 paise → 1 paisa.
	if got := RentFor(1, 1, Period{Num: 1, Den: 2}); got != 1 {
		t.Errorf("half a paisa should round up to 1, got %d", got)
	}
	if got := RentFor(0, 1000, Period{Num: 3, Den: 1}); got != 0 {
		t.Errorf("no bags, no rent; got %d", got)
	}
}

func TestParseAndFormatRupees(t *testing.T) {
	good := map[string]Paise{
		"1250": 125000, "1,250.50": 125050, "₹ 12.5": 1250, "Rs. 7": 700, ".75": 75, "": 0, "0.05": 5,
	}
	for in, want := range good {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"-5", "12.345", "abc", "1.", "99999999999"} {
		if _, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) should fail", in)
		}
	}
	fmts := map[Paise]string{0: "0.00", 5: "0.05", 123456789: "12,34,567.89", 100000: "1,000.00", -150: "-1.50"}
	for p, want := range fmts {
		if got := p.Rupees(); got != want {
			t.Errorf("%d.Rupees() = %q, want %q", p, got, want)
		}
	}
	if got := Paise(123456789).Plain(); got != "1234567.89" {
		t.Errorf("Plain = %q", got)
	}
	if got := percentBP(10000, 1800); got != 1800 {
		t.Errorf("18%% of ₹100 = %d paise, want 1800", got)
	}
}

func TestDateJSONRoundTrip(t *testing.T) {
	d := NewDate(2026, time.March, 5)
	raw, _ := d.MarshalJSON()
	var back Date
	if err := back.UnmarshalJSON(raw); err != nil || !back.Equal(d) {
		t.Fatalf("round trip %s → %v, %v", raw, back, err)
	}
	if d.Display() != "05-03-2026" {
		t.Errorf("Display = %q", d.Display())
	}
	if err := back.UnmarshalJSON([]byte(`"5 March"`)); err == nil {
		t.Error("a free-text date should be refused")
	}
}
