package coldstore

import (
	"fmt"
	"sort"
)

// PeakOccupancy is the most bags a chamber holds at the end of any day, with an
// optional extra lot counted as if it were booked. Stock only ever goes up on a
// day a lot comes in, so the peak is found by looking at those days alone.
func (b *Book) PeakOccupancy(chamberID string, extra *Lot) (int, Date) {
	var lots []Lot
	for _, l := range b.Lots {
		if l.ChamberID == chamberID {
			lots = append(lots, l)
		}
	}
	if extra != nil {
		lots = append(lots, *extra)
	}
	peak, on := 0, Date{}
	for _, probe := range lots {
		n := 0
		for _, l := range lots {
			n += l.BalanceOn(probe.InDate)
		}
		if n > peak || (n == peak && probe.InDate.Before(on)) {
			peak, on = n, probe.InDate
		}
	}
	return peak, on
}

func (b *Book) checkCapacity(chamberID string, extra *Lot) error {
	c, ok := b.Chamber(chamberID)
	if !ok {
		return fmt.Errorf("there is no chamber %q", chamberID)
	}
	if peak, on := b.PeakOccupancy(chamberID, extra); peak > c.CapacityBags {
		return fmt.Errorf("chamber %s holds %d bags; this would put %d in it on %s", c.ID, c.CapacityBags, peak, on.Display())
	}
	return nil
}

// LotLine is one lot as it stands on a day: what is in store, what has been
// billed and paid, and the rent that has built up on the bags still there.
type LotLine struct {
	Receipt   string `json:"receipt"`
	Owner     string `json:"owner"`
	Phone     string `json:"phone"`
	Commodity string `json:"commodity"`
	Variety   string `json:"variety"`
	Grade     string `json:"grade"`
	ChamberID string `json:"chamberId"`
	InDate    Date   `json:"inDate"`
	BagsIn    int    `json:"bagsIn"`
	BagsOut   int    `json:"bagsOut"`
	Balance   int    `json:"balance"`
	Rate      Paise  `json:"rate"`
	// Accrued is the rent on the bags still in store, as if they all left
	// at the end of the day asked about. It is not yet billed.
	Accrued       Paise  `json:"accrued"`
	AccruedPeriod string `json:"accruedPeriod"`
	Billed        Paise  `json:"billed"`
	Paid          Paise  `json:"paid"`
	// Due is billed less paid: what the depositor owes on bills already
	// issued. Negative means an advance is being held.
	Due Paise `json:"due"`
	// Exposure is due plus accrued: what the lot will owe if everything
	// left today.
	Exposure Paise `json:"exposure"`
}

// Line works out a lot's position at the end of a day. Bills dated after the
// day are left out, so the books can be read as they stood on any date.
func (b *Book) Line(l Lot, asOf Date) LotLine {
	line := LotLine{
		Receipt: l.Receipt, Owner: l.Owner.Name, Phone: l.Owner.Phone,
		Commodity: l.Commodity, Variety: l.Variety, Grade: l.Grade,
		ChamberID: l.ChamberID, InDate: l.InDate, BagsIn: l.BagsIn, Rate: l.Rate,
	}
	if asOf.Before(l.InDate) {
		return line
	}
	line.BagsOut = l.BagsOutBy(asOf)
	line.Balance = l.BagsIn - line.BagsOut
	for _, e := range l.Exits {
		if !e.Voided && !e.Date.After(asOf) {
			line.Billed += e.Total
		}
	}
	for _, p := range l.Payments {
		if !p.Date.After(asOf) {
			line.Paid += p.Amount
		}
	}
	if line.Balance > 0 {
		// The bags still in at the end of asOf are charged as if they leave
		// the next morning, so a lot in for a day has been stored a day.
		if p, err := b.Settings.Terms.Chargeable(l.InDate, asOf.AddDays(1)); err == nil {
			line.Accrued = RentFor(line.Balance, l.Rate, p)
			line.AccruedPeriod = p.Label
		}
	}
	line.Due = line.Billed - line.Paid
	line.Exposure = line.Due + line.Accrued
	return line
}

// Lines is every lot that has come in by a day, newest first.
func (b *Book) Lines(asOf Date) []LotLine {
	out := []LotLine{}
	for _, l := range b.Lots {
		if !l.InDate.After(asOf) {
			out = append(out, b.Line(l, asOf))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Receipt > out[j].Receipt })
	return out
}

// ChamberLoad is one chamber on a day.
type ChamberLoad struct {
	Chamber
	Bags int `json:"bags"`
	Kg   int `json:"kg"`
	Free int `json:"free"`
	// PercentFull in tenths of a per cent (734 = 73.4%), an integer so the
	// figure is the same on every machine.
	PermilleFull int      `json:"permilleFull"`
	Lots         []string `json:"lots"`
	Owners       int      `json:"owners"`
}

// Occupancy is every chamber's load at the end of a day, and the store total.
func (b *Book) Occupancy(asOf Date) (loads []ChamberLoad, total ChamberLoad) {
	loads = []ChamberLoad{}
	total = ChamberLoad{Chamber: Chamber{ID: "ALL", Name: "Whole store"}, Lots: []string{}}
	allOwners := map[string]bool{}
	for _, c := range b.Chambers {
		load := ChamberLoad{Chamber: c, Lots: []string{}}
		owners := map[string]bool{}
		for _, l := range b.Lots {
			if l.ChamberID != c.ID {
				continue
			}
			if n := l.BalanceOn(asOf); n > 0 {
				load.Bags += n
				load.Kg += n * l.KgPerBag
				load.Lots = append(load.Lots, l.Receipt)
				owners[l.Owner.Name] = true
				allOwners[l.Owner.Name] = true
			}
		}
		load.Owners = len(owners)
		load.Free = c.CapacityBags - load.Bags
		load.PermilleFull = permille(load.Bags, c.CapacityBags)
		total.CapacityBags += c.CapacityBags
		total.Bags += load.Bags
		total.Kg += load.Kg
		total.Lots = append(total.Lots, load.Lots...)
		loads = append(loads, load)
	}
	total.Owners = len(allOwners)
	total.Free = total.CapacityBags - total.Bags
	total.PermilleFull = permille(total.Bags, total.CapacityBags)
	return loads, total
}

func permille(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return int(mulDiv(int64(part), 1000, int64(whole)))
}

// Totals sums the money columns of a set of lines.
type Totals struct {
	Lots     int   `json:"lots"`
	BagsIn   int   `json:"bagsIn"`
	BagsOut  int   `json:"bagsOut"`
	Balance  int   `json:"balance"`
	Accrued  Paise `json:"accrued"`
	Billed   Paise `json:"billed"`
	Paid     Paise `json:"paid"`
	Due      Paise `json:"due"`
	Exposure Paise `json:"exposure"`
}

// Sum adds up lines.
func Sum(lines []LotLine) Totals {
	t := Totals{Lots: len(lines)}
	for _, l := range lines {
		t.BagsIn += l.BagsIn
		t.BagsOut += l.BagsOut
		t.Balance += l.Balance
		t.Accrued += l.Accrued
		t.Billed += l.Billed
		t.Paid += l.Paid
		t.Due += l.Due
		t.Exposure += l.Exposure
	}
	return t
}
