package main

import (
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/url"
 "os"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
)
type codalLetter struct{
 ID,Symbol,Company,Title,Code,Published,Period,Category,URL,PDF,Excel string
}
type codalState struct{
 Letters []codalLetter
 Checked time.Time
 Error string
 Busy bool
}
type codalCache struct{
 mu sync.Mutex
 state codalState
 path string
 fetch func(context.Context,string)(any,error)
}
func codalLink(s string)string{
 if s==""{return ""}
 base,_:=url.Parse("https://codal.ir/")
 u,e:=url.Parse(s);if e!=nil{return ""}
 u=base.ResolveReference(u)
 host:=strings.ToLower(u.Hostname())
 if u.Scheme!="https"&&u.Scheme!="http"||host!="codal.ir"&&!strings.HasSuffix(host,".codal.ir")||u.User!=nil{return ""}
 return u.String()
}
func codalDigits(s string)string{
 return strings.Map(func(r rune)rune{if r>='۰'&&r<='۹'{return '0'+r-'۰'};if r>='٠'&&r<='٩'{return '0'+r-'٠'};return r},s)
}
func codalCategory(title,code string)string{
 t:=norm(title)
 switch{
 case strings.Contains(t,"افشای اطلاعات بااهمیت")||strings.Contains(t,"افشای اطلاعات با اهمیت"):return "Material disclosure"
 case strings.Contains(t,"افزایش سرمایه"):return "Capital increase"
 case strings.Contains(t,"فعالیت ماهانه"):return "Monthly activity"
 case strings.Contains(t,"صورت های مالی")||strings.Contains(t,"صورتهای مالی")||strings.Contains(t,"صورت‌های مالی"):return "Financial statements"
 case strings.Contains(t,"مجمع")||strings.Contains(t,"سود نقدی"):return "Meeting / dividend"
 case strings.Contains(t,"شفاف")||strings.Contains(t,"توضیح"):return "Clarification"
 default:return "Other"
 }
}
func codalParse(raw any)([]codalLetter,error){
 rs,e:=rows(raw,"Letters");if e!=nil{return nil,e}
 out:=[]codalLetter{};seen:=map[string]bool{}
 for _,m:=range rs{
  id:=str(m,"TracingNo");title:=textOnly(str(m,"Title"));sym:=norm(str(m,"Symbol"))
  link:=codalLink(str(m,"Url"));if !validCode(id)||title==""||sym==""||link==""||seen[id]{continue}
  seen[id]=true
  code:=str(m,"LetterCode")
  out=append(out,codalLetter{ID:id,Symbol:sym,Company:textOnly(str(m,"CompanyName")),Title:title,Code:code,Published:codalDigits(str(m,"PublishDateTime")),Period:codalDigits(str(m,"PeriodEndToDate","PeriodEndDate")),Category:codalCategory(title,code),URL:link,PDF:codalLink(str(m,"PdfUrl","PDFUrl")),Excel:codalLink(str(m,"ExcelUrl"))})
 }
 if len(rs)>0&&len(out)==0{return nil,fmt.Errorf("CODAL returned rows but none matched expected letter schema")}
 return out,nil
}
func codalQuery(symbol string,page int)string{
 u,_:=url.Parse(codalURL);q:=u.Query();q.Set("PageNumber",strconv.Itoa(page));q.Set("search","true")
 if symbol!=""{q.Set("Symbol",symbol)}
 u.RawQuery=q.Encode();return u.String()
}
func newCodalCache(path string)*codalCache{
 c:=&codalCache{path:path,fetch:get}
 if path!=""{if b,e:=os.ReadFile(path);e==nil&&len(b)<=16<<20{_ = json.Unmarshal(b,&c.state);c.state.Busy=false}}
 return c
}
func (c *codalCache) snapshot()codalState{c.mu.Lock();defer c.mu.Unlock();s:=c.state;s.Letters=append([]codalLetter(nil),s.Letters...);return s}
// One in-flight refresh; no retry storm or captcha bypass.
func (c *codalCache) refresh(ctx context.Context,symbol string){
 c.mu.Lock();if c.state.Busy{c.mu.Unlock();return};c.state.Busy=true;c.mu.Unlock()
 var incoming []codalLetter;var fail string
 pages:=3;if symbol!=""{pages=2}
 for i:=1;i<=pages;i++{
  if i>1{select{case <-ctx.Done():fail=ctx.Err().Error();case <-time.After(2*time.Second):};if fail!=""{break}}
  raw,e:=c.fetch(ctx,codalQuery(symbol,i));if e!=nil{fail=e.Error();break}
  xs,e:=codalParse(raw);if e!=nil{fail=e.Error();break}
  incoming=append(incoming,xs...);if len(xs)<20{break}
 }
 c.mu.Lock();defer c.mu.Unlock()
 m:=map[string]codalLetter{};for _,x:=range c.state.Letters{m[x.ID]=x};for _,x:=range incoming{m[x.ID]=x}
 xs:=make([]codalLetter,0,len(m));for _,x:=range m{xs=append(xs,x)}
 sort.Slice(xs,func(i,j int)bool{if xs[i].Published==xs[j].Published{return xs[i].ID>xs[j].ID};return xs[i].Published>xs[j].Published})
 if len(xs)>10000{xs=xs[:10000]}
 c.state=codalState{Letters:xs,Checked:time.Now(),Error:fail}
 if c.path!=""{if raw,e:=json.Marshal(c.state);e==nil{if e=atomicWrite(c.path,raw);e!=nil{c.state.Error+="; cache write: "+e.Error()}}}
}
type codalView struct{ codalState; Symbol,Category string; Demo bool; Total int }
func codalRoutes(mux *http.ServeMux,a *App,demo bool){
 path:="";if a!=nil&&a.ledger!=nil&&a.ledger.path!=""&&!demo{path=a.ledger.path+".codal.json"}
 cache:=newCodalCache(path)
 ctx:=context.Background();if a!=nil&&a.engineContext!=nil{ctx=a.engineContext}
 if !demo&&a!=nil&&a.engineContext!=nil{go func(){
  for{req,cancel:=context.WithTimeout(ctx,45*time.Second);cache.refresh(req,"");cancel();select{case <-ctx.Done():return;case <-time.After(10*time.Minute):}}
 }()}
 mux.HandleFunc("/codal",func(w http.ResponseWriter,r *http.Request){
  if r.Method!="GET"{http.Error(w,"GET only",405);return}
  symbol:=norm(r.URL.Query().Get("symbol"));cat:=r.URL.Query().Get("category")
  if len(symbol)>128{http.Error(w,"Ticker too long",400);return}
  s:=cache.snapshot()
  if !demo&&r.URL.Query().Get("refresh")=="1"&&!s.Busy&&time.Since(s.Checked)>time.Minute{go func(){req,cancel:=context.WithTimeout(ctx,35*time.Second);defer cancel();cache.refresh(req,symbol)}()}
  v:=codalView{codalState:s,Symbol:symbol,Category:cat,Demo:demo,Total:len(s.Letters)}
  v.Letters=nil
  for _,x:=range s.Letters{if (symbol==""||norm(x.Symbol)==symbol)&&(cat==""||x.Category==cat){v.Letters=append(v.Letters,x)}}
  if r.URL.Query().Get("format")=="json"{w.Header().Set("Content-Type","application/json");_ = json.NewEncoder(w).Encode(v);return}
  renderIntel(w,"codal.html",v)
 })
}
