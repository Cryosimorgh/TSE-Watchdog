package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

type DecayPoint struct{ Days, Value float64 }
type SurfacePoint struct {
	History                IVStats
	Symbol, Kind, Expiry   string
	Strike, IV, OI, Spread float64
	HasIV, HasBook         bool
}
type RollCandidate struct {
	Symbol, Expiry                                                string
	Strike, Days, Ask, Spread, OI, Cost, CloseProceeds, Increment float64
}
type StressRow struct {
	Book, Symbol                                       string
	Cost, Down, Up, VolDown, VolUp, Delta, Theta, Vega float64
	Ready                                              bool
	Reason                                             string
}
type AdvancedLab struct {
	Fundamentals                       []FundamentalView
	StressTotals                       []StressTotal
	Depth                              []DepthSample
	TimeVolume                         RelativeTimeVolume
	ReplayDates                        []string
	Studies                            []EventStudy
	Demo                               bool
	Symbol, Compare, Date, Error, Note string
	Symbols                            []string
	Frames                             []TimeframeMetric
	Vol                                float64
	HasVol                             bool
	Corr                               float64
	CorrN                              int
	HasCorr                            bool
	Validation                         Validation
	Trades                             []ReplayTrade
	Replay                             []dailyBar
	Last                               *dailyBar
	Tech                               Technical
	Sectors                            []SectorMetric
	Micro                              []MicroMetric
	Surface                            []SurfacePoint
	Decay                              []DecayPoint
	Rolls                              []RollCandidate
	Stress                             []StressRow
	Calendar                           []SessionOverride
	Events                             []CalendarEvent
	Plugins                            []CalcOutput
	PluginErrors                       []string
}
type CalendarEvent struct {
	Title, Symbol, Source, Kind string
	At                          time.Time
}

func marketLab(b *marketBrowser, store *Store, l *Ledger, c Config, ctx context.Context, symbol, compare, date string) AdvancedLab {
	now := time.Now()
	v := AdvancedLab{Demo: b.demo, Symbol: norm(symbol), Compare: norm(compare), Date: date, Note: "Research only. Completed observations, not executable quotes. Replay uses conditional next-open prices; no order-queue or settlement simulation."}
	d := LedgerData{}
	if l != nil {
		d = l.snapshot()
	}
	qs := catalogQuotes(d)
	if b.demo {
		qs = researchDemoBoard().Quotes
	}
	if len(qs) == 0 {
		qs, _, _ = func() ([]Quote, string, time.Time) { s, src, at := b.latest(ctx, c, store); return s.Quotes, src, at }()
	}
	seen := map[string]bool{}
	for _, q := range qs {
		if q.Kind == "share" && !seen[norm(q.Symbol)] {
			v.Symbols = append(v.Symbols, norm(q.Symbol))
			seen[norm(q.Symbol)] = true
		}
	}
	if len(v.Symbols) == 0 {
		v.Symbols = append(v.Symbols, fallbackSymbols...)
	}
	if v.Symbol == "" {
		v.Symbol = v.Symbols[0]
	}
	if v.Compare == "" && len(v.Symbols) > 1 {
		v.Compare = v.Symbols[1]
	}
	if len(v.Symbol) > 128 || len(v.Compare) > 128 {
		v.Error = "Ticker too long"
		return v
	}
	cutoff := now
	if date != "" {
		x, e := time.ParseInLocation("2006-01-02", date, tehran)
		if e != nil || x.After(now) {
			v.Error = "Invalid replay date"
			return v
		}
		if date != scanDay(now) {
			cutoff = x.Add(23*time.Hour + 59*time.Minute)
		}
	}
	hist := func(sym string) []dailyBar {
		q, _ := uniqueQuote(qs, sym, "share", "")
		bars, e := b.history(ctx, sym, q.ID)
		if e != nil {
			v.Error += sym + ": " + e.Error() + "; "
			return nil
		}
		if sym == v.Symbol {
			for _, p := range completedBars(bars, c, now) {
				if !p.NoTrades && validPrice(p.Close) {
					v.ReplayDates = append(v.ReplayDates, p.Date)
				}
			}
		}
		bars = completedBars(bars, c, cutoff)
		if len(c.CorporateActions) > 0 {
			bars, e = adjustedHistory(bars, sym, c.CorporateActions, cutoff)
			if e != nil {
				v.Error += e.Error() + "; "
				return nil
			}
		}
		bars, _ = tradedBars(bars)
		return bars
	}
	bars := hist(v.Symbol)
	v.Replay = bars
	if len(v.Replay) > 120 {
		v.Replay = v.Replay[len(v.Replay)-120:]
	}
	if len(bars) > 0 {
		x := bars[len(bars)-1]
		v.Last = &x
		v.Tech = analyze(bars)
		v.Frames = []TimeframeMetric{timeframe("Daily", bars), timeframe("Weekly (completed buckets)", resampleBars(bars, "week")), timeframe("Monthly (completed buckets)", resampleBars(bars, "month"))}
		v.Vol, v.HasVol = historicalVol(bars)
		if !b.demo {
			v.Fundamentals = historicalFundamentals(c, v.Symbol, cutoff, x.Close)
		}
	}
	var benchmark []dailyBar
	var all []ReplayTrade
	dates := []string{}
	syms := []string{v.Symbol}
	if v.Compare != "" && v.Compare != v.Symbol {
		syms = append(syms, v.Compare)
	}
	for _, s := range v.Symbols {
		if len(syms) >= 4 {
			break
		}
		found := false
		for _, a := range syms {
			if a == s {
				found = true
			}
		}
		if !found {
			syms = append(syms, s)
		}
	}
	for _, s := range syms {
		bb := bars
		if s != v.Symbol {
			bb = hist(s)
		}
		if s == v.Compare {
			benchmark = bb
			v.Corr, v.CorrN, v.HasCorr = returnCorrelation(bars, bb)
		}
		for _, p := range bb {
			dates = append(dates, p.Date)
		}
		ts := replayTrades(s, bb, c.FeeRate, .001)
		all = append(all, ts...)
	}
	v.Validation = validateMulti(all, dates)
	sort.Slice(all, func(i, j int) bool { return all[i].Exit > all[j].Exit })
	v.Trades = all
	if len(v.Trades) > 100 {
		v.Trades = v.Trades[:100]
	}
	// No present-day metadata, portfolio or board leaked into historical replay.
	if date == "" {
		v.Sectors = sectorStats(qs, c.SectorMap, scanDay(now))
		sort.Slice(v.Sectors, func(i, j int) bool { return v.Sectors[i].Mean > v.Sectors[j].Mean })
		v.Calendar = c.SessionOverrides
		for _, e := range c.CalendarEvents {
			if norm(e.Symbol) == v.Symbol && !e.At.After(now) {
				v.Studies = append(v.Studies, eventStudy(e, bars, benchmark))
			}
		}
		v.Events = append([]CalendarEvent(nil), c.CalendarEvents...)
		sort.Slice(v.Events, func(i, j int) bool { return v.Events[i].At.Before(v.Events[j].At) })
		if store != nil {
			a, _ := store.archive(scanDay(now), b.demo, 60)
			v.Depth = depthSamples(append([]SavedScan(nil), a...), v.Symbol, c)
			if len(a) > 0 {
				p := map[string]Quote{}
				if len(a) > 1 {
					for _, q := range a[1].Snapshot.Quotes {
						p[quoteKey(q)] = q
					}
				}
				for _, q := range a[0].Snapshot.Quotes {
					if q.Symbol == v.Symbol && q.Kind == "share" {
						v.Micro = append(v.Micro, microstructure(q, p[quoteKey(q)], c, now))
						if len(v.Depth) > 0 {
							v.TimeVolume = sameTimeVolume(store, q, now, b.demo, c)
						}
					}
				}
			}
		}
		chain := chainView(d, c, now, v.Symbol)
		if b.demo {
			dd := LedgerData{Demo: true, Catalog: map[string]Quote{}}
			for _, q := range qs {
				dd.Catalog[quoteKey(q)] = q
			}
			chain = chainView(dd, c, now, v.Symbol)
		}
		for _, x := range chain.Rows {
			v.Surface = append(v.Surface, SurfacePoint{History: ivStats(d.IVHistory[ivKey(x.Quote)]), Symbol: x.Symbol, Kind: x.Kind, Expiry: scanDay(x.Expiry), Strike: x.Strike, IV: x.Model.IV * 100, OI: x.OI, Spread: x.Spread, HasIV: x.Model.Ready, HasBook: x.HasBook})
			if len(v.Decay) == 0 && x.Model.Ready && chain.Spot != nil {
				for i := 0; i <= 10; i++ {
					days := x.Expiry.Sub(now).Hours() / 24 * float64(10-i) / 10
					v.Decay = append(v.Decay, DecayPoint{days, bsmPrice(x.Kind, chain.Spot.Last, x.Strike, days/365, x.Model.Rate, x.Model.Yield, x.Model.IV)})
				}
				v.Note += " Theta path: " + x.Symbol + " at fixed spot and IV."
			}
		}
		v.Stress = stressPositions(d, c, now)
		v.StressTotals = aggregateStress(v.Stress, d.Positions)
		v.Rolls = rollCandidates(d, c, now, v.Symbol)
	}
	v.Plugins, v.PluginErrors = computeModules(c, v.Symbol, bars)
	return v
}
func stressPositions(d LedgerData, c Config, now time.Time) []StressRow {
	out := []StressRow{}
	qs := catalogQuotes(d)
	for _, p := range d.Positions {
		if !p.ExitAt.IsZero() {
			continue
		}
		x := StressRow{Book: p.Book, Symbol: p.Symbol, Cost: p.cost(), Reason: "Requires current synchronized model inputs."}
		q, ok := uniqueQuote(qs, p.Symbol, p.Kind, "")
		u, uok := uniqueQuote(qs, p.Underlying, "share", "")
		if d.Demo || !session(now, c) || !ok || !uok || !fresh(q, now, c) || !fresh(u, now, c) || !q.Active || !u.Active {
			out = append(out, x)
			continue
		}
		mult := p.Qty * p.Multiplier
		net := func(price float64) float64 { return p.pnl(price, price*mult*c.FeeRate) }
		if p.Kind == "share" && q.BidSize >= p.Qty && q.Bid > 0 && spread(q) >= 0 && spread(q) <= 5 {
			x.Ready = true
			x.Down = net(q.Bid * .9)
			x.Up = net(q.Bid * 1.1)
			x.Delta = mult
			x.VolDown = net(q.Bid)
			x.VolUp = x.VolDown
			x.Reason = "Share bid ±10%; modeled, not executable."
		} else if p.Kind != "share" && q.Strike == p.Strike && q.Multiplier == p.Multiplier && q.Expiry.Equal(p.Expiry) {
			m := modelFor(q, u, c, now)
			if m.Ready {
				t := q.Expiry.Sub(now).Hours() / (365 * 24)
				price := func(s, iv float64) float64 { return bsmPrice(q.Kind, s, q.Strike, t, m.Rate, m.Yield, iv) }
				x.Ready = true
				x.Down = net(price(u.Last*.9, m.IV))
				x.Up = net(price(u.Last*1.1, m.IV))
				x.VolDown = net(price(u.Last, math.Max(.001, m.IV-.1)))
				x.VolUp = net(price(u.Last, m.IV+.1))
				x.Delta = m.Delta * mult
				x.Theta = m.Theta * mult
				x.Vega = m.Vega * mult
				x.Reason = "European BSM, fixed duration/rates; spot ±10%, IV ±10 percentage points."
			}
		}
		out = append(out, x)
	}
	return out
}
func rollCandidates(d LedgerData, c Config, now time.Time, under string) []RollCandidate {
	if d.Demo || !session(now, c) {
		return nil
	}
	qs := catalogQuotes(d)
	out := []RollCandidate{}
	for _, p := range d.Positions {
		if !p.ExitAt.IsZero() || p.Kind == "share" || p.Underlying != under || p.Expiry.Sub(now) > 30*24*time.Hour || !p.Expiry.After(now) {
			continue
		}
		old, ok := uniqueQuote(qs, p.Symbol, p.Kind, "")
		if !ok || !fresh(old, now, c) || !old.Active || old.BidSize < p.Qty || spread(old) < 0 || spread(old) > 5 || old.Strike != p.Strike || old.Multiplier != p.Multiplier || !old.Expiry.Equal(p.Expiry) {
			continue
		}
		for _, q := range qs {
			if q.Kind != p.Kind || norm(q.Underlying) != under || q.Strike != p.Strike || q.Multiplier != p.Multiplier || q.Expiry.Sub(p.Expiry) < 14*24*time.Hour || !q.Active || !fresh(q, now, c) || q.AskSize < p.Qty || spread(q) < 0 || spread(q) > 5 || q.Volume <= 0 || math.Abs(q.AsOf.Sub(old.AsOf).Seconds()) > 60 {
				continue
			}
			cost := q.Ask * p.Qty * p.Multiplier * (1 + c.FeeRate)
			proceeds := old.Bid * p.Qty * p.Multiplier * (1 - c.FeeRate)
			out = append(out, RollCandidate{q.Symbol, scanDay(q.Expiry), q.Strike, q.Expiry.Sub(now).Hours() / 24, q.Ask, spread(q), q.OI, cost, proceeds, cost - proceeds})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Increment < out[j].Increment })
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}
func labRoutes(mux *http.ServeMux, b *marketBrowser, store *Store, l *Ledger, c Config) {
	mux.HandleFunc("/lab", func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		v := marketLab(b, store, l, c, ctx, r.URL.Query().Get("symbol"), r.URL.Query().Get("compare"), r.URL.Query().Get("date"))
		if r.URL.Query().Get("format") == "json" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
			return
		}
		if r.URL.Query().Get("format") == "csv" {
			cw := csvWriter(w, "research-replay.csv")
			defer cw.Flush()
			cw.Write([]string{"demo", "symbol", "strategy", "signal_date", "entry_date", "exit_date", "entry_irr", "exit_irr", "net_pct"})
			for _, x := range v.Trades {
				cw.Write([]string{fmt.Sprint(v.Demo), safeCSV(x.Symbol), x.Strategy, x.Signal, x.Entry, x.Exit, fmt.Sprint(x.In), fmt.Sprint(x.Out), fmt.Sprint(x.Net)})
			}
			return
		}
		renderIntel(w, "lab.html", v)
	})
	if l != nil {
		mux.HandleFunc("/paper", paperHandler(l, c))
	}
}

type PaperView struct {
	Positions    []Position
	Orders       []PaperOrder
	Quotes       []Quote
	Token, Error string
	Demo         bool
}

func paperHandler(l *Ledger, c Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		var e error
		now := time.Now()
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if r.ParseForm() != nil || r.Form.Get("token") != l.token {
				http.Error(w, "Invalid form", 403)
				return
			}
			if r.Form.Get("action") == "cancel" {
				e = l.cancelPaper(r.Form.Get("id"))
			} else if r.Form.Get("action") == "sell" {
				qty, e1 := formNumber(r, "qty", false)
				limit, e2 := formNumber(r, "limit", false)
				trigger, e3 := formNumber(r, "trigger", true)
				deadline, e4 := formDate(r, "deadline", false)
				if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
					e = fmt.Errorf("invalid paper sell fields")
				} else {
					e = l.addPaperExit(r.Form.Get("position"), r.Form.Get("instrument"), qty, limit, trigger, deadline.Add(12*time.Hour+30*time.Minute), now)
				}
			} else {
				d := l.snapshot()
				id := r.Form.Get("instrument")
				var q Quote
				found := false
				for _, x := range d.Catalog {
					if x.ID == id && validCode(id) {
						if found {
							e = fmt.Errorf("ambiguous instrument")
							break
						}
						q = x
						found = true
					}
				}
				qty, e1 := formNumber(r, "qty", false)
				limit, e2 := formNumber(r, "limit", false)
				deadline, e3 := formDate(r, "deadline", false)
				if e == nil {
					if !found || e1 != nil || e2 != nil || e3 != nil {
						e = fmt.Errorf("invalid order fields")
					} else {
						e = l.addPaper(PaperOrder{Symbol: q.Symbol, Kind: q.Kind, Underlying: q.Underlying, InstrumentID: q.ID, Qty: qty, Limit: limit, Multiplier: q.Multiplier, Strike: q.Strike, Expiry: q.Expiry, Deadline: deadline.Add(12*time.Hour + 30*time.Minute)}, now)
					}
				}
			}
			if e == nil {
				http.Redirect(w, r, "/paper", 303)
				return
			}
		} else if r.Method != "GET" {
			http.Error(w, "GET or POST", 405)
			return
		}
		d := l.snapshot()
		v := PaperView{Orders: d.PaperOrders, Token: l.token, Demo: d.Demo}
		for _, p := range d.Positions {
			if p.Book == "paper" && p.ExitAt.IsZero() {
				v.Positions = append(v.Positions, p)
			}
		}
		if e != nil {
			v.Error = e.Error()
		}
		for _, q := range catalogQuotes(d) {
			if validCode(q.ID) && (q.Kind == "share" || q.Expiry.After(now)) && !strings.Contains(q.Source, "SYNTHETIC") {
				v.Quotes = append(v.Quotes, q)
			}
		}
		renderIntel(w, "paper.html", v)
	}
}
