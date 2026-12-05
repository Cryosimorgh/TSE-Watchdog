package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func decodeFixture(t *testing.T, raw string) any {
	t.Helper()
	var v any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if e := d.Decode(&v); e != nil {
		t.Fatal(e)
	}
	return v
}
func TestDocumentedOptionSchema(t *testing.T) {
	v := decodeFixture(t, `{"instrumentOptMarketWatch":[{"insCode_C":"90000000000000001","insCode_P":"90000000000000002","uaInsCode":"35425587644337450","lval30_UA":"فملی","lVal18AFC_C":"ضملی1004","lVal18AFC_P":"طملی1004","contractSize":1000,"strikePrice":24000,"endDate":20261230,"pDrCotVal_C":3500,"pMeDem_C":3490,"pMeOf_C":3500,"qTitMeDem_C":10,"qTitMeOf_C":12,"qTotTran5J_C":1234,"qTotCap_C":4321000,"oP_C":6000,"pDrCotVal_P":500,"pMeDem_P":499,"pMeOf_P":500,"qTitMeDem_P":10,"qTitMeOf_P":12,"qTotTran5J_P":200,"oP_P":900}]}`)
	q, e := parseOptions(v)
	if e != nil || len(q) != 2 || q[0].ID != "90000000000000001" || q[0].UnderlyingID != "35425587644337450" || q[0].OI != 6000 || q[0].Volume != 1234 || q[1].Kind != "put" || q[0].Active || !q[0].AsOf.IsZero() {
		t.Fatalf("%+v %v", q, e)
	}
}
func TestTechnicalAndForecast(t *testing.T) {
	bars, e := researchDemoBars("فملی")
	if e != nil {
		t.Fatal(e)
	}
	v := analyze(bars)
	if !v.Ready || !v.Forecast.Ready || v.Forecast.Tests < 1 || v.Forecast.Bear > v.Forecast.Base || v.Forecast.Base > v.Forecast.Bull || v.RSI < 0 || v.RSI > 100 || len(v.Zones) != 2 {
		t.Fatalf("analysis failed: %+v", v.Forecast)
	}
	for i := 20; i < len(v.Points); i++ {
		if v.Points[i].Regime != analyze(bars[:i+1]).Trend {
			t.Fatalf("regime uses future data at %d", i)
		}
	}
	bars[0].NoTrades = true
	bars[0].Close = 1
	if a := analyze(bars); a.Excluded != 1 || a.N != 179 {
		t.Fatalf("non-traded record not excluded: %d", a.N)
	}
	if f := forecast(bars[:10], 5); f.Ready {
		t.Fatal("insufficient sample accepted")
	}
	r := replay(bars, .003)
	if !r.Ready || r.Wins > r.Trades || r.Drawdown < 0 {
		t.Fatalf("bad replay: %+v", r)
	}
}
func TestOptionModelRepricing(t *testing.T) {
	for _, k := range []string{"call", "put"} {
		p := bsmPrice(k, 100, 100, 30./365, .25, .02, .6)
		m := optionModel(k, 100, 100, 30./365, .25, .02, p)
		if !m.Ready || math.Abs(m.IV-.6) > 1e-7 || math.Abs(m.Price-p) > 1e-7 {
			t.Fatalf("%+v", m)
		}
	}
	if optionModel("call", 100, 100, .1, .25, 0, 150).Ready {
		t.Fatal("impossible IV accepted")
	}
}
func TestAutomaticFallbackWithoutBoard(t *testing.T) {
	b := &marketBrowser{load: func(context.Context, Config) (Snapshot, []Quote) {
		return Snapshot{Notes: []string{"board unavailable"}}, nil
	}, fetch: func(_ context.Context, u string) (any, error) {
		if strings.Contains(u, "GetInstrumentSearch") {
			return decodeFixture(t, `{"instrumentSearch":[{"insCode":"123","lVal18AFC":"فملی"}]}`), nil
		}
		bars, _ := researchDemoBars("فملی")
		out := []any{}
		for _, x := range bars {
			out = append(out, map[string]any{"dEven": strings.ReplaceAll(x.Date, "-", ""), "pClosing": x.Close, "priceFirst": x.Open, "priceMax": x.High, "priceMin": x.Low, "qTotTran5J": x.Volume})
		}
		return map[string]any{"closingPriceDaily": out}, nil
	}}
	c := defaults()
	c.ScoutSymbols = []string{"فملی"}
	v := b.view(context.Background(), c, nil, "", "")
	if len(v.ResearchRows) != 1 || v.ResearchRows[0].Symbol != "فملی" || !strings.Contains(v.Coverage, "NOT a market-wide") || v.ResearchRows[0].HasAsk {
		t.Fatalf("fallback %+v", v.ResearchRows)
	}
}
func TestNewsAndDemoResearchRoutes(t *testing.T) {
	n, e := parseRSS([]byte(`<rss><channel><item><title>Gold price</title><link>https://example.com/a</link><pubDate>Tue, 01 Dec 2026 12:00:00 GMT</pubDate></item><item><title>bad</title><link>javascript:bad</link></item></channel></rss>`), "fixture")
	if e != nil || len(n) != 1 || n[0].Topic != "Commodities" {
		t.Fatal(n, e)
	}
	codal, e := parseCodal(decodeFixture(t, `{"Letters":[{"Title":"گزارش","Symbol":"فملی","PublishDateTime":"1405/09/10","Url":"/Reports/a"}]}`))
	if e != nil || len(codal) != 1 || codal[0].Symbol != "فملی" {
		t.Fatal(codal, e)
	}
	s, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	mux := dashboardRoutes(&App{}, s, true, defaults())
	for path, markers := range map[string][]string{"/research": {"Automatically ranked candidates", "SYNTHETIC DEMO", "فملی"}, "/research?symbol=فملی&view=advanced": {"research-chart", "data-tech=", "5-session empirical scenarios", "Historical strategy replay"}, "/news": {"News & catalysts", "Demo mode", "LLM research assistant"}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()
		for _, m := range markers {
			if !strings.Contains(body, m) {
				t.Fatalf("%s missing %q", path, m)
			}
		}
		if w.Code != 200 || strings.Contains(body, "ZgotmplZ") {
			t.Fatalf("render %s", path)
		}
	}
	if len(s.previous(false)) != 0 {
		t.Fatal("demo leaked")
	}
}
func TestCompletedBars(t *testing.T) {
	n := time.Date(2026, 12, 2, 10, 0, 0, 0, tehran)
	b := []dailyBar{{Date: "2026-12-01", Close: 10}, {Date: "2026-12-02", Close: 20}}
	if len(completedBars(b, defaults(), n)) != 1 {
		t.Fatal("partial session leaked")
	}
}
func TestLegacyBoardUndated(t *testing.T) {
	row := strings.Join([]string{"123", "ISIN", "فملی", "Company", "123000", "100", "102", "103", "10", "1000", "103000", "99", "104", "100", "0", "0", "0", "1", "27", "105", "95", "0", "300", "0", "0", "N1"}, ",")
	q, e := parseLegacy("x@y@" + row + "@123,1,1,1,102,103,10,20@0")
	if e != nil || len(q) != 1 || q[0].Bid != 102 || q[0].Active || !q[0].AsOf.IsZero() {
		t.Fatal(q, e)
	}
}
