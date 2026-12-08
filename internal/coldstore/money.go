package coldstore

import (
	"fmt"
	"strconv"
	"strings"
)

// Paise is an amount of Indian rupees held as a whole number of paise. Every
// rupee figure in the books is one of these; there is no floating point
// anywhere in the arithmetic, so a bill adds up to the paisa every time.
type Paise int64

// maxPaise bounds any single amount the tool will accept (₹10 crore). It keeps
// every product the rent arithmetic forms well inside int64.
const maxPaise Paise = 10_000_000_00

// ParseRupees reads an amount typed by a person: "1250", "1,250.50", "₹ 12.5".
// At most two decimal places; negatives are refused because no amount in a
// cold-store book is entered negative — a refund is its own entry.
func ParseRupees(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(s, "Rs.")
	s = strings.TrimPrefix(s, "Rs")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q: amounts cannot be negative", raw)
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q: give rupees with at most two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	if w > int64(maxPaise/100) {
		return 0, fmt.Errorf("%q is larger than this tool accepts", raw)
	}
	return Paise(w*100 + f), nil
}

// Rupees formats an amount with Indian digit grouping: 1234567.5 rupees is
// "12,34,567.50".
func (p Paise) Rupees() string {
	sign := ""
	v := int64(p)
	if v < 0 {
		sign = "-"
		v = -v
	}
	whole := strconv.FormatInt(v/100, 10)
	return fmt.Sprintf("%s%s.%02d", sign, groupIndian(whole), v%100)
}

func (p Paise) String() string { return "₹" + p.Rupees() }

// Plain is the amount with no grouping, for a spreadsheet cell: "1234567.50".
func (p Paise) Plain() string {
	if p < 0 {
		return "-" + (-p).Plain()
	}
	return fmt.Sprintf("%d.%02d", int64(p)/100, int64(p)%100)
}

func groupIndian(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// mulDiv returns a*num/den rounded half up. Every argument is non-negative.
func mulDiv(a, num, den int64) int64 {
	return (a*num*2 + den) / (den * 2)
}

// percentBP takes a share of an amount given in basis points (1800 = 18%),
// rounded half up to the paisa.
func percentBP(p Paise, bp int64) Paise {
	return Paise(mulDiv(int64(p), bp, 10_000))
}
