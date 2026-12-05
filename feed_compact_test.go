package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMarketWatchCompactFields(t *testing.T) {
	raw := `{"marketwatch":[{"insCode":"35425587644337450","lva":"فملي","yVal":"300","pDrCotVal":26000,"pClosing":25800,"pmn":25000,"pmx":27000,"py":25500,"blDs":[{"number":2,"pMeDem":25000},{"number":1,"pMeDem":25990,"pMeOf":26000,"qTitMeDem":10,"qTitMeOf":20}]},{"insCode":"123","lva":"excluded","yVal":"999","pDrCotVal":100}]}`
	var v any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	qs, err := parseStocks(v)
	if err != nil || len(qs) != 1 {
		t.Fatalf("compact board: %v %v", qs, err)
	}
	q := qs[0]
	if q.Symbol != norm("فملي") || q.ID != "35425587644337450" || q.Last != 26000 || q.Close != 25800 || q.Low != 25000 || q.High != 27000 || q.Prev != 25500 || q.Bid != 25990 || q.Ask != 26000 || q.BidSize != 10 || q.AskSize != 20 {
		t.Fatalf("compact fields not mapped: %+v", q)
	}
	if !q.AsOf.IsZero() || q.Active {
		t.Fatal("undated/unknown-state quote must not be promoted to live")
	}
}

func TestMarketWatchRejectDiagnostics(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(`{"marketwatch":[{"insCode":"123","yVal":"300","pDrCotVal":100}]}`), &v); err != nil {
		t.Fatal(err)
	}
	_, err := parseStocks(v)
	if err == nil || !strings.Contains(err.Error(), "missing symbol=1") {
		t.Fatalf("missing diagnostic: %v", err)
	}
}
