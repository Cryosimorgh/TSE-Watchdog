package main

import (
	"context"
	"math"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRiskRankPrefersDownsideAdjusted(t *testing.T) {
	rows := []ResearchRow{{Symbol: "volatile", Kind: "share", Outcome: Outcome{Ready: true, High: 50, Median: -5, Low: -45, WilsonLow: 20}}, {Symbol: "balanced", Kind: "share", Outcome: Outcome{Ready: true, High: 12, Median: 4, Low: -4, WilsonLow: 60}}, {Symbol: "unknown", Score: 100}}
	rankResearch(rows)
	if rows[0].Symbol != "balanced" || rows[2].Symbol != "unknown" {
		t.Fatal(rows)
	}
	a := rows[0]
	a.Kind = "call"
	a.Terms = true
	a.HasAsk = false
	a.Days = 30
	if riskRank(a) >= rows[0].RiskRank {
		t.Fatal("missing book not penalized")
	}
}
func strategyFixture(n int) []dailyBar {
	b := []dailyBar{}
	for i := 0; i < n; i++ {
		v := 100 * math.Pow(1.02, float64(i))
		b = append(b, dailyBar{Date: time.Date(2025, 1, i+1, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), Close: v, Open: v * .99, High: v * 1.001, Low: v * .98, Volume: 1000})
	}
	return b
}
func TestStrategyTemporalSplit(t *testing.T) {
	b := strategyFixture(200)
	r, d := evaluateStrategies(b, analyze(b), .003)
	if d != b[130].Date || r[1].Train < 1 || r[1].Test < 1 || r[1].TestWins != r[1].Test || r[1].HasFactor || r[1].Brier >= r[1].Baseline {
		t.Fatalf("%+v %s", r, d)
	}
	before := r[1]
	for i := 130; i < len(b); i++ {
		b[i].Close = 100
		b[i].Open = 100
		b[i].High = 101
		b[i].Low = 99
	}
	r, _ = evaluateStrategies(b, analyze(b), .003)
	if r[1].Train != before.Train || r[1].TrainWins != before.TrainWins {
		t.Fatal("holdout contaminated training")
	}
	small, _ := evaluateStrategies(b[:30], analyze(b[:30]), .003)
	if small[1].Test != 0 || small[1].Signal != "Insufficient history" {
		t.Fatal(small)
	}
}
func TestLedgerPersistenceAndPortfolio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "intel.json")
	l, e := openLedger(path, false)
	if e != nil {
		t.Fatal(e)
	}
	now := testTime()
	c := defaults()
	p := Position{Symbol: "ضملی1004", Underlying: "فملی", Kind: "call", Book: "actual", Qty: 2, Multiplier: 1000, Strike: 24000, Entry: 3300, EntryFee: 1000, EntryAt: now.AddDate(0, 0, -1), Expiry: now.AddDate(0, 0, 29), Note: "actual"}
	if e = l.addPosition(p, now); e != nil {
		t.Fatal(e)
	}
	q := Quote{ID: "123", Symbol: p.Symbol, Underlying: p.Underlying, Kind: p.Kind, Strike: p.Strike, Multiplier: p.Multiplier, Expiry: p.Expiry, Last: 4000, Bid: 4000, Ask: 4010, BidSize: 2, AskSize: 10, Active: true, AsOf: now, Source: "fixture"}
	if e = l.captureBrowse(Snapshot{Quotes: []Quote{q}}, c, now); e != nil {
		t.Fatal(e)
	}
	v := portfolioView(l.snapshot(), c, now)
	if len(v.Rows) != 1 || !v.Rows[0].Marked || v.Rows[0].Cost != 6601000 || v.Rows[0].Unrealized != 1375000 || !v.Rows[0].OverBudget {
		t.Fatalf("%+v", v.Rows)
	}
	if portfolioView(l.snapshot(), c, now.Add(5*time.Minute)).Rows[0].Marked {
		t.Fatal("stale mark")
	}
	if e = l.closePosition(v.Rows[0].ID, 4000, 2000, now, now); e != nil {
		t.Fatal(e)
	}
	l, e = openLedger(path, false)
	if e != nil {
		t.Fatal(e)
	}
	v = portfolioView(l.snapshot(), c, now)
	if v.ActualRealized != 1397000 || v.ActualCost != 0 || v.PaperRealized != 0 {
		t.Fatalf("%+v", v)
	}
	if l.closePosition(v.Rows[0].ID, 4000, 0, now, now) == nil {
		t.Fatal("double exit")
	}
	if _, e = openLedger(path, true); e == nil {
		t.Fatal("demo/live mixed")
	}
	demo, _ := openLedger("", true)
	if demo.addPosition(p, now) == nil {
		t.Fatal("actual position accepted in demo")
	}
}
func TestCatalogFallbackAndHealth(t *testing.T) {
	l, _ := openLedger("", false)
	now := testTime()
	c := defaults()
	q := demo(now).Quotes[0]
	q.ID = "123"
	q.Source = "fixture"
	if e := l.captureBrowse(Snapshot{Quotes: []Quote{q}}, c, now); e != nil {
		t.Fatal(e)
	}
	q2 := q
	q2.AsOf = time.Time{}
	q2.Last += 100
	l.lastCatalog = time.Time{}
	l.captureBrowse(Snapshot{Quotes: []Quote{q2}}, c, now.Add(time.Minute))
	if got := l.snapshot().Catalog[quoteKey(q)]; !got.AsOf.Equal(q.AsOf) || got.Last != q.Last {
		t.Fatal("undated replaced dated")
	}
	l.lastCatalog = time.Time{}
	b := &marketBrowser{ledger: l, load: func(context.Context, Config) (Snapshot, []Quote) { return Snapshot{Notes: []string{"board down"}}, nil }}
	s, _, _ := b.latest(context.Background(), c, nil)
	if len(s.Quotes) != 1 || !strings.Contains(strings.Join(s.Notes, " "), "persistent catalog") || l.snapshot().Health.Total != 0 {
		t.Fatalf("%+v %+v", s, l.snapshot().Health)
	}
}
func TestSignalObservationNotTrade(t *testing.T) {
	l, _ := openLedger("", false)
	now := testTime()
	c := defaults()
	q := Quote{ID: "123", Symbol: "فملی", Kind: "share", Last: 26000, Ask: 26010, Bid: 25990, BidSize: 100, AskSize: 100, Volume: 1000, Active: true, Source: "first", AsOf: now}
	other := q
	other.Source = "second"
	s := Snapshot{Quotes: []Quote{q}}
	r := Report{Rows: []Row{{Symbol: q.Symbol, Underlying: q.Symbol, Kind: "share", Status: "WAIT", Reason: "price checks pass; manual news, fees, trading permission and execution review required", Verified: true, RR: 2.5, EntryLow: 25900, EntryMax: 26100, Stop: 25000, Target1: 28000, Target2: 30000}}}
	if e := l.observe(s, nil, r, c, now); e != nil {
		t.Fatal(e)
	}
	if len(l.snapshot().Signals) != 0 {
		t.Fatal("unverified logged")
	}
	if e := l.observe(s, []Quote{other}, r, c, now); e != nil {
		t.Fatal(e)
	}
	l.observe(s, []Quote{other}, r, c, now)
	if len(l.snapshot().Signals) != 1 {
		t.Fatal("duplicate or missing")
	}
	later := now.Add(time.Minute)
	q.Last = 30000
	q.Bid = 29990
	q.Ask = 30010
	q.AsOf = later
	other = q
	other.Source = "second"
	s.Quotes[0] = q
	l.observe(s, []Quote{other}, Report{}, c, later)
	d := l.snapshot()
	if d.Signals[0].Status != "Target 2 observed" || len(d.Positions) != 0 || d.Signals[0].ObservedSpot != 30000 {
		t.Fatalf("%+v", d.Signals)
	}
	if overviewView(d).Targets != 1 {
		t.Fatal("wrong count")
	}
}
func TestOptionLabNetPayoff(t *testing.T) {
	v, e := calculateLab(OptionLab{Kind: "put", Spot: 100, Strike: 110, Premium: 10, Multiplier: 1000, Contracts: 2, Fee: 0, Model: true, Days: 30, Remaining: 0, Vol: .3, Rate: .2, Yield: 0})
	if e != nil || !v.Ready || v.Cost != 20000 || v.BreakEven != 100 || v.Scenarios[4].Net != 0 || v.Scenarios[4].ModelReturn != 0 || v.Scenarios[8].Return != -100 {
		t.Fatalf("%+v %v", v, e)
	}
	v, e = calculateLab(OptionLab{Kind: "call", Spot: 100, Strike: 100, Premium: 10, Multiplier: 1000, Contracts: 1, Fee: .01})
	if e != nil || math.Abs(v.BreakEven-(100+10.1/.99)) > 1e-8 {
		t.Fatal(v, e)
	}
	if _, e = calculateLab(OptionLab{Kind: "call", Spot: 100, Strike: 100, Premium: 10, Multiplier: 1000, Contracts: 1, Fee: .01, Model: true, Days: 10, Remaining: 11, Vol: .2}); e == nil {
		t.Fatal("invalid scenario accepted")
	}
}
func TestEventGroups(t *testing.T) {
	x := []NewsItem{{Title: "Same", URL: "https://codal.ir/report", Source: "CODAL", Date: "1405/09/01"}, {Title: "Same", URL: "https://press.test/news", Source: "Press"}, {Title: "Same", URL: "https://press.test/news", Source: "Press"}, {Title: "Another", URL: "https://fakecodal.ir/news", Source: "CODAL"}}
	v := eventClusters(x)
	if len(v) != 2 || v[0].Sources != 2 || !v[0].HasOfficial || v[0].Dated != 1 || v[1].HasOfficial {
		t.Fatalf("%+v", v)
	}
}
func TestIntelligenceRoutes(t *testing.T) {
	l, _ := openLedger("", true)
	s, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	m := dashboardRoutes(&App{ledger: l}, s, true, defaults())
	for path, marker := range map[string]string{"/overview": "Persistent instrument catalog", "/options": "Strike and expiry matrix", "/signals": "Watch-candidate outcome ledger", "/portfolio": "Portfolio &amp; paper journal", "/options-lab?calculate=1&kind=call&spot=100&strike=100&premium=10&multiplier=1000&contracts=2&fee=0": "Spot shock scenarios", "/research?symbol=فملی&view=advanced": "Historical strategy replay", "/research": "Ranked shares", "/news": "Event evidence"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://127.0.0.1:8080"+path, nil)
		r.RemoteAddr = "127.0.0.1:3456"
		m.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), marker) || strings.Contains(w.Body.String(), "ZgotmplZ") {
			t.Fatalf("%s code=%d marker=%q body=%s", path, w.Code, marker, w.Body.String())
		}
	}
	form := url.Values{"action": {"add"}, "token": {"bad"}, "symbol": {"فملی"}, "kind": {"share"}, "book": {"paper"}, "qty": {"100"}, "entry": {"26000"}, "entrydate": {"2026-12-01"}}
	post := func() int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/portfolio", strings.NewReader(form.Encode()))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w.Code
	}
	if post() != 403 {
		t.Fatal("csrf")
	}
	form.Set("token", l.token)
	if post() != 303 || len(l.snapshot().Positions) != 1 {
		t.Fatal("valid post")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://127.0.0.1:8080/export/portfolio.csv", nil)
	r.RemoteAddr = "192.0.2.1:3333"
	m.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("remote private CSV")
	}
	w = httptest.NewRecorder()
	r.RemoteAddr = "127.0.0.1:1234"
	m.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "فملی") || !strings.Contains(w.Body.String(), "cost_toman") {
		t.Fatal("csv", w.Body.String())
	}
}
func TestChainComparison(t *testing.T) {
	now := testTime()
	c := defaults()
	s := researchDemoBoard()
	s = demo(now)
	d := LedgerData{Demo: false, Catalog: map[string]Quote{}}
	updateCatalog(&d, s)
	v := chainView(d, c, now, "خودرو")
	if len(v.Rows) != 2 || !v.Rows[0].HasPayoff || v.Rows[0].Model.Ready || v.Rows[0].OIBar != 100 {
		t.Fatalf("%+v", v)
	}
	v = chainView(d, c, now.AddDate(0, 0, 90), "خودرو")
	if len(v.Rows) != 0 {
		t.Fatal("expired options included")
	}
}
