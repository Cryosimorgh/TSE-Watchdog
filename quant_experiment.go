package main

import (
 "math"
 "math/rand"
 "sort"
)

// Fixed research protocol. Do not tune parameters against the evaluation block.
// A is the existing gap-only predictor. B conditions on multiple lagged features.
// Neither arm gets the target day's high, low, last, or volume as input.
const quantExperimentVersion = "ab-2026-12-v1"
const abFeatureCount = 8
const abLookback = 20
const abWindow = 180
const abNeighbors = 60
const abTestWindow = 40

type abVector [abFeatureCount]float64
type abSample struct {
 Date string
 Gap, Ratio float64
 X abVector
 Ready bool
}
type abPerformance struct {
 Trades int
 MAEPP, MeanNetPP, TradeMeanPP, CompoundPP, DrawdownPP, Sharpe, PSR float64
 HasSharpe, HasPSR bool
}
type abPair struct {
 Date string
 ActualPP, ForecastAPP, ForecastBPP, ReturnAPP, ReturnBPP float64
}
type abExperiment struct {
 Version, State, TestFrom, TestTo string
 Ready, Qualified, HasSharpe, HasOutcome, HasFrozen bool
 Samples, Tests, RankA, RankB int
 Score, Expected, MaxBuy, Target, Adverse, TailLoss, Sharpe, Volatility float64
 Quantity, CapitalToman, RiskToman float64
 ErrorPP, ActualPP, FrozenScore, FrozenExpected, FrozenErrorPP, FrozenActualPP float64
 A, B abPerformance
 DeltaMeanPP, DeltaMAEPP, DeltaLowPP, DeltaHighPP float64
 HasInterval bool
 Pairs []abPair
}
type abSummary struct {
 Version string
 Available, Matched, BLowerMAE, BHigherMean, BHigherSharpe, ComparableSharpe, BQualified, FrozenMatched int
 MeanDeltaMAEPP, MeanDeltaNetPP, MeanFrozenErrorAPP, MeanFrozenErrorBPP float64
}

// Only prior completed traded bars are supplied. Volume is in shares/contracts;
// close*volume is a monetary-volume approximation, not reported turnover.
func abFeatures(prior []dailyBar, opening float64)(abVector,bool) {
 var x abVector
 if len(prior)<abLookback+1||!validPrice(opening) {return x,false}
 b:=prior[len(prior)-abLookback-1:]
 last:=b[len(b)-1]
 if !validPrice(last.Close)||math.Abs(opening/last.Close-1)>.25 {return x,false}
 var returns,turns,impact []float64
 for i:=1;i<len(b);i++ {
  p,q:=b[i-1],b[i]
  if !quantBarOK(p)||!quantBarOK(q)||!validPrice(q.Volume) {return x,false}
  ret:=math.Log(q.Close/p.Close)
  turnover:=q.Close*q.Volume
  if !validPrice(turnover)||math.Abs(ret)>.30 {return x,false}
  returns=append(returns,ret)
  turns=append(turns,math.Log(turnover))
  // Amihud-inspired absolute return / monetary-volume proxy. Flooring
  // the numerator handles genuine zero-return sessions without log(0).
  impact=append(impact,math.Log(math.Max(math.Abs(ret),1e-8))-math.Log(turnover))
 }
 mean:=0.0
 for _,v:=range returns {mean+=v/float64(len(returns))}
 var ss,turnMean,impactMean float64
 for i,v:=range returns {ss+=(v-mean)*(v-mean);turnMean+=turns[i]/float64(len(turns));impactMean+=impact[i]/float64(len(impact))}
 x=abVector{
  opening/last.Close-1,
  returns[len(returns)-1],
  math.Log(last.Close/b[len(b)-6].Close),
  math.Log(last.Close/b[0].Close),
  math.Log(last.Last/last.Open),
  math.Sqrt(ss/float64(len(returns)-1)),
  turns[len(turns)-1]-turnMean,
  impact[len(impact)-1]-impactMean,
 }
 for _,v:=range x {if math.IsNaN(v)||math.IsInf(v,0) {return abVector{},false}}
 return x,true
}

// Preserve A's eligible gap/ratio history, even if B lacks feature data.
// B's target vector may use the known opening only, never the target outcome.
func abHistory(raw []dailyBar,day string,opening float64)([]abSample,abVector,bool) {
 bars:=append([]dailyBar(nil),raw...)
 sort.SliceStable(bars,func(i,j int)bool{return bars[i].Date<bars[j].Date})
 var samples []abSample
 var prior []dailyBar
 seen:=map[string]bool{}
 for _,b:=range bars {
  if b.Date>=day {break}
  if seen[b.Date] {continue};seen[b.Date]=true
  if !quantBarOK(b) {prior=nil;continue}
  if len(prior)>0 {
   gap:=b.Open/prior[len(prior)-1].Close-1
   if math.Abs(gap)<=.25 {
    x,ok:=abFeatures(prior,b.Open)
    samples=append(samples,abSample{Date:b.Date,Gap:gap,Ratio:b.Last/b.Open,X:x,Ready:ok})
   }
  }
  prior=append(prior,b)
  if len(prior)>abLookback+1 {prior=prior[1:]}
 }
 x,ok:=abFeatures(prior,opening)
 return samples,x,ok
}

// Standardize each feature on training observations alone; constant features
// contribute zero distance. Equal weights and K are fixed, not optimized.
func abPredict(samples []abSample,target abVector)quantEstimate {
 if len(samples)>abWindow {samples=samples[len(samples)-abWindow:]}
 train:=make([]abSample,0,len(samples))
 for _,s:=range samples {if s.Ready {train=append(train,s)}}
 if len(train)<quantMinTrain {return quantEstimate{}}
 var mu,sd abVector
 for _,s:=range train {for j,v:=range s.X {mu[j]+=v/float64(len(train))}}
 for _,s:=range train {for j,v:=range s.X {d:=v-mu[j];sd[j]+=d*d}}
 for j:=range sd {sd[j]=math.Sqrt(sd[j]/float64(len(train)-1))}
 type neighbor struct{d,y float64}
 near:=make([]neighbor,0,len(train))
 for _,s:=range train {
  var d float64
  for j,v:=range s.X {if sd[j]>1e-12 {z:=(v-target[j])/sd[j];d+=z*z}}
  near=append(near,neighbor{d,s.Ratio})
 }
 sort.SliceStable(near,func(i,j int)bool{return near[i].d<near[j].d})
 if len(near)>abNeighbors {near=near[:abNeighbors]}
 ratios:=make([]float64,len(near))
 var mean,ss,tail float64
 for i,n:=range near {ratios[i]=n.y;mean+=n.y/float64(len(near))}
 for _,v:=range ratios {d:=v-mean;ss+=d*d}
 sort.Float64s(ratios)
 n:=int(math.Ceil(.05*float64(len(ratios))))
 for _,v:=range ratios[:n] {tail+=v/float64(n)}
 return quantEstimate{Mean:mean,Tail:tail,SE:math.Sqrt(ss/float64(len(ratios)-1)/float64(len(ratios))),Q10:ratios[int(.1*float64(len(ratios)-1))],Q90:ratios[int(.9*float64(len(ratios)-1))],Samples:len(ratios)}
}

// Probabilistic Sharpe ratio relative to zero true excess Sharpe.
// The normal approximation assumes independent observations and is diagnostic;
// it is not DSR, a multiple-testing adjustment, or a trade-win probability.
func abPSR(returns []float64,rf float64)(float64,bool) {
 sr,_,ok:=quantSharpe(returns,rf)
 if !ok||len(returns)<30 {return 0,false}
 var mu,m2,m3,m4 float64
 for _,v:=range returns {mu+=v/float64(len(returns))}
 for _,v:=range returns {d:=v-mu;m2+=d*d;m3+=d*d*d;m4+=d*d*d*d}
 n:=float64(len(returns));m2/=n;m3/=n;m4/=n
 if m2<=0 {return 0,false}
 skew:=m3/math.Pow(m2,1.5);kurt:=m4/(m2*m2)
 variance:=1-skew*sr+(kurt-1)*sr*sr/4
 if variance<=0||math.IsNaN(variance)||math.IsInf(variance,0) {return 0,false}
 return .5*math.Erfc(-sr*math.Sqrt(n-1)/math.Sqrt(2*variance)),true
}
func abPerf(ret []float64,trades int,tradeSum,err,rf float64)abPerformance {
 p:=abPerformance{Trades:trades}
 if len(ret)==0{return p}
 wealth,peak:=1.0,1.0
 for _,v:=range ret {
  p.MeanNetPP+=100*v/float64(len(ret))
  wealth*=1+v
  peak=math.Max(peak,wealth)
  p.DrawdownPP=math.Max(p.DrawdownPP,100*(1-wealth/peak))
 }
 p.CompoundPP=100*(wealth-1);p.MAEPP=100*err/float64(len(ret))
 if trades>0 {p.TradeMeanPP=100*tradeSum/float64(trades)}
 p.Sharpe,_,p.HasSharpe=quantSharpe(ret,rf)
 p.PSR,p.HasPSR=abPSR(ret,rf)
 return p
}

// Circular moving-block resampling of paired differences, deterministic seed.
// A five-observation block preserves some local dependence, not all dependence.
func abInterval(d []float64)(lo,hi float64,ok bool) {
 if len(d)<30 {return 0,0,false}
 rng:=rand.New(rand.NewSource(20261208))
 sims:=make([]float64,400)
 for i:=range sims {
  var total float64
  for j:=0;j<len(d); {
   start:=rng.Intn(len(d))
   for k:=0;k<5&&j<len(d);k++ {total+=d[(start+k)%len(d)];j++}
  }
  sims[i]=100*total/float64(len(d))
 }
 sort.Float64s(sims)
 return sims[9],sims[389],true
}

func abEvaluate(q Quote,raw []dailyBar,day string,c Config,recap bool,control quantRow)abExperiment {
 b:=abExperiment{Version:quantExperimentVersion,State:"Insufficient matched feature history"}
 if !control.HasModel {return b}
 opening:=q.Open
 if recap {
  _,_,target:=quantSamples(raw,day);opening=target.Open
 }
 samples,x,ok:=abHistory(raw,day,opening)
 if !ok {return b}
 e:=abPredict(samples,x)
 if e.Samples==0 {return b}
 b.Ready=true;b.Samples=e.Samples;b.State="Experimental shadow only"
 expected,score,tail,cap,sh,vol,hasSh:=quantEdge(e,opening,control.Entry,c)
 b.Expected=100*expected;b.Score=10000*score;b.TailLoss=100*tail;b.MaxBuy=cap;b.Sharpe=sh;b.HasSharpe=hasSh;b.Volatility=100*vol
 b.Target=opening*e.Mean;b.Adverse=opening*e.Q10
 stress:=math.Min(1,math.Max(.10,2*tail));if q.Kind!="share" {stress=1}
 unitCost:=control.Entry*(1+c.FeeRate)*control.Multiplier/10
 if validPrice(unitCost) {
  qty:=math.Floor(math.Min(.10*c.PortfolioToman/unitCost,c.PortfolioToman*c.RiskFraction/(unitCost*stress)))
  if !recap {qty=math.Min(qty,math.Floor(math.Max(0,q.AskSize)*.10))}
  b.Quantity=math.Max(0,qty);b.CapitalToman=b.Quantity*unitCost;b.RiskToman=b.CapitalToman*stress
 }
 if control.Observed {b.HasOutcome=true;b.ActualPP=control.ActualReturn;b.ErrorPP=b.ActualPP-b.Expected}
 aTrain:=make([]quantSample,len(samples))
 for i,s:=range samples {aTrain[i]=quantSample{gap:s.Gap,ratio:s.Ratio}}
 start:=len(samples)-abTestWindow;if start<quantMinTrain {start=quantMinTrain}
 var ar,br,diff []float64
 var ae,be,baseErr,aTradeSum,bTradeSum float64
 var aTrades,bTrades int
 for i:=start;i<len(samples);i++ {
  s:=samples[i];if !s.Ready {continue}
  a:=quantPredict(aTrain[:i],s.Gap);z:=abPredict(samples[:i],s.X)
  if a.Samples==0||z.Samples==0 {continue}
  // A and B see the same test session and opening-entry/last-exit proxy.
  av,as,_,_,_,_,ash:=quantEdge(a,1,1+quantSlip,c)
  bv,bs,_,_,_,_,bsh:=quantEdge(z,1,1+quantSlip,c)
  actual:=s.Ratio*(1-quantSlip)*(1-c.FeeRate)/((1+quantSlip)*(1+c.FeeRate))-1
  at,bt:=0.0,0.0
  if as>0&&ash {at=actual;aTrades++;aTradeSum+=at}
  if bs>0&&bsh {bt=actual;bTrades++;bTradeSum+=bt}
  ae+=math.Abs(av-actual);be+=math.Abs(bv-actual);baseErr+=math.Abs(1-s.Ratio)
  ar=append(ar,at);br=append(br,bt);diff=append(diff,bt-at)
  b.Pairs=append(b.Pairs,abPair{s.Date,100*actual,100*av,100*bv,100*at,100*bt})
 }
 b.Tests=len(ar)
 if b.Tests>0 {b.TestFrom=b.Pairs[0].Date;b.TestTo=b.Pairs[b.Tests-1].Date}
 b.A=abPerf(ar,aTrades,aTradeSum,ae,c.QuantRiskFreePerSession)
 b.B=abPerf(br,bTrades,bTradeSum,be,c.QuantRiskFreePerSession)
 b.DeltaMeanPP=b.B.MeanNetPP-b.A.MeanNetPP;b.DeltaMAEPP=b.B.MAEPP-b.A.MAEPP
 b.DeltaLowPP,b.DeltaHighPP,b.HasInterval=abInterval(diff)
 // Diagnostic qualifies B only as a shadow-model candidate. Historical
 // price MAE gate is translated back from cost-adjusted return MAE.
 costFactor:=(1-quantSlip)*(1-c.FeeRate)/((1+quantSlip)*(1+c.FeeRate))
 b.Qualified=b.Tests>=quantMinTest&&b.B.Trades>=10&&b.B.TradeMeanPP>0&&b.B.HasSharpe&&b.B.Sharpe>0&&b.HasSharpe&&score>0&&b.Quantity>0&&b.B.MAEPP<=100*baseErr*costFactor/float64(b.Tests)
 if b.Qualified {b.State="Positive shadow candidate; not a live BUY"}
 return b
}

func abSummarize(rows []quantRow)abSummary {
 s:=abSummary{Version:quantExperimentVersion}
 for _,r:=range rows {
  b:=r.Experiment
  if !b.Ready {continue};s.Available++
  if b.Qualified {s.BQualified++}
  if b.Tests>=quantMinTest {
   s.Matched++;s.MeanDeltaMAEPP+=b.DeltaMAEPP;s.MeanDeltaNetPP+=b.DeltaMeanPP
   if b.DeltaMAEPP<0 {s.BLowerMAE++};if b.DeltaMeanPP>0 {s.BHigherMean++}
   if b.A.HasSharpe&&b.B.HasSharpe {s.ComparableSharpe++;if b.B.Sharpe>b.A.Sharpe {s.BHigherSharpe++}}
  }
  if b.HasFrozen&&r.Frozen {s.FrozenMatched++;s.MeanFrozenErrorAPP+=math.Abs(r.FrozenErrorPP);s.MeanFrozenErrorBPP+=math.Abs(b.FrozenErrorPP)}
 }
 if s.Matched>0 {s.MeanDeltaMAEPP/=float64(s.Matched);s.MeanDeltaNetPP/=float64(s.Matched)}
 if s.FrozenMatched>0 {s.MeanFrozenErrorAPP/=float64(s.FrozenMatched);s.MeanFrozenErrorBPP/=float64(s.FrozenMatched)}
 return s
}
