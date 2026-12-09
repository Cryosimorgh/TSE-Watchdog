package main
import (
 "math"
 "testing"
 "time"
)
func abFixture()[]dailyBar {
 out:=[]dailyBar{}
 t:=time.Date(2025,1,1,0,0,0,0,time.UTC)
 prev:=1000.
 for i:=0;i<240;i++ {
  f:=float64(i)
  op:=prev*(1+.012*math.Sin(f*.61))
  last:=op*(1+.009*math.Cos(f*.31)+.002)
  out=append(out,dailyBar{Date:t.AddDate(0,0,i).Format("2006-01-02"),Open:op,Last:last,Close:last,High:math.Max(op,last)*1.01,Low:math.Min(op,last)*.99,Volume:10000+1000*math.Sin(f)})
  prev=last
 }
 return out
}
func TestABIdenticalDatesAndNoLookahead(t *testing.T) {
 raw:=abFixture();day:=raw[230].Date;c:=defaults();q:=Quote{ID:"1",Symbol:"TEST",Kind:"share"}
 at:=time.Now();a:=quantEvaluate(q,raw,day,c,at,true);b:=abEvaluate(q,raw,day,c,true,a)
 if !b.Ready||b.Tests!=40||len(b.Pairs)!=40||b.TestTo>=day {t.Fatalf("unexpected experiment %+v",b)}
 for i:=range b.Pairs {if i>0&&b.Pairs[i].Date<=b.Pairs[i-1].Date {t.Fatal("out of order test date")}}
 // Change only today's outcome and all future observations.
 raw[230].Last=raw[230].Open*1.005;raw[230].High=math.Max(raw[230].High,raw[230].Last);raw[230].Close=raw[230].Last
 for i:=231;i<len(raw);i++ {raw[i].Last*=20;raw[i].Close*=20;raw[i].Volume*=20}
 aa:=quantEvaluate(q,raw,day,c,at,true);bb:=abEvaluate(q,raw,day,c,true,aa)
 if b.Score!=bb.Score||b.MaxBuy!=bb.MaxBuy||b.Expected!=bb.Expected||b.A!=bb.A||b.B!=bb.B||b.ActualPP==bb.ActualPP {t.Fatal("lookahead or outcome did not change")}
}
func TestABMissingVolumeAndIntervals(t *testing.T) {
 raw:=abFixture();raw[229].Volume=0
 q:=Quote{ID:"1",Kind:"share"};c:=defaults();day:=raw[230].Date
 a:=quantEvaluate(q,raw,day,c,time.Now(),true);b:=abEvaluate(q,raw,day,c,true,a)
 if !a.HasModel||b.Ready {t.Fatal("missing feature must not be invented")}
 d:=make([]float64,40);for i:=range d {d[i]=.01}
 lo,hi,ok:=abInterval(d);if !ok||math.Abs(lo-1)>1e-9||math.Abs(hi-1)>1e-9 {t.Fatal(lo,hi,ok)}
 if _,ok:=abPSR(d,0);ok {t.Fatal("undefined zero-variance Sharpe")}
}
func TestABMatchedPerformance(t *testing.T) {
 p:=abPerf([]float64{.1,0,-.1},2,0,.06,0)
 if p.Trades!=2||math.Abs(p.MeanNetPP)>1e-9||math.Abs(p.CompoundPP+1)>1e-9||math.Abs(p.DrawdownPP-10)>1e-9||math.Abs(p.MAEPP-2)>1e-9 {t.Fatalf("%+v",p)}
}
