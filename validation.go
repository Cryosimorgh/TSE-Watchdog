package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Each bar is labeled with the last observed trading date in its bucket. The
// incomplete last bucket is withheld by default, not treated as a full period.
func resampleBars(raw []dailyBar, period string) []dailyBar {
	bars, _ := tradedBars(raw)
	out := []dailyBar{}
	key := ""
	for _, b := range bars {
		d, e := time.Parse("2006-01-02", b.Date)
		if e != nil {
			continue
		}
		k := d.Format("2006-01")
		if period == "week" { // Tehran Saturday-start week
			offset := (int(d.Weekday()) + 1) % 7
			k = d.AddDate(0, 0, -offset).Format("2006-01-02")
		}
		if k != key {
			out = append(out, b)
			key = k
			continue
		}
		x := &out[len(out)-1]
		x.Date = b.Date
		x.Close = b.Close
		x.Last = b.Last
		x.High = math.Max(x.High, b.High)
		if b.Low > 0 && (x.Low == 0 || b.Low < x.Low) {
			x.Low = b.Low
		}
		x.Volume += b.Volume
	}
	if len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out
}

type TimeframeMetric struct {
	Name, Date, Trend string
	Count             int
	Last, Return, RSI float64
	HasReturn, HasRSI bool
}

func timeframe(name string, b []dailyBar) TimeframeMetric {
	x := TimeframeMetric{Name: name, Count: len(b), Trend: "Insufficient history"}
	if len(b) == 0 {
		return x
	}
	x.Date = b[len(b)-1].Date
	x.Last = b[len(b)-1].Close
	if len(b) >= 2 {
		x.Return = pctChange(x.Last, b[len(b)-2].Close)
		x.HasReturn = true
	}
	t := analyze(b)
	if len(b) >= 50 {
		x.Trend = t.Trend
	}
	if len(t.Points) > 0 && t.Points[len(t.Points)-1].RSIReady {
		x.RSI = t.RSI
		x.HasRSI = true
	}
	return x
}

type ReplayTrade struct {
	Symbol, Strategy, Signal, Entry, Exit string
	In, Out, Net                          float64
}

func replayTrades(symbol string, raw []dailyBar, fee, slip float64) []ReplayTrade {
	b, _ := tradedBars(raw)
	t := analyze(b)
	names := []string{"EMA reclaim", "Breakout", "RSI recovery"}
	out := []ReplayTrade{}
	for k, name := range names {
		next := 0
		for i := 50; i+6 < len(b); i++ {
			if i < next || !strategySignal(k, b, t.Points, i) {
				continue
			}
			a, z := b[i+1].Open, b[i+6].Open
			if !validPrice(a) || !validPrice(z) {
				continue
			}
			a *= 1 + slip
			z *= 1 - slip
			out = append(out, ReplayTrade{symbol, name, b[i].Date, b[i+1].Date, b[i+6].Date, a, z, 100 * (z*(1-fee)/(a*(1+fee)) - 1)})
			next = i + 6
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Exit < out[j].Exit })
	return out
}

type CalibrationBin struct {
	Band         string
	N, Wins      int
	Mean, Actual float64
}
type Fold struct {
	Name, Start, End               string
	Train, Test, Wins              int
	Brier, Baseline, LogLoss, Mean float64
	Ready                          bool
}
type Validation struct {
	Folds      []Fold
	Bins       []CalibrationBin
	Trades     int
	Drift      float64
	DriftReady bool
	Message    string
}

// Shared chronological date boundaries across assets. Labels must have exited
// before the fold begins. The final fold is never used to choose parameters.
func validateMulti(trades []ReplayTrade, dates []string) Validation {
	v := Validation{Message: "Research only: unadjusted histories, conditional next-open fills, correlated assets and no independently validated execution. Trade probability withheld."}
	seen := map[string]bool{}
	ds := []string{}
	for _, d := range dates {
		if !seen[d] {
			seen[d] = true
			ds = append(ds, d)
		}
	}
	sort.Strings(ds)
	if len(ds) < 100 {
		return v
	}
	bins := [5]CalibrationBin{}
	for i := range bins {
		bins[i].Band = fmt.Sprintf("%d–%d%%", i*20, (i+1)*20)
	}
	for k := 0; k < 4; k++ {
		start := ds[len(ds)*(50+k*10)/100]
		end := "9999-12-31"
		if k < 3 {
			end = ds[len(ds)*(60+k*10)/100]
		}
		f := Fold{Name: fmt.Sprintf("Walk-forward %d", k+1), Start: start, End: end}
		if k == 3 {
			f.Name = "Untouched final diagnostic"
		}
		n, w := map[string]int{}, map[string]int{}
		for _, x := range trades {
			if x.Exit < start {
				n[x.Strategy]++
				f.Train++
				if x.Net > 0 {
					w[x.Strategy]++
				}
			}
		}
		for _, x := range trades {
			if x.Signal < start || x.Exit >= end || n[x.Strategy] < 10 {
				continue
			}
			p := float64(w[x.Strategy]+1) / float64(n[x.Strategy]+2)
			y := 0.
			if x.Net > 0 {
				y = 1
				f.Wins++
			}
			f.Test++
			f.Brier += (p - y) * (p - y)
			f.Baseline += (.5 - y) * (.5 - y)
			f.LogLoss -= y*math.Log(p) + (1-y)*math.Log(1-p)
			f.Mean += x.Net
			j := int(p * 5)
			if j > 4 {
				j = 4
			}
			bins[j].N++
			bins[j].Wins += int(y)
			bins[j].Mean += p * 100
		}
		if f.Test > 0 {
			d := float64(f.Test)
			f.Brier /= d
			f.Baseline /= d
			f.LogLoss /= d
			f.Mean /= d
			f.Ready = true
			v.Trades += f.Test
		}
		v.Folds = append(v.Folds, f)
	}
	for _, b := range bins {
		if b.N > 0 {
			b.Mean /= float64(b.N)
			b.Actual = 100 * float64(b.Wins) / float64(b.N)
			v.Bins = append(v.Bins, b)
		}
	}
	if len(v.Folds) == 4 {
		a, z := v.Folds[0], v.Folds[3]
		if a.Test >= 20 && z.Test >= 20 {
			v.Drift = z.Brier - a.Brier
			v.DriftReady = true
		}
	}
	return v
}
func historicalVol(raw []dailyBar) (float64, bool) {
	b, _ := tradedBars(raw)
	if len(b) < 21 {
		return 0, false
	}
	b = b[len(b)-21:]
	r := []float64{}
	for i := 1; i < len(b); i++ {
		r = append(r, math.Log(b[i].Close/b[i-1].Close))
	}
	a := avg(r)
	s := 0.
	for _, x := range r {
		s += (x - a) * (x - a)
	}
	return math.Sqrt(s / float64(len(r)-1) * 252), true
}

// Correlation uses matching dates only and consecutive aligned observations.
func returnCorrelation(a, b []dailyBar) (float64, int, bool) {
	aa, _ := tradedBars(a)
	bb, _ := tradedBars(b)
	m := map[string]float64{}
	for _, x := range bb {
		m[x.Date] = x.Close
	}
	x, y := []float64{}, []float64{}
	prevA, prevB := 0., 0.
	for _, p := range aa {
		q, ok := m[p.Date]
		if !ok {
			continue
		}
		if prevA > 0 && prevB > 0 {
			x = append(x, math.Log(p.Close/prevA))
			y = append(y, math.Log(q/prevB))
		}
		prevA, prevB = p.Close, q
	}
	if len(x) < 20 {
		return 0, len(x), false
	}
	mx, my := avg(x), avg(y)
	sx, sy, xy := 0., 0., 0.
	for i := range x {
		dx, dy := x[i]-mx, y[i]-my
		sx += dx * dx
		sy += dy * dy
		xy += dx * dy
	}
	if sx*sy <= 0 {
		return 0, len(x), false
	}
	return xy / math.Sqrt(sx*sy), len(x), true
}
