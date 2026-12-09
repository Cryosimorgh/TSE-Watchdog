package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var assets embed.FS

type Tip struct{ Title, Short, Detail, Diagram string }

var tips = map[string]Tip{
	"status":     {"Status", "Trade readiness, not an order.", "WAIT: conditions or verification incomplete. AVOID: invalidated. DEMO: synthetic data. Archived quotes cannot be live signals.", ""},
	"ticker":     {"Ticker", "Instrument symbol.", "ض = call; ط = put. Click a symbol to inspect archived quotes, contract details and charts.", ""},
	"type":       {"Type", "Share, call or put.", "A call benefits from rising underlying prices; a put from falling prices at expiry. Both can lose the full premium.", "payoff"},
	"current":    {"Current ask", "Latest displayed offer price (IRR).", "The price offered by sellers, not a guaranteed fill. Compare with the entry zone immediately to its right.", "zone"},
	"entry":      {"Entry zone", "Preferred instrument purchase range.", "A conditional limit-price band. The underlying must also confirm the trade. Not a prediction that the price will reach this range.", "zone"},
	"move":       {"Move to entry", "Required instrument price change (%).", "Yellow + means price must rise; red − means it must fall (amber when close). Green IN ZONE means the price condition alone is met. Spot confirmation is separate.", "zone"},
	"spot":       {"Spot", "Underlying share or fund price (IRR).", "For derivatives, the underlying last price drives the payoff; it is not the option premium.", ""},
	"trigger":    {"Spot trigger", "Underlying price band for the setup.", "The underlying must enter this band and confirm the reversal or rejection. A spot in range is not a signal by itself.", "zone"},
	"spotmove":   {"Spot to trigger", "Move needed to reach the underlying trigger.", "Positive = wait for the underlying to rise (yellow). Negative = needs a decline. In range still requires demand or rejection confirmation.", "zone"},
	"stop":       {"Spot stop", "Underlying invalidation level.", "A break beyond this level invalidates the thesis. Stop execution is not guaranteed; option premium can be lost entirely.", ""},
	"targets":    {"Spot targets", "Scenario underlying prices.", "These are hypothetical targets, not forecasts. For options, expiry intrinsic value at these targets determines the scenario payoff.", "payoff"},
	"returns":    {"Scenario return", "Modeled percentage return at targets.", "Uses maximum entry price and configured fees. Option returns assume expiry intrinsic value, not a forecast of future option quotes.", "payoff"},
	"rr":         {"Reward / risk", "Target 2 reward divided by modeled risk.", "Options use full premium at risk. Shares use modeled stop loss including configured fees; gaps can exceed it. ≥2 is preferred.", ""},
	"quality":    {"Quality", "Rule-based setup score out of 100.", "Points: base 10, tight spread 10, volume 10, duration 10, ≥2R 20, independent quotes 15, reversal confirmation 15. Unscored factors are not assumed favorable. Not a probability.", ""},
	"bidask":     {"Bid / ask", "Best displayed buyer / seller prices.", "Bid is the highest displayed buy order; ask the lowest displayed sell order. Depth and timestamps matter; neither guarantees execution.", ""},
	"size":       {"Size", "Illustrative shares or contracts.", "Based on configured portfolio and risk. Long options use full premium as maximum loss. Not a recommended order quantity for your actual account.", ""},
	"days":       {"Days", "Calendar days until option expiry.", "Shorter duration usually makes time decay and execution timing more important. The scanner normally excludes fewer than 14 days.", ""},
	"spread":     {"Spread %", "Bid/ask gap divided by their midpoint.", "Lower is generally better for execution. ≤3% preferred; >5% normally excluded. Locked or missing quotes are unavailable.", ""},
	"intrinsic":  {"Intrinsic", "Expiry exercise value at current spot.", "Call: max(spot − strike, 0). Put: max(strike − spot, 0). This is not the full option value before expiry.", "payoff"},
	"extrinsic":  {"Extrinsic", "Ask minus intrinsic value.", "Reflects time and volatility plus market pricing. Negative values can reflect inconsistent quotes or market frictions; not automatically an arbitrage.", ""},
	"breakeven":  {"Expiry break-even", "Underlying price needed to recover the ask.", "Call: strike + ask. Put: strike − ask. Excludes fees and only applies at expiry.", "payoff"},
	"last":       {"Last", "Last recorded traded price.", "May differ from executable bid/ask. Archived prices are not current market quotes.", ""},
	"close":      {"Close", "Recorded closing/reference price.", "Intraday this may be the running official closing price, not the final session close.", ""},
	"source":     {"Source / time", "Provider and timestamp of observed quote.", "An archived observation may be unverified or delayed. The time is the provider quote time in Tehran.", ""},
	"strike":     {"Strike", "Contract exercise price per underlying unit.", "Used to calculate call or put expiry intrinsic value.", "payoff"},
	"expiry":     {"Expiry", "Recorded option expiration date.", "Check exchange notices for exercise deadlines and settlement rules.", ""},
	"volume":     {"Volume", "Recorded number of units or contracts traded.", "Cumulative reported volume for the session, not open interest or guaranteed liquidity.", ""},
	"oi":         {"Open interest", "Outstanding option contracts.", "Zero may mean the provider did not supply this value. Not the same as daily volume.", ""},
	"depth":      {"Depth", "Displayed quantity at best bid / ask.", "Only the best price level; orders can be changed or canceled.", ""},
	"multiplier": {"Multiplier", "Underlying units per option contract.", "Premium per unit × multiplier = contract cost in IRR, before fees.", ""},
}

func moveClass(v float64) string {
	if math.IsNaN(v) {
		return "neutral"
	}
	if v > 0 {
		return "warn"
	}
	if v == 0 {
		return "good"
	}
	if v >= -1 {
		return "near"
	}
	return "bad"
}
func move(spot, lo, hi float64) float64 {
	if spot <= 0 || lo <= 0 || hi < lo {
		return math.NaN()
	}
	if spot < lo {
		return 100 * (lo/spot - 1)
	}
	if spot > hi {
		return 100 * (hi/spot - 1)
	}
	return 0
}
func moveText(v float64) string {
	if math.IsNaN(v) {
		return "—"
	}
	if v == 0 {
		return "0.0% · IN ZONE"
	}
	return fmt.Sprintf("%+.1f%%", v)
}
func gapClass(v float64) string {
	if math.IsNaN(v) {
		return "neutral"
	}
	return moveClass(v)
}
func fmtNum(v float64) string {
	if v == 0 {
		return "0"
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—"
	}
	s := fmt.Sprintf("%.0f", v)
	n := len(s)
	for i := n - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func optional(v float64) string {
	if v <= 0 {
		return "—"
	}
	return fmtNum(v)
}
func rrClass(v float64) string {
	if v >= 3 {
		return "good"
	}
	if v >= 2 {
		return "warn"
	}
	if v >= 1.5 {
		return "near"
	}
	return "bad"
}
func scoreClass(v int) string {
	if v >= 75 {
		return "good"
	}
	if v >= 60 {
		return "warn"
	}
	if v >= 45 {
		return "near"
	}
	return "bad"
}
func spreadClass(v float64) string {
	if v < 0 {
		return "neutral"
	}
	if v <= 3 {
		return "good"
	}
	if v <= 5 {
		return "warn"
	}
	return "bad"
}
func statusClass(s string) string {
	switch s {
	case "DEMO":
		return "info"
	case "AVOID":
		return "bad"
	case "WAIT":
		return "warn"
	default:
		return "neutral"
	}
}
func quoteTime(t time.Time) string {
	if t.IsZero() {
		return "unavailable"
	}
	return t.In(tehran).Format("2006-01-02 15:04:05")
}

var uiFuncs = template.FuncMap{
	"workspacejson": func(v any) string {
		b, e := json.Marshal(v)
		if e != nil {
			return "null"
		}
		return string(b)
	},
	"alertlink": alertLink,
	"toman":     func(v float64) string { return fmtNum(v / 10) },
	"dateinput": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return scanDay(t)
	},
	"pctref": pctChange,
	"rsiClass": func(v float64) string {
		if v >= 70 || v <= 30 {
			return "warn"
		}
		return "neutral"
	},
	"rvolClass": func(v float64) string {
		if v >= 1.5 {
			return "info"
		}
		return "neutral"
	},

	"tip": func(s string) Tip { return tips[s] }, "num": fmtNum, "opt": optional, "pct": func(v float64) string { return fmt.Sprintf("%+.1f%%", v) }, "gap": moveText, "gapclass": gapClass, "move": move, "sign": func(v float64) string {
		if v > 0 {
			return "good"
		}
		if v < 0 {
			return "bad"
		}
		return "neutral"
	}, "rrclass": rrClass, "scoreclass": scoreClass, "spreadclass": spreadClass, "statusclass": statusClass, "qtime": quoteTime, "day": scanDay, "storage": func() string { return storageName }, "quoteURL": func(s string) string { return "/browse?symbol=" + urlQuery(s) }, "spread": func(q Quote) string {
		v := spread(q)
		if math.IsInf(v, 0) {
			return "—"
		}
		return fmt.Sprintf("%.2f%%", v)
	},
}

func urlQuery(s string) string { return url.QueryEscape(s) }

var page = template.Must(template.New("dashboard.html").Funcs(uiFuncs).ParseFS(assets, "web/*.html"))

type ChartPoint struct {
	X, Y      float64
	At, Value string
}
type BrowseView struct {
	Demo                             bool
	Day, Symbol, Query, Error        string
	Dates                            []string
	SelectedID                       int64
	Scans                            []SavedScan
	Symbols                          []Quote
	Selected                         *Quote
	Chain                            []Quote
	Points                           []ChartPoint
	ChartLine, Min, Max, First, Last string
	Report                           Report
	At                               time.Time
	Count                            int
}

func archiveView(store *Store, demo bool, day, symbol, id string) (BrowseView, error) {
	v := BrowseView{Demo: demo, Day: day, Query: symbol, Symbol: norm(symbol)}
	latest, e := store.archive("", demo, 1)
	if e != nil {
		return v, e
	}
	if day == "" && len(latest) > 0 {
		v.Day = scanDay(latest[0].Report.At)
	}
	if v.Day == "" {
		return v, nil
	}
	a, e := store.archive(v.Day, demo, archiveLimit)
	if e != nil {
		return v, e
	}
	v.Scans = a
	v.Count = len(a)
	if len(a) == 0 {
		return v, nil
	}
	selected := a[0]
	if id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return v, fmt.Errorf("invalid snapshot ID")
		}
		found := false
		for _, x := range a {
			if x.ID == n {
				selected = x
				found = true
				break
			}
		}
		if !found {
			return v, fmt.Errorf("snapshot not found for selected date")
		}
	}
	v.SelectedID = selected.ID
	v.Report = selected.Report
	v.At = selected.Report.At
	v.Symbols = append([]Quote(nil), selected.Snapshot.Quotes...)
	sort.SliceStable(v.Symbols, func(i, j int) bool { return v.Symbols[i].Symbol < v.Symbols[j].Symbol })
	if v.Symbol == "" && len(v.Symbols) > 0 {
		v.Symbol = norm(v.Symbols[0].Symbol)
		for _, q := range v.Symbols {
			if q.Kind == "share" {
				v.Symbol = norm(q.Symbol)
				break
			}
		}
	}
	for i := range v.Symbols {
		if norm(v.Symbols[i].Symbol) == v.Symbol {
			v.Selected = &v.Symbols[i]
			break
		}
	}
	if v.Selected == nil {
		return v, nil
	}
	under := v.Selected.Symbol
	if v.Selected.Kind != "share" {
		under = v.Selected.Underlying
	}
	for _, q := range v.Symbols {
		if q.Kind != "share" && norm(q.Underlying) == norm(under) {
			v.Chain = append(v.Chain, q)
		}
	}
	sort.SliceStable(v.Chain, func(i, j int) bool {
		if !v.Chain[i].Expiry.Equal(v.Chain[j].Expiry) {
			return v.Chain[i].Expiry.Before(v.Chain[j].Expiry)
		}
		if v.Chain[i].Strike != v.Chain[j].Strike {
			return v.Chain[i].Strike < v.Chain[j].Strike
		}
		return v.Chain[i].Kind < v.Chain[j].Kind
	})
	// Plot only recorded observations, no synthetic interpolation or projected prices.
	var hist []Quote
	seen := map[int64]bool{}
	for _, x := range a {
		for _, q := range x.Snapshot.Quotes {
			if norm(q.Symbol) == v.Symbol && q.Last > 0 && !q.AsOf.IsZero() && scanDay(q.AsOf) == v.Day && !seen[q.AsOf.UnixNano()] {
				hist = append(hist, q)
				seen[q.AsOf.UnixNano()] = true
				break
			}
		}
	}
	sort.Slice(hist, func(i, j int) bool { return hist[i].AsOf.Before(hist[j].AsOf) })
	if len(hist) > 0 {
		lo, hi := hist[0].Last, hist[0].Last
		for _, q := range hist {
			lo = math.Min(lo, q.Last)
			hi = math.Max(hi, q.Last)
		}
		v.Min = fmtNum(lo)
		v.Max = fmtNum(hi)
		v.First = quoteTime(hist[0].AsOf)
		v.Last = quoteTime(hist[len(hist)-1].AsOf)
		duration := hist[len(hist)-1].AsOf.Sub(hist[0].AsOf).Seconds()
		parts := []string{}
		for _, q := range hist {
			x, y := 360.0, 100.0
			if duration > 0 {
				x = 45 + 630*q.AsOf.Sub(hist[0].AsOf).Seconds()/duration
			}
			if hi > lo {
				y = 180 - 160*(q.Last-lo)/(hi-lo)
			}
			v.Points = append(v.Points, ChartPoint{x, y, quoteTime(q.AsOf), fmtNum(q.Last)})
			parts = append(parts, fmt.Sprintf("%.2f,%.2f", x, y))
		}
		v.ChartLine = strings.Join(parts, " ")
	}
	return v, nil
}
func dashboardRoutes(a *App, store *Store, demo bool, c Config) *http.ServeMux {
	mux := http.NewServeMux()
	asset := http.FileServer(http.FS(assets))
	mux.Handle("/web/", asset)
	render := func(w http.ResponseWriter, name string, data any) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if e := page.ExecuteTemplate(w, name, data); e != nil {
			fmt.Printf("render %s: %v\n", name, e)
		}
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/opportunities", http.StatusSeeOther)
	})
	mux.HandleFunc("/live", func(w http.ResponseWriter, r *http.Request) { render(w, "dashboard.html", a.report()) })
	if a.ledger != nil { mux.HandleFunc("/mock", mockHandler(a,c)) }
	mux.HandleFunc("/api/fragment", func(w http.ResponseWriter, r *http.Request) { render(w, "live", a.report()) })
	mux.HandleFunc("/export/live.csv", func(w http.ResponseWriter, r *http.Request) { reportCSV(w, a.report()) })
	mux.HandleFunc("/export/recorded-market.csv", func(w http.ResponseWriter, r *http.Request) { recordedCSV(w,a.report().Recorded) })
	if a.alerts != nil {
		mux.HandleFunc("/alerts", a.alerts.handler)
		mux.HandleFunc("/api/alerts", a.alerts.api)
	} else {
		disabled := &AlertStore{demo: true, token: randomToken()}
		mux.HandleFunc("/alerts", disabled.handler)
		mux.HandleFunc("/api/alerts", disabled.api)
	}
	mux.HandleFunc("/api/report", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(a.report())
	})
	browse := func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		v, e := archiveView(store, demo, q.Get("date"), q.Get("symbol"), q.Get("snapshot"))
		if e != nil {
			v.Error = e.Error()
		}
		render(w, "browse.html", v)
	}
	var labBrowser *marketBrowser
	if demo {
		mux.HandleFunc("/browse", browse) // compatibility with prior demo archive links
		b := demoBrowser()
		b.ledger = a.ledger
		labBrowser = b
		mux.HandleFunc("/research", latestHandler(b, store, c))
	} else {
		labBrowser = &marketBrowser{load: live, fetch: get, ledger: a.ledger, disk: a.history}
 if a.engineContext!=nil {labBrowser.ui=newResearchCache(a.engineContext);go labBrowser.ui.run(labBrowser,store,c)}
		h := latestHandler(labBrowser, store, c)
		mux.HandleFunc("/browse", h)
		mux.HandleFunc("/research", h)
	}
	mux.HandleFunc("/history", browse)
	news := &newsService{demo: demo, config: c}
	mux.HandleFunc("/news", news.handler)
 codalRoutes(mux,a,demo)
	workspaceRoutes(mux, c)
	if a.ledger != nil && a.ledger.path != "" {
		mux.HandleFunc("/api/workspace/sync", workspaceSync(a.ledger.path+".workspace.json"))
	}
	intelligenceRoutes(mux, a.ledger, c)
	labRoutes(mux, labBrowser, store, a.ledger, c)
	quantRoutes(mux, a, labBrowser, store, c, demo)
	mux.HandleFunc("/api/settings/config", configHandler(a.configPath, demo))
	return mux
}
