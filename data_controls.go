package main

import (
	"fmt"
	"math"
	"time"
)

// Explicit operator-supplied exchange exceptions. Source is a dated notice URL
// or reference. Not an automatically verified exchange calendar.
type SessionOverride struct {
	Date, Source            string
	Closed                  bool
	OpenMinute, CloseMinute int
}

func validateCalendar(c Config) error {
	if e := validateFundamentals(c); e != nil {
		return e
	}
	if e := validateEvents(c); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, x := range c.SessionOverrides {
		if _, e := time.Parse("2006-01-02", x.Date); e != nil || seen[x.Date] || x.Source == "" {
			return fmt.Errorf("invalid or duplicate session override: %s", x.Date)
		}
		seen[x.Date] = true
		if !x.Closed && (x.OpenMinute < 0 || x.CloseMinute > 1440 || x.CloseMinute <= x.OpenMinute) {
			return fmt.Errorf("invalid session minutes: %s", x.Date)
		}
	}
	return nil
}
func sessionBounds(t time.Time, c Config) (int, int, bool) {
	l := t.In(tehran)
	d := scanDay(l)
	for _, h := range c.Holidays {
		if h == d {
			return 0, 0, false
		}
	}
	for _, x := range c.SessionOverrides {
		if x.Date == d {
			return x.OpenMinute, x.CloseMinute, !x.Closed && x.Source != "" && x.OpenMinute >= 0 && x.CloseMinute <= 1440 && x.CloseMinute > x.OpenMinute
		}
	}
	return 540, 750, l.Weekday() != time.Thursday && l.Weekday() != time.Friday
}

type MicroMetric struct {
	Symbol, Source                                                string
	At                                                            time.Time
	VWAP, Imbalance, VolumeDelta, PriceMove, BidChange, AskChange float64
	HasVWAP, HasDepth, HasDelta, HasBookChange                    bool
}

// Snapshot-only statistics; changes in displayed orders are NOT fills or
// cancellations, and time gaps cannot establish uninterrupted queue duration.
func microstructure(q, prev Quote, c Config, now time.Time) MicroMetric {
	m := MicroMetric{Symbol: q.Symbol, Source: q.Source, At: q.AsOf}
	if !fresh(q, now, c) || !q.Active {
		return m
	}
	if q.Kind == "share" && validPrice(q.Volume) && validPrice(q.Turnover) {
		v := q.Turnover / q.Volume
		if validPrice(q.Low) && validPrice(q.High) && v >= q.Low && v <= q.High {
			m.VWAP = v
			m.HasVWAP = true
		}
	}
	if q.Bid > 0 && q.Ask >= q.Bid && q.BidSize > 0 && q.AskSize > 0 {
		m.Imbalance = (q.BidSize - q.AskSize) / (q.BidSize + q.AskSize)
		m.HasDepth = true
	}
	if prev.Source == q.Source && norm(prev.Symbol) == norm(q.Symbol) && prev.ID == q.ID && prev.Active && prev.AsOf.Before(q.AsOf) && scanDay(prev.AsOf) == scanDay(q.AsOf) && q.Volume >= prev.Volume && validPrice(prev.Last) && validPrice(q.Last) {
		m.HasDelta = true
		m.VolumeDelta = q.Volume - prev.Volume
		m.PriceMove = pctChange(q.Last, prev.Last)
		if q.Bid == prev.Bid && q.Ask == prev.Ask && m.HasDepth && prev.BidSize > 0 && prev.AskSize > 0 {
			m.HasBookChange = true
			m.BidChange = q.BidSize - prev.BidSize
			m.AskChange = q.AskSize - prev.AskSize
		}
	}
	return m
}

type SectorMetric struct {
	Sector              string
	Count, Up, Down     int
	Mean, TurnoverToman float64
}

// User-supplied sector mappings are explicit. Dated board quotes only; no
// undated legacy board is allowed to masquerade as current sector rotation.
func sectorStats(qs []Quote, sectors map[string]string, day string) []SectorMetric {
	m := map[string]SectorMetric{}
	seen := map[string]bool{}
	for _, q := range qs {
		s := sectors[norm(q.Symbol)]
		if s == "" || q.Kind != "share" || q.AsOf.IsZero() || scanDay(q.AsOf) != day || !validPrice(q.Last) || !validPrice(q.Prev) || seen[norm(q.Symbol)] {
			continue
		}
		seen[norm(q.Symbol)] = true
		x := m[s]
		x.Sector = s
		x.Count++
		v := pctChange(q.Last, q.Prev)
		x.Mean += v
		if v > 0 {
			x.Up++
		} else if v < 0 {
			x.Down++
		}
		if finiteNonneg(q.Turnover) {
			x.TurnoverToman += q.Turnover / 10
		}
		m[s] = x
	}
	out := []SectorMetric{}
	for _, x := range m {
		x.Mean /= float64(x.Count)
		out = append(out, x)
	}
	return out
}

type CorporateAction struct {
	Symbol, ExDate, Source string
	PriceFactor            float64
	KnownAt                time.Time
}

// Raw observations stay untouched. Back-adjust only through supplied positive
// factors known by the evaluation cut-off. No inference from gaps or dividends.
func adjustedHistory(raw []dailyBar, symbol string, actions []CorporateAction, asOf time.Time) ([]dailyBar, error) {
	b := append([]dailyBar(nil), raw...)
	seen := map[string]bool{}
	for _, x := range actions {
		if norm(x.Symbol) != norm(symbol) {
			continue
		}
		if _, e := time.Parse("2006-01-02", x.ExDate); e != nil || x.Source == "" || x.KnownAt.IsZero() || !validPrice(x.PriceFactor) || x.PriceFactor > 100 || seen[x.ExDate] {
			return nil, fmt.Errorf("invalid adjustment for %s", x.ExDate)
		}
		seen[x.ExDate] = true
		if x.KnownAt.After(asOf) || x.ExDate > scanDay(asOf) {
			continue
		}
		for i := range b {
			if b[i].Date < x.ExDate {
				p := &b[i]
				p.Close *= x.PriceFactor
				p.Open *= x.PriceFactor
				p.High *= x.PriceFactor
				p.Low *= x.PriceFactor
				p.Last *= x.PriceFactor
				if math.IsInf(p.Close, 0) {
					return nil, fmt.Errorf("adjustment overflow")
				}
			}
		}
	}
	return b, nil
}
