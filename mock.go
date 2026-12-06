package main

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Deliberately separate from strict paper execution and actual positions.
// Receipt times are local observations, never exchange timestamps.
type MockLot struct {
	ID, Key, Symbol, Kind, Source string
	Qty, Multiplier, Entry, EntryFee, Exit, ExitFee float64
	Opened, Closed, EntryReceipt, ExitReceipt, EntryQuoteAt, ExitQuoteAt, Expiry time.Time
}
func (p MockLot) cost() float64 {return p.Qty*p.Multiplier*p.Entry+p.EntryFee}
func (p MockLot) proceeds() float64 {return p.Qty*p.Multiplier*p.Exit-p.ExitFee}

type MockRow struct {
	MockLot
	Marked, CanSell bool
	Bid, PnL float64
}
type MockView struct {
	Token, Search, Error, FeedNote string
	Demo, Recent, CanBuy bool
	Received time.Time
	Selected *Quote
	Quotes []Quote
	Rows []MockRow
	Cash, Starting, Realized, OpenCost, Unrealized float64
	Unmarked int
}

func (a *App) mockSnapshot() (Snapshot,time.Time) {
	a.mu.RLock();defer a.mu.RUnlock()
	return a.marketSnapshot,a.marketReceived
}
func mockRecent(s Snapshot, received, now time.Time,c Config) bool {
	maxAge:=math.Max(90,math.Min(300,float64(c.PollSeconds)*2+30))
	return !received.IsZero()&&!received.After(now)&&now.Sub(received)<=time.Duration(maxAge)*time.Second&&(s.Demo||session(now,c))
}
func mockFind(s Snapshot,key string)(Quote,bool){
	if key=="" {return Quote{},false}
	var out Quote
	n:=0
	for _,q:=range s.Quotes {
		match:=false
		if strings.HasPrefix(key,"id:")||strings.HasPrefix(key,"symbol:"){match=quoteKey(q)==key}else if validCode(key){match=q.ID==key}else{match=norm(q.Symbol)==norm(key)}
		if match{out=q;n++}
	}
	return out,n==1
}
func mockBook(q Quote,s Snapshot,received,now time.Time,c Config,side string)(float64,float64,bool){
	if !mockRecent(s,received,now,c)||q.Symbol==""||q.Source==""||q.Kind!="share"&&q.Kind!="call"&&q.Kind!="put" {return 0,0,false}
	if !s.Demo&&!q.AsOf.IsZero()&&!fresh(q,now,c){return 0,0,false}
	if q.Kind!="share"&&(!q.Expiry.After(now)||!validPrice(q.Multiplier)||!validPrice(q.Strike)){return 0,0,false}
	if q.Bid>q.Ask&&validPrice(q.Ask){return 0,0,false}
	price,depth:=q.Ask,q.AskSize
	if side=="sell"{price,depth=q.Bid,q.BidSize}
	return price,depth,validPrice(price)&&validPrice(depth)
}
func mockMultiplier(q Quote)float64{if q.Kind=="share"{return 1};return q.Multiplier}
func mockCash(d LedgerData,c Config)(cash,realized,open float64){
	cash=c.PortfolioToman*10
	for _,p:=range d.MockLots {
		cash-=p.cost()
		if p.Closed.IsZero(){open+=p.cost()}else{cash+=p.proceeds();realized+=p.proceeds()-p.cost()}
	}
	return
}
func mockAvailable(d LedgerData,key,side string,receipt time.Time,depth float64)float64{
	for _,p:=range d.MockLots{
		if p.Key!=key{continue}
		if side=="buy"&&p.EntryReceipt.Equal(receipt){depth-=p.Qty}
		if side=="sell"&&p.ExitReceipt.Equal(receipt)&&!p.Closed.IsZero(){depth-=p.Qty}
	}
	return math.Floor(math.Max(0,depth))
}
// All simulated state mutations use the same persistent ledger transaction.
func (l *Ledger) mockTrade(s Snapshot,received,now time.Time,c Config,side,key,id string,qty,expected float64)error{
	l.mu.Lock();defer l.mu.Unlock()
	if l.data.Demo!=s.Demo||!mockRecent(s,received,now,c){return fmt.Errorf("No recent session snapshot. Refresh after the next market scan.")}
	if !validPrice(expected)||!validPrice(c.PortfolioToman)||!finiteNonneg(c.FeeRate)||c.FeeRate>=.1{return fmt.Errorf("Invalid price or account settings.")}
	d:=copyLedger(l.data)
	if side=="sell"{
		for i:=range d.MockLots{
			p:=&d.MockLots[i]
			if p.ID!=id||!p.Closed.IsZero(){continue}
			q,ok:=mockFind(s,p.Key)
			price,depth,valid:=mockBook(q,s,received,now,c,"sell")
			if !ok||!valid||q.Kind!=p.Kind||mockMultiplier(q)!=p.Multiplier||q.Kind!="share"&&!q.Expiry.Equal(p.Expiry)||price!=expected||mockAvailable(d,p.Key,"sell",received,depth)<p.Qty{return fmt.Errorf("Bid changed, depth insufficient, contract expired or quote unavailable. Refresh before closing.")}
			p.Exit=price;p.ExitFee=p.Qty*p.Multiplier*price*c.FeeRate
			p.Closed=now;p.ExitReceipt=received;p.ExitQuoteAt=q.AsOf
			return l.commit(d)
		}
		return fmt.Errorf("Open mock position not found.")
	}
	if side!="buy"||!validPrice(qty)||qty!=math.Trunc(qty)||qty>1e9||len(d.MockLots)>=tradeLimit{return fmt.Errorf("Invalid quantity or mock journal full.")}
	q,ok:=mockFind(s,key)
	price,depth,valid:=mockBook(q,s,received,now,c,"buy")
	if !ok||!valid||price!=expected||mockAvailable(d,quoteKey(q),"buy",received,depth)<qty{return fmt.Errorf("Ask changed or available depth is insufficient. Refresh before buying.")}
	m:=mockMultiplier(q)
	fee:=qty*m*price*c.FeeRate
	cash,_,_:=mockCash(d,c)
	if cost:=qty*m*price+fee;!validPrice(cost)||cost>cash{return fmt.Errorf("Insufficient mock cash.")}
	d.MockLots=append(d.MockLots,MockLot{ID:randomToken(),Key:quoteKey(q),Symbol:q.Symbol,Kind:q.Kind,Source:q.Source,Qty:qty,Multiplier:m,Entry:price,EntryFee:fee,Opened:now,EntryReceipt:received,EntryQuoteAt:q.AsOf,Expiry:q.Expiry})
	return l.commit(d)
}
func makeMockView(d LedgerData,s Snapshot,received,now time.Time,c Config,search string)MockView{
	v:=MockView{Search:search,Demo:d.Demo,Received:received,Recent:mockRecent(s,received,now,c),Starting:c.PortfolioToman*10}
	v.Cash,v.Realized,v.OpenCost=mockCash(d,c)
	v.FeedNote="No recent market snapshot; trade actions are unavailable."
	if v.Recent {v.FeedNote="Recently retrieved provider board. Undated quotes remain unverified; fills are hypothetical."}
	if d.Demo {v.FeedNote="Synthetic demo prices; not the real market."}
	for _,q:=range s.Quotes{if q.Symbol!=""{v.Quotes=append(v.Quotes,q)}}
	if q,ok:=mockFind(s,search);ok{
		v.Selected=&q
		price,depth,valid:=mockBook(q,s,received,now,c,"buy")
		v.CanBuy=valid&&mockAvailable(d,quoteKey(q),"buy",received,depth)>=1&&v.Cash>=price*mockMultiplier(q)*(1+c.FeeRate)
	}
	for i:=len(d.MockLots)-1;i>=0;i--{
		p:=d.MockLots[i];x:=MockRow{MockLot:p}
		if !p.Closed.IsZero(){x.PnL=p.proceeds()-p.cost();x.Marked=true}else{
			q,ok:=mockFind(s,p.Key)
			bid,depth,valid:=mockBook(q,s,received,now,c,"sell")
			if ok&&valid&&q.Kind==p.Kind&&mockMultiplier(q)==p.Multiplier&&(q.Kind=="share"||q.Expiry.Equal(p.Expiry)){
				x.Bid=bid
				x.CanSell=mockAvailable(d,p.Key,"sell",received,depth)>=p.Qty
				if depth>=p.Qty{x.Marked=true;x.PnL=p.Qty*p.Multiplier*bid*(1-c.FeeRate)-p.cost();v.Unrealized+=x.PnL}
			}
			if !x.Marked{v.Unmarked++}
		}
		v.Rows=append(v.Rows,x)
	}
	return v
}
func mockHandler(a *App,c Config)http.HandlerFunc{
	return func(w http.ResponseWriter,r *http.Request){
		if !localRequest(r){http.Error(w,"Local access only",403);return}
		if r.Method!="GET"&&r.Method!="POST"{http.Error(w,"GET or POST",405);return}
		now:=time.Now();s,received:=a.mockSnapshot();search:=strings.TrimSpace(r.URL.Query().Get("symbol"));var err error
		if r.Method=="POST"{
			r.Body=http.MaxBytesReader(w,r.Body,8192)
			if r.ParseForm()!=nil{http.Error(w,"Invalid form",400);return}
			if r.PostForm.Get("token")!=a.ledger.token{http.Error(w,"Invalid form token",403);return}
			search=r.PostForm.Get("symbol")
			qty,_:=strconv.ParseFloat(r.PostForm.Get("qty"),64)
			expected,_:=strconv.ParseFloat(r.PostForm.Get("price"),64)
			err=a.ledger.mockTrade(s,received,now,c,r.PostForm.Get("action"),r.PostForm.Get("key"),r.PostForm.Get("id"),qty,expected)
			if err==nil{http.Redirect(w,r,"/mock?"+url.Values{"symbol":{search}}.Encode(),303);return}
		}
		v:=makeMockView(a.ledger.snapshot(),s,received,now,c,search);v.Token=a.ledger.token
		if err!=nil{v.Error=err.Error()}
		renderIntel(w,"mock.html",v)
	}
}
