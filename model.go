package main

import (
	"math"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
)

var tehran, _ = time.LoadLocation("Asia/Tehran")

type Quote struct {
	Symbol, Underlying, Kind, ID, Source, UnderlyingID                                                                   string
	AsOf                                                                                                                 time.Time
	Expiry                                                                                                               time.Time
	Last, Close, Prev, Open, Low, High, Bid, Ask, BidSize, AskSize, Volume, Turnover, OI, Strike, Multiplier, BuyerPower float64
	Active                                                                                                               bool
}
type Snapshot struct {
	AsOf   time.Time
	Quotes []Quote
	Notes  []string
	Demo   bool
}
type Config struct {
	FundamentalHistory                         []FundamentalRecord
	HistoryCacheDir                            string
	HistoryBatch                               int
	SourceLineage                              map[string]string
	RequireLineage                             bool
	ModuleDir                                  string
	ScoutLimit, OptionScoutLimit, ScoutWorkers int
	PollSeconds                                int
	MaxAgeSeconds                              int
	FeeRate                                    float64
	QuantSharpeWeight, QuantRiskFreePerSession   float64
	PortfolioToman                             float64
	RiskFraction                               float64
	PrimaryURL                                 string
	SecondaryURL                               string
	Holidays                                   []string
	SessionOverrides                           []SessionOverride
	SectorMap                                  map[string]string
	CorporateActions                           []CorporateAction
	CalendarEvents                             []CalendarEvent
	Plans                                      []Plan
	ScoutSymbols                               []string
	NewsFeeds                                  []string
	MacroURL                                   string
	LLMModel                                   string
	LLMURL                                     string
	ModelRate, ModelYield                      *float64
}
type Plan struct {
	Symbol                                                              string
	TriggerLow, TriggerHigh, EntryLow, EntryMax, Stop, Target1, Target2 float64
}
type Row struct {
	Symbol, Underlying, Kind, Status, Reason                                                                                                                           string
	Spot, Ask, Bid, EntryLow, EntryMax, TriggerLow, TriggerHigh, Stop, Target1, Target2, Gap, Return1, Return2, RR, Spread, Intrinsic, Extrinsic, BreakEven, Contracts float64
	Score, Days                                                                                                                                                        int
	Verified                                                                                                                                                           bool
}
type Report struct {
	At           time.Time
	Demo         bool
	Notes        []string
	Rows, Liquid []Row
	Recorded RecordedMarket
}

func norm(s string) string {
	return strings.TrimSpace(strings.NewReplacer("ي", "ی", "ك", "ک", "\u200c", "").Replace(s))
}
func session(t time.Time, c Config) bool {
	lo, hi, open := sessionBounds(t, c)
	l := t.In(tehran)
	m := l.Hour()*60 + l.Minute()
	return open && m >= lo && m < hi
}
func fresh(q Quote, now time.Time, c Config) bool {
	age := now.Sub(q.AsOf)
	return !q.AsOf.IsZero() && age >= -5*time.Second && age <= time.Duration(c.MaxAgeSeconds)*time.Second && q.AsOf.In(tehran).Format("2006-01-02") == now.In(tehran).Format("2006-01-02")
}
func intrinsic(k string, s, strike float64) float64 {
	if k == "put" {
		return math.Max(strike-s, 0)
	}
	if k == "call" {
		return math.Max(s-strike, 0)
	}
	return s
}
func spread(q Quote) float64 {
	if q.Bid <= 0 || q.Ask <= q.Bid || q.BidSize <= 0 || q.AskSize <= 0 {
		return math.Inf(1)
	}
	return 200 * (q.Ask - q.Bid) / (q.Ask + q.Bid)
}
func same(a, b float64) bool { return a > 0 && b > 0 && math.Abs(a-b)/math.Max(a, b) <= .01 }
func corroborate(q Quote, others []Quote, now time.Time, c Config) bool {
	for _, x := range others {
		if c.RequireLineage && (c.SourceLineage[q.Source] == "" || c.SourceLineage[x.Source] == "" || c.SourceLineage[q.Source] == c.SourceLineage[x.Source]) {
			continue
		}
		if spread(q) >= 0 && spread(q) <= 5 && spread(x) >= 0 && spread(x) <= 5 && norm(x.Symbol) == norm(q.Symbol) && (q.ID == "" || x.ID == "" || q.ID == x.ID) && x.Source != "" && x.Source != q.Source && x.Active && fresh(x, now, c) && same(q.Last, x.Last) && same(q.Ask, x.Ask) && same(q.Bid, x.Bid) && x.BidSize > 0 && x.AskSize > 0 && math.Abs(q.AsOf.Sub(x.AsOf).Seconds()) <= 60 && q.Kind == x.Kind && q.Strike == x.Strike && q.Multiplier == x.Multiplier && q.Expiry.Equal(x.Expiry) && norm(q.Underlying) == norm(x.Underlying) {
			return true
		}
	}
	return false
}
func calculate(q, u Quote, p Plan, now time.Time, c Config, verified, confirmed bool) Row {
	r := Row{Symbol: q.Symbol, Underlying: u.Symbol, Kind: q.Kind, Status: "WAIT", Spot: u.Last, Ask: q.Ask, Bid: q.Bid, EntryLow: p.EntryLow, EntryMax: p.EntryMax, TriggerLow: p.TriggerLow, TriggerHigh: p.TriggerHigh, Stop: p.Stop, Target1: p.Target1, Target2: p.Target2, Verified: verified}
	if q.Kind != "share" {
		r.Days = int(math.Ceil(q.Expiry.Sub(now.In(tehran).Truncate(time.Second)).Hours() / 24))
		r.Intrinsic = intrinsic(q.Kind, u.Last, q.Strike)
		r.Extrinsic = q.Ask - r.Intrinsic
		r.BreakEven = q.Strike + q.Ask
		if q.Kind == "put" {
			r.BreakEven = q.Strike - q.Ask
		}
	}
	r.Spread = spread(q)
	if math.IsInf(r.Spread, 0) {
		r.Spread = -1
	}
	if p.EntryMax <= 0 || p.EntryLow <= 0 || p.EntryLow > p.EntryMax {
		r.Reason = "no valid plan"
		return r
	}
	if q.Ask > p.EntryMax {
		r.Gap = 100 * (p.EntryMax/q.Ask - 1)
	} else if q.Ask < p.EntryLow && q.Ask > 0 {
		r.Gap = 100 * (p.EntryLow/q.Ask - 1)
	}
	cost := p.EntryMax * (1 + c.FeeRate)
	risk := cost
	if q.Kind == "share" {
		risk = cost - p.Stop*(1-c.FeeRate)
		if risk <= 0 {
			r.Reason = "invalid share stop"
			return r
		}
	}
	r.Return1 = 100 * (intrinsic(q.Kind, p.Target1, q.Strike)*(1-c.FeeRate) - cost) / cost
	r.Return2 = 100 * (intrinsic(q.Kind, p.Target2, q.Strike)*(1-c.FeeRate) - cost) / cost
	r.RR = (intrinsic(q.Kind, p.Target2, q.Strike)*(1-c.FeeRate) - cost) / risk
	if q.Kind != "share" && q.Multiplier > 0 {
		r.Contracts = math.Floor(c.PortfolioToman * 10 * c.RiskFraction / (cost * q.Multiplier))
	} else if q.Kind == "share" {
		r.Contracts = math.Floor(math.Min(c.PortfolioToman*10/cost, c.PortfolioToman*10*c.RiskFraction/risk))
	}
	if q.Kind != "share" && (q.Strike <= 0 || q.Multiplier <= 0 || r.Days < 14 || r.Days > 90) {
		r.Status = "AVOID"
		r.Reason = "contract terms/duration"
		return r
	}
	if !q.Active || !u.Active || !fresh(q, now, c) || !fresh(u, now, c) || math.Abs(q.AsOf.Sub(u.AsOf).Seconds()) > 60 || r.Spread < 0 || r.Spread > 5 || q.Volume <= 0 || q.Ask <= 0 {
		r.Reason = "stale/inactive/illiquid quote"
		return r
	}
	if !session(now, c) {
		r.Reason = "outside session"
		return r
	}
	if q.Kind == "put" && u.Last >= p.Stop || q.Kind != "put" && u.Last <= p.Stop {
		r.Status = "AVOID"
		r.Reason = "underlying invalidation"
		return r
	}
	// Quality points, not win probability. Macro and independently calibrated evidence intentionally unscored.
	r.Score = 10
	if r.Spread <= 3 {
		r.Score += 10
	}
	if q.Volume >= 1000 {
		r.Score += 10
	}
	if q.Kind == "share" || r.Days >= 20 {
		r.Score += 10
	}
	if r.RR >= 2 {
		r.Score += 20
	}
	if verified {
		r.Score += 15
	}
	if confirmed {
		r.Score += 15
	}
	if !verified {
		r.Reason = "independent quote missing"
		return r
	}
	if !confirmed {
		r.Reason = "reversal not confirmed"
		return r
	}
	if r.RR < 2 {
		r.Reason = "below 2R (full premium for options)"
		return r
	}
	if q.Ask < p.EntryLow || q.Ask > p.EntryMax {
		r.Reason = "outside entry range"
		return r
	}
	if r.Contracts < 1 || q.AskSize < r.Contracts || q.BidSize < r.Contracts {
		r.Reason = "insufficient displayed depth/risk budget"
		return r
	}
	// MVP has no verified news/calendar/trading permission integration; deliberately no buy signal.
	r.Reason = "price checks pass; manual news, fees, trading permission and execution review required"
	return r
}
func build(s Snapshot, secondary []Quote, prev []Quote, c Config, now time.Time) Report {
	r := Report{At: now.In(tehran), Demo: s.Demo, Notes: s.Notes, Recorded: recordedMarket(s,c,now)}
	stocks := map[string]Quote{}
	history := map[string]Quote{}
	plans := map[string]Plan{}
	for _, q := range prev {
		history[norm(q.Symbol)] = q
	}
	for _, q := range s.Quotes {
		if q.Kind == "share" && fresh(q, now, c) {
			stocks[norm(q.Symbol)] = q
		}
	}
	for _, p := range c.Plans {
		plans[norm(p.Symbol)] = p
	}
	qs := append([]Quote(nil), s.Quotes...)
	sort.SliceStable(qs, func(i, j int) bool { return qs[i].Turnover > qs[j].Turnover })
	counts := map[string]int{}
	for _, q := range qs {
		if !fresh(q, now, c) || q.Ask <= 0 {
			continue
		}
		u := stocks[norm(q.Underlying)]
		if q.Kind == "share" {
			u = q
		}
		if u.Last <= 0 {
			continue
		}
		p, ok := plans[norm(q.Symbol)]
		if !ok { // automatic opening-range hypothesis, never claimed as proven support
			lo, hi := u.Low, u.High
			if lo <= 0 || hi <= lo || u.Prev <= 0 {
				continue
			}
			w := hi - lo
			if q.Kind == "put" {
				p = Plan{q.Symbol, hi - w*.25, hi, 0, 0, hi + w*.25, math.Max(0, lo-w), math.Max(0, lo-2*w)}
			} else {
				p = Plan{q.Symbol, lo, lo + w*.25, 0, 0, lo - w*.25, hi + w, hi + 2*w}
			}
			if q.Kind == "share" {
				p.EntryLow = p.TriggerLow
				p.EntryMax = p.TriggerHigh
			} else { // limit from payoff budget, not option price forecast
				p.EntryMax = math.Floor(intrinsic(q.Kind, p.Target2, q.Strike) * (1 - c.FeeRate) / (3 * (1 + c.FeeRate)))
				p.EntryLow = math.Max(1, math.Floor(p.EntryMax*.85))
			}
		}
		h := history[norm(u.Symbol)]
		confirmed := fresh(h, now, c) && h.AsOf.Before(u.AsOf) && h.Last >= p.TriggerLow && h.Last <= p.TriggerHigh && ((q.Kind == "put" && u.Last < h.Last && u.BuyerPower > 0 && u.BuyerPower < .8) || (q.Kind != "put" && u.Last > h.Last && u.BuyerPower > 1.2))
		v := corroborate(q, secondary, now, c) && corroborate(u, secondary, now, c)
		row := calculate(q, u, p, now, c, v, confirmed)
		if s.Demo {
			row.Status = "DEMO"
		}
		if q.Kind != "share" && row.Days >= 14 && row.Days <= 90 && row.Spread >= 0 && row.Spread <= 5 && fresh(q, now, c) && q.Volume > 0 && q.Active && counts[norm(u.Symbol)] < 2 && len(r.Liquid) < 10 {
			r.Liquid = append(r.Liquid, row)
			counts[norm(u.Symbol)]++
		}
		if row.Status != "AVOID" && row.EntryMax > 0 && (ok || row.Score >= 30) {
			r.Rows = append(r.Rows, row)
		}
	}
	sort.SliceStable(r.Rows, func(i, j int) bool { return r.Rows[i].Score > r.Rows[j].Score })
	seen := map[string]bool{}
	filtered := []Row{}
	for _, x := range r.Rows {
		key := norm(x.Underlying) + ":" + x.Kind
		if !seen[key] && len(filtered) < 5 {
			filtered = append(filtered, x)
			seen[key] = true
		}
	}
	r.Rows = filtered
	return r
}
