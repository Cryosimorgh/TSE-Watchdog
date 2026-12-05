package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Technical calculations use completed provider daily bars, never future bars.
// An explicitly zero-volume daily record is not a traded observation.
type TechPoint struct {
	Date                                                                 string
	Close, Open, High, Low, Volume, EMA20, EMA50, RSI, MACD, Signal, ATR float64
	Regime                                                               string
	RSIReady, MACDReady                                                  bool
}
type PriceZone struct {
	Name      string
	Low, High float64
}
type Forecast struct {
	Horizon, Samples, Tests                      int
	Bear, Base, Bull, Coverage, MAE, BaselineMAE float64
	Ready                                        bool
}
type Technical struct {
	Points                                          []TechPoint
	Zones                                           []PriceZone
	Forecast                                        Forecast
	Trend                                           string
	Last, RSI, ATR, RVOL, Momentum, EMA20, EMA50    float64
	N, Score, Excluded                              int
	Ready                                           bool
	Reasons                                         []string
	EntryLow, EntryHigh, Stop, Target1, Target2, RR float64
}

func avg(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}
func quant(x []float64, p float64) float64 {
	if len(x) == 0 {
		return 0
	}
	y := append([]float64(nil), x...)
	sort.Float64s(y)
	i := p * float64(len(y)-1)
	j := int(i)
	if j == len(y)-1 {
		return y[j]
	}
	return y[j] + (i-float64(j))*(y[j+1]-y[j])
}
func pctChange(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return 100 * (a/b - 1)
}
func ema(prev, x float64, n int) float64 { return prev + 2/(float64(n)+1)*(x-prev) }
func validPrice(x float64) bool          { return x > 0 && !math.IsNaN(x) && !math.IsInf(x, 0) }
func tradedBars(raw []dailyBar) ([]dailyBar, int) {
	out := []dailyBar{}
	excluded := 0
	for _, b := range raw {
		if !validPrice(b.Close) || b.NoTrades {
			excluded++
			continue
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, excluded
}

// Empirical log-return bands, not a probability of a winning trade. Non-overlapping samples in the training window.
func horizonReturns(b []dailyBar, h int) []float64 {
	out := []float64{}
	for i := len(b) - 1; i >= h; i -= h {
		out = append(out, math.Log(b[i].Close/b[i-h].Close))
	}
	return out
}
func forecast(b []dailyBar, h int) Forecast {
	f := Forecast{Horizon: h}
	if len(b) < h*12+1 {
		return f
	}
	r := horizonReturns(b, h)
	f.Samples = len(r)
	last := b[len(b)-1].Close
	f.Bear = last * math.Exp(quant(r, .1))
	f.Base = last * math.Exp(quant(r, .5))
	f.Bull = last * math.Exp(quant(r, .9))
	f.Ready = true
	// Expanding-window out-of-sample validation with disjoint test horizons; no lookahead.
	covered, errSum, baseline := 0., 0., 0.
	for i := h * 12; i+h < len(b); i += h {
		train := horizonReturns(b[:i+1], h)
		if len(train) < 12 {
			continue
		}
		spot := b[i].Close
		actual := b[i+h].Close
		lo, hi := spot*math.Exp(quant(train, .1)), spot*math.Exp(quant(train, .9))
		pred := spot * math.Exp(quant(train, .5))
		if actual >= lo && actual <= hi {
			covered++
		}
		errSum += math.Abs(pred/actual-1) * 100
		baseline += math.Abs(spot/actual-1) * 100
		f.Tests++
	}
	if f.Tests > 0 {
		f.Coverage = 100 * covered / float64(f.Tests)
		f.MAE = errSum / float64(f.Tests)
		f.BaselineMAE = baseline / float64(f.Tests)
	}
	return f
}
func analyze(raw []dailyBar) Technical {
	b, excluded := tradedBars(raw)
	t := Technical{N: len(b), Excluded: excluded, Trend: "Insufficient history"}
	if len(b) == 0 {
		return t
	}
	e20, e50, e12, e26, sig := b[0].Close, b[0].Close, b[0].Close, b[0].Close, 0.
	gain, loss, atr := 0., 0., 0.
	atrCount := 0
	vols := []float64{}
	highs, lows := []float64{}, []float64{}
	for i, x := range b {
		p := TechPoint{Date: x.Date, Close: x.Close, Open: x.Open, High: x.High, Low: x.Low, Volume: x.Volume, Regime: "warming up"}
		e20 = ema(e20, x.Close, 20)
		e50 = ema(e50, x.Close, 50)
		e12 = ema(e12, x.Close, 12)
		e26 = ema(e26, x.Close, 26)
		macd := e12 - e26
		sig = ema(sig, macd, 9)
		p.EMA20, p.EMA50, p.MACD, p.Signal = e20, e50, macd, sig
		p.MACDReady = i >= 34
		if i > 0 {
			prev := b[i-1].Close
			chg := x.Close - prev
			g, l := math.Max(chg, 0), math.Max(-chg, 0)
			if i <= 14 {
				gain += g / 14
				loss += l / 14
			} else {
				gain = (gain*13 + g) / 14
				loss = (loss*13 + l) / 14
			}
			if validPrice(x.High) && validPrice(x.Low) && x.High >= x.Low {
				tr := math.Max(x.High-x.Low, math.Max(math.Abs(x.High-prev), math.Abs(x.Low-prev)))
				atrCount++
				if atrCount <= 14 {
					atr += tr / 14
				} else {
					atr = (atr*13 + tr) / 14
				}
			} else {
				atr = 0
				atrCount = 0
			}
			if i >= 14 {
				p.RSIReady = true
				p.RSI = 50
				if loss > 0 {
					p.RSI = 100 - 100/(1+gain/loss)
				} else if gain > 0 {
					p.RSI = 100
				}
				if atrCount >= 14 {
					p.ATR = atr
				}
			}
		}
		if i >= 19 {
			p.Regime = "range"
			if x.Close > e20 && e20 > e50 {
				p.Regime = "rise"
			} else if x.Close < e20 && e20 < e50 {
				p.Regime = "fall"
			}
		}
		t.Points = append(t.Points, p)
		if i >= len(b)-21 && i < len(b)-1 && x.Volume > 0 {
			vols = append(vols, x.Volume)
		}
		if i >= len(b)-30 && validPrice(x.Low) && validPrice(x.High) && x.High >= x.Low {
			lows = append(lows, x.Low)
			highs = append(highs, x.High)
		}
	}
	p := t.Points[len(t.Points)-1]
	t.Last, t.RSI, t.ATR, t.EMA20, t.EMA50 = p.Close, p.RSI, p.ATR, p.EMA20, p.EMA50
	t.Trend = p.Regime
	if len(vols) >= 10 && p.Volume > 0 {
		t.RVOL = p.Volume / avg(vols)
	}
	if len(b) > 20 {
		t.Momentum = pctChange(p.Close, b[len(b)-21].Close)
	}
	t.Forecast = forecast(b, 5)
	if len(b) < 50 || p.ATR <= 0 || len(highs) < 15 {
		t.Reasons = append(t.Reasons, "Need ≥50 traded bars and valid OHLC/ATR for entry-zone research.")
		return t
	}
	// Historical 30-bar quantile bands, not guaranteed support/resistance. Require plausible non-overlapping levels.
	sup := quant(lows, .2)
	res := quant(highs, .8)
	w := .35 * p.ATR
	if sup > 0 && res > sup+2*w {
		t.Ready = true
		t.Zones = []PriceZone{{"Support hypothesis", math.Max(0, sup-w), sup + w}, {"Resistance hypothesis", res - w, res + w}}
		t.EntryLow, t.EntryHigh = math.Max(1, sup-w), sup+w
		t.Stop = math.Max(1, sup-1.5*p.ATR)
		t.Target1 = res
		t.Target2 = res + p.ATR
		risk := t.EntryHigh - t.Stop
		if risk > 0 {
			t.RR = (t.Target2 - t.EntryHigh) / risk
		}
	}
	if !t.Ready {
		t.Reasons = append(t.Reasons, "No separated support/resistance bands; no entry hypothesis.")
		return t
	}
	if t.Trend == "rise" {
		t.Score += 25
		t.Reasons = append(t.Reasons, "Close > EMA20 > EMA50.")
	} else if t.Trend == "fall" {
		t.Reasons = append(t.Reasons, "Falling regime; no bullish confirmation.")
	} else {
		t.Score += 10
		t.Reasons = append(t.Reasons, "Range regime; wait for break/retest.")
	}
	if p.RSI >= 40 && p.RSI <= 65 {
		t.Score += 15
	}
	if p.MACDReady && p.MACD > p.Signal {
		t.Score += 15
	}
	if t.RVOL >= 1.2 {
		t.Score += 15
	}
	if t.Momentum > 0 {
		t.Score += 10
	}
	if t.RR >= 2 {
		t.Score += 20
	}
	t.Reasons = append(t.Reasons, fmt.Sprintf("RSI %.1f; 20-session move %+.1f%%; historical range R/R %.2f before fees.", t.RSI, t.Momentum, t.RR))
	return t
}
func barDate(b dailyBar) time.Time {
	d, _ := time.ParseInLocation("2006-01-02", b.Date, tehran)
	return d
}

// The current session's daily row can still be provisional; use completed sessions for models.
func completedBars(b []dailyBar, c Config, now time.Time) []dailyBar {
	d := scanDay(now)
	_, end, open := sessionBounds(now, c)
	if !open || now.In(tehran).Hour()*60+now.In(tehran).Minute() < end {
		out := []dailyBar{}
		for _, p := range b {
			if p.Date < d {
				out = append(out, p)
			}
		}
		return out
	}
	out := []dailyBar{}
	for _, p := range b {
		if p.Date <= d {
			out = append(out, p)
		}
	}
	return out
}

type Breadth struct {
	Date                  string
	Up, Down, Flat, Total int
	TurnoverToman         float64
}

func marketBreadth(qs []Quote) Breadth {
	days := map[string]Breadth{}
	for _, q := range qs {
		if q.Kind != "share" || q.AsOf.IsZero() || q.Last <= 0 || q.Prev <= 0 || q.Volume <= 0 {
			continue
		}
		d := scanDay(q.AsOf)
		b := days[d]
		b.Date = d
		b.Total++
		b.TurnoverToman += math.Max(0, q.Turnover) / 10
		if q.Last > q.Prev {
			b.Up++
		} else if q.Last < q.Prev {
			b.Down++
		} else {
			b.Flat++
		}
		days[d] = b
	}
	out := Breadth{}
	for k, b := range days {
		if k > out.Date {
			out = b
		}
	}
	return out
}
