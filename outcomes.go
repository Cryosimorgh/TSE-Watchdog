package main

import (
	"math"
	"sort"
)

// Historical unconditional five-observation holding returns, net of configured fees.
// Not a calibrated forecast of an entry/stop strategy or an option expiry outcome.
type Outcome struct {
	Ready                                                                   bool
	Reference, Low, Median, High, Min, Max, Positive, WilsonLow, WilsonHigh float64
	Samples, Wins                                                           int
	Date                                                                    string
}

func outcomes(raw []dailyBar, fee float64) Outcome {
	b, _ := tradedBars(raw)
	o := Outcome{}
	if len(b) == 0 {
		return o
	}
	o.Reference = b[len(b)-1].Close
	o.Date = b[len(b)-1].Date
	if fee < 0 || fee >= .1 || len(b) < 61 {
		return o
	}
	rr := []float64{}
	for i := len(b) - 1; i >= 5; i -= 5 {
		v := pctChange(b[i].Close*(1-fee), b[i-5].Close*(1+fee))
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		rr = append(rr, v)
		if v > 0 {
			o.Wins++
		}
	}
	o.Samples = len(rr)
	if o.Samples < 12 {
		return o
	}
	sort.Float64s(rr)
	o.Low, o.Median, o.High = quant(rr, .1), quant(rr, .5), quant(rr, .9)
	o.Min, o.Max = rr[0], rr[len(rr)-1]
	n := float64(o.Samples)
	p := float64(o.Wins) / n
	z := 1.96
	den := 1 + z*z/n
	center := (p + z*z/(2*n)) / den
	half := z * math.Sqrt(p*(1-p)/n+z*z/(4*n*n)) / den
	o.Positive = 100 * p
	o.WilsonLow = 100 * math.Max(0, center-half)
	o.WilsonHigh = 100 * math.Min(1, center+half)
	o.Ready = true
	return o
}
func rankResearch(rows []ResearchRow) {
	for i := range rows {
		rows[i].RiskRank = riskRank(rows[i])
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Outcome.Ready != b.Outcome.Ready {
			return a.Outcome.Ready
		}
		if a.Outcome.Ready && a.RiskRank != b.RiskRank {
			return a.RiskRank > b.RiskRank
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.Symbol < b.Symbol
	})
}
