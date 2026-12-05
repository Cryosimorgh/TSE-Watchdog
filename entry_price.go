package main

import (
	"fmt"
	"math"
	"time"
)

// Entry policy is a scenario, not a forecast. Volatility is independently
// supplied or estimated from completed cached underlying daily closes.
type EntryPolicy struct {
	MovePct, ReturnPct, MarginPct, VolPct float64
}

type EntryQuote struct {
	Ready, HasPreferred, HasGap, HasModel, Provisional, AtOrBelow bool
	TargetSpot, ScenarioCap, ModelValue, ModelCap, Ceiling, Preferred, AskReduction, VolPct float64
	Method, Status, Reason, AlertURL string
}

func validEntryPolicy(p EntryPolicy) bool {
	for _, n := range []float64{p.MovePct,p.ReturnPct,p.MarginPct,p.VolPct} {
		if math.IsNaN(n)||math.IsInf(n,0) {return false}
	}
	return p.MovePct>=0&&p.MovePct<=50&&p.ReturnPct>=0&&p.ReturnPct<=500&&p.MarginPct>=0&&p.MarginPct<=90&&p.VolPct>=0&&p.VolPct<=500
}

// Returns the maximum premium consistent with the specified net expiry
// return and symmetric estimated transaction fees. No guaranteed fill or
// exercise/settlement cost is assumed.
func entryPrice(q Quote, spot float64, p EntryPolicy, fee float64, rate,yield *float64, now time.Time, vol float64, volSource string, referenceOnly bool) EntryQuote {
	e:=EntryQuote{Provisional:referenceOnly,Status:"Unavailable",Reason:"Missing reliable spot, terms or valid assumptions."}
	if !validEntryPolicy(p)||!validPrice(spot)||!validPrice(q.Strike)||!q.Expiry.After(now)||(q.Kind!="call"&&q.Kind!="put")||math.IsNaN(fee)||math.IsInf(fee,0)||fee<0||fee>=.1 {return e}
	direction:=1.
	if q.Kind=="put" {direction=-1}
	e.TargetSpot=spot*(1+direction*p.MovePct/100)
	e.ScenarioCap=math.Floor(intrinsic(q.Kind,e.TargetSpot,q.Strike)*(1-fee)/((1+fee)*(1+p.ReturnPct/100)))
	if math.IsNaN(e.ScenarioCap)||math.IsInf(e.ScenarioCap,0) {return e}
	e.Ceiling=e.ScenarioCap
	e.Method="Scenario only"
	e.Ready=true
	if p.VolPct>0 {vol=p.VolPct/100;volSource="explicit user volatility"}
	if rate!=nil&&yield!=nil&&validPrice(vol)&&vol<=5&&!math.IsNaN(*rate)&&!math.IsInf(*rate,0)&&math.Abs(*rate)<=2&&!math.IsNaN(*yield)&&!math.IsInf(*yield,0)&&*yield>=0&&*yield<=2 {
		v:=bsmPrice(q.Kind,spot,q.Strike,q.Expiry.Sub(now).Hours()/(365*24),*rate,*yield,vol)
		if v>=0&&!math.IsNaN(v)&&!math.IsInf(v,0) {
			e.HasModel=true;e.ModelValue=v;e.VolPct=100*vol
			e.ModelCap=math.Floor(v*(1-p.MarginPct/100))
			e.Ceiling=math.Min(e.Ceiling,e.ModelCap)
			e.Method="Scenario + model ("+volSource+")"
		}
	}
	e.Reason=fmt.Sprintf("Expiry spot %.0f (%g%% favorable move), minimum net return %g%%, scenario cap %.0f IRR. ",e.TargetSpot,p.MovePct,p.ReturnPct,e.ScenarioCap)
	if e.HasModel {e.Reason+=fmt.Sprintf("Independent-input European BSM %.0f IRR; %g%% haircut gives model cap %.0f IRR (%g%% annual volatility, %s). ",e.ModelValue,p.MarginPct,e.ModelCap,e.VolPct,volSource)} else {e.Reason+="No independent model ceiling: configure rate, yield and volatility or a recent history cache. Scenario is not fair value. "}
	if referenceOnly {e.Reason+="Recorded or unsynchronized reference: provisional, not an execution instruction. "}
	if e.Ceiling<1 {e.Status="No positive entry budget";return e}
	if validPrice(q.Ask) {
		e.HasGap=true
		e.AskReduction=100*math.Max(0,1-e.Ceiling/q.Ask)
		e.AtOrBelow=q.Ask<=e.Ceiling
		if e.AtOrBelow {e.Status="Ask within ceiling"} else {e.Status="Ask above ceiling"}
	} else {e.Status="No recorded ask"}
	if sp:=spread(q);sp>=0&&!math.IsInf(sp,0)&&!math.IsNaN(sp) {
		// A bid-side limit is a negotiation reference, not a promise of liquidity.
		e.Preferred=math.Floor(math.Min(e.Ceiling,q.Bid+.25*(q.Ask-q.Bid)))
		e.HasPreferred=e.Preferred>=1
	}
	if e.Ceiling>=1 {e.AlertURL=alertLink(q.Symbol,"buy_zone",1,e.Ceiling)}
	return e
}

// Twenty completed close-to-close log returns, sample standard deviation
// annualized by sqrt(252). Reject duplicate dates, stale series and large
// jumps that may be unadjusted corporate actions. This is only a proxy for
// future volatility; it is not implied volatility or calibrated fair value.
func cachedEntryVol(h *HistoryCache, u Quote, c Config, now time.Time) float64 {
	if h==nil||!validCode(u.ID) {return 0}
	f,err:=h.read(u.ID)
	if err!=nil||norm(f.Symbol)!=norm(u.Symbol) {return 0}
	b,_:=tradedBars(completedBars(f.Bars,c,now))
	if len(b)<21 {return 0}
	b=b[len(b)-21:]
	last,err:=time.ParseInLocation("2006-01-02",b[20].Date,tehran)
	if err!=nil||now.Sub(last)>10*24*time.Hour||last.After(now)||!validPrice(u.Last)||math.Abs(math.Log(u.Last/b[20].Close))>math.Log(1.3) {return 0}
	var sum,sq float64
	for i:=1;i<len(b);i++ {
		if b[i].Date<=b[i-1].Date {return 0}
		r:=math.Log(b[i].Close/b[i-1].Close)
		if math.Abs(r)>math.Log(1.3) {return 0}
		sum+=r;sq+=r*r
	}
	variance:=(sq-sum*sum/20)/19
	if variance<=0 {return 0}
	v:=math.Sqrt(252*variance)
	if !validPrice(v)||v>5 {return 0}
	return v
}
