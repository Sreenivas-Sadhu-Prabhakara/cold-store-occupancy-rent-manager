package coldstore

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
)

// Describe puts the rent rules into the words printed on a receipt, so the
// depositor knows at deposit how the bill will be worked out.
func (t Terms) Describe() string {
	var part string
	switch t.Rounding {
	case RoundHalfMonth:
		part = fmt.Sprintf("a part month of up to %d days is charged as half a month and a longer one as a full month", t.HalfMonthDays)
	case RoundDays:
		part = "a part month is charged by the day at one thirtieth of a month"
	default:
		part = "any part of a month is charged as a full month"
	}
	s := "Rent is charged per bag per month from the date of deposit; " + part
	if t.MinMonths > 0 && t.MinMonths == t.MaxMonths {
		return fmt.Sprintf("Rent is a flat %s per bag for the season, however long the bags stay.", monthsLabel(int64(t.MinMonths), 1))
	}
	if t.MinMonths > 0 {
		s += fmt.Sprintf("; the least charged is %s", monthsLabel(int64(t.MinMonths), 1))
	}
	if t.MaxMonths > 0 {
		s += fmt.Sprintf("; the most charged is %s", monthsLabel(int64(t.MaxMonths), 1))
	}
	return s + "."
}

// Movement is one line of the daily in/out register.
type Movement struct {
	Date      Date   `json:"date"`
	Kind      string `json:"kind"` // "in" or "out"
	Ref       string `json:"ref"`  // receipt or bill number
	Receipt   string `json:"receipt"`
	Owner     string `json:"owner"`
	Commodity string `json:"commodity"`
	Grade     string `json:"grade"`
	ChamberID string `json:"chamberId"`
	Bags      int    `json:"bags"`
	Amount    Paise  `json:"amount"`
}

// Movements is every deposit and every standing release between two dates,
// inclusive, in date order — the gate register.
func (b *Book) Movements(from, to Date) []Movement {
	out := []Movement{}
	in := func(d Date) bool { return !d.Before(from) && !d.After(to) }
	for _, l := range b.Lots {
		base := Movement{Receipt: l.Receipt, Owner: l.Owner.Name, Commodity: l.Commodity, Grade: l.Grade, ChamberID: l.ChamberID}
		if in(l.InDate) {
			m := base
			m.Date, m.Kind, m.Ref, m.Bags = l.InDate, "in", l.Receipt, l.BagsIn
			out = append(out, m)
		}
		for _, e := range l.Exits {
			if !e.Voided && in(e.Date) {
				m := base
				m.Date, m.Kind, m.Ref, m.Bags, m.Amount = e.Date, "out", e.Bill, e.Bags, e.Total
				out = append(out, m)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.Before(out[j].Date)
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == "in"
		}
		return out[i].Ref < out[j].Ref
	})
	return out
}

// Receipt is everything printed on a storage receipt.
type Receipt struct {
	Store       Settings `json:"store"`
	Lot         Lot      `json:"lot"`
	ChamberName string   `json:"chamberName"`
	TotalKg     int      `json:"totalKg"`
	TermsText   string   `json:"termsText"`
}

// ReceiptFor builds the storage receipt for a lot.
func (b *Book) ReceiptFor(receipt string) (Receipt, error) {
	l, ok := b.Lot(receipt)
	if !ok {
		return Receipt{}, fmt.Errorf("there is no lot %q", receipt)
	}
	c, _ := b.Chamber(l.ChamberID)
	return Receipt{
		Store: b.Settings, Lot: l, ChamberName: c.Name,
		TotalKg: l.BagsIn * l.KgPerBag, TermsText: b.Settings.Terms.Describe(),
	}, nil
}

// Bill is everything printed on an exit bill, with the lot's account as it
// stands on the bill's date.
type Bill struct {
	Store       Settings `json:"store"`
	Lot         Lot      `json:"lot"`
	Exit        Exit     `json:"exit"`
	ChamberName string   `json:"chamberName"`
	// BagsLeft is what remains of the lot after this release and every other
	// release up to the same date.
	BagsLeft  int    `json:"bagsLeft"`
	Billed    Paise  `json:"billed"`
	Paid      Paise  `json:"paid"`
	Due       Paise  `json:"due"`
	TermsText string `json:"termsText"`
}

// BillFor builds an exit bill.
func (b *Book) BillFor(receipt, bill string) (Bill, error) {
	l, ok := b.Lot(receipt)
	if !ok {
		return Bill{}, fmt.Errorf("there is no lot %q", receipt)
	}
	for _, e := range l.Exits {
		if e.Bill != bill {
			continue
		}
		c, _ := b.Chamber(l.ChamberID)
		line := b.Line(l, e.Date)
		return Bill{
			Store: b.Settings, Lot: l, Exit: e, ChamberName: c.Name,
			BagsLeft: line.Balance, Billed: line.Billed, Paid: line.Paid, Due: line.Due,
			TermsText: b.Settings.Terms.Describe(),
		}, nil
	}
	return Bill{}, fmt.Errorf("lot %s has no bill %q", receipt, bill)
}

// WriteRegisterCSV writes the stock and rent register as it stands on a day,
// one row per lot, for a spreadsheet or an accountant.
func (b *Book) WriteRegisterCSV(w io.Writer, asOf Date) error {
	cw := csv.NewWriter(w)
	header := []string{"receipt", "in_date", "owner", "phone", "commodity", "variety", "grade", "chamber",
		"bags_in", "bags_out", "balance", "rate_per_bag_month", "accrued_rent", "accrued_period", "billed", "paid", "due"}
	if err := cw.Write(header); err != nil {
		return err
	}
	lines := b.Lines(asOf)
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Receipt < lines[j].Receipt })
	for _, l := range lines {
		row := []string{l.Receipt, l.InDate.String(), safeCell(l.Owner), safeCell(l.Phone), safeCell(l.Commodity),
			safeCell(l.Variety), safeCell(l.Grade), l.ChamberID,
			strconv.Itoa(l.BagsIn), strconv.Itoa(l.BagsOut), strconv.Itoa(l.Balance),
			l.Rate.Plain(), l.Accrued.Plain(), l.AccruedPeriod, l.Billed.Plain(), l.Paid.Plain(), l.Due.Plain()}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// safeCell stops a name typed as "=HYPERLINK(...)" from running as a formula
// when the CSV is opened in a spreadsheet.
func safeCell(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@') {
		return "'" + s
	}
	return s
}
