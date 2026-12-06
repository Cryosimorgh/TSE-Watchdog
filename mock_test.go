package main

import (
	"testing"
	"time"
)

func TestMockTradingUndatedAndSeparate(t *testing.T){
	now:=testTime()
	c:=defaults()
	s:=Snapshot{Quotes:[]Quote{{ID:"123",Symbol:"test",Kind:"share",Source:"fixture",Last:100,Bid:99,Ask:100,BidSize:10,AskSize:10}}}
	l,err:=openLedger("",false);if err!=nil{t.Fatal(err)}
	if err=l.mockTrade(s,now,now,c,"buy","123","",5,100);err!=nil{t.Fatal(err)}
	d:=l.snapshot();if len(d.MockLots)!=1||len(d.Positions)!=0||!d.MockLots[0].EntryQuoteAt.IsZero(){t.Fatal("mixed or fabricated records")}
	if err=l.mockTrade(s,now,now,c,"buy","123","",6,100);err==nil{t.Fatal("reused depth")}
	if err=l.mockTrade(s,now,now,c,"sell","",d.MockLots[0].ID,0,98);err==nil{t.Fatal("accepted changed bid")}
	if err=l.mockTrade(s,now,now,c,"sell","",d.MockLots[0].ID,0,99);err!=nil{t.Fatal(err)}
	d=l.snapshot();_,realized,_:=mockCash(d,c)
	if realized>=0||d.MockLots[0].Closed.IsZero(){t.Fatal("wrong sell outcome")}
	if err=l.mockTrade(s,now.Add(-time.Hour),now,c,"buy","123","",1,100);err==nil{t.Fatal("stale retrieval")}
	s.Quotes[0].AsOf=now.Add(-time.Hour)
	if err=l.mockTrade(s,now,now,c,"buy","123","",1,100);err==nil{t.Fatal("known stale exchange time")}
}
