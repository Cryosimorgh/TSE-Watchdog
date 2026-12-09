package main

import (
 "context"
 "encoding/json"
 "errors"
 "os"
 "math"
 "sort"
 "time"
)

// All strategies use a limit fixed before the entry session. Entry is valid
// for that session only; after entry exits use stop, target or time limit.
// No claim of intraday queue fills is made from OHLC.
type tradeRule struct { Horizon int; Entry, Stop, Target float64 }
type tradeOutcome struct { Filled bool; Net, Low, Exit float64; Days int }
type tradePoint struct { Session int; P10, P50, P90 float64 }
type tradePlan struct {
 ID, Symbol, Kind, Group, State, Reason string
 At, QuoteAt, Expiry time.Time
 Rule tradeRule
 Entry, Ask, Stop, Target, MaxBuy, Expected, Score, Volatility, Sharpe, CVaR, WinChance, FillChance, TestNet, TestSharpe, TestMAE, BaselineMAE float64
 P10, P50, P90, Stress, Multiplier, UnitCost, QtyCap, Quantity, CapitalToman, RiskToman, ProfitToman float64
 Tests, Trades, Samples int
 Ready, Validated, Verified, HasSharpe, HasTestSharpe bool
 ActualReady, ActualFilled bool
 ActualNet, ErrorPP float64
 Path []tradePoint
 Daily map[string]float64 `json:"-"`
}
type tradePortfolio struct {
 Plans []tradePlan
 CapitalToman, CashToman, RiskToman, ExpectedDailyToman, Sharpe, Volatility float64
 HasSharpe bool
 Candidates int
}
type tradeExample struct { at int; feature [3]float64 }
func tradeBars(raw []dailyBar) []dailyBar {
 out:=append([]dailyBar(nil),raw...)
 sort.SliceStable(out,func(i,j int)bool{return out[i].Date<out[j].Date})
 clean:=make([]dailyBar,0,len(out))
 for _,b:=range out {if !quantBarOK(b)||len(clean)>0&&clean[len(clean)-1].Date==b.Date {continue};clean=append(clean,b)}
 return clean
}
func tradeFeatures(b []dailyBar,i int)(f [3]float64,ok bool) {
 if i<21||i>len(b){return}
 base:=b[i-1].Last
 f[0]=base/b[i-6].Last-1
 f[1]=base/b[i-21].Last-1
 var s,s2 float64
 for j:=i-20;j<i;j++ {r:=b[j].Last/b[j-1].Last-1;if math.Abs(r)>.35{return f,false};s+=r;s2+=r*r}
 f[2]=math.Sqrt(math.Max(0,(s2-s*s/20)/19))
 return f,true
}
func tradeDistance(a,b [3]float64)float64{
 x:=(a[0]-b[0])/.08;y:=(a[1]-b[1])/.20;z:=(a[2]-b[2])/.04
 return x*x+y*y+z*z
}
func tradeRules(h int,vol float64)[]tradeRule{
 // Fixed grid, chosen on training observations only.
 risk:=math.Min(.25,math.Max(.025,vol*math.Sqrt(float64(h))*1.5))
 var out []tradeRule
 for _,d:=range []float64{0,.005,.015}{
  for _,rr:=range []float64{1.5,2.5}{
   out=append(out,tradeRule{h,1-d,1-risk,1+risk*rr})
  }
 }
 return out
}
func tradeSim(b []dailyBar,start int,rule tradeRule,c Config)(tradeOutcome,bool){
 if start<1||start+rule.Horizon>len(b)||rule.Horizon<1{return tradeOutcome{},false}
 ref:=b[start-1].Last
 entry:=ref*rule.Entry
 stop,target:=entry*rule.Stop,entry*rule.Target
 first:=b[start]
 // Strict penetration, not a mere touch. No better-than-limit fill.
 if first.Low>=entry {return tradeOutcome{Days:rule.Horizon},true}
 o:=tradeOutcome{Filled:true,Low:1}
 for j:=start;j<start+rule.Horizon;j++ {
  v:=b[j]
  if j>start&&math.Abs(v.Open/b[j-1].Last-1)>.35{return tradeOutcome{},false}
  o.Low=math.Min(o.Low,v.Low/entry)
  exit:=0.0
  if v.Open<=stop {exit=v.Open} else if v.Low<=stop {exit=stop} else if j>start&&v.Open>=target {exit=target} else if j>start&&v.High>=target {exit=target}
  if exit==0&&j==start+rule.Horizon-1 {exit=v.Last}
  if exit>0 {o.Exit=exit;o.Days=j-start+1;o.Net=exit*(1-quantSlip)*(1-c.FeeRate)/(entry*(1+c.FeeRate))-1;return o,true}
 }
 return tradeOutcome{},false
}
type tradeStats struct { mean,sd,sharpe,tail,score,win,fill,p10,p50,p90 float64; has bool; n int }
func tradeStat(out []tradeOutcome,c Config,h int)tradeStats{
 s:=tradeStats{n:len(out)}
 if len(out)<2{return s}
 ret:=make([]float64,len(out));var wins,filled int
 for i,o:=range out {ret[i]=o.Net;if o.Filled{filled++;if o.Net>0{wins++}};s.mean+=o.Net}
 s.mean/=float64(len(out))
 rf:=math.Pow(1+c.QuantRiskFreePerSession,float64(h))-1
 s.sharpe,s.sd,s.has=quantSharpe(ret,rf)
 s.fill=float64(filled)/float64(len(out));if filled>0{s.win=float64(wins)/float64(filled)}
 sort.Float64s(ret);n:=int(math.Ceil(.05*float64(len(ret))))
 s.tail=math.Max(0,-avg(ret[:n]));s.p10=quant(ret,.1);s.p50=quant(ret,.5);s.p90=quant(ret,.9)
 s.score=(s.mean-rf-.5*s.tail-1.96*s.sd/math.Sqrt(float64(len(ret)))-c.QuantSharpeWeight*s.sd)/float64(h)
 return s
}
type tradeNeighbor struct{ i int; d float64 }
func tradeNeighbors(b []dailyBar,asof,h int)[]tradeNeighbor{
 f,ok:=tradeFeatures(b,asof);if !ok{return nil}
 var ns []tradeNeighbor
 for i:=asof-h;i>=21&&i>=asof-320;i-=h {
  if z,ok:=tradeFeatures(b,i);ok{ns=append(ns,tradeNeighbor{i,tradeDistance(f,z)})}
 }
 sort.SliceStable(ns,func(i,j int)bool{return ns[i].d<ns[j].d})
 if len(ns)>60{ns=ns[:60]}
 return ns
}
func tradePath(b []dailyBar,asof,h int)[]tradePoint{
 ns:=tradeNeighbors(b,asof,h);if len(ns)<2{return nil}
 ref:=b[asof-1].Last
 out:=make([]tradePoint,0,h+1)
 out=append(out,tradePoint{0,ref,ref,ref})
 for j:=0;j<h;j++{v:=make([]float64,0,len(ns));for _,n:=range ns{v=append(v,ref*b[n.i+j].Last/b[n.i-1].Last)};out=append(out,tradePoint{j+1,quant(v,.1),quant(v,.5),quant(v,.9)})}
 return out
}
func tradeFit(b []dailyBar,asof,h int,c Config)(tradeRule,tradeStats,bool){
 f,ok:=tradeFeatures(b,asof);if !ok{return tradeRule{},tradeStats{},false}
 // Non-overlapping scenario starts, purged so all outcomes precede asof.
 ns:=tradeNeighbors(b,asof,h)
 min:=20;if h>=20{min=10};if len(ns)<min{return tradeRule{},tradeStats{},false}
 var best tradeRule;var stat tradeStats;found:=false
 for _,r:=range tradeRules(h,f[2]){
  out:=make([]tradeOutcome,0,len(ns))
  for _,x:=range ns{if o,ok:=tradeSim(b,x.i,r,c);ok{out=append(out,o)}}
  if len(out)<min{continue}
  s:=tradeStat(out,c,h)
  if !s.has||s.fill<.25{continue}
  if !found||s.score>stat.score{best,stat,found=r,s,true}
 }
 return best,stat,found
}
func tradeEvaluate(q Quote,raw []dailyBar,day string,c Config,at time.Time,recap bool)[]tradePlan{
 b:=tradeBars(raw)
 cut:=sort.Search(len(b),func(i int)bool{return b[i].Date>=day})
 if cut<40{return nil}
 ref:=b[cut-1].Last
 if !validPrice(ref){return nil}
 isOption:=q.Kind!="share"
 if isOption&&(!validPrice(q.Multiplier)||!validPrice(q.Strike)||q.Expiry.IsZero()){return nil}
 horizons:=[]int{1,5,20}
 var plans []tradePlan
 for _,h:=range horizons{
  // Use a conservative calendar cushion; never plan to hold through expiry.
  if isOption {d,e:=time.ParseInLocation("2006-01-02",day,tehran);if e!=nil||q.Expiry.Before(d.AddDate(0,0,2*h+3)){continue}}
  rule,s,ok:=tradeFit(b,cut,h,c);if !ok{continue}
  p:=tradePlan{ID:q.ID,Symbol:q.Symbol,Kind:q.Kind,Group:q.ID,At:at,QuoteAt:q.AsOf,Expiry:q.Expiry,Rule:rule,Entry:ref*rule.Entry,Ask:q.Ask,Stop:ref*rule.Entry*rule.Stop,Target:ref*rule.Entry*rule.Target,MaxBuy:ref*rule.Entry,Expected:100*s.mean,Score:10000*s.score,Volatility:100*s.sd,Sharpe:s.sharpe,HasSharpe:s.has,CVaR:100*s.tail,WinChance:100*s.win,FillChance:100*s.fill,Samples:s.n,P10:100*s.p10,P50:100*s.p50,P90:100*s.p90,Ready:true,Multiplier:1,State:"RESEARCH",Reason:"Insufficient chronological validation",Daily:map[string]float64{}}
  if isOption{p.Multiplier=q.Multiplier;p.Group=q.UnderlyingID;if p.Group==""{p.Group=norm(q.Underlying)}}
  // Each test picks its own rule using only outcomes fully known at that date.
  // Non-overlapping test windows and no use of current/future bars.
  var out []tradeOutcome;var err,baseErr float64
  for i:=cut-h;i>=cut-160&&i>=60;i-=h{
   r,z,ok:=tradeFit(b,i,h,c);if !ok{continue}
   o,ok:=tradeSim(b,i,r,c);if !ok{continue}
   if z.score<=0{o=tradeOutcome{};z.mean=0}
   out=append(out,o);err+=math.Abs(o.Net-z.mean);baseErr+=math.Abs(o.Net)
   if o.Filled{p.Trades++}
  }
  p.Tests=len(out)
  if p.Tests>0{p.TestMAE=100*err/float64(p.Tests);p.BaselineMAE=100*baseErr/float64(p.Tests)}
  ts:=tradeStat(out,c,h);p.TestNet=100*ts.mean;p.TestSharpe=ts.sharpe;p.HasTestSharpe=ts.has
  minTests:=12;if h==20{minTests=6}
  p.Validated=p.Tests>=minTests&&p.Trades>=4&&p.HasTestSharpe&&p.TestSharpe>0&&p.TestNet>0&&p.TestMAE<=p.BaselineMAE
  if d,e:=time.ParseInLocation("2006-01-02",day,tehran);e!=nil||b[cut-1].Date!=quantDay(d,c){p.Validated=false;p.Reason="Prior completed session price missing; stale or suspended instrument"}
  p.Path=tradePath(b,cut,h)
  p.Stress=math.Min(1,math.Max(.1,math.Max(2*s.tail,2*(1-rule.Stop))))
  if isOption{p.Stress=1}
  p.UnitCost=p.Entry*(1+c.FeeRate)*p.Multiplier/10
  p.QtyCap=math.Floor(math.Min(.1*c.PortfolioToman/p.UnitCost,c.PortfolioToman*c.RiskFraction/(p.UnitCost*p.Stress)))
  if !recap{p.QtyCap=math.Min(p.QtyCap,math.Floor(math.Max(0,q.AskSize)*.1))}
  for i:=int(math.Max(1,float64(cut-90)));i<cut;i++{r:=b[i].Last/b[i-1].Last-1;if math.Abs(r)<=.35{p.Daily[b[i].Date]=r}}
  if p.Validated&&p.Score>0&&p.QtyCap>0{p.State="LIMIT PLAN";p.Reason="Validated positive historical edge; conditional limit for entry session"}
  if recap&&cut<len(b)&&b[cut].Date==day{
   if o,ok:=tradeSim(b,cut,rule,c);ok{p.ActualReady=true;p.ActualFilled=o.Filled;p.ActualNet=100*o.Net;p.ErrorPP=p.ActualNet-p.Expected}
  }
  plans=append(plans,p)
 }
 return plans
}
func tradeCov(a,b tradePlan)float64{
 var x,y []float64
 // Sort dates to make the floating-point calculation reproducible.
 dates:=make([]string,0,len(a.Daily));for d:=range a.Daily{dates=append(dates,d)};sort.Strings(dates)
 for _,d:=range dates{if v,ok:=b.Daily[d];ok{x=append(x,a.Daily[d]);y=append(y,v)}}
 if len(x)<30{return math.NaN()}
 mx,my:=avg(x),avg(y);var v float64
 for i:=range x{v+=(x[i]-mx)*(y[i]-my)}
 return v/float64(len(x)-1)
}
// Greedy long-only allocation. Shared stress budget; shrink off-diagonal
// covariance 50% to reduce noise. Missing aligned dates prevent joint sizing.
func tradeAllocate(plans []tradePlan,c Config,live bool)tradePortfolio{
 result:=tradePortfolio{CashToman:c.PortfolioToman}
 var candidates []tradePlan
 for _,p:=range plans{if p.Validated&&p.Score>0&&p.QtyCap>0&&(!live||p.Verified)&&len(p.Daily)>=30{candidates=append(candidates,p)}}
 sort.SliceStable(candidates,func(i,j int)bool{a,b:=candidates[i],candidates[j];if a.Score==b.Score{if a.ID==b.ID{return a.Rule.Horizon<b.Rule.Horizon};return a.ID<b.ID};return a.Score>b.Score})
 // One horizon per instrument and one position per underlying group.
 seen:=map[string]bool{};var selected []tradePlan
 for _,p:=range candidates{if !seen[p.Group]&&len(selected)<40{seen[p.Group]=true;selected=append(selected,p)}}
 result.Candidates=len(selected);n:=len(selected)
 cov:=make([][]float64,n);for i:=range cov{cov[i]=make([]float64,n);for j:=range cov[i]{v:=tradeCov(selected[i],selected[j]);if i!=j{v*=.5};cov[i][j]=v}}
 for i:=range cov {if math.IsNaN(cov[i][i]){continue};sum:=0.;for j,v:=range cov[i]{if i!=j&&!math.IsNaN(v){sum+=math.Abs(v)}};if sum>cov[i][i]{cov[i][i]=sum}}
 weights:=make([]float64,n);risk,capital,mean,variance:=0.,0.,0.,0.
 objective:=func(m,v float64)float64{return m-c.QuantSharpeWeight*math.Sqrt(math.Max(0,v))}
 for step:=0;step<100;step++{
  best:=-1;gain,bestW,bestV,bestM:=0.,0.,0.,0.
  for i,p:=range selected{
   if math.IsNaN(cov[i][i])||cov[i][i]<=0{continue}
   remaining:=math.Min(p.QtyCap*p.UnitCost-weights[i]*c.PortfolioToman,math.Min(c.PortfolioToman-capital,(c.PortfolioToman*c.RiskFraction-risk)/p.Stress))
   qty:=math.Floor(math.Min(remaining,.01*c.PortfolioToman)/p.UnitCost)
   if qty<=0{continue}
   w:=qty*p.UnitCost/c.PortfolioToman
   v:=variance+w*w*cov[i][i];ok:=true
   for j,wj:=range weights{if wj==0{continue};if math.IsNaN(cov[i][j]){ok=false;break};v+=2*w*wj*cov[i][j]}
   if !ok{continue}
   m:=mean+w*(p.Expected/100/float64(p.Rule.Horizon)-c.QuantRiskFreePerSession)
   g:=objective(m,v)-objective(mean,variance)
   if g>gain{best,gain,bestW,bestV,bestM=i,g,w,v,m}
  }
  if best<0{break}
  weights[best]+=bestW;capital+=bestW*c.PortfolioToman;risk+=bestW*c.PortfolioToman*selected[best].Stress;mean,variance=bestM,bestV
 }
 for i,w:=range weights{if w<=0{continue};p:=selected[i];p.Quantity=math.Round(w*c.PortfolioToman/p.UnitCost);p.CapitalToman=p.Quantity*p.UnitCost;p.RiskToman=p.CapitalToman*p.Stress;p.ProfitToman=p.CapitalToman*p.Expected/100;result.Plans=append(result.Plans,p);result.CapitalToman+=p.CapitalToman;result.RiskToman+=p.RiskToman}
 result.CashToman=c.PortfolioToman-result.CapitalToman
 result.ExpectedDailyToman=(mean+result.CapitalToman/c.PortfolioToman*c.QuantRiskFreePerSession)*c.PortfolioToman
 if variance>0{result.Volatility=100*math.Sqrt(variance);result.Sharpe=mean/math.Sqrt(variance);result.HasSharpe=true}
 return result
}

type tradeReview struct {
 Date, Symbol, Kind, State string
 Horizon int
 Expected, Score, Actual, ErrorPP, Entry, Exit, CapitalToman float64
 Matured, Filled, Allocated bool
}
func reviewTradeArchive(ctx context.Context,a *App,b *marketBrowser,r quantReport,c Config,hist map[string][]dailyBar)[]tradeReview{
 if a==nil||a.ledger==nil{return nil}
 asof,e:=time.ParseInLocation("2006-01-02",r.Date,tehran);if e!=nil{return nil}
 var reviews []tradeReview
 for offset:=0;offset<=45;offset++{
  if ctx.Err()!=nil{break}
  day:=asof.AddDate(0,0,-offset).Format("2006-01-02")
  archived,e:=tradeReadPremarket(a,day,c);if e!=nil||len(archived.TradePlans)==0{continue}
  picks:=archived.Portfolio.Plans;allocated:=len(picks)>0
  if len(picks)==0{picks=archived.ConditionalPortfolio.Plans}
  if len(picks)==0{for _,p:=range archived.TradePlans{if p.Validated&&p.Score>0{picks=append(picks,p);if len(picks)==10{break}}}}
  seen:=map[string]bool{}
  for _,p:=range picks{
   if seen[p.ID]||len(seen)>=10{continue};seen[p.ID]=true
   x:=tradeReview{Date:day,Symbol:p.Symbol,Kind:p.Kind,Horizon:p.Rule.Horizon,Expected:p.Expected,Score:p.Score,Entry:p.Entry,CapitalToman:p.CapitalToman,Allocated:allocated,State:"Pending / missing history"}
   raw:=hist[p.ID]
   if len(raw)==0&&ctx.Err()==nil{if z,e:=b.historyForDay(ctx,p.Symbol,p.ID,r.Date);e==nil{raw=z;hist[p.ID]=z}}
   bars:=tradeBars(raw);end:=sort.Search(len(bars),func(i int)bool{return bars[i].Date>r.Date||r.Mode=="LIVE"&&bars[i].Date==r.Date});bars=bars[:end]
   start:=sort.Search(len(bars),func(i int)bool{return bars[i].Date>=day})
   if start>0&&start<len(bars)&&bars[start].Date==day&&start+p.Rule.Horizon<=len(bars){
    rule:=p.Rule;rule.Entry=p.Entry/bars[start-1].Last
    cfg:=c;cfg.FeeRate=archived.FeeRate
    if o,ok:=tradeSim(bars,start,rule,cfg);ok{x.Matured=true;x.Filled=o.Filled;x.Exit=o.Exit;x.Actual=100*o.Net;x.ErrorPP=x.Actual-x.Expected;x.State="Matured OHLC proxy";if !o.Filled{x.State="Limit not filled"}}
   }
   reviews=append(reviews,x)
  }
 }
 return reviews
}

func tradeNextOpen(now time.Time,c Config)time.Time{
 n:=now.In(tehran)
 d:=time.Date(n.Year(),n.Month(),n.Day(),0,0,0,0,tehran)
 for i:=0;i<370;i++{lo,_,ok:=sessionBounds(d,c);if ok{t:=d.Add(time.Duration(lo)*time.Minute);if t.After(n){return t}};d=d.AddDate(0,0,1)}
 return time.Time{}
}
func tradePremarketPath(a *App,day string)string{
 if a==nil||a.ledger==nil||a.ledger.path==""||day==""{return ""}
 return a.ledger.path+".premarket-"+day+".json"
}
func tradeFreezePremarket(a *App,r quantReport,c Config)error{
 path:=tradePremarketPath(a,r.Date)
 if path==""||r.Demo||len(r.TradePlans)==0{return nil}
 now:=time.Now();next:=tradeNextOpen(now,c)
 if next.IsZero()||scanDay(next)!=r.Date||session(now,c){return nil}
 r.At=now;r.Mode="PREMARKET"
 file,e:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if errors.Is(e,os.ErrExist){return nil};if e!=nil{return e}
 defer file.Close()
 if e=json.NewEncoder(file).Encode(r);e!=nil{return e};return file.Sync()
}
func tradeReadPremarket(a *App,day string,c Config)(quantReport,error){
 var r quantReport
 path:=tradePremarketPath(a,day);if path==""{return r,nil}
 file,e:=os.Open(path);if errors.Is(e,os.ErrNotExist){return r,nil};if e!=nil{return r,e};defer file.Close()
 if e=json.NewDecoder(file).Decode(&r);e!=nil{return quantReport{},e}
 open:=tradeNextOpen(r.At,c)
 if r.Mode!="PREMARKET"||r.Date!=day||r.Demo||open.IsZero()||scanDay(open)!=day||!r.At.Before(open){return quantReport{},nil}
 return r,nil
}
