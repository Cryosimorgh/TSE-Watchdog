package main

import (
 "context"
 "fmt"
 "html/template"
 "math"
 "net/http"
 "net/url"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
)

// Browsing is intentionally separate from the signal engine and its freshness rules.
type marketBrowser struct {
 mu sync.Mutex
 checked time.Time
 board Snapshot
 load func(context.Context, Config) (Snapshot, []Quote)
 fetch func(context.Context, string) (any, error)
}

type dailyBar struct {
 Date string
 Last, Close, Open, Low, High, Volume float64
}

type latestView struct {
 Symbol, Date, MarketState, BoardSource, Checked, ChartLine, Min, Max, First, Last, HistoryError string
 Notes []string
 Symbols, Chain []Quote
 Selected *Quote
 Daily *dailyBar
 Bars []dailyBar
 Points []ChartPoint
}

func validCode(s string) bool {
 n, e := strconv.ParseUint(s, 10, 64)
 return e == nil && n > 0
}

func (b *marketBrowser) latest(ctx context.Context, c Config, store *Store) (Snapshot, string, time.Time) {
 b.mu.Lock()
 defer b.mu.Unlock()
 if !b.checked.IsZero() && time.Since(b.checked) < time.Minute {
  return b.board, "Cached provider lookup (60-second cache)", b.checked
 }
 c.SecondaryURL = "" // independent verification is for signals, not browsing
 s, _ := b.load(ctx, c)
 b.checked = time.Now()
 if len(s.Quotes) == 0 {
  if len(b.board.Quotes) > 0 {
   s.Quotes = b.board.Quotes
   s.Notes = append(s.Notes, "Provider lookup failed or returned no rows; showing previous cached quotes.")
  } else if store != nil {
   a, err := store.archive("", false, 1)
   if err != nil { s.Notes = append(s.Notes, "Local archive: " + err.Error()) }
   if len(a) > 0 {
    s.Quotes = a[0].Snapshot.Quotes
    s.Notes = append(s.Notes, "Provider lookup failed or returned no rows; showing local archive quotes.")
   }
  }
 }
 b.board = s
 return s, "Latest available provider board (see quote times and feed messages)", b.checked
}

func (b *marketBrowser) resolve(ctx context.Context, symbol string) (string, error) {
 raw, e := b.fetch(ctx, base+"Instrument/GetInstrumentSearch/"+url.PathEscape(symbol))
 if e != nil { return "", e }
 rs, e := rows(raw, "instrumentSearch")
 if e != nil { return "", e }
 ids := map[string]bool{}
 for _, m := range rs {
  id := str(m, "insCode")
  if norm(str(m, "lVal18AFC", "symbol")) == symbol && validCode(id) { ids[id] = true }
 }
 if len(ids) != 1 { return "", fmt.Errorf("expected one exact ticker match, found %d; check the symbol or contract series", len(ids)) }
 for id := range ids { return id, nil }
 return "", fmt.Errorf("ticker not found")
}

func parseDaily(raw any) ([]dailyBar, error) {
 rs, e := rows(raw, "closingPriceDaily")
 if e != nil { return nil, e }
 out := []dailyBar{}
 seen := map[string]bool{}
 for _, m := range rs {
  d, err := time.Parse("20060102", str(m, "dEven"))
  if err != nil { continue }
  date := d.Format("2006-01-02")
  close := num(m, "pClosing", "pc")
  if close <= 0 || math.IsNaN(close) || math.IsInf(close, 0) || seen[date] { continue }
  seen[date] = true
  out = append(out, dailyBar{date, num(m,"pDrCotVal","pl"), close, num(m,"priceFirst","pf"), num(m,"priceMin","pmin"), num(m,"priceMax","pmax"), num(m,"qTotTran5J","tvol")})
 }
 sort.Slice(out, func(i,j int) bool { return out[i].Date < out[j].Date })
 if len(out)==0 { return nil, fmt.Errorf("no dated daily closing prices returned") }
 return out,nil
}

func (b *marketBrowser) view(ctx context.Context, c Config, store *Store, symbol, date string) latestView {
 v := latestView{Symbol:norm(symbol), Date:date, MarketState:"Outside configured session — browse only"}
 if session(time.Now(),c) { v.MarketState="Configured session open — browse only" }
 if date != "" { if _,e:=time.Parse("2006-01-02",date); e!=nil { v.HistoryError="Invalid session date"; return v } }
 if len(v.Symbol)>128 { v.HistoryError="Ticker too long"; return v }
 s, source, checked := b.latest(ctx,c,store)
 v.BoardSource, v.Checked, v.Notes = source,quoteTime(checked),s.Notes
 v.Symbols=append([]Quote(nil),s.Quotes...)
 sort.SliceStable(v.Symbols,func(i,j int)bool{return v.Symbols[i].Symbol<v.Symbols[j].Symbol})
 if v.Symbol=="" { return v }
 for i:=range v.Symbols { if norm(v.Symbols[i].Symbol)==v.Symbol { v.Selected=&v.Symbols[i]; break } }
 id:=""
 if v.Selected!=nil {
  id=v.Selected.ID
  under:=v.Selected.Symbol
  if v.Selected.Kind!="share" { under=v.Selected.Underlying }
  if under!="" { for _,q:=range v.Symbols { if q.Kind!="share" && norm(q.Underlying)==norm(under) {v.Chain=append(v.Chain,q)} } }
 }
 // If the closed-session board is empty or omits expired contracts, search by exact ticker.
 if !validCode(id) { var e error; id,e=b.resolve(ctx,v.Symbol); if e!=nil {v.HistoryError="TSETMC ticker search: "+e.Error();return v} }
 raw,e:=b.fetch(ctx,base+"ClosingPrice/GetClosingPriceDailyList/"+id+"/400")
 if e!=nil {v.HistoryError="TSETMC daily history: "+e.Error();return v}
 bars,e:=parseDaily(raw)
 if e!=nil {v.HistoryError=e.Error();return v}
 // A requested date must match exactly; never substitute a different day's closing price.
 for _,bar:=range bars {
  if date=="" || bar.Date<=date {v.Bars=append(v.Bars,bar)}
  if date=="" || bar.Date==date {x:=bar;v.Daily=&x}
 }
 if v.Daily==nil {v.HistoryError="No exact daily record for this date in the latest 400 provider records."}
 if len(v.Bars)>90 {v.Bars=v.Bars[len(v.Bars)-90:]}
 if len(v.Bars)==0 {return v}
 lo,hi:=v.Bars[0].Close,v.Bars[0].Close
 for _,p:=range v.Bars {lo=math.Min(lo,p.Close);hi=math.Max(hi,p.Close)}
 v.Min,v.Max=fmtNum(lo),fmtNum(hi)
 v.First,v.Last=v.Bars[0].Date,v.Bars[len(v.Bars)-1].Date
 parts:=[]string{}
 for i,p:=range v.Bars {
  x,y:=360.0,100.0
  if len(v.Bars)>1 {x=45+630*float64(i)/float64(len(v.Bars)-1)}
  if hi>lo {y=180-160*(p.Close-lo)/(hi-lo)}
  v.Points=append(v.Points,ChartPoint{x,y,p.Date,fmtNum(p.Close)})
  parts=append(parts,fmt.Sprintf("%.2f,%.2f",x,y))
 }
 v.ChartLine=strings.Join(parts," ")
 return v
}

func latestHandler(b *marketBrowser, store *Store, c Config) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {
  if r.Method!=http.MethodGet {http.Error(w,"GET only",405);return}
  ctx,cancel:=context.WithTimeout(r.Context(),40*time.Second);defer cancel()
  q:=r.URL.Query()
  v:=b.view(ctx,c,store,q.Get("symbol"),q.Get("date"))
  w.Header().Set("Content-Type","text/html; charset=utf-8")
  w.Header().Set("Cache-Control","no-store")
  if e:=latestPage.ExecuteTemplate(w,"latest",v);e!=nil {fmt.Printf("latest browse: %v\n",e)}
 }
}

var latestPage = template.Must(template.Must(page.Clone()).Parse(`{{define "latest"}}<!doctype html><html lang="en"><head>{{template "head"}}</head><body>{{template "nav"}}<main><h1>Latest market lookup</h1><p class="info">{{.MarketState}} · Provider observations, not trading signals. Prices in IRR. Closed-market bid/ask is not executable.</p><form action="/browse" method="get" class="filters"><label>Ticker<input name="symbol" list="tickers" value="{{.Symbol}}" placeholder="ضملت9041 or فملی" dir="auto"><datalist id="tickers">{{range .Symbols}}<option value="{{.Symbol}}">{{.Kind}}</option>{{end}}</datalist></label><label>Historical date (optional, Tehran)<input type="date" name="date" value="{{.Date}}"></label><button>Look up ticker</button><a href="/browse">Latest market board</a><a href="/history">Local snapshots</a></form><p class="note">{{.BoardSource}} · lookup attempted {{.Checked}} Tehran. Reload to check again after 60 seconds. Each quote retains its provider timestamp.</p>{{range .Notes}}<p class="warn">{{.}}</p>{{end}}{{if .Symbol}}<h2><bdi>{{.Symbol}}</bdi> · ticker details</h2>{{if .Selected}}<p>Latest available board quote (not the selected historical date): {{qtime .Selected.AsOf}} Tehran · {{.Selected.Source}}</p><div class="metrics"><div><small>Last</small><strong>{{opt .Selected.Last}}</strong></div><div><small>Closing price</small><strong>{{opt .Selected.Close}}</strong></div><div><small>Recorded bid / ask</small><strong>{{opt .Selected.Bid}} / {{opt .Selected.Ask}}</strong></div><div><small>Volume</small><strong>{{opt .Selected.Volume}}</strong></div></div>{{else}}<p class="neutral">No matching board quote. Attempting direct instrument history independently of the board.</p>{{end}}{{if .HistoryError}}<p class="warn">{{.HistoryError}}</p>{{end}}{{if .Daily}}<h3>TSETMC daily record · {{.Daily.Date}} (date only; no intraday quote time)</h3><div class="metrics"><div><small>Daily close</small><strong>{{opt .Daily.Close}}</strong></div><div><small>Daily last</small><strong>{{opt .Daily.Last}}</strong></div><div><small>Open</small><strong>{{opt .Daily.Open}}</strong></div><div><small>Low / high</small><strong>{{opt .Daily.Low}} / {{opt .Daily.High}}</strong></div><div><small>Volume</small><strong>{{opt .Daily.Volume}}</strong></div></div>{{end}}{{if .Points}}<section class="chart"><h3>Provider daily closing prices · {{len .Points}} sessions · IRR</h3><svg viewBox="0 0 720 210" role="img" aria-label="Historical daily closing price chart"><path d="M45 20V180H675 M45 100H675 M45 20H675" class="gridlines"/><text x="40" y="17" text-anchor="end">{{.Max}}</text><text x="40" y="184" text-anchor="end">{{.Min}}</text><polyline points="{{.ChartLine}}" fill="none" stroke="#58d8b1" stroke-width="2.5"/>{{range .Points}}<circle cx="{{.X}}" cy="{{.Y}}" r="4" fill="#58d8b1" tabindex="0" data-title="{{.Value}} IRR" data-short="{{.At}}" data-detail="Provider daily closing price."/>{{end}}</svg><div class="chart-times"><small>{{.First}}</small><small>{{.Last}}</small></div><p class="note">Daily closes, not intraday candles. Prices may be unadjusted for corporate actions. No invented points.</p></section>{{end}}{{end}}<form action="/browse" method="get">{{if .Chain}}<details id="latest-chain" data-persist-open open><summary>Related option contracts · latest board</summary><div class="scroll"><table>{{template "quotehead"}}<tbody>{{range .Chain}}{{template "quoterow" .}}{{end}}</tbody></table></div></details>{{end}}<details id="latest-instruments" data-persist-open open><summary>Latest market board · {{len .Symbols}} instruments</summary><div class="filterbox"><input id="table-search" placeholder="Filter by ticker or type" aria-label="Filter market board"></div><div class="scroll tall"><table>{{template "quotehead"}}<tbody id="instrument-rows">{{range .Symbols}}{{template "quoterow" .}}{{else}}<tr><td colspan="12">No provider board available. You can still enter an exact ticker above to request daily history.</td></tr>{{end}}</tbody></table></div></details></form></main><div id="tooltip" role="tooltip" hidden></div></body></html>{{end}}`))
