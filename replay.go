package main

import "math"

// Fixed, predeclared rule; no parameter fitting. Next-open entry/exit; no same-close lookahead.
// This is a single-instrument, unadjusted daily research replay, not options execution simulation.
type Replay struct {
	Trades, Wins                       int
	Return, Drawdown, Average, WinRate float64
	Ready                              bool
}

func replay(raw []dailyBar, fee float64) Replay {
	b, _ := tradedBars(raw)
	r := Replay{}
	if len(b) < 80 {
		return r
	}
	r.Ready = true
	equity, peak, total := 1., 1., 0.
	e20, e50 := b[0].Close, b[0].Close
	next := 0
	for i := 1; i < len(b); i++ {
		prev20 := e20
		e20 = ema(e20, b[i].Close, 20)
		e50 = ema(e50, b[i].Close, 50)
		if i < 50 || i < next || i+6 >= len(b) || e20 <= e50 || b[i-1].Close > prev20 || b[i].Close <= e20 {
			continue
		}
		entry, exit := b[i+1].Open, b[i+6].Open
		if !validPrice(entry) || !validPrice(exit) {
			continue
		}
		ret := exit*(1-fee)/(entry*(1+fee)) - 1
		r.Trades++
		if ret > 0 {
			r.Wins++
		}
		total += ret
		equity *= 1 + ret
		peak = math.Max(peak, equity)
		r.Drawdown = math.Max(r.Drawdown, 100*(1-equity/peak))
		next = i + 6
	}
	if r.Trades > 0 {
		r.Return = (equity - 1) * 100
		r.Average = total / float64(r.Trades) * 100
		r.WinRate = 100 * float64(r.Wins) / float64(r.Trades)
	}
	return r
}
