package coldstore

import (
	"bytes"
	"strings"
	"testing"
)

// fixture: one 1,000-bag chamber, rent ₹12 a bag-month, ₹2 handling a bag,
// full-month rounding with a one-month minimum.
func fixture(t *testing.T) *Book {
	t.Helper()
	b := New()
	s := b.Settings
	s.Name = "Shree Cold Storage"
	s.HandlingPerBag = 200
	if err := b.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := b.PutChamber(Chamber{ID: "C1", Name: "Chamber 1", CapacityBags: 1000}); err != nil {
		t.Fatal(err)
	}
	return b
}

func lot(owner string, bags int, in string) Lot {
	return Lot{Owner: Party{Name: owner}, Commodity: "Potato", Grade: "Seed", ChamberID: "C1",
		InDate: MustDate(in), BagsIn: bags, KgPerBag: 50, Rate: 1200}
}

func TestAddLotNumbersReceiptsAndChecksCapacity(t *testing.T) {
	b := fixture(t)
	a, err := b.AddLot(lot("Ramesh", 600, "2026-02-20"))
	if err != nil || a.Receipt != "R-0001" {
		t.Fatalf("first lot: %v %q", err, a.Receipt)
	}
	c, err := b.AddLot(lot("Suresh", 400, "2026-02-21"))
	if err != nil || c.Receipt != "R-0002" {
		t.Fatalf("second lot: %v %q", err, c.Receipt)
	}
	// The chamber is now full: one more bag is refused and uses no number.
	if _, err := b.AddLot(lot("Mahesh", 1, "2026-02-22")); err == nil || !strings.Contains(err.Error(), "1001") {
		t.Fatalf("overfill should be refused naming 1001 bags, got %v", err)
	}
	// Release 100 from R-0001 on 1 March; then 100 more can come in after.
	if _, err := b.Release("R-0001", MustDate("2026-03-01"), 100, ""); err != nil {
		t.Fatal(err)
	}
	d, err := b.AddLot(lot("Mahesh", 100, "2026-03-02"))
	if err != nil || d.Receipt != "R-0003" {
		t.Fatalf("lot after release: %v %q", err, d.Receipt)
	}
	// But a back-dated lot on a day the chamber was full is refused.
	if _, err := b.AddLot(lot("Ganesh", 50, "2026-02-25")); err == nil {
		t.Fatal("a back-dated lot that overfills an earlier day should be refused")
	}
}

func TestLotValidation(t *testing.T) {
	b := fixture(t)
	bad := []Lot{
		{},
		func() Lot { l := lot("", 10, "2026-03-01"); return l }(),
		func() Lot { l := lot("A", 0, "2026-03-01"); return l }(),
		func() Lot { l := lot("A", 10, "2026-03-01"); l.ChamberID = "C9"; return l }(),
		func() Lot { l := lot("A", 10, "2026-03-01"); l.Commodity = " "; return l }(),
		func() Lot { l := lot("A", 10, "2026-03-01"); l.Rate = -1; return l }(),
		func() Lot { l := lot("A", 10, "2026-03-01"); l.KgPerBag = 500; return l }(),
	}
	for i, l := range bad {
		if _, err := b.AddLot(l); err == nil {
			t.Errorf("bad lot %d accepted", i)
		}
	}
	if b.NextReceipt != 1 {
		t.Errorf("refused lots must not use receipt numbers; next is %d", b.NextReceipt)
	}
}

func TestReleaseBillsRentHandlingAndTax(t *testing.T) {
	b := fixture(t)
	s := b.Settings
	s.TaxBP = 1800 // a user-set rate, to exercise the arithmetic
	if err := b.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	l, _ := b.AddLot(lot("Ramesh", 600, "2026-02-20"))

	// 20 Feb → 3 Jul: 4 months 13 days → 5 months under full rounding.
	e, err := b.Release(l.Receipt, MustDate("2026-07-03"), 250, "truck UP-80 1234")
	if err != nil {
		t.Fatal(err)
	}
	if e.Bill != "B-0001" || e.Period.Num != 5 || e.Period.Den != 1 {
		t.Fatalf("bill %q period %+v", e.Bill, e.Period)
	}
	// 250 × ₹12 × 5 = ₹15,000; handling 250 × ₹2 = ₹500; tax 18% of ₹15,500 = ₹2,790.
	if e.Rent != 15_000_00 || e.Handling != 500_00 || e.Tax != 2_790_00 || e.Total != 18_290_00 {
		t.Fatalf("amounts %+v", e)
	}
	// Cannot release more than is left.
	if _, err := b.Release(l.Receipt, MustDate("2026-07-04"), 351, ""); err == nil {
		t.Fatal("releasing 351 of 350 left should fail")
	}
	// Cannot leave before coming in.
	if _, err := b.Release(l.Receipt, MustDate("2026-02-19"), 1, ""); err == nil {
		t.Fatal("release before the in date should fail")
	}
	got, _ := b.Lot(l.Receipt)
	if got.BagsOut() != 250 || got.BalanceOn(MustDate("2026-07-03")) != 350 || got.BalanceOn(MustDate("2026-07-02")) != 600 {
		t.Fatalf("balances wrong: out %d", got.BagsOut())
	}
}

func TestBillsAreFrozenWhenRatesChange(t *testing.T) {
	b := fixture(t)
	l, _ := b.AddLot(lot("Ramesh", 100, "2026-03-01"))
	e, _ := b.Release(l.Receipt, MustDate("2026-04-01"), 10, "")
	s := b.Settings
	s.HandlingPerBag = 999
	s.Terms = Terms{Rounding: RoundDays, HalfMonthDays: 15, MinMonths: 6}
	if err := b.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	bill, err := b.BillFor(l.Receipt, e.Bill)
	if err != nil {
		t.Fatal(err)
	}
	if bill.Exit.Total != e.Total || bill.Exit.Total != 10*1200+10*200 {
		t.Fatalf("issued bill changed: %d, want %d", bill.Exit.Total, e.Total)
	}
}

func TestVoidBillPutsBagsBackAndKeepsTheNumber(t *testing.T) {
	b := fixture(t)
	l, _ := b.AddLot(lot("Ramesh", 1000, "2026-03-01"))
	e, _ := b.Release(l.Receipt, MustDate("2026-05-01"), 300, "")
	if _, err := b.AddLot(lot("Suresh", 300, "2026-05-02")); err != nil {
		t.Fatal(err)
	}
	// Voiding now would put 1,300 bags in a 1,000-bag chamber.
	if err := b.VoidBill(l.Receipt, e.Bill); err == nil {
		t.Fatal("void that overfills the chamber should be refused")
	}
	if err := b.DeleteLot("R-0002"); err != nil {
		t.Fatal(err)
	}
	if err := b.VoidBill(l.Receipt, e.Bill); err != nil {
		t.Fatal(err)
	}
	if err := b.VoidBill(l.Receipt, e.Bill); err == nil {
		t.Fatal("voiding twice should fail")
	}
	got, _ := b.Lot(l.Receipt)
	if got.BagsOut() != 0 {
		t.Fatalf("voided bags should be back in store, out = %d", got.BagsOut())
	}
	e2, _ := b.Release(l.Receipt, MustDate("2026-05-01"), 300, "")
	if e2.Bill != "B-0002" {
		t.Fatalf("the series must not reuse a voided number, got %s", e2.Bill)
	}
}

func TestLineAccruesRentAndNetsPayments(t *testing.T) {
	b := fixture(t)
	l, _ := b.AddLot(lot("Ramesh", 600, "2026-02-20"))
	if err := b.Pay(l.Receipt, Payment{Date: MustDate("2026-02-20"), Amount: 5_000_00, Note: "advance"}); err != nil {
		t.Fatal(err)
	}
	// End of 19 March: bags in 20 Feb, charged as leaving 20 March = 1 month.
	line := b.Line(mustLot(t, b, l.Receipt), MustDate("2026-03-19"))
	if line.Accrued != 600*1200 || line.AccruedPeriod != "1 month" {
		t.Fatalf("accrued %d %q", line.Accrued, line.AccruedPeriod)
	}
	// End of 20 March: a month and a day → 2 months.
	line = b.Line(mustLot(t, b, l.Receipt), MustDate("2026-03-20"))
	if line.Accrued != 600*1200*2 {
		t.Fatalf("accrued day after the month %d", line.Accrued)
	}
	if line.Due != -5_000_00 || line.Exposure != 600*1200*2-5_000_00 {
		t.Fatalf("an advance should show as negative due: %+v", line)
	}
	_, _ = b.Release(l.Receipt, MustDate("2026-04-10"), 600, "")
	line = b.Line(mustLot(t, b, l.Receipt), MustDate("2026-04-10"))
	// 20 Feb → 10 Apr = 1m 21d → 2 months: 600 × ₹12 × 2 + 600 × ₹2.
	if line.Balance != 0 || line.Accrued != 0 || line.Billed != 15_600_00 || line.Due != 10_600_00 {
		t.Fatalf("after full release: %+v", line)
	}
	// Seen from before the release, the bill does not exist yet.
	if early := b.Line(mustLot(t, b, l.Receipt), MustDate("2026-04-09")); early.Billed != 0 || early.Balance != 600 {
		t.Fatalf("as-of before the bill: %+v", early)
	}
	if err := b.Pay(l.Receipt, Payment{Date: MustDate("2026-04-10"), Amount: 0}); err == nil {
		t.Fatal("a zero payment should be refused")
	}
}

func mustLot(t *testing.T, b *Book, r string) Lot {
	t.Helper()
	l, ok := b.Lot(r)
	if !ok {
		t.Fatalf("no lot %s", r)
	}
	return l
}

func TestOccupancyByChamber(t *testing.T) {
	b := fixture(t)
	if err := b.PutChamber(Chamber{ID: "C2", CapacityBags: 500}); err != nil {
		t.Fatal(err)
	}
	b.AddLot(lot("Ramesh", 400, "2026-02-20"))
	l2 := lot("Suresh", 250, "2026-02-21")
	l2.ChamberID = "C2"
	b.AddLot(l2)
	b.AddLot(lot("Ramesh", 334, "2026-02-22"))
	b.Release("R-0001", MustDate("2026-06-01"), 100, "")

	loads, total := b.Occupancy(MustDate("2026-05-31"))
	if loads[0].Bags != 734 || loads[0].PermilleFull != 734 || loads[0].Owners != 1 || len(loads[0].Lots) != 2 {
		t.Fatalf("C1 on 31 May: %+v", loads[0])
	}
	if loads[1].Bags != 250 || loads[1].Name != "C2" || loads[1].Kg != 12500 || loads[1].Free != 250 {
		t.Fatalf("C2: %+v", loads[1])
	}
	if total.Bags != 984 || total.CapacityBags != 1500 || total.Owners != 2 || total.PermilleFull != 656 {
		t.Fatalf("total: %+v", total)
	}
	loads, _ = b.Occupancy(MustDate("2026-06-01"))
	if loads[0].Bags != 634 {
		t.Fatalf("C1 after release: %d", loads[0].Bags)
	}
	loads, _ = b.Occupancy(MustDate("2026-02-20"))
	if loads[0].Bags != 400 || loads[1].Bags != 0 {
		t.Fatalf("on the first day: %+v", loads)
	}
}

func TestChamberRules(t *testing.T) {
	b := fixture(t)
	b.AddLot(lot("Ramesh", 800, "2026-02-20"))
	if err := b.PutChamber(Chamber{ID: "C1", CapacityBags: 700}); err == nil {
		t.Fatal("capacity below the peak should be refused")
	}
	if err := b.PutChamber(Chamber{ID: "C1", Name: "Chamber One", CapacityBags: 900}); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.Chamber("C1"); c.Name != "Chamber One" {
		t.Fatalf("rename lost: %+v", c)
	}
	if err := b.DeleteChamber("C1"); err == nil {
		t.Fatal("a chamber with a lot booked to it cannot be deleted")
	}
	for _, bad := range []Chamber{{ID: ""}, {ID: "C 1", CapacityBags: 10}, {ID: "C3", CapacityBags: 0}} {
		if err := b.PutChamber(bad); err == nil {
			t.Errorf("chamber %+v accepted", bad)
		}
	}
	b.PutChamber(Chamber{ID: "C3", CapacityBags: 10})
	if err := b.DeleteChamber("C3"); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateLotGuards(t *testing.T) {
	b := fixture(t)
	l, _ := b.AddLot(lot("Ramesh", 600, "2026-02-20"))
	b.Release(l.Receipt, MustDate("2026-04-01"), 200, "")

	edit := mustLot(t, b, l.Receipt)
	edit.BagsIn = 150
	if _, err := b.UpdateLot(edit); err == nil {
		t.Fatal("bags in below bags out should be refused")
	}
	edit = mustLot(t, b, l.Receipt)
	edit.InDate = MustDate("2026-04-02")
	if _, err := b.UpdateLot(edit); err == nil {
		t.Fatal("in date after a bill should be refused")
	}
	edit = mustLot(t, b, l.Receipt)
	edit.BagsIn = 1200
	if _, err := b.UpdateLot(edit); err == nil {
		t.Fatal("an edit that overfills the chamber should be refused")
	}
	if got := mustLot(t, b, l.Receipt); got.BagsIn != 600 {
		t.Fatalf("a refused edit must leave the lot alone, bags in = %d", got.BagsIn)
	}
	edit = mustLot(t, b, l.Receipt)
	edit.Owner.Name = "Ramesh Yadav"
	edit.Exits = nil // the edit cannot drop bills
	saved, err := b.UpdateLot(edit)
	if err != nil || saved.Owner.Name != "Ramesh Yadav" || len(saved.Exits) != 1 {
		t.Fatalf("plain edit: %v %+v", err, saved)
	}
	if err := b.DeleteLot(l.Receipt); err == nil {
		t.Fatal("a lot with a bill cannot be deleted")
	}
}

func TestMovementsAndCSV(t *testing.T) {
	b := fixture(t)
	b.AddLot(lot("=cmd()", 100, "2026-03-01"))
	b.AddLot(lot("Suresh", 50, "2026-03-03"))
	b.Release("R-0001", MustDate("2026-03-03"), 40, "")

	m := b.Movements(MustDate("2026-03-02"), MustDate("2026-03-03"))
	if len(m) != 2 || m[0].Kind != "in" || m[0].Ref != "R-0002" || m[1].Kind != "out" || m[1].Bags != 40 {
		t.Fatalf("movements %+v", m)
	}

	var buf bytes.Buffer
	if err := b.WriteRegisterCSV(&buf, MustDate("2026-03-03")); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "R-0001,2026-03-01,'=cmd()") {
		t.Fatalf("formula cell not neutralised:\n%s", out)
	}
	if !strings.Contains(out, ",100,40,60,12.00,") {
		t.Fatalf("balance row wrong:\n%s", out)
	}
}

func TestReceiptAndTermsText(t *testing.T) {
	b := fixture(t)
	l, _ := b.AddLot(lot("Ramesh", 600, "2026-02-20"))
	r, err := b.ReceiptFor(l.Receipt)
	if err != nil || r.TotalKg != 30000 || r.ChamberName != "Chamber 1" || r.Store.Name != "Shree Cold Storage" {
		t.Fatalf("receipt %+v %v", r, err)
	}
	if !strings.Contains(r.TermsText, "full month") || !strings.Contains(r.TermsText, "least charged is 1 month") {
		t.Fatalf("terms text %q", r.TermsText)
	}
	if _, err := b.ReceiptFor("R-9999"); err == nil {
		t.Fatal("unknown receipt should fail")
	}
}
