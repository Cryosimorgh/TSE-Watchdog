package main

import (
	"context"
	"encoding/json"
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
 legacyFallback bool
 ui *researchCache
 refreshMu sync.Mutex
	disk    *HistoryCache
	demo    bool
	ledger  *Ledger
	mu      sync.Mutex
	histMu  sync.Mutex
	hist    map[string]cachedBars
	checked time.Time
	board   Snapshot
	load    func(context.Context, Config) (Snapshot, []Quote)
	fetch   func(context.Context, string) (any, error)
}

type dailyBar struct {
	Date                                 string
	Last, Close, Open, Low, High, Volume float64
	NoTrades                             bool
}

type latestView struct {
 Pending bool
	ExportBars []dailyBar

	Advanced bool
	Outcome  Outcome
	Council  Intelligence

	Symbol, Date, MarketState, BoardSource, Checked, ChartLine, Min, Max, First, Last, HistoryError string
	Notes                                                                                           []string
	Symbols, Chain                                                                                  []Quote
	Selected                                                                                        *Quote
	Daily                                                                                           *dailyBar
	Bars                                                                                            []dailyBar
	Points                                                                                          []ChartPoint
	Tech                                                                                            Technical
	ResearchRows                                                                                    []ResearchRow
	Coverage                                                                                        string
	News                                                                                            []NewsItem
	NewsNotes                                                                                       []string
	Replay                                                                                          Replay
	Model                                                                                           ModelResult
	Breadth                                                                                         Breadth
	Demo                                                                                            bool
	Detail                                                                                          InstrumentDetail
	Flow                                                                                            FlowDetail
	DetailNotes                                                                                     []string
}

func validCode(s string) bool {
	n, e := strconv.ParseUint(s, 10, 64)
	return e == nil && n > 0
}

func (b *marketBrowser) latest(ctx context.Context, c Config, store *Store) (Snapshot, string, time.Time) {
	b.refreshMu.Lock()
 defer b.refreshMu.Unlock()
 b.mu.Lock()
 if !b.checked.IsZero() && time.Since(b.checked) < time.Minute {s,t:=b.board,b.checked;b.mu.Unlock();return s,"Cached provider lookup (60-second cache)",t}
 previous:=b.board
 b.mu.Unlock()
	c.SecondaryURL = "" // independent verification is for signals, not browsing
	s, _ := collectMarket(ctx,c,time.Now(),b.load)
	checked:=time.Now()
	if b.ledger != nil {
		if e := b.ledger.captureBrowse(s, c, checked); e != nil {
			s.Notes = append(s.Notes, "Catalog: "+e.Error())
		}
	}
	if len(s.Quotes) == 0 {
		if len(previous.Quotes) > 0 {
			s.Quotes = previous.Quotes
			s.Notes = append(s.Notes, "Provider lookup failed or returned no rows; showing previous cached quotes.")
		} else if store != nil {
			a, err := store.archive("", false, 1)
			if err != nil {
				s.Notes = append(s.Notes, "Local archive: "+err.Error())
			}
			if len(a) > 0 {
				s.Quotes = a[0].Snapshot.Quotes
				s.Notes = append(s.Notes, "Provider lookup failed or returned no rows; showing local archive quotes.")
			}
		}
	}
	if len(s.Quotes) == 0 && b.ledger != nil {
		s.Quotes = catalogQuotes(b.ledger.snapshot())
		if len(s.Quotes) > 0 {
			s.Notes = append(s.Notes, "Provider and archive unavailable; using persistent catalog for research discovery only. Quote times are original.")
		}
	}
	if len(s.Quotes)==0&&b.disk!=nil{if qs:=b.disk.catalog();len(qs)>0{s.Quotes=qs;s.Notes=append(s.Notes,"Provider unavailable; using last dated local equity histories, no live book.")}}
 b.mu.Lock();b.board=s;b.checked=checked;b.mu.Unlock()
 return s, "Latest available provider board (see quote times and feed messages)", checked
}

func (b *marketBrowser) resolve(ctx context.Context, symbol string) (string, error) {
	if b.ui!=nil {if id:=b.cachedTickerID(symbol);id!=""{return id,nil}}
 raw,e:=b.fetch(ctx,base+"Instrument/GetInstrumentSearch/"+url.PathEscape(symbol))
 if e!=nil {if b.ui!=nil&&ctx.Err()==nil{return legacyResolve(ctx,symbol)};return "",e}
	rs, e := rows(raw, "instrumentSearch")
	if e != nil {
		return "", e
	}
	ids := map[string]bool{}
	for _, m := range rs {
		id := str(m, "insCode")
		if norm(str(m, "lVal18AFC", "symbol")) == symbol && validCode(id) {
			ids[id] = true
		}
	}
	if len(ids)==0&&b.ui!=nil&&ctx.Err()==nil{return legacyResolve(ctx,symbol)}
 if len(ids) != 1 {
		return "", fmt.Errorf("expected one exact ticker match, found %d; check the symbol or contract series", len(ids))
	}
	for id := range ids {
		return id, nil
	}
	return "", fmt.Errorf("ticker not found")
}

func parseDaily(raw any) ([]dailyBar, error) {
	rs, e := rows(raw, "closingPriceDaily")
	if e != nil {
		return nil, e
	}
	out := []dailyBar{}
	seen := map[string]bool{}
	for _, m := range rs {
		d, err := time.Parse("20060102", str(m, "dEven"))
		if err != nil {
			continue
		}
		date := d.Format("2006-01-02")
		close := num(m, "pClosing", "pc")
		if close <= 0 || math.IsNaN(close) || math.IsInf(close, 0) || seen[date] {
			continue
		}
		seen[date] = true
		out = append(out, dailyBar{date, num(m, "pDrCotVal", "pl"), close, num(m, "priceFirst", "pf"), num(m, "priceMin", "pmin"), num(m, "priceMax", "pmax"), num(m, "qTotTran5J", "tvol"), field(m, "qTotTran5J", "tvol") != nil && num(m, "qTotTran5J", "tvol") == 0})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	if len(out) == 0 {
		return nil, fmt.Errorf("no dated daily closing prices returned")
	}
	return out, nil
}

func (b *marketBrowser) view(ctx context.Context, c Config, store *Store, symbol, date string) latestView {
	v := latestView{Demo: b.demo, Symbol: norm(symbol), Date: date, MarketState: "Market closed — latest available board and historical data"}
	if b.demo {
		v.MarketState = "SYNTHETIC DEMO — research UI only"
	} else if session(time.Now(), c) {
		v.MarketState = "Configured session open — browse only"
	}
	if date != "" {
		if _, e := time.Parse("2006-01-02", date); e != nil {
			v.HistoryError = "Invalid session date"
			return v
		}
	}
	if len(v.Symbol) > 128 {
		v.HistoryError = "Ticker too long"
		return v
	}
	s, source, checked := b.latest(ctx, c, store)
	v.BoardSource, v.Checked, v.Notes = source, quoteTime(checked), s.Notes
	v.Symbols = append([]Quote(nil), s.Quotes...)
	v.Breadth = marketBreadth(v.Symbols)
	sort.SliceStable(v.Symbols, func(i, j int) bool { return v.Symbols[i].Turnover > v.Symbols[j].Turnover })
	if v.Symbol == "" {
		shareBoard:=[]Quote{}
		for _,q:=range v.Symbols { if q.Kind=="share" {shareBoard=append(shareBoard,q)} }
		v.ResearchRows, v.Coverage, v.NewsNotes = b.scout(ctx, c, shareBoard)
		ranks := map[string]int{}
		for i, r := range v.ResearchRows {
			if r.Outcome.Ready {
				ranks[norm(r.Symbol)] = i + 1
			}
		}
		sort.SliceStable(v.Symbols, func(i, j int) bool {
			a, z := ranks[norm(v.Symbols[i].Symbol)], ranks[norm(v.Symbols[j].Symbol)]
			if a == 0 {
				return false
			}
			return z == 0 || a < z
		})
		return v
	}
	for i := range v.Symbols {
		if norm(v.Symbols[i].Symbol) == v.Symbol {
			v.Selected = &v.Symbols[i]
			break
		}
	}
	id := ""
	if v.Selected != nil {
		id = v.Selected.ID
		under := v.Selected.Symbol
		if v.Selected.Kind != "share" {
			under = v.Selected.Underlying
		}
		if under != "" {
			for _, q := range v.Symbols {
				if q.Kind != "share" && norm(q.Underlying) == norm(under) {
					v.Chain = append(v.Chain, q)
				}
			}
		}
	}
	// If the closed-session board is empty or omits expired contracts, search by exact ticker.
	if !validCode(id) && !b.demo {
		var e error
		id, e = b.resolve(ctx, v.Symbol)
		if e != nil {
			v.HistoryError = "TSETMC ticker search: " + e.Error()
			return v
		}
	}
	bars, e := b.history(ctx, v.Symbol, id)
	if e != nil {
		v.HistoryError = e.Error()
		return v
	}
	// A requested date must match exactly; never substitute a different day's closing price.
	for _, bar := range bars {
		if date == "" || bar.Date <= date {
			v.Bars = append(v.Bars, bar)
		}
		if date == "" || bar.Date == date {
			x := bar
			v.Daily = &x
		}
	}
	if v.Daily == nil {
		v.HistoryError = "No exact daily record for this date in the latest 400 provider records."
	}
	v.Tech = analyze(completedBars(v.Bars, c, time.Now()))
	v.Outcome = outcomes(completedBars(v.Bars, c, time.Now()), c.FeeRate)
	b.details(ctx, &v, id)
	v.Replay = replay(completedBars(v.Bars, c, time.Now()), c.FeeRate)
	v.Council = council(completedBars(v.Bars, c, time.Now()), v.Tech, v.Outcome, v.Selected, c, time.Now())
	if v.Selected != nil && v.Selected.Kind != "share" {
		v.Model = ModelResult{Reason: "No matching underlying board quote."}
		for _, u := range v.Symbols {
			if u.Kind == "share" && norm(u.Symbol) == norm(v.Selected.Underlying) {
				v.Model = modelFor(*v.Selected, u, c, time.Now())
				break
			}
		}
	}
	v.ExportBars = append([]dailyBar(nil), v.Bars...)
	if len(v.Bars) > 90 {
		v.Bars = v.Bars[len(v.Bars)-90:]
	}
	if len(v.Bars) == 0 {
		return v
	}
	lo, hi := v.Bars[0].Close, v.Bars[0].Close
	for _, p := range v.Bars {
		lo = math.Min(lo, p.Close)
		hi = math.Max(hi, p.Close)
	}
	v.Min, v.Max = fmtNum(lo), fmtNum(hi)
	v.First, v.Last = v.Bars[0].Date, v.Bars[len(v.Bars)-1].Date
	parts := []string{}
	for i, p := range v.Bars {
		x, y := 360.0, 100.0
		if len(v.Bars) > 1 {
			x = 45 + 630*float64(i)/float64(len(v.Bars)-1)
		}
		if hi > lo {
			y = 180 - 160*(p.Close-lo)/(hi-lo)
		}
		v.Points = append(v.Points, ChartPoint{x, y, p.Date, fmtNum(p.Close)})
		parts = append(parts, fmt.Sprintf("%.2f,%.2f", x, y))
	}
	v.ChartLine = strings.Join(parts, " ")
	return v
}

func latestHandler(b *marketBrowser, store *Store, c Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET only", 405)
			return
		}
		q := r.URL.Query()
  var v latestView
  if b.ui!=nil {v=b.ui.view(b,store,c,q.Get("symbol"),q.Get("date"),q.Get("refresh")=="1")}else{ctx,cancel:=context.WithTimeout(r.Context(),20*time.Second);defer cancel();v=b.view(ctx,c,store,q.Get("symbol"),q.Get("date"))}
		v.Advanced = q.Get("view") == "advanced"
		if q.Get("format") == "csv" {
 if v.Pending {http.Error(w,"Research loading; retry export after results are available",http.StatusServiceUnavailable);return}
			writeResearchCSV(w, v)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if e := latestPage.ExecuteTemplate(w, "latest", v); e != nil {
			fmt.Printf("latest browse: %v\n", e)
		}
	}
}

var latestPage = template.Must(template.Must(page.Clone()).Funcs(template.FuncMap{"researchjson": func(r []ResearchRow) string { b, _ := json.Marshal(r); return string(b) }, "techjson": func(t Technical) string { b, _ := json.Marshal(t); return string(b) }}).ParseFS(assets, "web/research.tmpl"))
