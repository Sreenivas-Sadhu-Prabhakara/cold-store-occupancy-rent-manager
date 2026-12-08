package coldstore

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Limits that keep a typing slip from becoming a nonsense book entry and keep
// every rent product well inside int64.
const (
	MaxBags          = 1_000_000
	MaxKgPerBag      = 200
	MaxRatePerBagMon = Paise(10_000_00) // ₹10,000 a bag a month
	MaxTaxBP         = 2_800            // 28%
)

// Settings describe the store itself and how it bills. They are printed on
// every receipt and bill.
type Settings struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Phone   string `json:"phone"`
	// LicenceNo is the number on the state cold-storage licence, printed on
	// receipts. The tool does not check it against anything.
	LicenceNo string `json:"licenceNo"`
	// WDRANo is the Warehousing Development and Regulatory Authority
	// registration, only if the store holds one.
	WDRANo string `json:"wdraNo"`
	GSTIN  string `json:"gstin"`

	Terms Terms `json:"terms"`
	// DefaultRate pre-fills the rent per bag-month on a new lot.
	DefaultRate Paise `json:"defaultRate"`
	// HandlingPerBag is a loading/unloading charge per bag released, added
	// to each exit bill. 0 if the store does not charge one separately.
	HandlingPerBag Paise `json:"handlingPerBag"`
	// TaxBP is a tax rate in basis points applied to an exit bill. It
	// defaults to 0 because storage of agricultural produce is generally
	// exempt from GST; check current rules for what you store.
	TaxBP int64 `json:"taxBP"`
}

// Chamber is one insulated room. Capacity is in bags, the unit the store
// thinks in.
type Chamber struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CapacityBags int    `json:"capacityBags"`
	Note         string `json:"note"`
}

// Party is the depositor: the farmer or trader whose stock it is.
type Party struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
}

// Lot is one deposit, the unit a storage receipt is issued for: bags of one
// commodity and grade from one depositor, into one chamber, on one day.
type Lot struct {
	Receipt   string `json:"receipt"`
	Owner     Party  `json:"owner"`
	Commodity string `json:"commodity"`
	Variety   string `json:"variety"`
	Grade     string `json:"grade"`
	Marks     string `json:"marks"`
	ChamberID string `json:"chamberId"`
	InDate    Date   `json:"inDate"`
	BagsIn    int    `json:"bagsIn"`
	KgPerBag  int    `json:"kgPerBag"`
	// Rate is the rent per bag per month agreed for this lot.
	Rate     Paise     `json:"rate"`
	Note     string    `json:"note"`
	Exits    []Exit    `json:"exits"`
	Payments []Payment `json:"payments"`
}

// Exit is a release of bags from a lot, and the bill for it. Amounts are fixed
// when the bill is issued: changing the store's rates later does not rewrite a
// bill a depositor already holds.
type Exit struct {
	Bill     string `json:"bill"`
	Date     Date   `json:"date"`
	Bags     int    `json:"bags"`
	Period   Period `json:"period"`
	Rate     Paise  `json:"rate"`
	Rent     Paise  `json:"rent"`
	Handling Paise  `json:"handling"`
	TaxBP    int64  `json:"taxBP"`
	Tax      Paise  `json:"tax"`
	Total    Paise  `json:"total"`
	Note     string `json:"note"`
	// Voided bills keep their number so the series has no unexplained gaps;
	// their bags go back into store and their amount no longer counts.
	Voided bool `json:"voided"`
}

// Payment is money received from the depositor against the lot — an advance
// or a settlement.
type Payment struct {
	Date   Date   `json:"date"`
	Amount Paise  `json:"amount"`
	Note   string `json:"note"`
}

// Book is the whole store: settings, chambers, lots and the two number series.
type Book struct {
	Settings    Settings  `json:"settings"`
	Chambers    []Chamber `json:"chambers"`
	Lots        []Lot     `json:"lots"`
	NextReceipt int       `json:"nextReceipt"`
	NextBill    int       `json:"nextBill"`
}

// New gives an empty book with default terms.
func New() *Book {
	b := &Book{}
	b.Normalise()
	return b
}

// Normalise fills defaults and nil slices after loading a file, so the rest of
// the code never has to ask whether something is there.
func (b *Book) Normalise() {
	if b.Settings.Terms.Rounding == "" {
		b.Settings.Terms = DefaultTerms()
	}
	if b.Settings.Terms.HalfMonthDays == 0 {
		b.Settings.Terms.HalfMonthDays = 15
	}
	if b.Chambers == nil {
		b.Chambers = []Chamber{}
	}
	if b.Lots == nil {
		b.Lots = []Lot{}
	}
	for i := range b.Lots {
		if b.Lots[i].Exits == nil {
			b.Lots[i].Exits = []Exit{}
		}
		if b.Lots[i].Payments == nil {
			b.Lots[i].Payments = []Payment{}
		}
	}
	if b.NextReceipt < 1 {
		b.NextReceipt = 1
	}
	if b.NextBill < 1 {
		b.NextBill = 1
	}
}

// ---------- settings ----------

// SetSettings validates and stores new settings.
func (b *Book) SetSettings(s Settings) error {
	s.Name = strings.TrimSpace(s.Name)
	if err := s.Terms.Validate(); err != nil {
		return err
	}
	if s.DefaultRate < 0 || s.DefaultRate > MaxRatePerBagMon {
		return fmt.Errorf("the default rate must be between ₹0 and %s a bag a month", MaxRatePerBagMon)
	}
	if s.HandlingPerBag < 0 || s.HandlingPerBag > MaxRatePerBagMon {
		return fmt.Errorf("the handling charge must be between ₹0 and %s a bag", MaxRatePerBagMon)
	}
	if s.TaxBP < 0 || s.TaxBP > MaxTaxBP {
		return errors.New("the tax rate must be between 0% and 28%")
	}
	b.Settings = s
	return nil
}

// ---------- chambers ----------

func (b *Book) chamberIndex(id string) int {
	for i, c := range b.Chambers {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// Chamber finds a chamber by id.
func (b *Book) Chamber(id string) (Chamber, bool) {
	if i := b.chamberIndex(id); i >= 0 {
		return b.Chambers[i], true
	}
	return Chamber{}, false
}

// PutChamber adds a chamber or changes one. A chamber's capacity cannot be cut
// below what is already in it at its fullest.
func (b *Book) PutChamber(c Chamber) error {
	c.ID = strings.TrimSpace(c.ID)
	c.Name = strings.TrimSpace(c.Name)
	if c.ID == "" {
		return errors.New("a chamber needs a short id, such as C1")
	}
	if len(c.ID) > 20 || strings.ContainsAny(c.ID, " ,\"\n") {
		return errors.New("a chamber id is up to 20 characters with no spaces or commas")
	}
	if c.Name == "" {
		c.Name = c.ID
	}
	if c.CapacityBags < 1 || c.CapacityBags > MaxBags {
		return fmt.Errorf("chamber %s needs a capacity between 1 and %d bags", c.ID, MaxBags)
	}
	if peak, on := b.PeakOccupancy(c.ID, nil); peak > c.CapacityBags {
		return fmt.Errorf("chamber %s held %d bags on %s; its capacity cannot be set to %d", c.ID, peak, on.Display(), c.CapacityBags)
	}
	if i := b.chamberIndex(c.ID); i >= 0 {
		b.Chambers[i] = c
		return nil
	}
	b.Chambers = append(b.Chambers, c)
	sort.SliceStable(b.Chambers, func(i, j int) bool { return b.Chambers[i].ID < b.Chambers[j].ID })
	return nil
}

// DeleteChamber removes a chamber that no lot has ever been stored in.
func (b *Book) DeleteChamber(id string) error {
	i := b.chamberIndex(id)
	if i < 0 {
		return fmt.Errorf("there is no chamber %q", id)
	}
	for _, l := range b.Lots {
		if l.ChamberID == id {
			return fmt.Errorf("chamber %s has lot %s booked to it and cannot be deleted", id, l.Receipt)
		}
	}
	b.Chambers = append(b.Chambers[:i], b.Chambers[i+1:]...)
	return nil
}

// ---------- lots ----------

func (b *Book) lotIndex(receipt string) int {
	for i, l := range b.Lots {
		if l.Receipt == receipt {
			return i
		}
	}
	return -1
}

// Lot finds a lot by its receipt number.
func (b *Book) Lot(receipt string) (Lot, bool) {
	if i := b.lotIndex(receipt); i >= 0 {
		return b.Lots[i], true
	}
	return Lot{}, false
}

func (l *Lot) tidy() {
	l.Owner.Name = strings.TrimSpace(l.Owner.Name)
	l.Owner.Phone = strings.TrimSpace(l.Owner.Phone)
	l.Owner.Address = strings.TrimSpace(l.Owner.Address)
	l.Commodity = strings.TrimSpace(l.Commodity)
	l.Variety = strings.TrimSpace(l.Variety)
	l.Grade = strings.TrimSpace(l.Grade)
	l.Marks = strings.TrimSpace(l.Marks)
	l.ChamberID = strings.TrimSpace(l.ChamberID)
}

func (b *Book) validateLot(l Lot) error {
	if l.Owner.Name == "" {
		return errors.New("a lot needs the depositor's name")
	}
	if l.Commodity == "" {
		return errors.New("a lot needs a commodity, such as Potato")
	}
	if _, ok := b.Chamber(l.ChamberID); !ok {
		return fmt.Errorf("there is no chamber %q; add it under Chambers first", l.ChamberID)
	}
	if l.InDate.Zero() {
		return errors.New("a lot needs the date it came in")
	}
	if l.BagsIn < 1 || l.BagsIn > MaxBags {
		return fmt.Errorf("bags in must be between 1 and %d", MaxBags)
	}
	if l.KgPerBag < 0 || l.KgPerBag > MaxKgPerBag {
		return fmt.Errorf("weight per bag must be between 0 and %d kg", MaxKgPerBag)
	}
	if l.Rate < 0 || l.Rate > MaxRatePerBagMon {
		return fmt.Errorf("the rent must be between ₹0 and %s a bag a month", MaxRatePerBagMon)
	}
	return nil
}

// AddLot books a new deposit in, gives it the next receipt number and returns
// it. It is refused if it would put the chamber over capacity on any day.
func (b *Book) AddLot(l Lot) (Lot, error) {
	l.tidy()
	l.Exits, l.Payments = []Exit{}, []Payment{}
	if err := b.validateLot(l); err != nil {
		return Lot{}, err
	}
	if err := b.checkCapacity(l.ChamberID, &l); err != nil {
		return Lot{}, err
	}
	l.Receipt = fmt.Sprintf("R-%04d", b.NextReceipt)
	b.NextReceipt++
	b.Lots = append(b.Lots, l)
	return l, nil
}

// UpdateLot corrects a lot's details. The receipt number, the exits and the
// payments are kept from the book; everything else comes from the edit. The
// bags in cannot drop below the bags already released, and the in date cannot
// move after the first release.
func (b *Book) UpdateLot(edit Lot) (Lot, error) {
	i := b.lotIndex(edit.Receipt)
	if i < 0 {
		return Lot{}, fmt.Errorf("there is no lot %q", edit.Receipt)
	}
	old := b.Lots[i]
	edit.tidy()
	edit.Exits, edit.Payments = old.Exits, old.Payments
	if err := b.validateLot(edit); err != nil {
		return Lot{}, err
	}
	if out := edit.BagsOut(); edit.BagsIn < out {
		return Lot{}, fmt.Errorf("%d bags have already been released from %s; bags in cannot be %d", out, edit.Receipt, edit.BagsIn)
	}
	for _, e := range edit.Exits {
		if !e.Voided && e.Date.Before(edit.InDate) {
			return Lot{}, fmt.Errorf("bill %s on %s is before that in date", e.Bill, e.Date.Display())
		}
	}
	b.Lots[i] = edit
	if err := b.checkCapacity(edit.ChamberID, nil); err != nil {
		b.Lots[i] = old
		return Lot{}, err
	}
	return edit, nil
}

// DeleteLot removes a lot booked in error. Once a bill or a payment exists the
// lot is part of the money trail and cannot be deleted.
func (b *Book) DeleteLot(receipt string) error {
	i := b.lotIndex(receipt)
	if i < 0 {
		return fmt.Errorf("there is no lot %q", receipt)
	}
	if len(b.Lots[i].Exits) > 0 || len(b.Lots[i].Payments) > 0 {
		return fmt.Errorf("lot %s has bills or payments against it and cannot be deleted", receipt)
	}
	b.Lots = append(b.Lots[:i], b.Lots[i+1:]...)
	return nil
}

// BagsOut is the bags released by bills that stand.
func (l Lot) BagsOut() int {
	n := 0
	for _, e := range l.Exits {
		if !e.Voided {
			n += e.Bags
		}
	}
	return n
}

// BagsOutBy is the bags released on or before a date.
func (l Lot) BagsOutBy(d Date) int {
	n := 0
	for _, e := range l.Exits {
		if !e.Voided && !e.Date.After(d) {
			n += e.Bags
		}
	}
	return n
}

// BalanceOn is the bags of this lot physically in store at the end of a day:
// zero before it came in.
func (l Lot) BalanceOn(d Date) int {
	if d.Before(l.InDate) {
		return 0
	}
	return l.BagsIn - l.BagsOutBy(d)
}

// ---------- exits and bills ----------

// QuoteExit prices a release without saving it: the bill that would be issued
// for these bags on this date.
func (b *Book) QuoteExit(receipt string, date Date, bags int) (Exit, error) {
	i := b.lotIndex(receipt)
	if i < 0 {
		return Exit{}, fmt.Errorf("there is no lot %q", receipt)
	}
	l := b.Lots[i]
	if date.Zero() {
		return Exit{}, errors.New("a release needs a date")
	}
	if date.Before(l.InDate) {
		return Exit{}, fmt.Errorf("lot %s came in on %s; it cannot leave before that", receipt, l.InDate.Display())
	}
	if bags < 1 {
		return Exit{}, errors.New("release at least one bag")
	}
	// Bags still in store after every release already booked, whatever its
	// date, so a back-dated release cannot oversell the lot.
	if left := l.BagsIn - l.BagsOut(); bags > left {
		return Exit{}, fmt.Errorf("lot %s has %d bags left; %d cannot be released", receipt, left, bags)
	}
	period, err := b.Settings.Terms.Chargeable(l.InDate, date)
	if err != nil {
		return Exit{}, err
	}
	e := Exit{Date: date, Bags: bags, Period: period, Rate: l.Rate, TaxBP: b.Settings.TaxBP}
	e.Rent = RentFor(bags, l.Rate, period)
	e.Handling = Paise(int64(bags) * int64(b.Settings.HandlingPerBag))
	e.Tax = percentBP(e.Rent+e.Handling, e.TaxBP)
	e.Total = e.Rent + e.Handling + e.Tax
	return e, nil
}

// Release books bags out of a lot and issues the exit bill with the next bill
// number.
func (b *Book) Release(receipt string, date Date, bags int, note string) (Exit, error) {
	e, err := b.QuoteExit(receipt, date, bags)
	if err != nil {
		return Exit{}, err
	}
	e.Note = strings.TrimSpace(note)
	e.Bill = fmt.Sprintf("B-%04d", b.NextBill)
	b.NextBill++
	i := b.lotIndex(receipt)
	b.Lots[i].Exits = append(b.Lots[i].Exits, e)
	return e, nil
}

// VoidBill cancels an exit bill issued in error. The bill keeps its number and
// is marked void; its bags count as back in store. Refused if putting them
// back would overfill the chamber.
func (b *Book) VoidBill(receipt, bill string) error {
	i := b.lotIndex(receipt)
	if i < 0 {
		return fmt.Errorf("there is no lot %q", receipt)
	}
	for j, e := range b.Lots[i].Exits {
		if e.Bill != bill {
			continue
		}
		if e.Voided {
			return fmt.Errorf("bill %s is already void", bill)
		}
		b.Lots[i].Exits[j].Voided = true
		if err := b.checkCapacity(b.Lots[i].ChamberID, nil); err != nil {
			b.Lots[i].Exits[j].Voided = false
			return err
		}
		return nil
	}
	return fmt.Errorf("lot %s has no bill %q", receipt, bill)
}

// Pay records money received against a lot.
func (b *Book) Pay(receipt string, p Payment) error {
	i := b.lotIndex(receipt)
	if i < 0 {
		return fmt.Errorf("there is no lot %q", receipt)
	}
	if p.Date.Zero() {
		return errors.New("a payment needs a date")
	}
	if p.Amount <= 0 || p.Amount > maxPaise {
		return errors.New("a payment must be more than ₹0")
	}
	p.Note = strings.TrimSpace(p.Note)
	b.Lots[i].Payments = append(b.Lots[i].Payments, p)
	return nil
}
