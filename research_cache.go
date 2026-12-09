package main
import("context";"sync";"time";"sort")
type researchKey struct{symbol,date string}
type researchEntry struct{view latestView; at time.Time; busy bool}
type researchCache struct{ctx context.Context;mu sync.Mutex;entries map[researchKey]researchEntry;slots chan struct{}}
func newResearchCache(ctx context.Context)*researchCache{return &researchCache{ctx:ctx,entries:map[researchKey]researchEntry{},slots:make(chan struct{},3)}}
func(b *marketBrowser)cachedTickerID(symbol string)string{
 ids:=map[string]bool{}
 b.mu.Lock();for _,q:=range b.board.Quotes{if norm(q.Symbol)==symbol&&validCode(q.ID){ids[q.ID]=true}};b.mu.Unlock()
 if b.ledger!=nil{for _,q:=range catalogQuotes(b.ledger.snapshot()){if norm(q.Symbol)==symbol&&validCode(q.ID){ids[q.ID]=true}}}
 if len(ids)==1{for id:=range ids{return id}}
 return ""
}
func(ca *researchCache)view(b *marketBrowser,store *Store,c Config,symbol,date string,force bool)latestView{
 k:=researchKey{norm(symbol),date}
 if len(k.symbol)>128||len(k.date)>10{return latestView{Symbol:k.symbol,Date:k.date,HistoryError:"Invalid ticker or date"}}
 ca.mu.Lock();e,ok:=ca.entries[k]
 if !e.busy&&(e.at.IsZero()||time.Since(e.at)>2*time.Minute||force&&time.Since(e.at)>10*time.Second){
  select{case ca.slots<-struct{}{}:
   if len(ca.entries)>=128&&!ok{for x,y:=range ca.entries{if !y.busy{delete(ca.entries,x);break}}}
   e.busy=true;ca.entries[k]=e
   go func(){defer func(){<-ca.slots}();ctx,cancel:=context.WithTimeout(ca.ctx,45*time.Second);defer cancel()
    v:=b.view(ctx,c,store,k.symbol,k.date)
    ca.mu.Lock();ca.entries[k]=researchEntry{view:v,at:time.Now()};ca.mu.Unlock()
   }()
  default:
  }
 }
 ca.mu.Unlock()
 if !e.at.IsZero(){v:=e.view;v.Pending=e.busy;return v}
 b.mu.Lock();s:=b.board;checked:=b.checked;b.mu.Unlock()
 v:=latestView{Symbol:k.symbol,Date:k.date,Pending:true,BoardSource:"Local snapshot; refresh runs separately",Checked:quoteTime(checked),MarketState:"Research only",Coverage:"Retrieving histories in background; navigation is available."}
 v.Symbols=append([]Quote(nil),s.Quotes...);v.Notes=append([]string(nil),s.Notes...)
 if len(v.Symbols)==0&&b.ledger!=nil{v.Symbols=catalogQuotes(b.ledger.snapshot())}
 if len(v.Symbols)>0{sort.SliceStable(v.Symbols,func(i,j int)bool{return v.Symbols[i].Turnover>v.Symbols[j].Turnover})}
 if len(v.Notes)==0{v.Notes=[]string{"Waiting for provider data; cached records will remain visible when available."}}
 return v
}
func(ca *researchCache)run(b *marketBrowser,store *Store,c Config){
 tick:=time.NewTicker(45*time.Second);defer tick.Stop()
 for{ca.view(b,store,c,"","",false);select{case <-ca.ctx.Done():return;case <-tick.C:}}
}
