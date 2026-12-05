package main

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

func TestMarketWideOptionRankingAndFilters(t *testing.T) {
	now:=testTime()
	c:=defaults()
	d:=LedgerData{Catalog:map[string]Quote{}}
	q:=func(id,symbol,under,kind string,strike float64,days int) Quote {
		return Quote{ID:id,Symbol:symbol,Underlying:under,Kind:kind,Last:100,Ask:100,Bid:99,BidSize:100,AskSize:100,Volume:1000,OI:1000,Strike:strike,Multiplier:1000,Expiry:now.Add(time.Duration(days)*24*time.Hour),Source:"fixture"}
	}
	d.Catalog["spot1"]=Quote{ID:"11",Symbol:"A",Kind:"share",Last:1000}
	d.Catalog["spot2"]=Quote{ID:"12",Symbol:"B",Kind:"share",Last:1000}
	d.Catalog["a"]=q("21","call-a","A","call",900,45)
	d.Catalog["b"]=q("22","put-b","B","put",1100,45)
	d.Catalog["c"]=q("23","otm-a","A","call",1300,45)
	d.Catalog["d"]=q("24","short-b","B","put",1200,5)
	d.Catalog["e"]=q("25","unknown","C","call",900,45)
	f:=chainFilters(url.Values{})
	v:=filteredChainView(d,c,now,f)
	if v.Universe!=5||v.Total!=4||v.UnknownSpot!=1 {t.Fatalf("counts: %+v",v)}
	if v.Rows[0].BuyScore<=v.Rows[len(v.Rows)-1].BuyScore {t.Fatal("not ranked")}
	for _,x:=range v.Rows {if x.BuyScore<0||x.BuyScore>5||x.Fresh||x.HasPayoff {t.Fatalf("invalid score or fabricated live state: %+v",x)}}
	f.Moneyness="not-otm"
	v=filteredChainView(d,c,now,f)
	if v.Total!=2 {t.Fatalf("strict no OTM should exclude unknown/short/OTM: %+v",v)}
	f.Kind="put"
	v=filteredChainView(d,c,now,f)
	if v.Total!=1||v.Rows[0].Underlying!="B" {t.Fatalf("put filter: %+v",v)}
	f.FreshOnly=true
	if filteredChainView(d,c,now,f).Total!=0 {t.Fatal("undated options should fail fresh filter")}
}
func TestOptionRankingDoesNotTruncateUniverse(t *testing.T){
	now:=testTime();d:=LedgerData{Catalog:map[string]Quote{}}
	for i:=0;i<601;i++ {
		key:=fmt.Sprint(i+1);d.Catalog[key]=Quote{ID:key,Symbol:"option"+key,Kind:"call",Underlying:"A",Strike:100,Multiplier:1000,Ask:10,Last:10,Expiry:now.Add(45*24*time.Hour)}
	}
	v:=filteredChainView(d,defaults(),now,chainFilters(url.Values{}))
	if len(v.Rows)!=601||v.Total!=601 {t.Fatalf("truncated: %d",len(v.Rows))}
}
