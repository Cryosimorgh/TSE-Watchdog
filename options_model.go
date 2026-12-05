package main

import (
	"math"
	"time"
)

type ModelResult struct {
	Ready                                             bool
	IV, Delta, Gamma, Theta, Vega, Price, Rate, Yield float64
	Reason                                            string
}

func cdf(x float64) float64 { return .5 * (1 + math.Erf(x/math.Sqrt2)) }
func pdf(x float64) float64 { return math.Exp(-x*x/2) / math.Sqrt(2*math.Pi) }
func bsmPrice(kind string, s, k, t, r, q, vol float64) float64 {
	if t <= 0 {
		return intrinsic(kind, s, k)
	}
	a, b := s*math.Exp(-q*t), k*math.Exp(-r*t)
	if vol <= 0 {
		if kind == "put" {
			return math.Max(b-a, 0)
		}
		return math.Max(a-b, 0)
	}
	d1 := (math.Log(s/k) + (r-q+.5*vol*vol)*t) / (vol * math.Sqrt(t))
	d2 := d1 - vol*math.Sqrt(t)
	if kind == "put" {
		return b*cdf(-d2) - a*cdf(-d1)
	}
	return a*cdf(d1) - b*cdf(d2)
}
func optionModel(kind string, s, k, t, r, q, p float64) ModelResult {
	m := ModelResult{Rate: r, Yield: q, Reason: "Model inconsistent with input price or insufficient inputs."}
	if !validPrice(s) || !validPrice(k) || !validPrice(t) || !validPrice(p) || (kind != "call" && kind != "put") || math.IsNaN(r) || math.IsNaN(q) || math.Abs(r) > 2 || q < 0 || q > 2 {
		return m
	}
	lo, hi := 0., .5
	floor := bsmPrice(kind, s, k, t, r, q, 0)
	upper := s * math.Exp(-q*t)
	if kind == "put" {
		upper = k * math.Exp(-r*t)
	}
	if p <= floor || p >= upper {
		return m
	}
	for hi < 64 && bsmPrice(kind, s, k, t, r, q, hi) < p {
		hi *= 2
	}
	if bsmPrice(kind, s, k, t, r, q, hi) < p {
		return m
	}
	for i := 0; i < 100; i++ {
		mid := (lo + hi) / 2
		if bsmPrice(kind, s, k, t, r, q, mid) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	v := (lo + hi) / 2
	price := bsmPrice(kind, s, k, t, r, q, v)
	if math.Abs(price-p) > 1e-7*math.Max(1, p) || v <= 0 {
		return m
	}
	d1 := (math.Log(s/k) + (r-q+.5*v*v)*t) / (v * math.Sqrt(t))
	d2 := d1 - v*math.Sqrt(t)
	a, b := math.Exp(-q*t), math.Exp(-r*t)
	delta := a * cdf(d1)
	theta := -s*a*pdf(d1)*v/(2*math.Sqrt(t)) + q*s*a*cdf(d1) - r*k*b*cdf(d2)
	if kind == "put" {
		delta = a * (cdf(d1) - 1)
		theta = -s*a*pdf(d1)*v/(2*math.Sqrt(t)) - q*s*a*cdf(-d1) + r*k*b*cdf(-d2)
	}
	return ModelResult{true, v, delta, a * pdf(d1) / (s * v * math.Sqrt(t)), theta / 365, s * a * pdf(d1) * math.Sqrt(t) / 100, price, r, q, "European continuous-rate model; IV from midpoint, theta per calendar day, vega per +1 volatility percentage point. Not a forecast."}
}
func modelFor(q, u Quote, c Config, now time.Time) ModelResult {
	if c.ModelRate == nil || c.ModelYield == nil {
		return ModelResult{Reason: "Set explicit annual decimal ModelRate and ModelYield to enable illustrative IV/Greeks."}
	}
	if !fresh(q, now, c) || !fresh(u, now, c) || !q.Active || !u.Active || math.Abs(q.AsOf.Sub(u.AsOf).Seconds()) > 60 || q.Expiry.Sub(now) < 14*24*time.Hour || math.IsInf(spread(q), 0) || spread(q) > 5 {
		return ModelResult{Reason: "Fresh synchronized active spot and two-sided book with ≥14 days required; no IV from undated data."}
	}
	return optionModel(q.Kind, u.Last, q.Strike, q.Expiry.Sub(now).Hours()/(365*24), *c.ModelRate, *c.ModelYield, (q.Ask+q.Bid)/2)
}
