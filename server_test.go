package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/cold-store-occupancy-rent-manager/internal/coldstore"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "books.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), path
}

func do(t *testing.T, srv http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func must(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
}

func TestEndToEndDepositReleaseAndBill(t *testing.T) {
	srv, path := newTestServer(t)

	must(t, do(t, srv, "GET", "/", nil), http.StatusOK)

	must(t, do(t, srv, "PUT", "/api/settings", map[string]any{
		"name": "Shree Cold Storage", "licenceNo": "CS/123", "defaultRate": "12",
		"handlingPerBag": "2.00", "taxPercent": "0",
		"terms": map[string]any{"rounding": "half", "halfMonthDays": 15, "minMonths": 1},
	}), http.StatusOK)
	must(t, do(t, srv, "PUT", "/api/chamber", map[string]any{"id": "C1", "name": "Chamber 1", "capacityBags": 5000}), http.StatusOK)

	rec := do(t, srv, "POST", "/api/lot", map[string]any{
		"owner": map[string]string{"name": "Ramesh Kumar", "phone": "98xxxxxx10"}, "commodity": "Potato",
		"variety": "Kufri Jyoti", "grade": "Seed", "chamberId": "C1", "inDate": "2026-02-20",
		"bagsIn": 600, "kgPerBag": 50, "rate": "12.50",
	})
	must(t, rec, http.StatusCreated)
	lot := decode[coldstore.Lot](t, rec)
	if lot.Receipt != "R-0001" || lot.Rate != 1250 {
		t.Fatalf("lot %+v", lot)
	}

	// Quote then release 200 bags on 5 May: 2m 15d → 2½ months under the half rule.
	rec = do(t, srv, "GET", "/api/quote?receipt=R-0001&date=2026-05-05&bags=200", nil)
	must(t, rec, http.StatusOK)
	quote := decode[coldstore.Exit](t, rec)
	// 200 × ₹12.50 × 2.5 = ₹6,250; handling ₹400.
	if quote.Rent != 6_250_00 || quote.Handling != 400_00 || quote.Total != 6_650_00 || quote.Bill != "" {
		t.Fatalf("quote %+v", quote)
	}
	rec = do(t, srv, "POST", "/api/release", map[string]any{"receipt": "R-0001", "date": "2026-05-05", "bags": 200, "note": "gate pass 17"})
	must(t, rec, http.StatusCreated)
	exit := decode[coldstore.Exit](t, rec)
	if exit.Bill != "B-0001" || exit.Total != quote.Total {
		t.Fatalf("exit %+v", exit)
	}

	must(t, do(t, srv, "POST", "/api/payment", map[string]any{"receipt": "R-0001", "date": "2026-05-05", "amount": "5,000"}), http.StatusCreated)

	rec = do(t, srv, "GET", "/api/bill?receipt=R-0001&bill=B-0001", nil)
	must(t, rec, http.StatusOK)
	bill := decode[coldstore.Bill](t, rec)
	if bill.BagsLeft != 400 || bill.Due != 1_650_00 || bill.Store.LicenceNo != "CS/123" {
		t.Fatalf("bill %+v", bill)
	}

	rec = do(t, srv, "GET", "/api/state?asOf=2026-05-05", nil)
	must(t, rec, http.StatusOK)
	state := decode[stateResponse](t, rec)
	if state.Store.Bags != 400 || len(state.Lines) != 1 || state.Totals.Due != 1_650_00 {
		t.Fatalf("state %+v", state)
	}
	// 400 bags left, charged as leaving 6 May: 2m 16d → 3 months → ₹15,000.
	if state.Lines[0].Accrued != 15_000_00 {
		t.Fatalf("accrued %d", state.Lines[0].Accrued)
	}

	rec = do(t, srv, "GET", "/api/register.csv?asOf=2026-05-05", nil)
	must(t, rec, http.StatusOK)
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") || !strings.Contains(rec.Body.String(), "R-0001,2026-02-20,Ramesh Kumar") {
		t.Fatalf("csv %s\n%s", ct, rec.Body.String())
	}

	rec = do(t, srv, "GET", "/api/movements?from=2026-05-05&to=2026-02-01", nil)
	must(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"ref":"B-0001"`) || !strings.Contains(rec.Body.String(), `"ref":"R-0001"`) {
		t.Fatalf("movements %s", rec.Body.String())
	}

	// The file on disk is owner-only and reloads to the same books.
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file %v %v", info, err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *coldstore.Book) {
		if l, ok := b.Lot("R-0001"); !ok || len(l.Exits) != 1 || len(l.Payments) != 1 || b.NextBill != 2 {
			t.Fatalf("reloaded %+v", l)
		}
	})
}

func TestServerRefusesBadInput(t *testing.T) {
	srv, _ := newTestServer(t)
	must(t, do(t, srv, "PUT", "/api/chamber", map[string]any{"id": "C1", "capacityBags": 100}), http.StatusOK)
	base := map[string]any{"owner": map[string]string{"name": "A"}, "commodity": "Potato", "chamberId": "C1", "inDate": "2026-03-01", "bagsIn": 10}

	cases := []struct {
		name, method, target string
		body                 any
		want                 int
	}{
		{"bad rate", "POST", "/api/lot", merge(base, "rate", "12.345"), 400},
		{"bad date", "POST", "/api/lot", merge(base, "inDate", "1/3/26"), 400},
		{"unknown field", "POST", "/api/lot", merge(base, "colour", "red"), 400},
		{"overfill", "POST", "/api/lot", merge(base, "bagsIn", 101), 400},
		{"bad tax", "PUT", "/api/settings", map[string]any{"taxPercent": "30", "terms": map[string]any{"rounding": "full"}}, 400},
		{"bad terms", "PUT", "/api/settings", map[string]any{"terms": map[string]any{"rounding": "weekly"}}, 400},
		{"no lot", "GET", "/api/lot?receipt=R-9", nil, 404},
		{"quote bags", "GET", "/api/quote?receipt=R-0001&bags=x", nil, 400},
		{"release no lot", "POST", "/api/release", map[string]any{"receipt": "R-9", "date": "2026-03-02", "bags": 1}, 400},
		{"negative payment", "POST", "/api/payment", map[string]any{"receipt": "R-0001", "date": "2026-03-02", "amount": "-5"}, 400},
		{"bad as-of", "GET", "/api/state?asOf=yesterday", nil, 400},
	}
	for _, c := range cases {
		rec := do(t, srv, c.method, c.target, c.body)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body.String())
		}
		if c.want >= 400 && !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: no error message", c.name)
		}
	}
}

func merge(m map[string]any, k string, v any) map[string]any {
	out := map[string]any{}
	for kk, vv := range m {
		out[kk] = vv
	}
	out[k] = v
	return out
}

func TestEditVoidAndDelete(t *testing.T) {
	srv, _ := newTestServer(t)
	must(t, do(t, srv, "PUT", "/api/chamber", map[string]any{"id": "C1", "capacityBags": 100}), http.StatusOK)
	must(t, do(t, srv, "POST", "/api/lot", map[string]any{"owner": map[string]string{"name": "A"}, "commodity": "Potato", "chamberId": "C1", "inDate": "2026-03-01", "bagsIn": 10, "rate": "10"}), http.StatusCreated)
	must(t, do(t, srv, "PUT", "/api/lot", map[string]any{"receipt": "R-0001", "owner": map[string]string{"name": "A. Kumar"}, "commodity": "Potato", "chamberId": "C1", "inDate": "2026-03-01", "bagsIn": 12, "rate": "10"}), http.StatusOK)
	must(t, do(t, srv, "POST", "/api/release", map[string]any{"receipt": "R-0001", "date": "2026-04-01", "bags": 12}), http.StatusCreated)
	must(t, do(t, srv, "DELETE", "/api/lot?receipt=R-0001", nil), http.StatusBadRequest)
	must(t, do(t, srv, "DELETE", "/api/chamber?id=C1", nil), http.StatusBadRequest)
	must(t, do(t, srv, "POST", "/api/void", map[string]any{"receipt": "R-0001", "bill": "B-0001"}), http.StatusOK)

	rec := do(t, srv, "GET", "/api/lot?receipt=R-0001", nil)
	must(t, rec, http.StatusOK)
	l := decode[coldstore.Lot](t, rec)
	if l.Owner.Name != "A. Kumar" || l.BagsIn != 12 || !l.Exits[0].Voided || l.BagsOut() != 0 {
		t.Fatalf("lot %+v", l)
	}
	must(t, do(t, srv, "PUT", "/api/chamber", map[string]any{"id": "C2", "capacityBags": 5}), http.StatusOK)
	must(t, do(t, srv, "DELETE", "/api/chamber?id=C2", nil), http.StatusOK)
}

func TestOpenStoreRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "books.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file must be refused, not silently replaced")
	}
	empty := filepath.Join(t.TempDir(), "missing.json")
	s, err := OpenStore(empty)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatal("opening must not create the file until something is saved")
	}
	s.Read(func(b *coldstore.Book) {
		if b.NextReceipt != 1 || b.Settings.Terms.Rounding != coldstore.RoundFullMonth {
			t.Fatalf("fresh book %+v", b)
		}
	})
}
