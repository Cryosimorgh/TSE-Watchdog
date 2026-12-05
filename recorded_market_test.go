package main

import (
	"strings"
	"testing"
	"time"
)

func TestRecordedMarketDoesNotBypassLiveGates(t *testing.T) {
	now:=testTime()
	s:=demo(now);s.Demo=false
	for i:=range s.Quotes {s.Quotes[i].AsOf=time.Time{};s.Quotes[i].Active=false}
	c:=defaults()
	r:=build(s,nil,nil,c,now)
	if len(r.Rows)!=0||len(r.Liquid)!=0 {t.Fatal("unverified quotes entered live watchlist")}
	if len(r.Recorded.Shares)==0||len(r.Recorded.Options)==0||r.Recorded.Undated!=r.Recorded.ShareCount+r.Recorded.OptionCount||r.Recorded.FreshActive!=0 {t.Fatalf("missing recorded data: %+v",r.Recorded)}
	for _,x:=range r.Recorded.Options {if x.Status!="Undated / unverified"||!x.AsOf.IsZero(){t.Fatalf("fabricated status/time: %+v",x)}}
	var out strings.Builder
	if err:=page.ExecuteTemplate(&out,"live",r);err!=nil {t.Fatal(err)}
	if !strings.Contains(out.String(),"recordedoptions")||!strings.Contains(out.String(),"Undated / unverified"){t.Fatal("recorded fragment missing")}
}
func TestRecordedMarketRanksBookAndTurnover(t *testing.T) {
	now:=testTime();c:=defaults()
	s:=Snapshot{AsOf:now,Quotes:[]Quote{
		{Symbol:"no-book",Kind:"share",Last:100,Turnover:1e10},
		{Symbol:"lower",Kind:"share",Last:100,Bid:99,Ask:100,BidSize:10,AskSize:10,Turnover:100},
		{Symbol:"higher",Kind:"share",Last:100,Bid:99,Ask:100,BidSize:10,AskSize:10,Turnover:200},
		{Symbol:"expired",Kind:"call",Last:10,Expiry:now.Add(-time.Hour)},
	}}
	v:=recordedMarket(s,c,now)
	if v.ShareCount!=3||v.OptionCount!=0||v.Shares[0].Symbol!="higher"||v.Shares[2].Symbol!="no-book"{t.Fatalf("rank: %+v",v)}
}
