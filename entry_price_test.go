package main

import (
	"math"
	"net/url"
	"testing"
	"time"
)

func TestEntryScenarioCapAndNegotiation(t *testing.T) {
	now:=testTime()
	q:=Quote{Kind:"call",Symbol:"call",Strike:24000,Ask:3400,Bid:3300,BidSize:10,AskSize:10,Expiry:now.Add(45*24*time.Hour)}
	p:=EntryPolicy{MovePct:10,ReturnPct:25,MarginPct:10}
	e:=entryPrice(q,26000,p,.003,nil,nil,now,0,"",true)
	want:=math.Floor((28600.-24000)*.997/(1.003*1.25))
	if !e.Ready||e.Ceiling!=want||e.Preferred!=3325||!e.AtOrBelow||!e.Provisional||e.HasModel {t.Fatalf("call: %+v want %v",e,want)}
	q.Ask=4000;q.Bid=3900
	e2:=entryPrice(q,26000,p,.003,nil,nil,now,0,"",true)
	if e2.Ceiling!=e.Ceiling||e2.Preferred>e2.Ceiling||e2.AtOrBelow||e2.AskReduction<=0 {t.Fatalf("ask must not set valuation: %+v",e2)}
	q.Kind="put";q.Strike=28000
	e3:=entryPrice(q,26000,p,.003,nil,nil,now,0,"",true)
	if e3.Ceiling!=want {t.Fatalf("put symmetry: %+v",e3)}
	q.Strike=20000
	z:=entryPrice(q,26000,p,.003,nil,nil,now,0,"",true)
	if !z.Ready||z.Ceiling!=0||z.HasPreferred||z.AtOrBelow||z.AlertURL!="" {t.Fatalf("zero payoff: %+v",z)}
	if entryPrice(q,0,p,.003,nil,nil,now,0,"",true).Ready {t.Fatal("missing spot invented ceiling")}
}
func TestEntryIndependentModelCap(t *testing.T){
	now:=testTime();r,y:=.2,0.
	q:=Quote{Kind:"call",Strike:1000,Ask:200,Bid:190,BidSize:10,AskSize:10,Expiry:now.Add(60*24*time.Hour)}
	p:=EntryPolicy{MovePct:40,ReturnPct:25,MarginPct:10,VolPct:30}
	e:=entryPrice(q,1000,p,.003,&r,&y,now,0,"",false)
	want:=math.Floor(.9*bsmPrice("call",1000,1000,60./365,r,y,.3))
	if !e.HasModel||e.ModelCap!=want||e.Ceiling!=math.Min(want,e.ScenarioCap) {t.Fatalf("independent model: %+v",e)}
	q.Ask=999
	z:=entryPrice(q,1000,p,.003,&r,&y,now,0,"",false)
	if z.Ceiling!=e.Ceiling {t.Fatal("ask leaked into model")}
	f:=chainFilters(url.Values{"entry_move":{"12"},"entry_return":{"40"},"entry_margin":{"15"},"entry_vol":{"45"},"entry_only":{"1"}})
	if f.EntryPolicy.MovePct!=12||f.EntryPolicy.ReturnPct!=40||f.EntryPolicy.MarginPct!=15||f.EntryPolicy.VolPct!=45||!f.EntryOnly {t.Fatal(f)}
}
