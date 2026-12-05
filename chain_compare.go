package main

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ChainRow struct {
	Quote
	Spread, Days, Intrinsic, Extrinsic, BreakEven, OIBar float64
	HasBook, HasPayoff, Fresh bool
	Model ModelResult
	BuyScore, SpreadPoints, ActivityPoints, TimePoints, MoneyPoints, BreakEvenPoints float64
	ScoreReady, HasSpot, SpotSynchronized bool
	SpotPrice, MoneyPct, RequiredMove float64
	SpotAsOf time.Time
	SpotSource, Moneyness, ScoreNote, ScoreClass string
	Entry EntryQuote
}

type ChainFilters struct {
	Underlying, Kind, Moneyness string
	MinDays, MaxDays, MaxSpread, MinVolume, MinOI, MinScore float64
	BookOnly, FreshOnly, EntryOnly bool
	EntryPolicy EntryPolicy
}

type ChainView struct {
	Demo bool
	Underlying string
	Underlyings []string
	Rows []ChainRow
	Total, Universe, Scope, UnknownSpot int
	Spot *Quote
	Note string
	Filters ChainFilters
	Query string
}

func chainFilters(q url.Values) ChainFilters {
	f := ChainFilters{Underlying: norm(q.Get("underlying")), Kind: q.Get("kind"), Moneyness: q.Get("money"), MinDays: 14, EntryPolicy: EntryPolicy{MovePct:5, ReturnPct:25, MarginPct:10}}
	if f.Kind != "call" && f.Kind != "put" { f.Kind = "" }
	switch f.Moneyness { case "not-otm", "itm", "atm", "otm": default: f.Moneyness = "" }
	read := func(key string, target *float64, max float64) {
		if n, err := strconv.ParseFloat(q.Get(key), 64); err == nil && !math.IsNaN(n) && !math.IsInf(n,0) && n >= 0 && n <= max { *target = n }
	}
	read("min_days", &f.MinDays, 3650)
	read("max_days", &f.MaxDays, 3650)
	read("max_spread", &f.MaxSpread, 200)
	read("min_volume", &f.MinVolume, 1e15)
	read("min_oi", &f.MinOI, 1e15)
	read("min_score", &f.MinScore, 5)
	read("entry_move", &f.EntryPolicy.MovePct, 50)
	read("entry_return", &f.EntryPolicy.ReturnPct, 500)
	read("entry_margin", &f.EntryPolicy.MarginPct, 90)
	read("entry_vol", &f.EntryPolicy.VolPct, 500)
	f.EntryOnly=q.Get("entry_only")=="1"
	f.BookOnly = q.Get("book") == "1"
	f.FreshOnly = q.Get("fresh") == "1"
	return f
}

func chainSpot(q Quote, byID, bySymbol map[string][]Quote) (Quote, bool) {
	// Prefer exact exchange IDs. Never silently use a conflicting ID.
	if q.UnderlyingID != "" {
		if a := byID[q.UnderlyingID]; len(a)==1 && validPrice(a[0].Last) { return a[0], true }
		a := bySymbol[norm(q.Underlying)]
		if len(a)==1 && a[0].ID=="" && validPrice(a[0].Last) { return a[0],true }
		return Quote{},false
	}
	if a := bySymbol[norm(q.Underlying)]; len(a)==1 && validPrice(a[0].Last) { return a[0],true }
	return Quote{},false
}

func chainClamp(x float64) float64 { return math.Max(0,math.Min(1,x)) }

// A transparent contract-quality heuristic, not directional alpha or win odds.
// Missing evidence earns no points; it is not imputed or rescaled.
func scoreChain(x *ChainRow, c Config) {
	x.Moneyness = "Unknown"
	if x.HasSpot {
		x.MoneyPct = 100*(x.SpotPrice-x.Strike)/x.SpotPrice
		if x.Kind=="put" { x.MoneyPct = -x.MoneyPct }
		switch {
		case math.Abs(x.MoneyPct)<=1: x.Moneyness="ATM (±1%)"
		case x.MoneyPct>0: x.Moneyness="ITM"
		default: x.Moneyness="OTM"
		}
	}
	if !validPrice(x.Ask) {
		x.ScoreNote="No positive ask: buy score unavailable."
		x.ScoreClass="neutral"
		return
	}
	x.ScoreReady=true
	// 1.25 spread, 1.00 activity/depth, 1.00 time, 1.00 moneyness,
	// 0.75 fee-adjusted break-even burden = 5.00 possible points.
	if x.HasBook {
		x.SpreadPoints=1.25*chainClamp((12-x.Spread)/10)
		x.ActivityPoints=.5*chainClamp(math.Min(x.BidSize,x.AskSize)/100)
	}
	x.ActivityPoints+=.25*chainClamp(x.Volume/1000)+.25*chainClamp(x.OI/1000)
	switch {
	case x.Days<7: x.TimePoints=0
	case x.Days<14: x.TimePoints=.25
	case x.Days<30: x.TimePoints=.65
	case x.Days<=90: x.TimePoints=1
	case x.Days<=180: x.TimePoints=.75
	default: x.TimePoints=.5
	}
	if x.HasSpot {
		x.MoneyPoints=chainClamp(1+math.Min(0,x.MoneyPct)/15)
		fee:=c.FeeRate
		if math.IsNaN(fee)||math.IsInf(fee,0)||fee<0||fee>=.1 { fee=0 }
		// Estimated premium plus entry/exit cost convention, excludes
		// exchange-specific exercise/settlement charges.
		be:=x.Strike+x.Ask*(1+fee)/(1-fee)
		if x.Kind=="put" { be=x.Strike-x.Ask*(1+fee)/(1-fee) }
		x.RequiredMove=100*(be-x.SpotPrice)/x.SpotPrice
		if x.Kind=="put" { x.RequiredMove=-x.RequiredMove }
		x.BreakEvenPoints=.75*chainClamp(1-math.Max(0,x.RequiredMove)/20)
	}
	x.BuyScore=math.Max(0,math.Min(5,x.SpreadPoints+x.ActivityPoints+x.TimePoints+x.MoneyPoints+x.BreakEvenPoints))
	x.ScoreClass="bad"
	if x.BuyScore>=4 { x.ScoreClass="good" } else if x.BuyScore>=2.5 { x.ScoreClass="warn" }
	x.ScoreNote=fmt.Sprintf("Spread %.2f/1.25 · Activity/depth %.2f/1 · Expiry %.2f/1 · Moneyness %.2f/1 · Break-even %.2f/0.75. Contract quality only; no directional forecast.",x.SpreadPoints,x.ActivityPoints,x.TimePoints,x.MoneyPoints,x.BreakEvenPoints)
	if !x.HasSpot { x.ScoreNote+=" Missing spot: moneyness and break-even points withheld." } else if !x.SpotSynchronized { x.ScoreNote+=" Underlying reference is not synchronized; moneyness and break-even are provisional." }
	if !x.Fresh { x.ScoreNote+=" Quote not verified fresh/active." }
}

func chainMatches(x ChainRow, f ChainFilters) bool {
	if f.Kind!="" && x.Kind!=f.Kind || x.Days<f.MinDays || f.MaxDays>0 && x.Days>f.MaxDays || f.BookOnly && !x.HasBook || f.FreshOnly && !x.Fresh { return false }
	if f.MaxSpread>0 && (!x.HasBook || x.Spread>f.MaxSpread) || f.MinVolume>0 && x.Volume<f.MinVolume || f.MinOI>0 && x.OI<f.MinOI || f.MinScore>0 && (!x.ScoreReady || x.BuyScore<f.MinScore) { return false }
	if f.EntryOnly && (!x.Entry.Ready || !x.Entry.AtOrBelow) {return false}
	if f.Moneyness!="" {
		if !x.HasSpot { return false }
		switch f.Moneyness {
		case "not-otm": return x.MoneyPct>=0
		case "itm": return x.MoneyPct>0
		case "otm": return x.MoneyPct<0
		case "atm": return math.Abs(x.MoneyPct)<=1
		}
	}
	return true
}

func chainView(d LedgerData, c Config, now time.Time, under string) ChainView {
	return filteredChainView(d,c,now,ChainFilters{Underlying:norm(under)})
}

func filteredChainView(d LedgerData, c Config, now time.Time, f ChainFilters) ChainView {
	v:=ChainView{Demo:d.Demo,Underlying:f.Underlying,Filters:f}
	qs:=catalogQuotes(d)
	set:=map[string]bool{}
	byID,bySymbol:=map[string][]Quote{},map[string][]Quote{}
	for _,q:=range qs {
		if q.Kind=="share" {
			if q.ID!="" { byID[q.ID]=append(byID[q.ID],q) }
			bySymbol[norm(q.Symbol)]=append(bySymbol[norm(q.Symbol)],q)
		} else if (q.Kind=="call"||q.Kind=="put") && q.Underlying!="" && validPrice(q.Strike) && validPrice(q.Multiplier) && q.Expiry.After(now) {
			set[norm(q.Underlying)]=true
		}
	}
	for k:=range set { v.Underlyings=append(v.Underlyings,k) }
	sort.Strings(v.Underlyings)
	if v.Underlying!="" {
		if a:=bySymbol[v.Underlying]; len(a)==1 && validPrice(a[0].Last) { u:=a[0];v.Spot=&u }
	}
	maxOI:=0.
	volCache:=map[string]float64{}
	var history *HistoryCache
	if c.HistoryCacheDir!="" {history=&HistoryCache{Dir:c.HistoryCacheDir}}
	for _,q:=range qs {
		if (q.Kind!="call"&&q.Kind!="put") || q.Underlying=="" || !validPrice(q.Strike) || !validPrice(q.Multiplier) || !q.Expiry.After(now) { continue }
		v.Universe++
		if f.Underlying!=""&&norm(q.Underlying)!=f.Underlying { continue }
		v.Scope++
		x:=ChainRow{Quote:q,Days:math.Ceil(q.Expiry.Sub(now).Hours()/24),Fresh:!d.Demo&&session(now,c)&&fresh(q,now,c)&&q.Active,Model:ModelResult{Reason:"No fresh synchronized quotes or explicit model assumptions."}}
		if s:=spread(q); s>=0&&!math.IsInf(s,0)&&!math.IsNaN(s) { x.HasBook=true;x.Spread=s }
		if u,ok:=chainSpot(q,byID,bySymbol);ok {
			x.HasSpot=true;x.SpotPrice=u.Last;x.SpotAsOf=u.AsOf;x.SpotSource=u.Source
			x.SpotSynchronized=!q.AsOf.IsZero()&&!u.AsOf.IsZero()&&math.Abs(q.AsOf.Sub(u.AsOf).Seconds())<=60
			vol:=0.
			if f.EntryPolicy.VolPct==0&&history!=nil&&c.ModelRate!=nil&&c.ModelYield!=nil {
				var found bool
				vol,found=volCache[u.ID]
				if !found {vol=cachedEntryVol(history,u,c,now);volCache[u.ID]=vol}
			}
			x.Entry=entryPrice(q,u.Last,f.EntryPolicy,c.FeeRate,c.ModelRate,c.ModelYield,now,vol,"20-return cached underlying volatility",!x.Fresh||!x.SpotSynchronized||!fresh(u,now,c)||!u.Active)
			if x.SpotSynchronized&&validPrice(q.Ask) {
				x.HasPayoff=true;x.Intrinsic=intrinsic(q.Kind,u.Last,q.Strike);x.Extrinsic=q.Ask-x.Intrinsic
				x.BreakEven=q.Strike+q.Ask
				if q.Kind=="put" { x.BreakEven=q.Strike-q.Ask }
				if x.Fresh { x.Model=modelFor(q,u,c,now) }
			}
		} else { v.UnknownSpot++;x.Entry=EntryQuote{Status:"Unavailable",Reason:"No matching underlying reference price.",Provisional:true} }
		scoreChain(&x,c)
		if !chainMatches(x,f) { continue }
		maxOI=math.Max(maxOI,q.OI)
		v.Rows=append(v.Rows,x)
	}
	v.Total=len(v.Rows)
	sort.SliceStable(v.Rows,func(i,j int)bool{
		a,b:=v.Rows[i],v.Rows[j]
		if a.ScoreReady!=b.ScoreReady { return a.ScoreReady }
		if a.BuyScore!=b.BuyScore { return a.BuyScore>b.BuyScore }
		if !a.Expiry.Equal(b.Expiry) { return a.Expiry.Before(b.Expiry) }
		if a.Strike!=b.Strike { return a.Strike<b.Strike }
		return quoteKey(a.Quote)<quoteKey(b.Quote)
	})
	if maxOI>0 { for i:=range v.Rows { v.Rows[i].OIBar=100*math.Max(0,v.Rows[i].OI)/maxOI } }
	return v
}

func writeChainCSV(w http.ResponseWriter,v ChainView) {
	cw:=csvWriter(w,"watchdog-options.csv");defer cw.Flush()
	cw.Write([]string{"demo","rank","ticker","underlying","type","buy_score_out_of_5","score_explanation","expiry","days","strike_irr","bid_irr","ask_irr","spread_pct","volume","open_interest","spot_reference_irr","moneyness","signed_moneyness_pct","required_move_to_estimated_break_even_pct","spot_time","spot_source","quote_time","source","fresh_active","buy_around_irr","maximum_buy_irr","ask_reduction_pct","scenario_spot_irr","scenario_cap_irr","independent_model_value_irr","model_cap_irr","entry_method","entry_status","entry_provisional","entry_reason"})
	for i,x:=range v.Rows {
		score,sp,spot,money,req,st:="","","","","",""
		if x.ScoreReady { score=fcsv(x.BuyScore) }
		if x.HasBook { sp=fcsv(x.Spread) }
		if x.HasSpot { spot=fcsv(x.SpotPrice);money=fcsv(x.MoneyPct);if x.ScoreReady { req=fcsv(x.RequiredMove) };if !x.SpotAsOf.IsZero(){ st=x.SpotAsOf.Format(time.RFC3339) } }
		qt:="";if !x.AsOf.IsZero(){qt=x.AsOf.Format(time.RFC3339)}
		pref,cap,gap,target,scenario,mv,mc:="","","","","","",""
		if x.Entry.Ready {cap=fcsv(x.Entry.Ceiling);target=fcsv(x.Entry.TargetSpot);scenario=fcsv(x.Entry.ScenarioCap)}
		if x.Entry.HasPreferred {pref=fcsv(x.Entry.Preferred)}
		if x.Entry.HasGap {gap=fcsv(x.Entry.AskReduction)}
		if x.Entry.HasModel {mv=fcsv(x.Entry.ModelValue);mc=fcsv(x.Entry.ModelCap)}
		cw.Write([]string{strconv.FormatBool(v.Demo),strconv.Itoa(i+1),safeCSV(x.Symbol),safeCSV(x.Underlying),x.Kind,score,x.ScoreNote,x.Expiry.In(tehran).Format("2006-01-02"),fcsv(x.Days),fcsv(x.Strike),fcsv(x.Bid),fcsv(x.Ask),sp,fcsv(x.Volume),fcsv(x.OI),spot,x.Moneyness,money,req,st,safeCSV(x.SpotSource),qt,safeCSV(x.Source),strconv.FormatBool(x.Fresh),pref,cap,gap,target,scenario,mv,mc,x.Entry.Method,x.Entry.Status,strconv.FormatBool(x.Entry.Provisional),x.Entry.Reason})
	}
}

func chainHandler(l *Ledger,c Config) http.HandlerFunc {
	return func(w http.ResponseWriter,r *http.Request){
		q:=r.URL.Query()
		v:=filteredChainView(l.snapshot(),c,time.Now(),chainFilters(q))
		if strings.EqualFold(q.Get("export"),"csv"){ writeChainCSV(w,v);return }
		renderIntel(w,"chaincompare.html",v)
	}
}
