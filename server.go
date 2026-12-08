package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/cold-store-occupancy-rent-manager/internal/coldstore"
)

// maxBodyBytes caps every request body; nothing the interface sends is large.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no outbound request of any kind.
//
// Every rupee figure the interface sends is a string ("1,250.50") and is parsed
// here into paise, so the browser never does money arithmetic.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/lot", s.handleGetLot)
	s.mux.HandleFunc("GET /api/quote", s.handleQuote)
	s.mux.HandleFunc("GET /api/receipt", s.handleReceipt)
	s.mux.HandleFunc("GET /api/bill", s.handleBill)
	s.mux.HandleFunc("GET /api/movements", s.handleMovements)
	s.mux.HandleFunc("GET /api/register.csv", s.handleRegisterCSV)

	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/chamber", s.handlePutChamber)
	s.mux.HandleFunc("DELETE /api/chamber", s.handleDeleteChamber)
	s.mux.HandleFunc("POST /api/lot", s.handlePostLot)
	s.mux.HandleFunc("PUT /api/lot", s.handlePutLot)
	s.mux.HandleFunc("DELETE /api/lot", s.handleDeleteLot)
	s.mux.HandleFunc("POST /api/release", s.handleRelease)
	s.mux.HandleFunc("POST /api/void", s.handleVoid)
	s.mux.HandleFunc("POST /api/payment", s.handlePayment)
}

// ---------- reads ----------

type stateResponse struct {
	Today     coldstore.Date          `json:"today"`
	AsOf      coldstore.Date          `json:"asOf"`
	DataFile  string                  `json:"dataFile"`
	Settings  coldstore.Settings      `json:"settings"`
	TermsText string                  `json:"termsText"`
	Chambers  []coldstore.ChamberLoad `json:"chambers"`
	Store     coldstore.ChamberLoad   `json:"store"`
	Lines     []coldstore.LotLine     `json:"lines"`
	Totals    coldstore.Totals        `json:"totals"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{Today: coldstore.Today(), AsOf: asOf, DataFile: s.store.Path()}
	s.store.Read(func(b *coldstore.Book) {
		out.Settings = b.Settings
		out.TermsText = b.Settings.Terms.Describe()
		out.Chambers, out.Store = b.Occupancy(asOf)
		out.Lines = b.Lines(asOf)
	})
	out.Totals = coldstore.Sum(out.Lines)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetLot(w http.ResponseWriter, r *http.Request) {
	receipt := r.URL.Query().Get("receipt")
	var (
		l  coldstore.Lot
		ok bool
	)
	s.store.Read(func(b *coldstore.Book) { l, ok = b.Lot(receipt) })
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no lot %q", receipt))
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) handleQuote(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	date, err := dateParam(r, "date")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	bags, err := strconv.Atoi(strings.TrimSpace(q.Get("bags")))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("give the number of bags as a whole number"))
		return
	}
	var e coldstore.Exit
	s.store.Read(func(b *coldstore.Book) { e, err = b.QuoteExit(q.Get("receipt"), date, bags) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	var (
		out coldstore.Receipt
		err error
	)
	s.store.Read(func(b *coldstore.Book) { out, err = b.ReceiptFor(r.URL.Query().Get("receipt")) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBill(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var (
		out coldstore.Bill
		err error
	)
	s.store.Read(func(b *coldstore.Book) { out, err = b.BillFor(q.Get("receipt"), q.Get("bill")) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMovements(w http.ResponseWriter, r *http.Request) {
	from, err := dateParam(r, "from")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	to, err := dateParam(r, "to")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if to.Before(from) {
		from, to = to, from
	}
	var out []coldstore.Movement
	s.store.Read(func(b *coldstore.Book) { out = b.Movements(from, to) })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "movements": out})
}

func (s *Server) handleRegisterCSV(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var buf strings.Builder
	s.store.Read(func(b *coldstore.Book) { err = b.WriteRegisterCSV(&buf, asOf) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cold-store-register-%s.csv"`, asOf))
	_, _ = io.WriteString(w, buf.String())
}

// ---------- writes ----------

type settingsRequest struct {
	Name           string          `json:"name"`
	Address        string          `json:"address"`
	Phone          string          `json:"phone"`
	LicenceNo      string          `json:"licenceNo"`
	WDRANo         string          `json:"wdraNo"`
	GSTIN          string          `json:"gstin"`
	Terms          coldstore.Terms `json:"terms"`
	DefaultRate    string          `json:"defaultRate"`
	HandlingPerBag string          `json:"handlingPerBag"`
	// TaxPercent is typed as a percentage with up to two decimals ("18",
	// "2.5") and held as basis points.
	TaxPercent string `json:"taxPercent"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rate, err := coldstore.ParseRupees(in.DefaultRate)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("default rate: %w", err))
		return
	}
	handling, err := coldstore.ParseRupees(in.HandlingPerBag)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("handling charge: %w", err))
		return
	}
	// A percentage with two decimals parses exactly like rupees with two
	// decimals: "18" → 1800 basis points.
	taxBP, err := coldstore.ParseRupees(strings.TrimSuffix(strings.TrimSpace(in.TaxPercent), "%"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tax rate: %w", err))
		return
	}
	settings := coldstore.Settings{
		Name: in.Name, Address: strings.TrimSpace(in.Address), Phone: strings.TrimSpace(in.Phone),
		LicenceNo: strings.TrimSpace(in.LicenceNo), WDRANo: strings.TrimSpace(in.WDRANo), GSTIN: strings.TrimSpace(in.GSTIN),
		Terms: in.Terms, DefaultRate: rate, HandlingPerBag: handling, TaxBP: int64(taxBP),
	}
	if err := s.store.Write(func(b *coldstore.Book) error { return b.SetSettings(settings) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutChamber(w http.ResponseWriter, r *http.Request) {
	var in coldstore.Chamber
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *coldstore.Book) error { return b.PutChamber(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handleDeleteChamber(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(b *coldstore.Book) error { return b.DeleteChamber(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

type lotRequest struct {
	Receipt   string          `json:"receipt"`
	Owner     coldstore.Party `json:"owner"`
	Commodity string          `json:"commodity"`
	Variety   string          `json:"variety"`
	Grade     string          `json:"grade"`
	Marks     string          `json:"marks"`
	ChamberID string          `json:"chamberId"`
	InDate    coldstore.Date  `json:"inDate"`
	BagsIn    int             `json:"bagsIn"`
	KgPerBag  int             `json:"kgPerBag"`
	Rate      string          `json:"rate"`
	Note      string          `json:"note"`
}

func (in lotRequest) lot() (coldstore.Lot, error) {
	rate, err := coldstore.ParseRupees(in.Rate)
	if err != nil {
		return coldstore.Lot{}, fmt.Errorf("rent per bag-month: %w", err)
	}
	return coldstore.Lot{
		Receipt: strings.TrimSpace(in.Receipt), Owner: in.Owner, Commodity: in.Commodity, Variety: in.Variety,
		Grade: in.Grade, Marks: in.Marks, ChamberID: in.ChamberID, InDate: in.InDate,
		BagsIn: in.BagsIn, KgPerBag: in.KgPerBag, Rate: rate, Note: strings.TrimSpace(in.Note),
	}, nil
}

func (s *Server) handlePostLot(w http.ResponseWriter, r *http.Request) {
	s.saveLot(w, r, (*coldstore.Book).AddLot, http.StatusCreated)
}

func (s *Server) handlePutLot(w http.ResponseWriter, r *http.Request) {
	s.saveLot(w, r, (*coldstore.Book).UpdateLot, http.StatusOK)
}

func (s *Server) saveLot(w http.ResponseWriter, r *http.Request, op func(*coldstore.Book, coldstore.Lot) (coldstore.Lot, error), status int) {
	var in lotRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	l, err := in.lot()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved coldstore.Lot
	if err := s.store.Write(func(b *coldstore.Book) error {
		saved, err = op(b, l)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, status, saved)
}

func (s *Server) handleDeleteLot(w http.ResponseWriter, r *http.Request) {
	receipt := r.URL.Query().Get("receipt")
	if err := s.store.Write(func(b *coldstore.Book) error { return b.DeleteLot(receipt) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": receipt})
}

type releaseRequest struct {
	Receipt string         `json:"receipt"`
	Date    coldstore.Date `json:"date"`
	Bags    int            `json:"bags"`
	Note    string         `json:"note"`
}

func (s *Server) handleRelease(w http.ResponseWriter, r *http.Request) {
	var in releaseRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e coldstore.Exit
	if err := s.store.Write(func(b *coldstore.Book) error {
		var err error
		e, err = b.Release(in.Receipt, in.Date, in.Bags, in.Note)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

type voidRequest struct {
	Receipt string `json:"receipt"`
	Bill    string `json:"bill"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in voidRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *coldstore.Book) error { return b.VoidBill(in.Receipt, in.Bill) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

type paymentRequest struct {
	Receipt string         `json:"receipt"`
	Date    coldstore.Date `json:"date"`
	Amount  string         `json:"amount"`
	Note    string         `json:"note"`
}

func (s *Server) handlePayment(w http.ResponseWriter, r *http.Request) {
	var in paymentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := coldstore.ParseRupees(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p := coldstore.Payment{Date: in.Date, Amount: amount, Note: in.Note}
	if err := s.store.Write(func(b *coldstore.Book) error { return b.Pay(in.Receipt, p) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// ---------- plumbing ----------

// dateParam reads a date from the query; absent or empty means today.
func dateParam(r *http.Request, name string) (coldstore.Date, error) {
	parsed, err := coldstore.ParseDate(r.URL.Query().Get(name))
	if err != nil {
		return coldstore.Date{}, fmt.Errorf("%s: %w", name, err)
	}
	if parsed.Zero() {
		return coldstore.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
