package main

import (
	"math"
	"sort"
	"time"
)

type IVSample struct {
	Day    string
	At     time.Time
	IV, OI float64
}
type IVStats struct {
	N                                int
	Rank, Percentile, Last, OIChange float64
	Ready, HasOIChange               bool
}

// One verified observation per contract per session; no comparison across
// different contract terms or expiration series.
func (l *Ledger) recordIV(s Snapshot, other []Quote, c Config, now time.Time) error {
	if l == nil || s.Demo || c.ModelRate == nil || c.ModelYield == nil || !session(now, c) {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.data.Demo {
		return nil
	}
	d := copyLedger(l.data)
	if d.IVHistory == nil {
		d.IVHistory = map[string][]IVSample{}
	}
	shares := map[string]Quote{}
	dups := map[string]bool{}
	for _, q := range s.Quotes {
		if q.Kind == "share" {
			k := norm(q.Symbol)
			if _, ok := shares[k]; ok {
				dups[k] = true
			}
			shares[k] = q
		}
	}
	total := 0
	for _, h := range d.IVHistory {
		total += len(h)
	}
	changed := false
	seen := map[string]bool{}
	day := scanDay(now)
	for _, q := range s.Quotes {
		if q.Kind == "share" || !validCode(q.ID) || seen[q.ID] || !verifiedBook(q, other, c, now) {
			continue
		}
		seen[q.ID] = true
		u, ok := shares[norm(q.Underlying)]
		if !ok || dups[norm(q.Underlying)] || !verifiedBook(u, other, c, now) {
			continue
		}
		key := ivKey(q)
		h := d.IVHistory[key]
		if len(h) > 0 && h[len(h)-1].Day >= day {
			continue
		}
		if total >= 40000 || len(h) == 0 && len(d.IVHistory) >= 5000 {
			continue
		}
		m := modelFor(q, u, c, now)
		if !m.Ready {
			continue
		}
		h = append(h, IVSample{day, q.AsOf, m.IV, q.OI})
		if len(h) > 252 {
			h = h[len(h)-252:]
		}
		d.IVHistory[key] = h
		total++
		changed = true
	}
	if changed {
		return l.commit(d)
	}
	return nil
}
func ivKey(q Quote) string {
	return q.ID + ":" + q.Kind + ":" + norm(q.Underlying) + ":" + scanDay(q.Expiry) + ":" + fcsv(q.Strike) + ":" + fcsv(q.Multiplier)
}
func ivStats(h []IVSample) IVStats {
	x := IVStats{N: len(h)}
	if len(h) == 0 {
		return x
	}
	last := h[len(h)-1]
	x.Last = last.IV * 100
	if len(h) > 1 && last.OI > 0 && h[len(h)-2].OI > 0 {
		x.OIChange = pctChange(last.OI, h[len(h)-2].OI)
		x.HasOIChange = true
	}
	if len(h) < 20 {
		return x
	}
	a := []float64{}
	for _, p := range h {
		if validPrice(p.IV) {
			a = append(a, p.IV)
		}
	}
	if len(a) < 20 {
		return x
	}
	sort.Float64s(a)
	lo, hi := a[0], a[len(a)-1]
	if hi-lo <= 1e-12 {
		return x
	}
	x.Rank = 100 * (last.IV - lo) / (hi - lo)
	n := 0
	for _, p := range a {
		if p <= last.IV {
			n++
		}
	}
	x.Percentile = 100 * float64(n) / float64(len(a))
	x.Ready = !math.IsNaN(x.Rank)
	return x
}
