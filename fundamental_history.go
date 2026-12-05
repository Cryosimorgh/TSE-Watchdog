package main

import (
	"fmt"
	"sort"
	"time"
)

// Optional point-in-time disclosures imported by the operator. No inferred
// historic EPS/NAV from today's metadata; publication and period are distinct.
type FundamentalRecord struct {
	Symbol, PeriodEnd, Source, EPSBasis string
	KnownAt                             time.Time
	EPS, NAV, Revenue, Profit           *float64
}
type FundamentalView struct {
	Record                        FundamentalRecord
	PE, Discount, Margin          float64
	HasPE, HasDiscount, HasMargin bool
}

func validateFundamentals(c Config) error {
	if len(c.FundamentalHistory) > 10000 {
		return fmt.Errorf("fundamental record limit")
	}
	for _, x := range c.FundamentalHistory {
		d, e := time.ParseInLocation("2006-01-02", x.PeriodEnd, tehran)
		if e != nil || x.Symbol == "" || x.Source == "" || x.KnownAt.IsZero() || d.After(x.KnownAt) {
			return fmt.Errorf("invalid fundamental record: %s", x.Symbol)
		}
		for _, p := range []*float64{x.EPS, x.NAV, x.Revenue, x.Profit} {
			if p != nil && (!finiteNonneg(*p) && !finiteNonneg(-*p)) {
				return fmt.Errorf("nonfinite fundamental value")
			}
		}
	}
	return nil
}
func historicalFundamentals(c Config, symbol string, cut time.Time, close float64) []FundamentalView {
	xs := []FundamentalRecord{}
	for _, x := range c.FundamentalHistory {
		if norm(x.Symbol) == norm(symbol) && !x.KnownAt.After(cut) && x.PeriodEnd <= scanDay(cut) {
			xs = append(xs, x)
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].KnownAt.After(xs[j].KnownAt) })
	if len(xs) > 20 {
		xs = xs[:20]
	}
	out := []FundamentalView{}
	for _, x := range xs {
		v := FundamentalView{Record: x}
		if x.EPS != nil && validPrice(*x.EPS) && validPrice(close) && (x.EPSBasis == "annual" || x.EPSBasis == "TTM") {
			v.PE = close / *x.EPS
			v.HasPE = true
		}
		if x.NAV != nil && validPrice(*x.NAV) && validPrice(close) {
			v.Discount = pctChange(close, *x.NAV)
			v.HasDiscount = true
		}
		if x.Revenue != nil && x.Profit != nil && validPrice(*x.Revenue) {
			v.Margin = 100 * *x.Profit / *x.Revenue
			v.HasMargin = true
		}
		out = append(out, v)
	}
	return out
}

type StressTotal struct {
	Book, Underlying                                   string
	N, Ready                                           int
	Cost, Down, Up, VolDown, VolUp, Delta, Theta, Vega float64
}

func aggregateStress(rows []StressRow, positions []Position) []StressTotal {
	by := map[string]StressTotal{}
	i := 0
	for _, p := range positions {
		if !p.ExitAt.IsZero() {
			continue
		}
		if i >= len(rows) {
			break
		}
		x := rows[i]
		i++
		k := p.Book + ":" + p.Underlying
		t := by[k]
		t.Book, t.Underlying = p.Book, p.Underlying
		t.N++
		t.Cost += x.Cost
		if x.Ready {
			t.Ready++
			t.Down += x.Down
			t.Up += x.Up
			t.VolDown += x.VolDown
			t.VolUp += x.VolUp
			t.Delta += x.Delta
			t.Theta += x.Theta
			t.Vega += x.Vega
		}
		by[k] = t
	}
	out := []StressTotal{}
	for _, x := range by {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Book+out[i].Underlying < out[j].Book+out[j].Underlying })
	return out
}
