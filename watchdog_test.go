package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testTime() time.Time { return time.Date(2026, 12, 2, 9, 30, 0, 0, tehran) }
func TestPayoff(t *testing.T) {
	c := defaults()
	c.FeeRate = 0
	n := testTime()
	s := demo(n)
	var q, u Quote
	for _, x := range s.Quotes {
		if x.Symbol == "طهرم9033" {
			q = x
		}
		if x.Symbol == "اهرم" {
			u = x
		}
	}
	r := calculate(q, u, c.Plans[1], n, c, true, true)
	if r.Return1 != 50 || r.Return2 != 100 || r.RR != 1 || r.Contracts != 0 || r.BreakEven != 102018 {
		t.Fatalf("unexpected %+v", r)
	}
	if r.Status != "WAIT" {
		t.Fatal("must wait")
	}
	if intrinsic("call", 880, 700) != 180 || intrinsic("put", 120000, 110000) != 0 {
		t.Fatal("payoff")
	}
}
func TestFreshAndSession(t *testing.T) {
	n := testTime()
	c := defaults()
	if !session(n, c) || session(n.Add(4*time.Hour), c) || session(n.AddDate(0, 0, 1), c) {
		t.Fatal("session")
	}
	q := Quote{AsOf: n.Add(-4 * time.Minute)}
	if fresh(q, n, c) {
		t.Fatal("stale")
	}
	q.AsOf = time.Time{}
	if fresh(q, n, c) {
		t.Fatal("missing")
	}
	c.Holidays = []string{"2026-12-02"}
	if session(n, c) {
		t.Fatal("holiday")
	}
}
func TestCrossCheck(t *testing.T) {
	c := defaults()
	n := testTime()
	q := demo(n).Quotes[0]
	x := q
	x.Source = "another"
	if !corroborate(q, []Quote{x}, n, c) {
		t.Fatal("should match")
	}
	x.Ask *= 1.1
	if corroborate(q, []Quote{x}, n, c) {
		t.Fatal("conflict accepted")
	}
	if corroborate(q, []Quote{q}, n, c) {
		t.Fatal("same source accepted")
	}
	q.Bid = q.Ask
	if !math.IsInf(spread(q), 1) {
		t.Fatal("locked quote accepted")
	}
}
func TestDatabase(t *testing.T) {
	s, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	n := testTime()
	d := demo(n)
	r := build(d, nil, nil, defaults(), n)
	if len(r.Rows) == 0 {
		t.Fatal("empty demo")
	}
	if e = s.save(d, r); e != nil {
		t.Fatal(e)
	}
	if len(s.previous(true)) != len(d.Quotes) || len(s.previous(false)) != 0 {
		t.Fatal("demo isolation")
	}
	for _, x := range r.Rows {
		if x.Status != "DEMO" {
			t.Fatal("demo label")
		}
	}
	if e = page.Execute(&strings.Builder{}, r); e != nil {
		t.Fatal(e)
	}
}
func TestMissingTimestampRejected(t *testing.T) {
	n := testTime()
	d := demo(n)
	d.Demo = false
	for i := range d.Quotes {
		d.Quotes[i].AsOf = time.Time{}
	}
	r := build(d, nil, nil, defaults(), n)
	if len(r.Rows) != 0 || len(r.Liquid) != 0 {
		t.Fatal("stale displayed")
	}
}
func TestProvider(t *testing.T) {
	raw := `{"marketwatch":[{"insCode":"35425587644337450","lVal18AFC":"فملي","yVal":"300","dEven":20261202,"hEven":93000,"pl":26000,"cEtaval":"A","bestLimits":[{"number":1,"pMeDem":25990,"pMeOf":26000,"qTitMeDem":10,"qTitMeOf":20}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(raw)) }))
	defer srv.Close()
	v, e := get(context.Background(), srv.URL)
	if e != nil {
		t.Fatal(e)
	}
	q, e := parseStocks(v)
	if e != nil || len(q) != 1 || q[0].ID != "35425587644337450" || q[0].Symbol != "فملی" || q[0].AsOf != testTime() || q[0].Bid != 25990 {
		t.Fatalf("parse: %+v %v", q, e)
	}
	var j any
	json.Unmarshal([]byte(`{"wrong":[]}`), &j)
	if _, e = parseOptions(j); e == nil {
		t.Fatal("unknown schema accepted")
	}
}
