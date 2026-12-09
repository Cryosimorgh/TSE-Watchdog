package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Research rows are NOT live entry signals. Missing contract terms or quotes are never inferred.
type ResearchRow struct {
	Outcome  Outcome
	RiskRank float64

	Symbol, Underlying, Kind, Date, Trend, Status, Reason, Source                                                                                                   string
	Last, Ask, EntryLow, EntryHigh, Stop, Target1, Target2, Gap, RR, RSI, RVOL, Ret1, Ret2, Strike, Spread, Intrinsic, Extrinsic, BreakEven, Volume, OI, Multiplier float64
	Score, Days                                                                                                                                                     int
	Terms, HasAsk, Ready                                                                                                                                            bool
}
type cachedBars struct {
	At   time.Time
	Bars []dailyBar
}

var fallbackSymbols = []string{"فملی", "فولاد", "خودرو", "اهرم", "وبملت", "فزر", "شستا", "فارس", "شپنا", "شبندر", "کگل", "کچاد", "وپاسار", "خساپا", "وتجارت", "وغدیر"}

func (b *marketBrowser) history(ctx context.Context, symbol, id string) ([]dailyBar, error) {
	if b.demo {
		return researchDemoBars(symbol)
	}
	if !validCode(id) {
		var e error
		id, e = b.resolve(ctx, symbol)
		if e != nil {
			return nil, e
		}
	}
	if b.disk != nil {
		if x, e := b.disk.read(id); e == nil && norm(x.Symbol) == norm(symbol) && time.Since(x.Fetched) < 10*time.Minute {
			return x.Bars, nil
		}
	}
	b.histMu.Lock()
	cached, ok := b.hist[id]
	b.histMu.Unlock()
	if ok && time.Since(cached.At) < 10*time.Minute {
		return cached.Bars, nil
	}
	raw,e:=b.fetch(ctx,base+"ClosingPrice/GetClosingPriceDailyList/"+id+"/400")
 var bars []dailyBar
 if e==nil{bars,e=parseDaily(raw)}
 if e!=nil&&(b.ui!=nil||b.legacyFallback)&&ctx.Err()==nil {bars,e=legacyHistory(ctx,id)}
 if e!=nil {
  if ok&&len(cached.Bars)>0{return cached.Bars,nil}
  if b.disk!=nil{if x,z:=b.disk.read(id);z==nil&&norm(x.Symbol)==norm(symbol){return x.Bars,nil}}
  return nil,e
 }
	if b.disk != nil {
		if e := b.disk.write(id, symbol, bars, time.Now()); e == nil {
			if x, e := b.disk.read(id); e == nil {
				bars = x.Bars
			}
		}
	}
	b.histMu.Lock()
	if b.hist == nil || len(b.hist) > 8192 {
		b.hist = map[string]cachedBars{}
	}
	b.hist[id] = cachedBars{time.Now(), bars}
	b.histMu.Unlock()
	return bars, nil
}
func researchShare(q Quote, t Technical, day string, c Config) ResearchRow {
	r := ResearchRow{Symbol: q.Symbol, Underlying: q.Symbol, Kind: "share", Last: t.Last, Ask: q.Ask, HasAsk: q.Ask > 0, Source: q.Source, Date: day, Trend: t.Trend, Status: "RESEARCH / WAIT", Reason: strings.Join(t.Reasons, " "), RSI: t.RSI, RVOL: t.RVOL, Score: t.Score, Ready: t.Ready, EntryLow: t.EntryLow, EntryHigh: t.EntryHigh, Stop: t.Stop, Target1: t.Target1, Target2: t.Target2, Spread: -1, Volume: q.Volume}
	r.Gap = move(r.Last, r.EntryLow, r.EntryHigh)
	if math.IsNaN(r.Gap) {
		r.Gap = 0
	}
	if t.EntryHigh > 0 {
		cost := t.EntryHigh * (1 + c.FeeRate)
		risk := cost - t.Stop*(1-c.FeeRate)
		if risk > 0 {
			r.RR = (t.Target2*(1-c.FeeRate) - cost) / risk
		}
		r.Ret1 = pctChange(t.Target1*(1-c.FeeRate), cost)
		r.Ret2 = pctChange(t.Target2*(1-c.FeeRate), cost)
	}
	if t.Trend == "fall" {
		r.Status = "BEARISH / WAIT"
	}
	if !t.Ready {
		r.Status = "INSUFFICIENT"
	}
	return r
}
func researchOption(q Quote, u ResearchRow, t Technical, c Config, now time.Time) ResearchRow {
	r := ResearchRow{Symbol: q.Symbol, Underlying: u.Symbol, Kind: q.Kind, Last: q.Last, Ask: q.Ask, HasAsk: q.Ask > 0, Date: quoteTime(q.AsOf), Source: q.Source, Trend: t.Trend, Status: "RESEARCH / WAIT", Reason: "Expiry payoff scenarios, not premium forecasts. Confirm underlying reversal/rejection and fresh executable quotes.", Strike: q.Strike, Volume: q.Volume, OI: q.OI, Multiplier: q.Multiplier, Spread: -1, RSI: t.RSI, RVOL: t.RVOL}
	r.Terms = validPrice(q.Strike) && validPrice(q.Multiplier) && !q.Expiry.IsZero() && q.Expiry.After(now)
	if !r.Terms {
		r.Status = "TERMS MISSING / EXPIRED"
		r.Reason = "Cannot infer strike, multiplier or expiry from ticker; no payoff plan."
		return r
	}
	r.Days = int(math.Ceil(q.Expiry.Sub(now).Hours() / 24))
	if q.Ask > 0 && u.Last > 0 {
		r.Intrinsic = intrinsic(q.Kind, u.Last, q.Strike)
		r.Extrinsic = q.Ask - r.Intrinsic
		r.BreakEven = q.Strike + q.Ask
		if q.Kind == "put" {
			r.BreakEven = q.Strike - q.Ask
		}
	}
	if s := spread(q); !math.IsInf(s, 0) {
		r.Spread = s
	}
	if !t.Ready || len(t.Zones) < 2 || r.Days < 14 || r.Days > 90 {
		r.Status = "WAIT / DURATION OR DATA"
		return r
	}
	r.Score = t.Score / 2
	r.Stop = t.Stop
	r.Target1 = t.Target1
	r.Target2 = t.Target2
	if q.Kind == "put" {
		sup, res := t.Zones[0], t.Zones[1]
		r.Stop = res.High + t.ATR
		r.Target1 = sup.Low
		r.Target2 = math.Max(1, sup.Low-t.ATR)
		r.Score = 0
		if t.Trend == "fall" {
			r.Score += 25
		}
		if t.RSI >= 35 && t.RSI <= 60 {
			r.Score += 10
		}
		if t.Momentum < 0 {
			r.Score += 10
		}
		if t.RVOL >= 1.2 {
			r.Score += 5
		}
	}
	if r.Spread >= 0 && r.Spread <= 3 {
		r.Score += 15
	}
	if r.Days >= 20 {
		r.Score += 10
	}
	if q.Volume > 1000 {
		r.Score += 10
	}
	r.EntryHigh = math.Floor(intrinsic(q.Kind, r.Target2, q.Strike) * (1 - c.FeeRate) / (3 * (1 + c.FeeRate)))
	if r.EntryHigh < 1 {
		return r
	}
	r.EntryLow = math.Max(1, math.Floor(r.EntryHigh*.85))
	cost := r.EntryHigh * (1 + c.FeeRate)
	r.Ret1 = pctChange(intrinsic(q.Kind, r.Target1, q.Strike)*(1-c.FeeRate), cost)
	r.Ret2 = pctChange(intrinsic(q.Kind, r.Target2, q.Strike)*(1-c.FeeRate), cost)
	r.RR = r.Ret2 / 100
	if r.RR >= 2 {
		r.Score += 15
	}
	r.Ready = true
	if q.Ask > 0 {
		r.Gap = move(q.Ask, r.EntryLow, r.EntryHigh)
	}
	if !q.Active || q.AsOf.IsZero() || r.Spread < 0 || r.Spread > 5 || q.Volume <= 0 {
		r.Status = "UNVERIFIED / WAIT"
	}
	return r
}
func (b *marketBrowser) scout(ctx context.Context, c Config, board []Quote) ([]ResearchRow, string, []string) {
	// Bounded top-turnover shortlist; configured limits never silently imply full-market coverage.
	equityLimit, optLimit, workers := scoutLimits(c)
	qs := append([]Quote(nil), board...)
	sort.SliceStable(qs, func(i, j int) bool { return qs[i].Turnover > qs[j].Turnover })
	shares := map[string]Quote{}
	for _, q := range qs {
		if q.Kind == "share" {
			shares[norm(q.Symbol)] = q
		}
	}
	picks := []Quote{}
	seen := map[string]bool{}
	add := func(q Quote) {
		k := norm(q.Symbol)
		if k != "" && !seen[k] && len(picks) < equityLimit {
			seen[k] = true
			picks = append(picks, q)
		}
	}
	for _, q := range qs {
		if q.Kind != "share" && q.Underlying != "" && q.Strike > 0 && q.Expiry.After(time.Now()) && len(picks) < 6 {
			if u, ok := shares[norm(q.Underlying)]; ok {
				add(u)
			} else {
				add(Quote{Symbol: q.Underlying, ID: q.UnderlyingID, Kind: "share", Source: "Ticker discovery"})
			}
		}
	}
	for _, q := range qs {
		if q.Kind == "share" {
			add(q)
		}
	}
	scope := fmt.Sprintf("Board: %d instruments; bounded top-turnover equity scan (%d histories maximum).", len(board), equityLimit)
	if len(picks) == 0 {
		scope = "Board unavailable: automatic fallback to configured major-stock/ETF universe; NOT a market-wide ranking."
		symbols := c.ScoutSymbols
		if len(symbols) == 0 {
			symbols = fallbackSymbols
		}
		for _, s := range symbols {
			add(Quote{Symbol: norm(s), Kind: "share", Source: "TSETMC daily history"})
		}
	}
	type result struct {
		q       Quote
		t       Technical
		outcome Outcome
		day     string
		err     error
	}
	res := make(chan result, len(picks))
	jobs := make(chan Quote, len(picks))
	for _, q := range picks {
		jobs <- q
	}
	close(jobs)
	var wg sync.WaitGroup
	for i := 0; i < workers && i < len(picks); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for q := range jobs {
				if ctx.Err() != nil {
					res <- result{q: q, err: ctx.Err()}
					continue
				}
				bars, e := b.history(ctx, q.Symbol, q.ID)
				if e != nil {
					res <- result{q: q, err: e}
					continue
				}
				traded, _ := tradedBars(completedBars(bars, c, time.Now()))
				if len(traded) == 0 {
					res <- result{q: q, err: fmt.Errorf("no traded history")}
					continue
				}
				res <- result{q: q, t: analyze(completedBars(bars, c, time.Now())), outcome: outcomes(traded, c.FeeRate), day: traded[len(traded)-1].Date}
			}
		}()
	}
	wg.Wait()
	close(res)
	rows := []ResearchRow{}
	notes := []string{}
	tech := map[string]Technical{}
	under := map[string]ResearchRow{}
	for v := range res {
		if v.err != nil {
			notes = append(notes, v.q.Symbol+": "+v.err.Error())
			continue
		}
		r := researchShare(v.q, v.t, v.day, c)
		r.Outcome = v.outcome
		tech[norm(r.Symbol)] = v.t
		under[norm(r.Symbol)] = r
		rows = append(rows, r)
	}
	rankResearch(rows)
	hasOptions:=false
	for _,q:=range qs {if q.Kind=="call"||q.Kind=="put" {hasOptions=true;break}}
	if !hasOptions {return rows,scope+fmt.Sprintf(" %d/%d share histories retrieved.",len(under),len(picks)),notes}
	scope += fmt.Sprintf(" %d/%d equity histories retrieved; at most %d option histories.", len(under), len(picks), optLimit)
	opts := []ResearchRow{}
	counts := map[string]int{}
	for _, q := range qs {
		if q.Kind == "share" || q.Underlying == "" {
			continue
		}
		u, ok := under[norm(q.Underlying)]
		if !ok {
			continue
		}
		r := researchOption(q, u, tech[norm(q.Underlying)], c, time.Now())
		if !r.Terms || r.Days < 14 || r.Days > 90 || q.Volume <= 0 {
			continue
		}
		key := norm(q.Underlying)
		if counts[key] >= 2 {
			continue
		}
		opts = append(opts, r)
		counts[key]++
		if len(opts) >= optLimit {
			break
		}
	}
	// Dry-run option histories as well; do not compare a hypothetical 2R entry ceiling
	// to an equity's five-session outcome. Bounded parallel fetches.
	jobsOpt := make(chan int, len(opts))
	for i := range opts {
		jobsOpt <- i
	}
	close(jobsOpt)
	wg = sync.WaitGroup{}
	for w := 0; w < workers && w < len(opts); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobsOpt {
				var id string
				for _, q := range qs {
					if q.Symbol == opts[i].Symbol {
						id = q.ID
						break
					}
				}
				bars, e := b.history(ctx, opts[i].Symbol, id)
				if e == nil {
					opts[i].Outcome = outcomes(completedBars(bars, c, time.Now()), c.FeeRate)
				}
			}
		}()
	}
	wg.Wait()
	rankResearch(opts)
	if len(opts) == 0 {
		notes = append(notes, "No verifiable option terms with an analyzed underlying. No invented option candidates; equity fallback remains available.")
	}
	all := append(rows, opts...)
	rankResearch(all)
	return all, scope, notes
}

func scoutLimits(c Config) (int, int, int) {
	e, o, w := c.ScoutLimit, c.OptionScoutLimit, c.ScoutWorkers
	if e < 1 || e > 64 {
		e = 16
	}
	if o < 1 || o > 30 {
		o = 10
	}
	if w < 1 || w > 8 {
		w = 4
	}
	return e, o, w
}

func (b *marketBrowser) historyForDay(ctx context.Context,symbol,id,day string)([]dailyBar,error){
 if b.demo||day==""{return b.history(ctx,symbol,id)}
 contains:=func(bars []dailyBar)bool{for _,x:=range bars{if x.Date==day&&quantBarOK(x){return true}};return false}
 minFetch,e:=time.ParseInLocation("2006-01-02",day,tehran)
 if e!=nil{return b.history(ctx,symbol,id)}
 minFetch=minFetch.Add(13*time.Hour+30*time.Minute)
 b.histMu.Lock();x,ok:=b.hist[id];b.histMu.Unlock()
 if ok&&x.At.After(minFetch)&&contains(x.Bars){return x.Bars,nil}
 if b.disk!=nil{if x,e:=b.disk.read(id);e==nil&&norm(x.Symbol)==norm(symbol)&&x.Fetched.After(minFetch)&&contains(x.Bars){return x.Bars,nil}}
 return b.history(ctx,symbol,id)
}
