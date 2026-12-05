package main

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// RecordedMarket is display-only. It is never passed to execution, alert,
// paper-fill or signal verification routines.
type RecordedObservation struct {
	Quote
	HasBook bool
	Spread float64
	Status string
}
type RecordedMarket struct {
	At time.Time
	Demo bool
	ShareCount, OptionCount, Undated, FreshActive int
	Shares, Options []RecordedObservation
}

func recordedMarket(s Snapshot,c Config,now time.Time) RecordedMarket {
	v:=RecordedMarket{At:s.AsOf,Demo:s.Demo}
	for _,q:=range s.Quotes {
		if q.Symbol=="" || (q.Kind!="share"&&q.Kind!="call"&&q.Kind!="put") || (!validPrice(q.Last)&&!validPrice(q.Ask)&&!validPrice(q.Bid)) {continue}
		if q.Kind!="share" && !q.Expiry.After(now) {continue}
		x:=RecordedObservation{Quote:q}
		if sp:=spread(q);sp>=0&&!math.IsInf(sp,0)&&!math.IsNaN(sp) {x.HasBook=true;x.Spread=sp}
		switch {
		case s.Demo: x.Status="Synthetic demo"
		case q.AsOf.IsZero(): x.Status="Undated / unverified"
		case !fresh(q,now,c): x.Status="Stale or future / unverified"
		case !session(now,c): x.Status="Outside session / unverified"
		case !q.Active: x.Status="Trading state unconfirmed"
		default: x.Status="Fresh active / single-source";v.FreshActive++
		}
		if q.AsOf.IsZero(){v.Undated++}
		if q.Kind=="share" {v.ShareCount++;v.Shares=append(v.Shares,x)} else {v.OptionCount++;v.Options=append(v.Options,x)}
	}
	rank:=func(a []RecordedObservation) []RecordedObservation {
		sort.SliceStable(a,func(i,j int)bool{
			x,y:=a[i],a[j]
			if x.HasBook!=y.HasBook{return x.HasBook}
			xt,yt:=x.Turnover,y.Turnover
			if !validPrice(xt){xt=0};if !validPrice(yt){yt=0}
			if xt!=yt{return xt>yt}
			xv,yv:=x.Volume,y.Volume
			if !validPrice(xv){xv=0};if !validPrice(yv){yv=0}
			if xv!=yv{return xv>yv}
			return quoteKey(x.Quote)<quoteKey(y.Quote)
		})
		if len(a)>12 {a=a[:12]}
		return a
	}
	v.Shares=rank(v.Shares);v.Options=rank(v.Options)
	return v
}

func recordedCSV(w http.ResponseWriter,v RecordedMarket){
	cw:=csvWriter(w,"watchdog-recorded-market.csv");defer cw.Flush()
	cw.Write([]string{"demo","scan_started","ticker","underlying","kind","last_irr","bid_irr","ask_irr","bid_size","ask_size","spread_pct","volume","turnover_irr","quote_time","source","status"})
	for _,rows:=range [][]RecordedObservation{v.Shares,v.Options}{
		for _,x:=range rows {
			num:=func(n float64)string{if !validPrice(n){return ""};return fcsv(n)}
			sp,qt:="","";if x.HasBook{sp=fcsv(x.Spread)};if !x.AsOf.IsZero(){qt=x.AsOf.Format(time.RFC3339)}
			cw.Write([]string{strconv.FormatBool(v.Demo),v.At.Format(time.RFC3339),safeCSV(x.Symbol),safeCSV(x.Underlying),x.Kind,num(x.Last),num(x.Bid),num(x.Ask),num(x.BidSize),num(x.AskSize),sp,num(x.Volume),num(x.Turnover),qt,safeCSV(x.Source),x.Status})
		}
	}
}
