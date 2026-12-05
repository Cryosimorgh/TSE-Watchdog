package main

import (
	"math"
	"net/http"
	"sort"
	"time"
)

type ChainRow struct {
	Quote
	Spread, Days, Intrinsic, Extrinsic, BreakEven, OIBar float64
	HasBook, HasPayoff, Fresh                            bool
	Model                                                ModelResult
}
type ChainView struct {
	Demo        bool
	Underlying  string
	Underlyings []string
	Rows        []ChainRow
	Total       int
	Spot        *Quote
	Note        string
}

func chainView(d LedgerData, c Config, now time.Time, under string) ChainView {
	v := ChainView{Demo: d.Demo, Underlying: norm(under)}
	qs := catalogQuotes(d)
	set := map[string]bool{}
	for _, q := range qs {
		if q.Kind != "share" && q.Underlying != "" && validPrice(q.Strike) && validPrice(q.Multiplier) && q.Expiry.After(now) {
			set[norm(q.Underlying)] = true
		}
	}
	for k := range set {
		v.Underlyings = append(v.Underlyings, k)
	}
	sort.Strings(v.Underlyings)
	if v.Underlying == "" && len(v.Underlyings) > 0 {
		v.Underlying = v.Underlyings[0]
	}
	if u, ok := uniqueQuote(qs, v.Underlying, "share", ""); ok {
		v.Spot = &u
	}
	maxOI := 0.
	for _, q := range qs {
		if q.Kind == "share" || norm(q.Underlying) != v.Underlying || !validPrice(q.Strike) || !validPrice(q.Multiplier) || !q.Expiry.After(now) {
			continue
		}
		x := ChainRow{Quote: q, Days: math.Ceil(q.Expiry.Sub(now).Hours() / 24), Fresh: !d.Demo && session(now, c) && fresh(q, now, c) && q.Active, Model: ModelResult{Reason: "No fresh synchronized quotes or explicit model assumptions."}}
		if s := spread(q); s >= 0 && !math.IsInf(s, 0) {
			x.HasBook = true
			x.Spread = s
		}
		if v.Spot != nil && !q.AsOf.IsZero() && !v.Spot.AsOf.IsZero() && math.Abs(q.AsOf.Sub(v.Spot.AsOf).Seconds()) <= 60 && validPrice(q.Ask) && validPrice(v.Spot.Last) {
			x.HasPayoff = true
			x.Intrinsic = intrinsic(q.Kind, v.Spot.Last, q.Strike)
			x.Extrinsic = q.Ask - x.Intrinsic
			x.BreakEven = q.Strike + q.Ask
			if q.Kind == "put" {
				x.BreakEven = q.Strike - q.Ask
			}
			if x.Fresh {
				x.Model = modelFor(q, *v.Spot, c, now)
			}
		}
		maxOI = math.Max(maxOI, q.OI)
		v.Rows = append(v.Rows, x)
	}
	v.Total = len(v.Rows)
	sort.SliceStable(v.Rows, func(i, j int) bool {
		a, b := v.Rows[i], v.Rows[j]
		if !a.Expiry.Equal(b.Expiry) {
			return a.Expiry.Before(b.Expiry)
		}
		if a.Strike != b.Strike {
			return a.Strike < b.Strike
		}
		return a.Kind < b.Kind
	})
	if len(v.Rows) > 500 {
		v.Rows = v.Rows[:500]
	}
	if maxOI > 0 {
		for i := range v.Rows {
			v.Rows[i].OIBar = 100 * math.Max(0, v.Rows[i].OI) / maxOI
		}
	}
	return v
}
func chainHandler(l *Ledger, c Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		renderIntel(w, "chaincompare.html", chainView(l.snapshot(), c, time.Now(), r.URL.Query().Get("underlying")))
	}
}
