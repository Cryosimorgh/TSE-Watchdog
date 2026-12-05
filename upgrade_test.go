package main

import (
	"context"
	"encoding/csv"
	"math"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutcomeNetAndRank(t *testing.T) {
	bars := []dailyBar{}
	for i := 0; i <= 65; i++ {
		bars = append(bars, dailyBar{Date: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), Close: 100 * math.Pow(1.01, float64(i)), Volume: 100})
	}
	o := outcomes(bars, .003)
	expected := 100 * (math.Pow(1.01, 5)*.997/1.003 - 1)
	if !o.Ready || o.Samples != 13 || o.Positive != 100 || math.Abs(o.High-expected) > 1e-8 || o.WilsonLow >= 100 {
		t.Fatalf("outcome %+v", o)
	}
	if outcomes(bars[:60], .003).Ready {
		t.Fatal("insufficient data ranked")
	}
	r := []ResearchRow{{Symbol: "A", Outcome: Outcome{Ready: true, High: 2}}, {Symbol: "B", Score: 100}, {Symbol: "Z", Outcome: Outcome{Ready: true, High: 30}}}
	rankResearch(r)
	if r[0].Symbol != "Z" || r[2].Symbol != "B" {
		t.Fatal(r)
	}
}
func TestAlertPersistenceAndGates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.json")
	a, e := openAlerts(path, false)
	if e != nil {
		t.Fatal(e)
	}
	c := defaults()
	now := testTime()
	for _, x := range []PriceAlert{{Symbol: "فملی", Kind: "buy_zone", Low: 25500, High: 26500}, {Symbol: "فملی", Kind: "sell_zone", Low: 25900, High: 26100}, {Symbol: "فملی", Kind: "stop_below", Low: 26100}, {Symbol: "فملی", Kind: "stop_above", Low: 25900}} {
		if e = a.add(x); e != nil {
			t.Fatal(e)
		}
	}
	q := Quote{Symbol: "فملی", Kind: "share", AsOf: now.Add(-5 * time.Minute), Active: true, Source: "fixture", Last: 26000, Ask: 26000, Bid: 25990, AskSize: 10, BidSize: 10, Volume: 20}
	s := Snapshot{Quotes: []Quote{q}}
	if e = a.check(s, now, c); e != nil {
		t.Fatal(e)
	}
	for _, r := range a.list() {
		if !r.Triggered.IsZero() {
			t.Fatal("stale trigger")
		}
	}
	q.AsOf = now
	s.Quotes[0] = q
	s.Demo = true
	a.check(s, now, c)
	s.Demo = false
	a.check(s, now.Add(4*time.Hour), c)
	for _, r := range a.list() {
		if !r.Triggered.IsZero() {
			t.Fatal("closed/demo trigger")
		}
	}
	if e = a.check(s, now, c); e != nil {
		t.Fatal(e)
	}
	b, e := openAlerts(path, false)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range b.list() {
		if r.Triggered.IsZero() || r.Price <= 0 {
			t.Fatal("did not persist", r)
		}
	}
	b.check(s, now.Add(time.Minute), c)
	for _, r := range b.list() {
		if !r.Triggered.Equal(now) {
			t.Fatal("duplicate trigger")
		}
	}
	if e = b.remove(b.list()[0].ID); e != nil {
		t.Fatal(e)
	}
	if len(b.list()) != 3 {
		t.Fatal("delete failed")
	}
}
func TestAlertHTTPAndCSV(t *testing.T) {
	a, e := openAlerts(filepath.Join(t.TempDir(), "alert.json"), false)
	if e != nil {
		t.Fatal(e)
	}
	form := url.Values{"token": {a.token}, "symbol": {"فملی"}, "kind": {"buy_zone"}, "low": {"25000"}, "high": {"26000"}}
	r := httptest.NewRequest("POST", "/alerts", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.1:12345"
	r.Host = "localhost"
	w := httptest.NewRecorder()
	a.handler(w, r)
	if w.Code != 303 || len(a.list()) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	form.Set("token", "wrong")
	r = httptest.NewRequest("POST", "/alerts", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "127.0.0.1:12345"
	r.Host = "localhost"
	w = httptest.NewRecorder()
	a.handler(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	writeResearchCSV(w, latestView{Demo: true, ResearchRows: []ResearchRow{{Symbol: "=bad", Outcome: Outcome{Ready: true, High: 3, Samples: 12}}}})
	data, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
	if err != nil || len(data) != 2 || data[1][2] != "'=bad" || len(data[0]) != len(data[1]) {
		t.Fatal(data, err)
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), ".csv") {
		t.Fatal("missing download")
	}
}
func TestSimpleAndAdvanced(t *testing.T) {
	store, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer store.close()
	mux := dashboardRoutes(&App{}, store, true, defaults())
	for path, marker := range map[string]string{"/research": "Historical wins", "/research?symbol=فملی": "five-session outlook", "/research?symbol=فملی&view=advanced": "chart-pan", "/research?format=csv": "historical_p90_net_pct", "/research?symbol=فملی&format=csv": "open_irr", "/alerts": "Demo mode: real alerts disabled", "/export/live.csv": "entry_max_irr"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Host = "localhost"
		mux.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), marker) || strings.Contains(w.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s missing %s: %d", path, marker, w.Code)
		}
	}
}

func TestDirectAlertQuote(t *testing.T) {
	n := testTime()
	c := defaults()
	q := Quote{ID: "123", Symbol: "فملی", Kind: "share"}
	b := &marketBrowser{fetch: func(_ context.Context, u string) (any, error) {
		if strings.Contains(u, "GetClosingPriceInfo") {
			return decodeFixture(t, `{"closingPriceInfo":{"insCode":"123","dEven":20261202,"hEven":93000,"finalLastDate":20261202,"lastHEven":93000,"pDrCotVal":26000,"pClosing":26010,"qTotTran5J":1000,"instrumentState":{"cEtaval":"A","dEven":20261202}}}`), nil
		}
		return decodeFixture(t, `{"bestLimits":[{"number":1,"pMeDem":25990,"pMeOf":26000,"qTitMeDem":100,"qTitMeOf":100}]}`), nil
	}}
	v, e := directAlertQuote(context.Background(), b, q, n, c, true)
	if e != nil || !v.Active || v.Last != 26000 || v.Ask != 0 {
		t.Fatalf("undated book must not be filled: %+v %v", v, e)
	}
	if _, hit := alertPrice(PriceAlert{Symbol: q.Symbol, Kind: "buy_last_zone", Low: 25500, High: 26500}, v, n, c); !hit {
		t.Fatal("valid last zone not detected")
	}
	if _, hit := alertPrice(PriceAlert{Symbol: q.Symbol, Kind: "buy_zone", Low: 25500, High: 26500}, v, n, c); hit {
		t.Fatal("undated book triggered")
	}
	if _, e := directAlertQuote(context.Background(), b, q, n.Add(5*time.Minute), c, false); e == nil {
		t.Fatal("stale direct quote accepted")
	}
}
