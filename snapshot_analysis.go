package main

import (
	"math"
	"sort"
	"time"
)

type DepthSample struct {
	At                                                          time.Time
	Bid, Ask, BidSize, AskSize, Imbalance, Spread, Last, Volume float64
	HasBook, HasDelta                                           bool
	Delta, PriceDelta                                           float64
}

func depthSamples(scans []SavedScan, symbol string, c Config) []DepthSample {
	sort.Slice(scans, func(i, j int) bool { return scans[i].Report.At.Before(scans[j].Report.At) })
	out := []DepthSample{}
	var prev Quote
	for _, s := range scans {
		var q Quote
		found := false
		for _, x := range s.Snapshot.Quotes {
			if norm(x.Symbol) != norm(symbol) {
				continue
			}
			if found {
				found = false
				break
			}
			q = x
			found = true
		}
		if !found || q.AsOf.IsZero() || !q.AsOf.After(prev.AsOf) || !fresh(q, s.Report.At, c) || !q.Active {
			continue
		}
		x := DepthSample{At: q.AsOf, Bid: q.Bid, Ask: q.Ask, BidSize: q.BidSize, AskSize: q.AskSize, Last: q.Last, Volume: q.Volume}
		if q.Bid > 0 && q.Ask >= q.Bid && q.BidSize > 0 && q.AskSize > 0 {
			x.HasBook = true
			x.Imbalance = (q.BidSize - q.AskSize) / (q.BidSize + q.AskSize)
			x.Spread = spread(q)
		}
		if prev.Source == q.Source && prev.ID == q.ID && scanDay(prev.AsOf) == scanDay(q.AsOf) && q.Volume >= prev.Volume && validPrice(prev.Last) && validPrice(q.Last) {
			x.HasDelta = true
			x.Delta = q.Volume - prev.Volume
			x.PriceDelta = pctChange(q.Last, prev.Last)
		}
		out = append(out, x)
		prev = q
	}
	return out
}

type RelativeTimeVolume struct {
	Ready                  bool
	N                      int
	Current, Median, Ratio float64
}

func sameTimeVolume(store *Store, q Quote, now time.Time, demo bool, c Config) RelativeTimeVolume {
	x := RelativeTimeVolume{Current: q.Volume}
	if store == nil || !validCode(q.ID) || q.AsOf.IsZero() || q.Volume <= 0 {
		return x
	}
	target := q.AsOf.In(tehran)
	targetMin := target.Hour()*60 + target.Minute()
	day := target
	values := []float64{}
	for i := 0; i < 12; i++ {
		if len(values) >= 5 {
			break
		}
		day = day.AddDate(0, 0, -1)
		scans, e := store.archive(scanDay(day), demo, archiveLimit)
		if e != nil {
			continue
		}
		best := math.Inf(1)
		v := 0.
		for _, s := range scans {
			for _, p := range s.Snapshot.Quotes {
				if p.ID != q.ID || p.Symbol != q.Symbol || p.Source != q.Source || p.AsOf.IsZero() || !fresh(p, s.Report.At, c) || p.Volume <= 0 {
					continue
				}
				t := p.AsOf.In(tehran)
				diff := math.Abs(float64(t.Hour()*60 + t.Minute() - targetMin))
				if diff <= 5 && diff < best {
					best = diff
					v = p.Volume
				}
			}
		}
		if v > 0 {
			values = append(values, v)
		}
	}
	x.N = len(values)
	if len(values) >= 3 {
		x.Median = quant(values, .5)
		x.Ready = x.Median > 0
		x.Ratio = q.Volume / x.Median
	}
	return x
}
