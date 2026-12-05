package main

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func renderIntel(w http.ResponseWriter, name string, v any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if e := page.ExecuteTemplate(w, name, v); e != nil {
		fmt.Printf("render %s: %v\n", name, e)
	}
}
func formNumber(r *http.Request, key string, optional bool) (float64, error) {
	s := strings.TrimSpace(r.Form.Get(key))
	if s == "" && optional {
		return 0, nil
	}
	v, e := strconv.ParseFloat(s, 64)
	if e != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return v, nil
}
func formDate(r *http.Request, key string, optional bool) (time.Time, error) {
	s := r.Form.Get(key)
	if s == "" && optional {
		return time.Time{}, nil
	}
	t, e := time.ParseInLocation("2006-01-02", s, tehran)
	if e != nil {
		return t, fmt.Errorf("invalid %s (YYYY-MM-DD)", key)
	}
	if key == "expiry" {
		t = t.Add(12*time.Hour + 30*time.Minute)
	}
	return t, nil
}
func parsePosition(r *http.Request) (Position, error) {
	p := Position{Symbol: r.Form.Get("symbol"), Underlying: r.Form.Get("underlying"), Kind: r.Form.Get("kind"), Book: r.Form.Get("book"), Note: r.Form.Get("note")}
	for _, x := range []struct {
		k   string
		dst *float64
		opt bool
	}{{"qty", &p.Qty, false}, {"entry", &p.Entry, false}, {"entryfee", &p.EntryFee, true}, {"multiplier", &p.Multiplier, true}, {"strike", &p.Strike, true}} {
		v, e := formNumber(r, x.k, x.opt)
		if e != nil {
			return p, e
		}
		*x.dst = v
	}
	var e error
	p.EntryAt, e = formDate(r, "entrydate", false)
	if e != nil {
		return p, e
	}
	p.Expiry, e = formDate(r, "expiry", true)
	return p, e
}
func portfolioHandler(l *Ledger, c Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Portfolio is available only on the local computer.", 403)
			return
		}
		if r.Method != "GET" && r.Method != "POST" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		now := time.Now()
		var err error
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			if e := r.ParseForm(); e != nil {
				http.Error(w, "Invalid form", 400)
				return
			}
			if r.PostForm.Get("token") != l.token {
				http.Error(w, "Invalid form token", 403)
				return
			}
			switch r.PostForm.Get("action") {
			case "add":
				var p Position
				p, err = parsePosition(r)
				if err == nil {
					err = l.addPosition(p, now)
				}
			case "partial":
				qty, e := formNumber(r, "exitqty", false)
				price, e2 := formNumber(r, "exit", false)
				fee, e3 := formNumber(r, "exitfee", true)
				at, e4 := formDate(r, "exitdate", false)
				if e != nil || e2 != nil || e3 != nil || e4 != nil {
					err = fmt.Errorf("invalid partial exit")
				} else {
					err = l.partialClose(r.Form.Get("id"), qty, price, fee, at, now)
				}
			case "close":
				var price, fee float64
				var at time.Time
				price, err = formNumber(r, "exit", false)
				if err == nil {
					fee, err = formNumber(r, "exitfee", true)
				}
				if err == nil {
					at, err = formDate(r, "exitdate", false)
				}
				if err == nil {
					err = l.closePosition(r.Form.Get("id"), price, fee, at, now)
				}
			default:
				err = fmt.Errorf("unknown action")
			}
			if err == nil {
				http.Redirect(w, r, "/portfolio", 303)
				return
			}
		}
		v := portfolioView(l.snapshot(), c, now)
		v.Token = l.token
		if err != nil {
			v.Error = err.Error()
		}
		renderIntel(w, "portfolio.html", v)
	}
}
func portfolioCSV(w http.ResponseWriter, l *Ledger, c Config) {
	v := portfolioView(l.snapshot(), c, time.Now())
	cw := csvWriter(w, "watchdog-portfolio.csv")
	defer cw.Flush()
	cw.Write([]string{"demo", "book", "symbol", "underlying", "kind", "quantity", "multiplier", "entry_irr", "entry_fee_irr", "entry_date", "expiry", "exit_irr", "exit_fee_irr", "exit_date", "cost_toman", "realized_toman", "unrealized_toman", "mark_reason", "note"})
	for _, x := range v.Rows {
		exit, fee, at, realized, unrealized := "", "", "", "", ""
		if x.Closed {
			exit, fee, at, realized = fcsv(x.Exit), fcsv(x.ExitFee), quoteTime(x.ExitAt), fcsv(x.Realized/10)
		}
		if x.Marked {
			unrealized = fcsv(x.Unrealized / 10)
		}
		cw.Write([]string{strconv.FormatBool(v.Demo), x.Book, safeCSV(x.Symbol), safeCSV(x.Underlying), x.Kind, fcsv(x.Qty), fcsv(x.Multiplier), fcsv(x.Entry), fcsv(x.EntryFee), quoteTime(x.EntryAt), quoteTime(x.Expiry), exit, fee, at, fcsv(x.Cost / 10), realized, unrealized, x.MarkReason, safeCSV(x.Note)})
	}
}
func signalsCSV(w http.ResponseWriter, l *Ledger) {
	d := l.snapshot()
	cw := csvWriter(w, "watchdog-watch-candidates.csv")
	defer cw.Flush()
	cw.Write([]string{"id", "symbol", "underlying", "kind", "version", "status", "source", "created", "quote_at", "deadline", "expiry", "entry_low_irr", "entry_high_irr", "stop_spot_irr", "target1_spot_irr", "target2_spot_irr", "ask_irr", "initial_spot_irr", "observed_at", "observed_spot_irr"})
	for _, x := range d.Signals {
		observed := ""
		if x.ObservedSpot > 0 {
			observed = fcsv(x.ObservedSpot)
		}
		cw.Write([]string{safeCSV(x.ID), safeCSV(x.Symbol), safeCSV(x.Underlying), x.Kind, x.Version, x.Status, safeCSV(x.Source), quoteTime(x.Created), quoteTime(x.QuoteAt), quoteTime(x.Deadline), quoteTime(x.Expiry), fcsv(x.EntryLow), fcsv(x.EntryHigh), fcsv(x.Stop), fcsv(x.Target1), fcsv(x.Target2), fcsv(x.Ask), fcsv(x.Spot), quoteTime(x.ObservedAt), observed})
	}
}

type MarketTile struct {
	Quote
	Change    float64
	HasChange bool
	Date      string
	Class     string
}
type Overview struct {
	Demo                                   bool
	Health                                 FeedHealth
	CatalogCount, DatedCount, UndatedCount int
	Tiles                                  []MarketTile
	Catalog                                []Quote
	Signals                                []SignalRecord
	Watching, Stops, Targets, Ended        int
}

func overviewView(d LedgerData) Overview {
	v := Overview{Demo: d.Demo, Health: d.Health, CatalogCount: len(d.Catalog), Signals: d.Signals}
	qs := catalogQuotes(d)
	for _, q := range qs {
		if q.AsOf.IsZero() {
			v.UndatedCount++
		} else {
			v.DatedCount++
		}
		if len(v.Catalog) < 500 {
			v.Catalog = append(v.Catalog, q)
		}
		if q.Kind != "share" || len(v.Tiles) >= 24 {
			continue
		}
		x := MarketTile{Quote: q, Date: quoteTime(q.AsOf), Class: "neutral"}
		if validPrice(q.Prev) && validPrice(q.Last) {
			x.Change = pctChange(q.Last, q.Prev)
			x.HasChange = true
			if !q.AsOf.IsZero() {
				if x.Change > 0 {
					x.Class = "good"
				} else if x.Change < 0 {
					x.Class = "bad"
				}
			}
		}
		v.Tiles = append(v.Tiles, x)
	}
	for _, s := range v.Signals {
		switch s.Status {
		case "Watching":
			v.Watching++
		case "Stop observed":
			v.Stops++
		case "Target 2 observed":
			v.Targets++
		default:
			v.Ended++
		}
	}
	return v
}
func catalogCSV(w http.ResponseWriter, d LedgerData) {
	cw := csvWriter(w, "watchdog-instrument-catalog.csv")
	defer cw.Flush()
	cw.Write([]string{"demo", "id", "symbol", "kind", "underlying", "source", "quote_at", "last_irr", "bid_irr", "ask_irr", "volume", "turnover_irr", "strike_irr", "multiplier", "expiry", "active_reported"})
	for _, q := range catalogQuotes(d) {
		cw.Write([]string{strconv.FormatBool(d.Demo), safeCSV(q.ID), safeCSV(q.Symbol), q.Kind, safeCSV(q.Underlying), safeCSV(q.Source), quoteTime(q.AsOf), fcsv(q.Last), fcsv(q.Bid), fcsv(q.Ask), fcsv(q.Volume), fcsv(q.Turnover), fcsv(q.Strike), fcsv(q.Multiplier), quoteTime(q.Expiry), strconv.FormatBool(q.Active)})
	}
}

type OptionLab struct {
	Kind, Error                                                                          string
	Spot, Strike, Premium, Multiplier, Contracts, Fee, Days, Remaining, Vol, Rate, Yield float64
	Ready, Model                                                                         bool
	Cost, MaxLoss, BreakEven                                                             float64
	Scenarios                                                                            []LabScenario
}
type LabScenario struct{ Shock, Spot, Payoff, Net, Return, ModelPrice, ModelReturn float64 }

func calculateLab(v OptionLab) (OptionLab, error) {
	if v.Kind != "call" && v.Kind != "put" || !validPrice(v.Spot) || !validPrice(v.Strike) || !validPrice(v.Premium) || v.Spot > 1e12 || v.Strike > 1e12 || v.Premium > 1e12 || !validPrice(v.Multiplier) || v.Multiplier != math.Trunc(v.Multiplier) || v.Multiplier > 1e8 || !validPrice(v.Contracts) || v.Contracts != math.Trunc(v.Contracts) || v.Contracts > 1e8 || v.Fee < 0 || v.Fee >= .1 || math.IsNaN(v.Fee) {
		return v, fmt.Errorf("invalid terms or fee; all inputs must be explicit")
	}
	if v.Model && (!validPrice(v.Days) || v.Days > 3650 || v.Remaining < 0 || v.Remaining > v.Days || !validPrice(v.Vol) || v.Vol > 10 || math.Abs(v.Rate) > 2 || v.Yield < 0 || v.Yield > 2 || math.IsNaN(v.Rate) || math.IsNaN(v.Yield) || math.IsNaN(v.Remaining)) {
		return v, fmt.Errorf("invalid model inputs")
	}
	cost := v.Premium * (1 + v.Fee)
	v.Cost = cost * v.Multiplier * v.Contracts
	v.MaxLoss = v.Cost
	v.BreakEven = v.Strike + cost/(1-v.Fee)
	if v.Kind == "put" {
		v.BreakEven = v.Strike - cost/(1-v.Fee)
	}
	for _, shock := range []float64{-30, -20, -10, -5, 0, 5, 10, 20, 30} {
		s := v.Spot * (1 + shock/100)
		payoff := intrinsic(v.Kind, s, v.Strike)
		n := payoff*(1-v.Fee) - cost
		x := LabScenario{Shock: shock, Spot: s, Payoff: payoff, Net: n * v.Multiplier * v.Contracts, Return: 100 * n / cost}
		if v.Model {
			x.ModelPrice = bsmPrice(v.Kind, s, v.Strike, v.Remaining/365, v.Rate, v.Yield, v.Vol)
			x.ModelReturn = 100 * (x.ModelPrice*(1-v.Fee) - cost) / cost
		}
		v.Scenarios = append(v.Scenarios, x)
	}
	v.Ready = true
	return v, nil
}
func optionLabHandler(w http.ResponseWriter, r *http.Request) {
	v := OptionLab{Kind: "call"}
	if r.Method != "GET" {
		http.Error(w, "GET only", 405)
		return
	}
	if r.URL.Query().Get("calculate") == "1" {
		_ = r.ParseForm()
		v.Kind = r.Form.Get("kind")
		v.Model = r.Form.Get("model") == "1"
		var e error
		for _, x := range []struct {
			k   string
			dst *float64
			opt bool
		}{{"spot", &v.Spot, false}, {"strike", &v.Strike, false}, {"premium", &v.Premium, false}, {"multiplier", &v.Multiplier, false}, {"contracts", &v.Contracts, false}, {"fee", &v.Fee, false}, {"days", &v.Days, !v.Model}, {"remaining", &v.Remaining, !v.Model}, {"vol", &v.Vol, !v.Model}, {"rate", &v.Rate, !v.Model}, {"yield", &v.Yield, !v.Model}} {
			*x.dst, e = formNumber(r, x.k, x.opt)
			if e != nil {
				break
			}
		}
		if e == nil {
			v, e = calculateLab(v)
		}
		if e != nil {
			v.Error = e.Error()
		}
	}
	renderIntel(w, "optionlab.html", v)
}
func intelligenceRoutes(mux *http.ServeMux, l *Ledger, c Config) {
	mux.HandleFunc("/options-lab", optionLabHandler)
	if l == nil {
		return
	}
	mux.HandleFunc("/portfolio", portfolioHandler(l, c))
	mux.HandleFunc("/options", chainHandler(l, c))
	mux.HandleFunc("/overview", func(w http.ResponseWriter, r *http.Request) {
		renderIntel(w, "overview.html", overviewView(l.snapshot()))
	})
	mux.HandleFunc("/signals", func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		renderIntel(w, "signals.html", overviewView(l.snapshot()))
	})
	mux.HandleFunc("/export/portfolio.csv", func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		portfolioCSV(w, l, c)
	})
	mux.HandleFunc("/export/signals.csv", func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		signalsCSV(w, l)
	})
	mux.HandleFunc("/export/catalog.csv", func(w http.ResponseWriter, r *http.Request) { catalogCSV(w, l.snapshot()) })
}
