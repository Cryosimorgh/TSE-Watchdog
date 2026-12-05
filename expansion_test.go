package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExpansionCalendarAndActions(t *testing.T) {
	n := testTime()
	c := defaults()
	c.SessionOverrides = []SessionOverride{{Date: scanDay(n), Source: "fixture notice", OpenMinute: 540, CloseMinute: 555}}
	if validateCalendar(c) != nil || session(n, c) || !session(n.Add(-20*time.Minute), c) {
		t.Fatal("early close")
	}
	c.Holidays = []string{scanDay(n)}
	if session(n.Add(-20*time.Minute), c) {
		t.Fatal("holiday override")
	}
	b := strategyFixture(100)
	action := CorporateAction{Symbol: "X", ExDate: b[50].Date, Source: "fixture notice", PriceFactor: .5, KnownAt: n}
	a, e := adjustedHistory(b, "X", []CorporateAction{action}, n)
	if e != nil || a[0].Close != b[0].Close*.5 || a[50].Close != b[50].Close || b[0].Close != 100 {
		t.Fatal("raw/adjusted")
	}
	a, e = adjustedHistory(b, "X", []CorporateAction{action}, n.Add(-time.Hour))
	if e != nil || a[0].Close != b[0].Close {
		t.Fatal("future action leaked")
	}
}
func TestExpansionWalkForwardAndTimeframes(t *testing.T) {
	b := strategyFixture(200)
	w := resampleBars(b, "week")
	m := resampleBars(b, "month")
	if len(w) < 20 || len(m) < 5 || w[len(w)-1].Date >= b[len(b)-1].Date {
		t.Fatal("resampling")
	}
	trades := []ReplayTrade{}
	dates := []string{}
	for _, x := range b {
		dates = append(dates, x.Date)
	}
	for i := 0; i+2 < len(b); i += 2 {
		trades = append(trades, ReplayTrade{Strategy: "fixture", Symbol: "X", Signal: b[i].Date, Entry: b[i+1].Date, Exit: b[i+2].Date, Net: 2})
	}
	v := validateMulti(trades, dates)
	if len(v.Folds) != 4 || v.Trades == 0 || !v.Folds[3].Ready || v.Folds[3].Brier >= v.Folds[3].Baseline {
		t.Fatalf("%+v", v)
	}
	before := v.Folds[0]
	for i := range trades {
		if trades[i].Signal >= v.Folds[0].End {
			trades[i].Net = -99
		}
	}
	z := validateMulti(trades, dates)
	if z.Folds[0] != before {
		t.Fatal("future labels changed prior fold")
	}
	if corr, n, ok := returnCorrelation(b, b); !ok || n < 20 || math.Abs(corr-1) > 1e-9 { // monotonic exponential logs can have zero variance, use varying sample below
		for i := range b {
			b[i].Close *= 1 + .05*math.Sin(float64(i))
		}
		corr, n, ok = returnCorrelation(b, b)
		if !ok || n < 20 || math.Abs(corr-1) > 1e-9 {
			t.Fatal(corr, n, ok)
		}
	}
}
func TestExpansionPaperExecutionAndPartial(t *testing.T) {
	l, e := openLedger(filepath.Join(t.TempDir(), "ledger.json"), false)
	if e != nil {
		t.Fatal(e)
	}
	n := testTime()
	c := defaults()
	c.FeeRate = .003
	c.RequireLineage = true
	c.SourceLineage = map[string]string{"a": "origin-a", "b": "origin-b"}
	q := Quote{ID: "123", Symbol: "X", Kind: "share", Source: "a", AsOf: n, Last: 100, Bid: 99, Ask: 100, AskSize: 2, BidSize: 2, Volume: 500, Active: true}
	x := q
	x.Source = "b"
	if e = l.captureBrowse(Snapshot{Quotes: []Quote{q}}, c, n); e != nil {
		t.Fatal(e)
	}
	o := PaperOrder{Symbol: "X", Kind: "share", InstrumentID: "123", Qty: 3, Limit: 101, Deadline: n.Add(time.Hour)}
	if e = l.addPaper(o, n); e != nil {
		t.Fatal(e)
	}
	if e = l.paperObserve(Snapshot{Quotes: []Quote{q}}, []Quote{x}, c, n); e != nil {
		t.Fatal(e)
	}
	if len(l.snapshot().Positions) != 0 {
		t.Fatal("same-time fill")
	}
	q.AsOf = n.Add(time.Minute)
	x.AsOf = q.AsOf
	for _, other := range [][]Quote{nil, {x}} {
		if e = l.paperObserve(Snapshot{Quotes: []Quote{q}}, other, c, q.AsOf); e != nil {
			t.Fatal(e)
		}
	}
	d := l.snapshot()
	if len(d.Positions) != 1 || d.Positions[0].Qty != 2 || d.PaperOrders[0].Filled != 2 {
		t.Fatalf("%+v", d.PaperOrders)
	}
	if e = l.paperObserve(Snapshot{Quotes: []Quote{q}}, []Quote{x}, c, q.AsOf); e != nil || len(l.snapshot().Positions) != 1 {
		t.Fatal("duplicate fill")
	}
	id := d.Positions[0].ID
	if e = l.addPaperExit(id, "123", 1, 105, 0, n.Add(time.Hour), q.AsOf); e != nil {
		t.Fatal(e)
	}
	q.AsOf = n.Add(2 * time.Minute)
	q.Bid = 110
	q.Ask = 111
	q.Last = 110
	x = q
	x.Source = "b"
	if e = l.paperObserve(Snapshot{Quotes: []Quote{q}}, []Quote{x}, c, q.AsOf); e != nil {
		t.Fatal(e)
	}
	d = l.snapshot()
	if len(d.Positions) != 2 || d.Positions[0].Qty != 1 || d.Positions[1].Exit != 110 || d.Positions[1].Qty != 1 || d.PaperOrders[1].Filled != 1 {
		t.Fatalf("%+v %+v", d.Positions, d.PaperOrders)
	}
	if math.Abs(d.Positions[0].EntryFee+d.Positions[1].EntryFee-.6) > 1e-9 {
		t.Fatal("fee allocation")
	}
	if e = l.partialClose(id, 1, 112, .2, q.AsOf, q.AsOf); e != nil {
		t.Fatal(e)
	}
	if l.snapshot().Positions[0].Exit != 112 {
		t.Fatal("manual close")
	}
}
func TestExpansionLineageAndTrails(t *testing.T) {
	n := testTime()
	c := defaults()
	q := Quote{ID: "123", Symbol: "X", Kind: "share", Source: "a", AsOf: n, Last: 100, Bid: 99, Ask: 100, BidSize: 10, AskSize: 10, Volume: 100, Active: true}
	x := q
	x.Source = "b"
	c.RequireLineage = true
	c.SourceLineage = map[string]string{"a": "same", "b": "same"}
	if corroborate(q, []Quote{x}, n, c) {
		t.Fatal("shared lineage accepted")
	}
	c.SourceLineage["b"] = "other"
	if !corroborate(q, []Quote{x}, n, c) {
		t.Fatal("independent declaration rejected")
	}
	x.Ask = 98
	if corroborate(q, []Quote{x}, n, c) {
		t.Fatal("crossed quote")
	}
	path := filepath.Join(t.TempDir(), "alerts.json")
	a, _ := openAlerts(path, false)
	a.rules = []PriceAlert{{ID: "trail", Symbol: "X", Kind: "trailing_below", Low: 10, Created: n.Add(-time.Minute)}}
	if e := a.check(Snapshot{Quotes: []Quote{q}}, n, c); e != nil {
		t.Fatal(e)
	}
	q.Last = 120
	q.AsOf = n.Add(time.Minute)
	a.check(Snapshot{Quotes: []Quote{q}}, q.AsOf, c)
	a, e := openAlerts(path, false)
	if e != nil || a.rules[0].Peak != 120 {
		t.Fatal("peak not persisted")
	}
	q.Last = 107
	q.AsOf = n.Add(2 * time.Minute)
	a.check(Snapshot{Quotes: []Quote{q}}, q.AsOf, c)
	if a.rules[0].Triggered.IsZero() {
		t.Fatal("trailing not triggered")
	}
	q.Bid = 101
	q.Ask = 102
	if _, ok := alertPrice(PriceAlert{Symbol: "X", Kind: "break_even_bid", Low: 100}, q, q.AsOf, c); !ok {
		t.Fatal("break even")
	}
}
func TestExpansionCacheAndModules(t *testing.T) {
	dir := t.TempDir()
	h := &HistoryCache{Dir: dir}
	b := strategyFixture(100)
	now := time.Now()
	if e := h.write("123", "X", b[:70], now); e != nil {
		t.Fatal(e)
	}
	if e := h.write("123", "X", b[60:], now); e != nil {
		t.Fatal(e)
	}
	v, e := h.read("123")
	if e != nil || len(v.Bars) != 100 {
		t.Fatal(v, e)
	}
	if _, e = h.read("../secret"); e == nil {
		t.Fatal("unsafe ID")
	}
	m := CalcModule{API: 1, ID: "calc", Version: "1", Title: "Test", Operator: "return", Window: 20}
	x := evalCalc(m, "X", b)
	if !x.Ready || math.Abs(x.Value-(math.Pow(1.02, 20)-1)*100) > 1e-8 {
		t.Fatal(x)
	}
	m.Operator = "exec"
	if evalCalc(m, "X", b).Ready {
		t.Fatal("unsupported operation")
	}
	c := defaults()
	c.ModuleDir = dir
	os.Mkdir(filepath.Join(dir, "compute"), 0700)
	m.Operator = "sma"
	raw, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(dir, "compute", "a.json"), raw, 0600)
	xs, errs := computeModules(c, "X", b)
	if len(xs) != 1 || len(errs) != 0 {
		t.Fatal(xs, errs)
	}
	os.Remove(filepath.Join(dir, "compute", "a.json"))
	xs, _ = computeModules(c, "X", b)
	if len(xs) != 0 {
		t.Fatal("removed module retained")
	}
}
func TestExpansionNewsAndIV(t *testing.T) {
	items := []NewsItem{{URL: "https://example.org/a"}}
	raw := `{"perspectives":[{"role":"bullish","summary":"hypothesis","sources":[1]},{"role":"bearish","summary":"counter","sources":[1]},{"role":"risk","summary":"risk","sources":[1]}],"uncertainty":"headlines only"}`
	if _, e := validateNewsCouncil(raw, items); e != nil {
		t.Fatal(e)
	}
	if _, e := validateNewsCouncil(strings.Replace(raw, "[1]", "[2]", 1), items); e == nil {
		t.Fatal("invented citation")
	}
	if _, e := validateNewsCouncil(raw+"garbage", items); e == nil {
		t.Fatal("trailing content")
	}
	h := []IVSample{}
	for i := 0; i < 20; i++ {
		h = append(h, IVSample{IV: .1 + float64(i)*.01, OI: 100 + float64(i)})
	}
	v := ivStats(h)
	if !v.Ready || math.Abs(v.Rank-100) > 1e-8 || !v.HasOIChange {
		t.Fatal(v)
	}
	if ivStats(h[:10]).Ready {
		t.Fatal("sample gate")
	}
}
func TestExpansionReplayNoFutureAndHTTP(t *testing.T) {
	c := defaults()
	store, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer store.close()
	l, e := openLedger("", true)
	if e != nil {
		t.Fatal(e)
	}
	b := demoBrowser()
	v := marketLab(b, store, l, c, context.Background(), "فملی", "اهرم", "")
	if v.Last == nil || len(v.Frames) != 3 || len(v.ReplayDates) < 100 {
		t.Fatalf("bad replay: %s", v.Error)
	}
	cut := v.ReplayDates[100]
	past := marketLab(b, store, l, c, context.Background(), "فملی", "اهرم", cut)
	if past.Last == nil || past.Last.Date != cut || len(past.Surface) > 0 || len(past.Stress) > 0 {
		t.Fatal("replay cutoff")
	}
	for _, x := range past.Trades {
		if x.Exit > cut {
			t.Fatal("future execution")
		}
	}
	mux := dashboardRoutes(&App{ledger: l}, store, true, c)
	for _, path := range []string{"/lab", "/lab?symbol=فملی&date=" + cut, "/lab?format=csv", "/paper", "/portfolio", "/news"} {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = "localhost"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "ZgotmplZ") || (!strings.Contains(path, "format=csv") && !strings.Contains(body, "</html>")) {
			t.Fatalf("route %s %d %s", path, w.Code, body[len(body)-min(200, len(body)):])
		}
	}
}
func TestExpansionWorkspaceRevision(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ws.json")
	h := workspaceSync(p)
	call := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/workspace/sync", strings.NewReader(body))
		r.Host = "localhost"
		r.RemoteAddr = "127.0.0.1:1234"
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	v := WorkspaceEnvelope{}
	w := call("GET", "")
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	v.Data = json.RawMessage(`{"version":1,"appearance":{},"lists":[]}`)
	raw, _ := json.Marshal(v)
	if w = call("POST", string(raw)); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = call("POST", string(raw)); w.Code != 409 {
		t.Fatal("stale revision", w.Code)
	}
}

func TestExpansionFundamentalsAndReminders(t *testing.T) {
	n := testTime()
	c := defaults()
	eps, nav, rev, profit := 100., 110., 1000., 200.
	c.FundamentalHistory = []FundamentalRecord{{Symbol: "X", PeriodEnd: "2026-10-01", Source: "fixture disclosure", KnownAt: n, EPS: &eps, EPSBasis: "TTM", NAV: &nav, Revenue: &rev, Profit: &profit}}
	if validateFundamentals(c) != nil || len(historicalFundamentals(c, "X", n.Add(-time.Second), 100)) != 0 {
		t.Fatal("future disclosure")
	}
	v := historicalFundamentals(c, "X", n, 100)
	if len(v) != 1 || v[0].PE != 1 || v[0].Margin != 20 || !v[0].HasDiscount {
		t.Fatal(v)
	}
	l, e := openLedger(filepath.Join(t.TempDir(), "ledger.json"), false)
	if e != nil {
		t.Fatal(e)
	}
	p := Position{Symbol: "CALL", Underlying: "X", Kind: "call", Book: "paper", Qty: 1, Multiplier: 1000, Strike: 100, Entry: 5, EntryAt: n.Add(-24 * time.Hour), Expiry: n.AddDate(0, 0, 7)}
	if e = l.addPosition(p, n); e != nil {
		t.Fatal(e)
	}
	if e = l.reminders(n); e != nil {
		t.Fatal(e)
	}
	l.reminders(n)
	if len(l.snapshot().Reminders) != 1 {
		t.Fatal("duplicate reminder")
	}
	l.reminders(n.AddDate(0, 0, 4))
	if len(l.snapshot().Reminders) != 2 {
		t.Fatal("3 day reminder")
	}
}
