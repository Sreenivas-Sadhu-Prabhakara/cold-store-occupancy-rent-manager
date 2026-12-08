package coldstore

import (
	"errors"
	"fmt"
)

// Rounding says what a part month costs. Cold stores do this differently, and
// the depositor's receipt should say which way this store does it, so it is a
// setting rather than an assumption.
type Rounding string

const (
	// RoundFullMonth charges any part of a month as a whole month: 3 months
	// and 2 days is 4 months. The commonest way a per-month rent is written.
	RoundFullMonth Rounding = "full"
	// RoundHalfMonth charges a part month of up to HalfMonthDays as half a
	// month and anything longer as a whole one.
	RoundHalfMonth Rounding = "half"
	// RoundDays charges a part month pro rata at one thirtieth of a month
	// per day.
	RoundDays Rounding = "days"
)

// Terms are the store's rent rules, applied to every lot. The rate itself is
// per lot, because it is agreed with each depositor and differs by commodity
// and by grade.
type Terms struct {
	Rounding      Rounding `json:"rounding"`
	HalfMonthDays int      `json:"halfMonthDays"`
	// MinMonths is the least a lot is ever charged for, however soon it
	// leaves. 0 means no minimum.
	MinMonths int `json:"minMonths"`
	// MaxMonths caps the charge. Setting MinMonths and MaxMonths to the same
	// figure turns per-bag-month rent into a flat per-bag season rent, which
	// is how many potato stores charge. 0 means no cap.
	MaxMonths int `json:"maxMonths"`
}

// DefaultTerms: a part month is a full month, with a one-month minimum. This is
// a starting point, not a rule of any state — check your licence conditions and
// your own rate card.
func DefaultTerms() Terms {
	return Terms{Rounding: RoundFullMonth, HalfMonthDays: 15, MinMonths: 1}
}

// Validate refuses terms that cannot be applied consistently.
func (t Terms) Validate() error {
	switch t.Rounding {
	case RoundFullMonth, RoundHalfMonth, RoundDays:
	default:
		return fmt.Errorf("part-month rule %q is not one of full, half or days", t.Rounding)
	}
	if t.Rounding == RoundHalfMonth && (t.HalfMonthDays < 1 || t.HalfMonthDays > 29) {
		return errors.New("the half-month limit must be between 1 and 29 days")
	}
	if t.MinMonths < 0 || t.MinMonths > 24 {
		return errors.New("the minimum charge must be between 0 and 24 months")
	}
	if t.MaxMonths < 0 || t.MaxMonths > 36 {
		return errors.New("the season cap must be between 0 (no cap) and 36 months")
	}
	if t.MaxMonths > 0 && t.MaxMonths < t.MinMonths {
		return errors.New("the season cap cannot be shorter than the minimum charge")
	}
	return nil
}

// Period is how long a bag was in store and how many months it is charged for.
// The chargeable months are an exact fraction Num/Den, never a float.
type Period struct {
	Days        int    `json:"days"`
	WholeMonths int    `json:"wholeMonths"`
	ExtraDays   int    `json:"extraDays"`
	Num         int64  `json:"num"`
	Den         int64  `json:"den"`
	Label       string `json:"label"`
	MinApplied  bool   `json:"minApplied"`
	CapApplied  bool   `json:"capApplied"`
}

// MonthsBetween counts whole calendar months from in to out and the days left
// over. A month is complete on the same date in the next month, or on that
// month's last day if it is shorter, so 31 January to 28 February is a month.
func MonthsBetween(in, out Date) (months, days int) {
	if out.Before(in) {
		return 0, 0
	}
	iy, im, _ := in.t.Date()
	oy, om, _ := out.t.Date()
	months = (oy-iy)*12 + int(om-im)
	for months > 0 && in.AddMonths(months).After(out) {
		months--
	}
	return months, in.AddMonths(months).DaysUntil(out)
}

// Chargeable works out the months a bag stored from in to out is charged for.
// The day it comes in is counted and the day it goes out is not, so a bag in
// on 1 March and out on 1 April has been stored exactly one month.
func (t Terms) Chargeable(in, out Date) (Period, error) {
	if in.Zero() || out.Zero() {
		return Period{}, errors.New("both the in date and the out date are needed to work out rent")
	}
	if out.Before(in) {
		return Period{}, fmt.Errorf("out date %s is before the in date %s", out.Display(), in.Display())
	}
	if err := t.Validate(); err != nil {
		return Period{}, err
	}
	m, d := MonthsBetween(in, out)
	p := Period{Days: in.DaysUntil(out), WholeMonths: m, ExtraDays: d}

	switch {
	case d == 0:
		p.Num, p.Den = int64(m), 1
	case t.Rounding == RoundFullMonth:
		p.Num, p.Den = int64(m+1), 1
	case t.Rounding == RoundHalfMonth && d <= t.HalfMonthDays:
		p.Num, p.Den = int64(2*m+1), 2
	case t.Rounding == RoundHalfMonth:
		p.Num, p.Den = int64(m+1), 1
	default: // RoundDays
		p.Num, p.Den = int64(30*m+d), 30
	}

	if t.MinMonths > 0 && p.Num < int64(t.MinMonths)*p.Den {
		p.Num, p.Den, p.MinApplied = int64(t.MinMonths), 1, true
	}
	if t.MaxMonths > 0 && p.Num > int64(t.MaxMonths)*p.Den {
		p.Num, p.Den, p.CapApplied = int64(t.MaxMonths), 1, true
	}
	p.Label = monthsLabel(p.Num, p.Den)
	return p, nil
}

func monthsLabel(num, den int64) string {
	switch {
	case den == 1 && num == 1:
		return "1 month"
	case den == 1:
		return fmt.Sprintf("%d months", num)
	case den == 2 && num == 1:
		return "½ month"
	case den == 2:
		return fmt.Sprintf("%d½ months", num/2)
	default:
		whole, rest := num/den, num%den
		if whole == 0 {
			return fmt.Sprintf("%d/%d month", rest, den)
		}
		return fmt.Sprintf("%d months %d/%d", whole, rest, den)
	}
}

// RentFor is bags × rate per bag-month × chargeable months, rounded half up to
// the paisa once, on the total — never per bag, so the rounding cannot add up.
func RentFor(bags int, rate Paise, p Period) Paise {
	if bags <= 0 || rate <= 0 || p.Den == 0 {
		return 0
	}
	return Paise(mulDiv(int64(bags)*int64(rate), p.Num, p.Den))
}
