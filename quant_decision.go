package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "math"
 "net/http"
 "os"
 "sort"
 "sync"
 "time"
)

// Opening-to-last research model. All price inputs and outputs are IRR per unit.
// A positive score is a conservative modeled edge in basis points, not a
// probability, a broker fill, or a guarantee of profitability.
const quantVersion = "opening-edge-v2-sharpe"
const quantSlip = 0.001
const quantMinTrain = 60
const quantMinTest = 30

type quantSample struct { gap, ratio float64 }
type quantEstimate struct {
 Mean, Tail, SE, Q10, Q90 float64
 Samples int
}
type quantRow struct {
 ID, Symbol, Kind, Action, Reason string
 At, QuoteAt, Expiry time.Time
 Entry, MaxBuy, Target, Adverse, Upper, Expected, Score, TailLoss, StressLoss float64
 Quantity, Multiplier, CapitalToman, RiskToman float64
 Samples, Tests, TestTrades, PredictedRank, ActualRank int
 MAE, BaselineMAE, TestNet float64
 Sharpe, ReturnVolatility, TestSharpe float64
 HasSharpe, HasTestSharpe bool
 Validated, Verified, Observed, HasModel, HasEntry bool
 ActualExit, ActualReturn, ErrorPP float64
 Frozen bool
 FrozenScore, FrozenExpected, FrozenEntry, FrozenErrorPP, FrozenActual float64
 FrozenSharpe float64
 FrozenHasSharpe bool
 FrozenVersion string
 Experiment abExperiment
}
type quantReport struct {
 Version, Mode, Date, Source, Warning string
 At time.Time
 FeeRate, SharpeWeight, RiskFreePerSession float64
 Demo, Partial bool
 BoardCount, Eligible, Attempted, Modeled, Validated, Qualified, Observed, FrozenCount int
 Rows, Hindsight []quantRow
 TradePlans []tradePlan
 Portfolio, ConditionalPortfolio tradePortfolio
 TradeReviews []tradeReview
 NextDate string
 NextPortfolio tradePortfolio
 NextPlans []tradePlan
 NextFrozen bool
 Pending bool
 ReplayEvaluation, FrozenEvaluation quantAssessment
 Experiment abSummary
}

type quantAssessment struct {
 Matched, TopN, TopOverlap int
 MAEPP, BiasPP, DirectionAccuracy, TopRegretPP float64
}

// Compare the same matched universe; regret is not an achievable trade return.
func assessQuant(rows []quantRow,frozen bool) quantAssessment {
 type item struct {id string; score,expected,actual float64}
 var items []item
 for _,r:=range rows {
  if frozen && r.Frozen {items=append(items,item{r.ID,r.FrozenScore,r.FrozenExpected,r.FrozenActual})}
  if !frozen && r.HasModel && r.Observed {items=append(items,item{r.ID,r.Score,r.Expected,r.ActualReturn})}
 }
 a:=quantAssessment{Matched:len(items)}
 if a.Matched==0 {return a}
 for _,x:=range items {a.MAEPP+=math.Abs(x.actual-x.expected);a.BiasPP+=x.actual-x.expected;if (x.expected>0)==(x.actual>0) {a.DirectionAccuracy++}}
 n:=float64(a.Matched);a.MAEPP/=n;a.BiasPP/=n;a.DirectionAccuracy=100*a.DirectionAccuracy/n
 a.TopN=10;if len(items)<10 {a.TopN=len(items)}
 sort.SliceStable(items,func(i,j int)bool{if items[i].score==items[j].score{return items[i].id<items[j].id};return items[i].score>items[j].score})
 picked:=map[string]bool{};var predictedTotal float64
 for _,x:=range items[:a.TopN] {picked[x.id]=true;predictedTotal+=x.actual}
 sort.SliceStable(items,func(i,j int)bool{if items[i].actual==items[j].actual{return items[i].id<items[j].id};return items[i].actual>items[j].actual})
 var actualTotal float64
 for _,x:=range items[:a.TopN] {actualTotal+=x.actual;if picked[x.id] {a.TopOverlap++}}
 a.TopRegretPP=math.Max(0,(actualTotal-predictedTotal)/float64(a.TopN))
 return a
}

func quantBarOK(b dailyBar) bool {
 return !b.NoTrades && validPrice(b.Open) && validPrice(b.Last) &&
 validPrice(b.Close) && validPrice(b.Low) && validPrice(b.High) &&
 b.Low <= b.Open && b.Open <= b.High && b.Low <= b.Last && b.Last <= b.High
}
func quantSamples(raw []dailyBar, day string) ([]quantSample, dailyBar, dailyBar) {
 bars:=append([]dailyBar(nil),raw...)
 sort.Slice(bars,func(i,j int)bool{return bars[i].Date<bars[j].Date})
 var samples []quantSample
 var prev, target dailyBar
 seen:=map[string]bool{}
 for _,b:=range bars {
  if b.Date>day {break}
  if seen[b.Date] {continue}
  seen[b.Date]=true
  if b.Date==day {target=b;break}
  if !quantBarOK(b) {prev=dailyBar{};continue}
  if validPrice(prev.Close) {
   gap:=b.Open/prev.Close-1
   if math.Abs(gap)<=.25 {samples=append(samples,quantSample{gap,b.Last/b.Open})}
  }
  prev=b
 }
 return samples,prev,target
}
func quantPredict(samples []quantSample,gap float64) quantEstimate {
 if len(samples)<quantMinTrain || math.Abs(gap)>.25 {return quantEstimate{}}
 if len(samples)>180 {samples=samples[len(samples)-180:]}
 near:=append([]quantSample(nil),samples...)
 sort.SliceStable(near,func(i,j int)bool{return math.Abs(near[i].gap-gap)<math.Abs(near[j].gap-gap)})
 if len(near)>60 {near=near[:60]}
 ratios:=make([]float64,len(near))
 var sum float64
 for i,s:=range near {ratios[i]=s.ratio;sum+=s.ratio}
 mean:=sum/float64(len(ratios))
 var ss float64
 for _,v:=range ratios {ss+=(v-mean)*(v-mean)}
 sort.Float64s(ratios)
 n:=int(math.Ceil(.05*float64(len(ratios))))
 var tail float64
 for _,v:=range ratios[:n] {tail+=v}
 return quantEstimate{Mean:mean,Tail:tail/float64(n),SE:math.Sqrt(ss/float64(len(ratios)-1)/float64(len(ratios))),Q10:ratios[int(.1*float64(len(ratios)-1))],Q90:ratios[int(.9*float64(len(ratios)-1))],Samples:len(ratios)}
}
// The risk-free benchmark is an explicit return fraction for one session.
// Zero means a cash benchmark, not a claim about prevailing interest rates.
func validateQuantConfig(c Config) error {
 if !finiteNonneg(c.QuantSharpeWeight)||c.QuantSharpeWeight>5||!finiteNonneg(c.QuantRiskFreePerSession)||c.QuantRiskFreePerSession>.1 {
  return fmt.Errorf("QuantSharpeWeight must be 0–5 and QuantRiskFreePerSession 0–0.1")
 }
 return nil
}

func quantSharpe(returns []float64,rf float64)(sharpe,sd float64,ok bool) {
 if len(returns)<2 {return}
 var mean float64
 for _,v:=range returns {if math.IsNaN(v)||math.IsInf(v,0){return 0,0,false};mean+=v}
 mean/=float64(len(returns))
 var sum float64
 for _,v:=range returns {d:=v-mean;sum+=d*d}
 sd=math.Sqrt(sum/float64(len(returns)-1))
 if sd<=1e-12||math.IsNaN(sd)||math.IsInf(sd,0) {return 0,0,false}
 return (mean-rf)/sd,sd,true
}

// Sharpe enters the objective in return units: excess return minus
// weight*volatility = volatility*(Sharpe-weight). Never add dimensionless
// Sharpe directly to a basis-point score. Solve the same objective for entry.
func quantEdge(e quantEstimate,open,entry float64,c Config)(expected,score,tailLoss,maxBuy,sharpe,vol float64,hasSharpe bool) {
 if e.Samples<2||!validPrice(open)||!validPrice(entry) {return}
 factor:=open*(1-quantSlip)*(1-c.FeeRate)
 cost:=entry*(1+c.FeeRate)
 mean,tail,se:=e.Mean*factor,e.Tail*factor,e.SE*factor
 sigma:=se*math.Sqrt(float64(e.Samples))
 expected=mean/cost-1
 vol=sigma/cost
 excess:=expected-c.QuantRiskFreePerSession
 if vol>1e-12 {sharpe=excess/vol;hasSharpe=true}
 tailLoss=math.Max(0,1-tail/cost)
 score=excess-.5*tailLoss-1.96*se/cost-c.QuantSharpeWeight*vol
 adjustedMean:=mean-1.96*se-c.QuantSharpeWeight*sigma
 ceiling:=adjustedMean/(1+c.QuantRiskFreePerSession)
 if ceiling>tail {ceiling=(adjustedMean+.5*tail)/(1.5+c.QuantRiskFreePerSession)}
 maxBuy=math.Max(0,math.Floor(ceiling/(1+c.FeeRate)))
 return
}
func quantValidate(samples []quantSample,c Config)(tests,trades int,mae,baseline,net,sharpe float64,hasSharpe bool) {
 start:=len(samples)-40
 if start<quantMinTrain {start=quantMinTrain}
 var sessionReturns []float64
 for i:=start;i<len(samples);i++ {
  s:=samples[i]
  e:=quantPredict(samples[:i],s.gap)
  if e.Samples==0 {continue}
  tests++
  mae+=math.Abs(e.Mean-s.ratio)
  baseline+=math.Abs(1-s.ratio)
  _,score,_,_,_,_,validSharpe:=quantEdge(e,1,1+quantSlip,c)
  realized:=0.0 // cash earns zero in the simulated no-trade session
  if score>0&&validSharpe {
   trades++
   realized=s.ratio*(1-quantSlip)*(1-c.FeeRate)/((1+quantSlip)*(1+c.FeeRate))-1
   net+=realized
  }
  sessionReturns=append(sessionReturns,realized)
 }
 if tests>0 {mae/=float64(tests);baseline/=float64(tests)}
 if trades>0 {net/=float64(trades)}
 sharpe,_,hasSharpe=quantSharpe(sessionReturns,c.QuantRiskFreePerSession)
 return
}
func quantEvaluate(q Quote,raw []dailyBar,day string,c Config,at time.Time,recap bool) quantRow {
 r:=quantRow{ID:q.ID,Symbol:q.Symbol,Kind:q.Kind,At:at,QuoteAt:q.AsOf,Expiry:q.Expiry,Action:"INSUFFICIENT",Reason:"Missing valid dated opening price or training history",Multiplier:1}
 if q.Kind!="share" {
  if !validPrice(q.Multiplier)||q.Expiry.IsZero()||scanDay(q.Expiry)<=day {r.Reason="Missing contract terms or expiry on/before session";return r}
  r.Multiplier=q.Multiplier
 }
 samples,prev,target:=quantSamples(raw,day)
 opening,entry:=q.Open,q.Ask
 if recap {opening=target.Open;entry=opening*(1+quantSlip)}
 if recap && quantBarOK(target) {
  r.HasEntry=true;r.Entry=entry;r.ActualExit=target.Last
  r.Observed=true;r.ActualReturn=100*(target.Last*(1-quantSlip)*(1-c.FeeRate)/(entry*(1+c.FeeRate))-1)
 }
 if !validPrice(opening)||!validPrice(prev.Close)||!validPrice(entry) {return r}
 r.HasEntry=true;r.Entry=entry
 // For a live session only use the explicitly supplied previous close if it
 // agrees with the last daily observation; never train on today's final bar.
 if !recap && (!validPrice(q.Prev)||math.Abs(q.Prev/prev.Close-1)>.01) {r.Reason="Previous daily close and board reference disagree";return r}
 e:=quantPredict(samples,opening/prev.Close-1)
 if e.Samples==0 {return r}
 r.HasModel=true;r.Samples=e.Samples
 r.Tests,r.TestTrades,r.MAE,r.BaselineMAE,r.TestNet,r.TestSharpe,r.HasTestSharpe=quantValidate(samples,c)
 r.MAE*=100;r.BaselineMAE*=100;r.TestNet*=100
 expected,score,tail,maxBuy,sharpe,vol,hasSharpe:=quantEdge(e,opening,entry,c)
 r.Sharpe=sharpe;r.ReturnVolatility=100*vol;r.HasSharpe=hasSharpe
 r.Validated=r.Tests>=quantMinTest&&r.TestTrades>=10&&r.MAE<=r.BaselineMAE&&r.TestNet>0&&r.HasTestSharpe&&r.TestSharpe>0&&r.HasSharpe
 r.Expected=100*expected;r.Score=10000*score;r.TailLoss=100*tail;r.MaxBuy=maxBuy
 r.Target=opening*e.Mean;r.Adverse=opening*e.Q10;r.Upper=opening*e.Q90
 // Long options are sized for full-premium loss; for shares a minimum 10%
 // stress loss or twice estimated tail loss is used, capped at full cost.
 stress:=math.Min(1,math.Max(.10,2*tail))
 if q.Kind!="share" {stress=1}
 r.StressLoss=100*stress
 unitCost:=entry*(1+c.FeeRate)*r.Multiplier/10
 if validPrice(unitCost) {
  qty:=math.Floor(math.Min(.10*c.PortfolioToman/unitCost,c.PortfolioToman*c.RiskFraction/(unitCost*stress)))
  if !recap {qty=math.Min(qty,math.Floor(math.Max(0,q.AskSize)*.10))}
  r.Quantity=math.Max(0,qty);r.CapitalToman=r.Quantity*unitCost;r.RiskToman=r.CapitalToman*stress
 }
 if r.Observed {r.ErrorPP=r.ActualReturn-r.Expected}
 r.Action="AVOID";r.Reason="Non-positive conservative modeled edge"
 if score>0 {
  r.Action="WAIT";r.Reason="Wait for entry at or below maximum buy price with verified liquidity"
 }
 if !r.Validated {r.Action="RESEARCH";r.Reason="Walk-forward diagnostic did not clear sample, baseline, net-return and positive Sharpe gates"}
 if q.Kind!="share" {r.Action="RESEARCH";r.Reason="Exact-contract premium model only; expiry/IV/settlement and option-specific prospective validation required"}
 if recap && r.Validated && score>0 && q.Kind=="share" {r.Action="REPLAY PICK";r.Reason="Opening-price proxy; not an actual order or archived prediction"}
 return r
}

func quantDay(now time.Time,c Config)string {
 n:=now.In(tehran)
 for i:=0;i<370;i++ {
  _,end,open:=sessionBounds(n,c)
  if open&&(i>0||n.Hour()*60+n.Minute()>=end) {return scanDay(n)}
  n=n.AddDate(0,0,-1)
 }
 return ""
}

func quantFrozenPath(a *App,day string)string {
 if a==nil||a.ledger==nil||a.ledger.path==""||day=="" {return ""}
 return a.ledger.path+".quant-"+day+".json"
}
func quantFreeze(a *App,r quantReport)error {
 path:=quantFrozenPath(a,r.Date)
 if path==""||r.Demo||r.Mode!="LIVE"||(r.Modeled==0&&len(r.TradePlans)==0) {return nil}
 // First completed request with a model is immutable. Never replace a
 // historical score with one computed after outcomes were available.
 f,e:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if errors.Is(e,os.ErrExist) {return nil}
 if e!=nil {return e}
 defer f.Close()
 if e=json.NewEncoder(f).Encode(r);e!=nil {return e}
 return f.Sync()
}
func quantReadFrozen(a *App,day string)(quantReport,error) {
 var r quantReport
 path:=quantFrozenPath(a,day)
 if path=="" {return r,nil}
 f,e:=os.Open(path)
 if errors.Is(e,os.ErrNotExist) {return r,nil}
 if e!=nil{return r,e}
 defer f.Close()
 if e=json.NewDecoder(f).Decode(&r);e!=nil{return quantReport{},e}
 if (r.Version!=quantVersion&&r.Version!="opening-edge-v1")||r.Date!=day||r.Mode!="LIVE"||r.Demo||scanDay(r.At)!=day||r.FeeRate<0||r.FeeRate>=.1 {return quantReport{},fmt.Errorf("invalid frozen forecast")}
 return r,nil
}

func quantScan(ctx context.Context,a *App,b *marketBrowser,store *Store,c Config,demo bool,now time.Time) quantReport {
 r:=quantReport{Version:quantVersion,At:now,Demo:demo,Mode:"RECAP",Date:quantDay(now,c),FeeRate:c.FeeRate,SharpeWeight:c.QuantSharpeWeight,RiskFreePerSession:c.QuantRiskFreePerSession,Source:"Daily open/last proxies; not executable prices"}
 if demo {r.Warning="Synthetic fixture data; not live market evidence. "}
 liveMode:=!demo&&session(now,c)
 if liveMode {r.Mode="LIVE";r.Date=scanDay(now);r.Source="Provider board + dated histories; opening-to-close model"}
 if r.Date=="" {r.Warning+="No completed configured session.";return r}
 if !liveMode&&!demo {if next:=tradeNextOpen(now,c);!next.IsZero(){r.NextDate=scanDay(next)}}
 var board Snapshot
 var secondary []Quote
 if liveMode {board,secondary=b.load(ctx,c);r.At=time.Now()}
 if !liveMode {
  // Always refresh the latest provider/catalog even when an archive exists.
  latest,_,_:=b.latest(ctx,c,store)
  // Prefer the actual historical session universe, not today's survivors.
  if store!=nil&&!demo {
   scans,e:=store.quantOpeningArchive(r.Date,false)
   if e==nil&&len(scans)>0 {board=scans[0].Snapshot;r.Source+="; first recorded session board"}
   if e!=nil {r.Warning+="Session archive unavailable: "+e.Error()+". "}
  }
  if len(board.Quotes)==0 {
   board=latest
   r.Source+="; current catalog membership proxy (survivorship bias)"
  } else {board.Notes=append(append([]string(nil),board.Notes...),latest.Notes...)}
 }
 if len(board.Quotes)==0 {r.Warning+="No provider or archive board. ";return r}
 r.BoardCount=len(board.Quotes)
 for _,note:=range board.Notes {r.Warning+=note+". "}
 var frozen quantReport
 if !liveMode&&!demo {
  var e error
  frozen,e=quantReadFrozen(a,r.Date)
  if e!=nil {r.Warning+="Frozen forecast unavailable: "+e.Error()+". "}
  if len(frozen.Rows)==0 {r.Warning+="No prospectively saved forecast for this date; replay scores are retrospective only. "}
 }
 jobs:=make(chan Quote,len(board.Quotes)+len(frozen.Rows))
 seen:=map[string]bool{}
 add:=func(q Quote) {
  if !validCode(q.ID)||seen[q.ID]||(q.Kind!="share"&&q.Kind!="call"&&q.Kind!="put"){return}
  seen[q.ID]=true;jobs<-q;r.Eligible++
 }
 for _,q:=range board.Quotes {add(q)}
 // Frozen symbols absent from a subsequent board still require outcome review.
 // Shares can be resolved by exact ID; missing option terms remain unavailable.
 for _,x:=range frozen.Rows {add(Quote{ID:x.ID,Symbol:x.Symbol,Kind:x.Kind,Expiry:x.Expiry,Multiplier:x.Multiplier})}
 close(jobs)
 type result struct {row quantRow;plans,nextPlans []tradePlan;bars []dailyBar;err bool}
 results:=make(chan result,r.Eligible)
 workers:=c.ScoutWorkers;if workers<1||workers>8 {workers=4}
 var wg sync.WaitGroup
 for i:=0;i<workers;i++ {
  wg.Add(1);go func(){
   defer wg.Done()
   for q:=range jobs {
    if ctx.Err()!=nil {continue}
    required:=r.Date;if liveMode{required=quantDay(r.At,c)}
    bars,e:=b.historyForDay(ctx,q.Symbol,q.ID,required)
    if e!=nil {results<-result{err:true};continue}
    verified:=false
    if liveMode&&q.Active&&fresh(q,r.At,c)&&spread(q)<=5 {
     for _,x:=range secondary {
      if x.ID!=q.ID||!corroborate(q,[]Quote{x},r.At,c) {continue}
      verified=true
      // Conservative execution inputs: more expensive ask, lower displayed
      // depth, and older exchange timestamp, not the more favorable feed.
      q.Ask=math.Max(q.Ask,x.Ask);q.Bid=math.Min(q.Bid,x.Bid)
      q.AskSize=math.Min(q.AskSize,x.AskSize)
      if x.AsOf.Before(q.AsOf) {q.AsOf=x.AsOf}
      break
     }
    }
    row:=quantEvaluate(q,bars,r.Date,c,r.At,!liveMode)
    plans:=tradeEvaluate(q,bars,r.Date,c,r.At,!liveMode)
    var nextPlans []tradePlan
    if r.NextDate!="" {nextPlans=tradeEvaluate(q,bars,r.NextDate,c,r.At,true)}
    for i:=range plans {p:=&plans[i];p.Verified=liveMode&&verified&&spread(q)<=5&&fresh(q,time.Now(),c);if liveMode&&p.State=="LIMIT PLAN" {if !p.Verified {p.State="UNVERIFIED LIMIT";p.Reason="Independent fresh quote required for allocation"} else if q.Ask<=p.Entry {p.State="ENTRY AVAILABLE"} else {p.State="WAIT FOR LIMIT"}}}
    row.Experiment=abEvaluate(q,bars,r.Date,c,!liveMode,row)
    if liveMode {
     lo,_,_:=sessionBounds(r.At,c);lt:=r.At.In(tehran)
     openingWindow:=lt.Hour()*60+lt.Minute()<lo+20
     // A strict verification gate is separate from the numerical forecast.
     row.Verified=verified&&spread(q)<=5
     if row.Validated&&row.Score>0&&q.Kind=="share" {
      if row.Verified&&openingWindow&&row.Quantity>0&&q.Ask<=row.MaxBuy {row.Action="BUY CANDIDATE";row.Reason="Positive edge, opening window, fresh corroborated book; manual execution only"}
      if !openingWindow {row.Reason="Model validated for opening entries only; wait for next session"}
     }
    }
    results<-result{row:row,plans:plans,nextPlans:nextPlans,bars:bars}
   }
  }()
 }
 wg.Wait();close(results)
 frozenByID:=map[string]quantRow{}
 for _,x:=range frozen.Rows {if x.HasModel {frozenByID[x.ID]=x}}
 historyByID:=map[string][]dailyBar{}
 for x:=range results {
  r.Attempted++
  if x.err {continue}
  row:=x.row
  historyByID[row.ID]=x.bars
  r.NextPlans=append(r.NextPlans,x.nextPlans...)
  for _,p:=range x.plans {if liveMode&&(!session(time.Now(),c)||time.Since(p.QuoteAt)>time.Duration(c.MaxAgeSeconds)*time.Second){p.Verified=false;p.QtyCap=0;if p.State!="RESEARCH"{p.State="UNVERIFIED LIMIT";p.Reason="Quote expired during scan"}};r.TradePlans=append(r.TradePlans,p)}
  if z,ok:=frozenByID[row.ID];ok&&row.Observed&&validPrice(z.Entry) {
   row.Frozen=true;row.FrozenScore=z.Score;row.FrozenExpected=z.Expected;row.FrozenEntry=z.Entry
   row.FrozenVersion=frozen.Version;row.FrozenSharpe=z.Sharpe;row.FrozenHasSharpe=z.HasSharpe
   row.FrozenActual=100*(row.ActualExit*(1-quantSlip)*(1-frozen.FeeRate)/(z.Entry*(1+frozen.FeeRate))-1)
   row.FrozenErrorPP=row.FrozenActual-z.Expected;r.FrozenCount++
   if z.Experiment.Ready&&z.Experiment.Version==quantExperimentVersion {
    row.Experiment.HasFrozen=true;row.Experiment.FrozenScore=z.Experiment.Score;row.Experiment.FrozenExpected=z.Experiment.Expected
    row.Experiment.FrozenActualPP=row.FrozenActual;row.Experiment.FrozenErrorPP=row.FrozenActual-z.Experiment.Expected
   }
  }
  if row.HasModel {r.Modeled++}
  if row.Validated {r.Validated++}
  if row.Observed {r.Observed++}
  if row.Action=="BUY CANDIDATE" {
   // Data acquisition can consume the quote lifetime or end the session.
   endCheck:=time.Now()
   lo,_,_:=sessionBounds(endCheck,c);lt:=endCheck.In(tehran)
   if !session(endCheck,c)||lt.Hour()*60+lt.Minute()>=lo+20||row.QuoteAt.IsZero()||time.Since(row.QuoteAt)>time.Duration(c.MaxAgeSeconds)*time.Second {row.Action="WAIT";row.Reason="Scan elapsed beyond quote lifetime or opening window";row.Verified=false}
  }
  if row.Action=="BUY CANDIDATE"||row.Action=="REPLAY PICK" {r.Qualified++}
  r.Rows=append(r.Rows,row)
 }
 r.Partial=r.Attempted<r.Eligible||len(r.Rows)<r.Attempted
 if r.Partial {r.Warning+="History coverage incomplete; ranking is not a full-market result. "}
 sort.SliceStable(r.Rows,func(i,j int)bool{
  a,b:=r.Rows[i],r.Rows[j]
  if a.HasModel!=b.HasModel {return a.HasModel}
  if a.Score!=b.Score {return a.Score>b.Score}
  return a.ID<b.ID
 })
 rank:=0
 for i:=range r.Rows {if r.Rows[i].HasModel {rank++;r.Rows[i].PredictedRank=rank};if r.Rows[i].Observed {r.Hindsight=append(r.Hindsight,r.Rows[i])}}
 sort.SliceStable(r.Hindsight,func(i,j int)bool{if r.Hindsight[i].ActualReturn!=r.Hindsight[j].ActualReturn{return r.Hindsight[i].ActualReturn>r.Hindsight[j].ActualReturn};return r.Hindsight[i].ID<r.Hindsight[j].ID})
 actualRanks:=map[string]int{}
 for i:=range r.Hindsight {r.Hindsight[i].ActualRank=i+1;actualRanks[r.Hindsight[i].ID]=i+1}
 for i:=range r.Rows {r.Rows[i].ActualRank=actualRanks[r.Rows[i].ID]}
 // Both rankings use the identical subset where both models are available.
 matched:=[]int{}
 for i:=range r.Rows {if r.Rows[i].HasModel&&r.Rows[i].Experiment.Ready {matched=append(matched,i);r.Rows[i].Experiment.RankA=len(matched)}}
 sort.SliceStable(matched,func(i,j int)bool{a,b:=r.Rows[matched[i]],r.Rows[matched[j]];if a.Experiment.Score==b.Experiment.Score {return a.ID<b.ID};return a.Experiment.Score>b.Experiment.Score})
 for i,j:=range matched {r.Rows[j].Experiment.RankB=i+1}
 r.Experiment=abSummarize(r.Rows)
 sort.SliceStable(r.TradePlans,func(i,j int)bool{a,b:=r.TradePlans[i],r.TradePlans[j];if a.Score==b.Score {if a.ID==b.ID{return a.Rule.Horizon<b.Rule.Horizon};return a.ID<b.ID};return a.Score>b.Score})
 if liveMode&&session(time.Now(),c)&&scanDay(time.Now())==r.Date&&ctx.Err()==nil {
  refreshCtx,cancel:=context.WithTimeout(ctx,20*time.Second);freshBoard,second:=b.load(refreshCtx,c);cancel();refreshAt:=time.Now()
  books:=map[string]Quote{};others:=map[string]Quote{}
  for _,q:=range freshBoard.Quotes{books[q.ID]=q};for _,q:=range second{others[q.ID]=q}
  for i:=range r.TradePlans {p:=&r.TradePlans[i];q,ok:=books[p.ID];x,hasSecond:=others[p.ID];p.Verified=false;p.QtyCap=0
   if ok&&q.Active&&fresh(q,refreshAt,c)&&spread(q)<=5 {
    p.QuoteAt=q.AsOf;p.QtyCap=math.Floor(math.Min(.1*c.PortfolioToman/p.UnitCost,c.PortfolioToman*c.RiskFraction/(p.UnitCost*p.Stress)))
    p.QtyCap=math.Min(p.QtyCap,math.Floor(q.AskSize*.1));p.Ask=q.Ask
    if hasSecond&&corroborate(q,[]Quote{x},refreshAt,c) {p.Verified=true;p.Ask=math.Max(q.Ask,x.Ask);p.QtyCap=math.Min(p.QtyCap,math.Floor(x.AskSize*.1));if x.AsOf.Before(p.QuoteAt){p.QuoteAt=x.AsOf}}
   }
   if p.Validated&&p.Score>0&&p.QtyCap>0 {p.State="UNVERIFIED LIMIT";p.Reason="Conditional only: independent quote not confirmed";if p.Verified{p.Reason="Fresh corroborated book; manual limit order";if p.Ask<=p.Entry{p.State="ENTRY AVAILABLE"}else{p.State="WAIT FOR LIMIT"}}}else{p.State="RESEARCH";p.Reason="No positive validated edge or fresh executable depth"}
  }
 }
 r.Portfolio=tradeAllocate(r.TradePlans,c,liveMode)
 if liveMode {r.ConditionalPortfolio=tradeAllocate(r.TradePlans,c,false)}
 if r.NextDate!="" {
  sort.SliceStable(r.NextPlans,func(i,j int)bool{a,b:=r.NextPlans[i],r.NextPlans[j];if a.Score==b.Score{if a.ID==b.ID{return a.Rule.Horizon<b.Rule.Horizon};return a.ID<b.ID};return a.Score>b.Score})
  r.NextPortfolio=tradeAllocate(r.NextPlans,c,false)
  archive:=quantReport{Version:quantVersion,Date:r.NextDate,FeeRate:c.FeeRate,SharpeWeight:c.QuantSharpeWeight,RiskFreePerSession:c.QuantRiskFreePerSession,Partial:r.Partial,Portfolio:r.NextPortfolio,TradePlans:r.NextPlans}
  // Never claim a partial first scan was the full market.
  if !r.Partial {if e:=tradeFreezePremarket(a,archive,c);e!=nil{r.Warning+="Premarket archive write failed: "+e.Error()+". "}}
  if z,e:=tradeReadPremarket(a,r.NextDate,c);e==nil&&len(z.TradePlans)>0 {r.NextFrozen=true}
  if len(r.NextPlans)>25 {r.NextPlans=r.NextPlans[:25]}
 }
 if !demo {r.TradeReviews=reviewTradeArchive(ctx,a,b,r,c,historyByID)}
 if !liveMode {r.ReplayEvaluation=assessQuant(r.Rows,false);r.FrozenEvaluation=assessQuant(r.Rows,true)}
 if liveMode {
  if !session(time.Now(),c)||scanDay(time.Now())!=r.Date {r.Warning+="Session ended during scan; no forecast frozen. "} else if e:=quantFreeze(a,r);e!=nil {r.Warning+="Forecast archive write failed: "+e.Error()+". "}
 }
 return r
}

type quantChartData struct {
 Mode, Date string
 Plan quantRow
 TradePlans, NextPlans []tradePlan
 NextDate string
 Bars []dailyBar
}
func quantRoutes(mux *http.ServeMux,a *App,b *marketBrowser,store *Store,c Config,demo bool) {
 var mu sync.Mutex
 var cached quantReport
 var checked time.Time
 refresh:=make(chan struct{},1)
 modeAt:=func(now time.Time)(string,string){if !demo&&session(now,c){return "LIVE",scanDay(now)};return "RECAP",quantDay(now,c)}
 continuous:=!demo&&a!=nil&&a.engineContext!=nil
 if continuous {
  go func(){
   for {
    if a.engineContext.Err()!=nil{return}
    ctx,cancel:=context.WithTimeout(a.engineContext,5*time.Minute)
    r:=quantScan(ctx,a,b,store,c,false,time.Now());cancel()
    mu.Lock();cached=r;checked=time.Now();mu.Unlock()
    delay:=time.Duration(c.PollSeconds)*time.Second
    if delay<30*time.Second{delay=30*time.Second}
    if r.Mode=="RECAP"&&!r.Partial{delay=5*time.Minute}
    timer:=time.NewTimer(delay)
    select{case <-a.engineContext.Done():timer.Stop();return;case <-refresh:timer.Stop();case <-timer.C:}
   }
  }()
 }
 getReport:=func(req *http.Request)quantReport {
  now:=time.Now();mode,day:=modeAt(now)
  if continuous{
   if req.URL.Query().Get("refresh")=="1"{select{case refresh<-struct{}{}:default:}}
   mu.Lock();r:=cached;mu.Unlock()
   if r.Mode!=mode||r.Date!=day{return quantReport{Version:quantVersion,Mode:mode,Date:day,Pending:true,Warning:"Computing market-wide trade plans. This page refreshes automatically; no current result yet."}}
   if mode=="LIVE" {
    r.TradePlans=append([]tradePlan(nil),r.TradePlans...)
    stale:=false
    for i:=range r.TradePlans{p:=&r.TradePlans[i];if p.QuoteAt.IsZero()||now.Sub(p.QuoteAt)>time.Duration(c.MaxAgeSeconds)*time.Second{p.Verified=false;if p.State!="RESEARCH"{p.State="UNVERIFIED LIMIT";p.Reason="Quote expired; awaiting fresh scan";p.QtyCap=0;stale=true}}}
    if stale {r.Portfolio=tradeAllocate(r.TradePlans,c,true);r.ConditionalPortfolio=tradeAllocate(r.TradePlans,c,false);r.Warning+="Expired quotes excluded from allocation. "}
    r.Rows=append([]quantRow(nil),r.Rows...)
    lo,_,_:=sessionBounds(now,c);lt:=now.In(tehran)
    for i:=range r.Rows{p:=&r.Rows[i];if p.Action=="BUY CANDIDATE"&&(lt.Hour()*60+lt.Minute()>=lo+20||now.Sub(p.QuoteAt)>time.Duration(c.MaxAgeSeconds)*time.Second){p.Action="WAIT";p.Verified=false}}
   }
   return r
  }
  mu.Lock();defer mu.Unlock()
  if cached.Mode==mode&&cached.Date==day&&time.Since(checked)<time.Minute&&req.URL.Query().Get("refresh")!="1"{return cached}
  ctx,cancel:=context.WithTimeout(req.Context(),90*time.Second);defer cancel()
  cached=quantScan(ctx,a,b,store,c,demo,now);checked=time.Now()
  return cached
 }
 mux.HandleFunc("/opportunities",func(w http.ResponseWriter,req *http.Request){
  if req.Method!="GET" {http.Error(w,"GET only",405);return}
  r:=getReport(req);w.Header().Set("Content-Type","text/html; charset=utf-8");w.Header().Set("Cache-Control","no-store")
  if e:=page.ExecuteTemplate(w,"opportunities.html",r);e!=nil {fmt.Printf("opportunities render: %v\n",e)}
 })
 mux.HandleFunc("/api/opportunity-chart",func(w http.ResponseWriter,req *http.Request){
  if req.Method!="GET" {http.Error(w,"GET only",405);return}
  id:=req.URL.Query().Get("id")
  if !validCode(id) {http.Error(w,"Invalid instrument ID",400);return}
  mu.Lock()
  date,mode:=cached.Date,cached.Mode
  var row quantRow
  var plans,nextPlans []tradePlan
  nextDate:=cached.NextDate
  for _,x:=range cached.NextPlans{if x.ID==id{nextPlans=append(nextPlans,x)}}
  for _,x:=range cached.NextPortfolio.Plans{if x.ID==id{nextPlans=append(nextPlans,x)}}
  for _,x:=range cached.TradePlans {if x.ID==id{plans=append(plans,x)}}
  for _,x:=range cached.Rows {if x.ID==id {row=x;break}}
  mu.Unlock()
  if row.ID=="" {http.Error(w,"Recompute opportunities before viewing this instrument",404);return}
  ctx,cancel:=context.WithTimeout(req.Context(),15*time.Second);defer cancel()
  raw,e:=b.history(ctx,row.Symbol,row.ID)
  if e!=nil {http.Error(w,"Daily price history unavailable",502);return}
  bars:=[]dailyBar{}
  for _,x:=range raw {
   if quantBarOK(x)&&(x.Date<date||mode=="RECAP"&&x.Date==date) {bars=append(bars,x)}
  }
  sort.Slice(bars,func(i,j int)bool{return bars[i].Date<bars[j].Date})
  if len(bars)>45 {bars=bars[len(bars)-45:]}
  w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store")
  _=json.NewEncoder(w).Encode(quantChartData{Mode:mode,Date:date,Plan:row,TradePlans:plans,NextPlans:nextPlans,NextDate:nextDate,Bars:bars})
 })
 mux.HandleFunc("/api/opportunities",func(w http.ResponseWriter,req *http.Request){
  if req.Method!="GET" {http.Error(w,"GET only",405);return}
  w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store")
  _=json.NewEncoder(w).Encode(getReport(req))
 })
}
