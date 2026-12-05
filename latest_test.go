package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLatestLookupWithoutArchive(t *testing.T) {
	store, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer store.close()
	calls := 0
	b := &marketBrowser{load: func(context.Context, Config) (Snapshot, []Quote) {
		calls++
		return Snapshot{Notes: []string{"empty closed board"}}, nil
	}, fetch: func(_ context.Context, u string) (any, error) {
		raw := ""
		if strings.Contains(u, "GetInstrumentSearch/") {
			raw = `{"instrumentSearch":[{"insCode":35425587644337450,"lVal18AFC":"ضملت9041"}]}`
		} else if strings.Contains(u, "GetClosingPriceDailyList/35425587644337450/400") {
			raw = `{"closingPriceDaily":[{"dEven":20261202,"pClosing":115,"pDrCotVal":116},{"dEven":20261201,"pClosing":105,"pDrCotVal":104,"priceFirst":100,"priceMin":98,"priceMax":108,"qTotTran5J":20000}]}`
		} else {
			return nil, fmt.Errorf("unexpected URL %s", u)
		}
		var v any
		d := json.NewDecoder(strings.NewReader(raw))
		d.UseNumber()
		err := d.Decode(&v)
		return v, err
	}}
	c := defaults()
	c.Holidays = []string{scanDay(time.Now())}
	v := b.view(context.Background(), c, store, "ضملت9041", "2026-12-01")
	if v.Daily == nil || v.Daily.Close != 105 || len(v.Points) != 1 || v.Selected != nil || !strings.Contains(v.MarketState, "Outside") {
		t.Fatalf("bad historical lookup: %+v", v)
	}
	v = b.view(context.Background(), c, store, "ضملت9041", "")
	if v.Daily == nil || v.Daily.Close != 115 || len(v.Points) != 2 || calls != 1 {
		t.Fatalf("bad latest lookup: %+v", v)
	}
	v = b.view(context.Background(), c, store, "ضملت9041", "2026-11-30")
	if v.Daily != nil || v.HistoryError == "" || len(v.Points) != 0 {
		t.Fatalf("wrong date substituted: %+v", v)
	}
	w := httptest.NewRecorder()
	latestHandler(b, store, c)(w, httptest.NewRequest("GET", "/browse?symbol=ضملت9041&date=2026-12-01&view=advanced", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Daily close") || !strings.Contains(w.Body.String(), "105") || strings.Contains(w.Body.String(), "ZgotmplZ") {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(store.previous(false)) != 0 {
		t.Fatal("browsing contaminated trading archive")
	}
}

func TestLatestFallbackPreservesTimestamp(t *testing.T) {
	n := testTime()
	q := demo(n).Quotes[0]
	q.Source = "fixture"
	calls := 0
	b := &marketBrowser{load: func(context.Context, Config) (Snapshot, []Quote) {
		calls++
		if calls == 1 {
			return Snapshot{Quotes: []Quote{q}}, nil
		}
		return Snapshot{Notes: []string{"HTTP 403"}}, nil
	}}
	b.latest(context.Background(), defaults(), nil)
	b.checked = time.Now().Add(-2 * time.Minute)
	s, _, _ := b.latest(context.Background(), defaults(), nil)
	if len(s.Quotes) != 1 || !s.Quotes[0].AsOf.Equal(n) || !strings.Contains(strings.Join(s.Notes, " "), "previous cached") {
		t.Fatalf("fallback: %+v", s)
	}
}
