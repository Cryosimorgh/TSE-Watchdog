package main

import (
	"fmt"
	"math"
	"time"
)

const intelligenceVersion = "v0.7-fixed-rules-1"

type Evidence struct{ Name, Stance, Detail string }
type StrategyResult struct {
	Name, Signal                                                      string
	Train, TrainWins, Test, TestWins                                  int
	Rate, Low, High, Brier, Baseline, Average, Drawdown, ProfitFactor float64
	HasFactor                                                         bool
}
type Intelligence struct {
	Votes                   []Evidence
	Strategies              []StrategyResult
	Warnings                []string
	Version, SplitDate      string
	Momentum50, Momentum100 float64
	Has50, Has100           bool
}

func wilson(w, n int) (float64, float64) {
	if n <= 0 {
		return 0, 0
	}
	p := float64(w) / float64(n)
	z := 1.96
	d := 1 + z*z/float64(n)
	mid := (p + z*z/(2*float64(n))) / d
	h := z * math.Sqrt(p*(1-p)/float64(n)+z*z/(4*float64(n*n))) / d
	return 100 * math.Max(0, mid-h), 100 * math.Min(1, mid+h)
}
func strategySignal(k int, b []dailyBar, p []TechPoint, i int) bool {
	if i < 50 || i >= len(b) || len(p) != len(b) {
		return false
	}
	switch k {
	case 0:
		return p[i].EMA20 > p[i].EMA50 && b[i-1].Close <= p[i-1].EMA20 && b[i].Close > p[i].EMA20
	case 1:
		hi := 0.
		for j := i - 20; j < i; j++ {
			if !validPrice(b[j].High) {
				return false
			}
			hi = math.Max(hi, b[j].High)
		}
		return b[i].Close > hi && p[i].EMA20 > p[i].EMA50
	case 2:
		return p[i-1].RSIReady && p[i].RSIReady && p[i-1].RSI < 30 && p[i].RSI >= 30
	}
	return false
}

// Fixed rules, chronologically separated, no trades crossing the split. The test
// set is never used to choose a strategy or fit parameters. No calibrated odds.
func evaluateStrategies(raw []dailyBar, t Technical, fee float64) ([]StrategyResult, string) {
	b, _ := tradedBars(raw)
	p := t.Points
	split := len(b) * 65 / 100
	date := ""
	if split < len(b) {
		date = b[split].Date
	}
	names := []string{"EMA20 reclaim", "20-bar breakout", "RSI recovery"}
	out := []StrategyResult{}
	for k, name := range names {
		r := StrategyResult{Name: name, Signal: "No trigger"}
		if len(b) < 51 || len(p) != len(b) {
			r.Signal = "Insufficient history"
			out = append(out, r)
			continue
		}
		if strategySignal(k, b, p, len(b)-1) {
			r.Signal = "Historical close trigger"
		}
		next := 0
		testRet := []float64{}
		for i := 50; i+6 < len(b); i++ {
			if i < next || !strategySignal(k, b, p, i) {
				continue
			}
			end := i + 6
			if i < split && end >= split {
				continue
			}
			entry, exit := b[i+1].Open, b[end].Open
			if !validPrice(entry) || !validPrice(exit) {
				continue
			}
			ret := exit*(1-fee)/(entry*(1+fee)) - 1
			if math.IsNaN(ret) || math.IsInf(ret, 0) {
				continue
			}
			next = end
			if i < split {
				r.Train++
				if ret > 0 {
					r.TrainWins++
				}
			} else {
				testRet = append(testRet, ret)
			}
		}
		r.Test = len(testRet)
		eq, peak, wins, losses := 1., 1., 0., 0.
		pred := (float64(r.TrainWins) + 1) / (float64(r.Train) + 2)
		for _, ret := range testRet {
			y := 0.
			if ret > 0 {
				r.TestWins++
				y = 1
				wins += ret
			} else {
				losses -= ret
			}
			r.Brier += (pred - y) * (pred - y)
			r.Average += ret * 100
			eq *= 1 + ret
			peak = math.Max(peak, eq)
			r.Drawdown = math.Max(r.Drawdown, 100*(1-eq/peak))
		}
		if r.Test > 0 {
			r.Rate = 100 * float64(r.TestWins) / float64(r.Test)
			r.Low, r.High = wilson(r.TestWins, r.Test)
			r.Average /= float64(r.Test)
			r.Brier /= float64(r.Test)
			r.Baseline = .25
		}
		if losses > 0 {
			r.HasFactor = true
			r.ProfitFactor = wins / losses
		}
		out = append(out, r)
	}
	return out, date
}
func council(raw []dailyBar, t Technical, o Outcome, q *Quote, c Config, now time.Time) Intelligence {
	b, _ := tradedBars(raw)
	a := Intelligence{Version: intelligenceVersion}
	a.Strategies, a.SplitDate = evaluateStrategies(b, t, c.FeeRate)
	add := func(n, s, d string) { a.Votes = append(a.Votes, Evidence{n, s, d}) }
	if t.N >= 50 {
		stance := "Mixed"
		if t.Trend == "rise" {
			stance = "Bullish"
		} else if t.Trend == "fall" {
			stance = "Bearish"
		}
		add("Trend", stance, "Completed daily close relative to EMA20/50. Not an intraday confirmation.")
	} else {
		add("Trend", "Unknown", "Insufficient traded observations.")
	}
	if t.N >= 15 {
		s := "Mixed"
		if t.RSI > 70 {
			s = "Caution"
			a.Warnings = append(a.Warnings, "RSI above 70: momentum is extended; do not chase.")
		} else if t.RSI < 30 {
			s = "Caution"
			a.Warnings = append(a.Warnings, "RSI below 30 is not selling exhaustion.")
		}
		add("Momentum", s, fmt.Sprintf("RSI %.1f; 20-observation return %+.1f%% where available.", t.RSI, t.Momentum))
	} else {
		add("Momentum", "Unknown", "RSI warm-up.")
	}
	if t.RVOL > 0 {
		add("Volume", "Observed", fmt.Sprintf("%.2fx prior daily volume; direction of order flow not inferred.", t.RVOL))
	} else {
		add("Volume", "Unknown", "No valid reference volume.")
	}
	if o.Ready {
		s := "Mixed"
		if o.Median < 0 {
			s = "Caution"
			a.Warnings = append(a.Warnings, "Median historical net return is negative.")
		}
		if -o.Low > o.High {
			a.Warnings = append(a.Warnings, "Adverse historical tail exceeds favorable tail.")
		}
		add("Statistical outcomes", s, fmt.Sprintf("P10 %+.1f%%, P50 %+.1f%%, P90 %+.1f%%; %d non-overlapping periods.", o.Low, o.Median, o.High, o.Samples))
	} else {
		add("Statistical outcomes", "Unknown", "Not enough history.")
	}
	if q != nil && fresh(*q, now, c) && q.Active && spread(*q) >= 0 && spread(*q) <= 5 && session(now, c) {
		add("Execution", "Observed", "Single-source fresh book; independent agreement and execution still unconfirmed.")
	} else {
		add("Execution", "Unknown", "No usable contemporaneous active book; no entry confirmation.")
	}
	add("Fundamentals", "Unknown", "Point-in-time valuation not validated; current metadata is insufficient.")
	add("Order flow", "Unknown", "No independently verified absorption or queue history.")
	add("News / catalysts", "Unknown", "Review linked news and original disclosures; headline presence is not a directional vote.")
	for _, s := range a.Strategies {
		if s.Signal == "Historical close trigger" {
			add(s.Name, "Bullish hypothesis", "Fixed historical trigger only; inspect separate holdout results.")
		}
	}
	if len(b) > 50 {
		a.Has50 = true
		a.Momentum50 = pctChange(b[len(b)-1].Close, b[len(b)-51].Close)
	}
	if len(b) > 100 {
		a.Has100 = true
		a.Momentum100 = pctChange(b[len(b)-1].Close, b[len(b)-101].Close)
	}
	a.Warnings = append(a.Warnings, "Trade-specific probability withheld: unadjusted daily data, unverified execution and insufficient calibration.")
	return a
}
func riskRank(r ResearchRow) float64 {
	o := r.Outcome
	if !o.Ready {
		return 0
	}
	clamp := func(x, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, x)) }
	// Score units are heuristic points, not return %. Penalize large adverse tails and low conservative win-frequency bounds.
	v := clamp(o.Median, -100, 50) + .35*clamp(o.High, -100, 100) + .65*clamp(o.Low, -100, 100) + .1*(o.WilsonLow-50)
	if r.Kind == "call" || r.Kind == "put" {
		if !r.Terms || !r.HasAsk || r.Spread < 0 || r.Spread > 5 {
			v -= 15
		} else {
			v -= r.Spread
		}
		if r.Days < 20 {
			v -= 5
		}
	}
	return v
}
