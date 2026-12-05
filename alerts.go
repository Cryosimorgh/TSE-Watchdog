package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type PriceAlert struct {
	ID, Symbol, Kind            string
	Low, High                   float64
	Peak                        float64
	PeakAt                      time.Time
	Created, Triggered, QuoteAt time.Time
	LastCheck                   time.Time
	Monitor                     string
	Price                       float64
	Source                      string
	Delivered                   bool
}
type AlertStore struct {
	mu      sync.Mutex
	path    string
	rules   []PriceAlert
	token   string
	demo    bool
	cursor  int
	browser *marketBrowser
}

func randomToken() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func openAlerts(path string, demo bool) (*AlertStore, error) {
	a := &AlertStore{path: path, token: randomToken(), demo: demo}
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return a, nil
	}
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &a.rules); e != nil {
		return nil, e
	}
	return a, nil
}
func (a *AlertStore) persist() error {
	if a.path == "" {
		return nil
	}
	b, e := json.MarshalIndent(a.rules, "", "  ")
	if e != nil {
		return e
	}
	return atomicWrite(a.path, b)
}
func (a *AlertStore) list() []PriceAlert {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]PriceAlert(nil), a.rules...)
}
func validAlert(x PriceAlert) bool {
	if x.Symbol == "" || len(x.Symbol) > 128 || !validPrice(x.Low) {
		return false
	}
	switch x.Kind {
	case "buy_zone", "sell_zone", "buy_last_zone", "sell_last_zone":
		return validPrice(x.High) && x.High >= x.Low
	case "stop_below", "stop_above":
		return true
	case "trailing_below":
		return x.Low > 0 && x.Low < 100
	case "break_even_bid":
		return true
	}
	return false
}
func (a *AlertStore) add(x PriceAlert) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.demo {
		return fmt.Errorf("alerts disabled in demo mode")
	}
	x.Symbol = norm(x.Symbol)
	if !validAlert(x) {
		return fmt.Errorf("invalid ticker, condition or price band")
	}
	if len(a.rules) >= 500 {
		return fmt.Errorf("limit of 500 alerts; delete old alerts")
	}
	x.ID = randomToken()
	x.Created = time.Now()
	a.rules = append(a.rules, x)
	if e := a.persist(); e != nil {
		a.rules = a.rules[:len(a.rules)-1]
		return e
	}
	return nil
}
func (a *AlertStore) remove(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, x := range a.rules {
		if x.ID == id {
			old := append([]PriceAlert(nil), a.rules...)
			a.rules = append(a.rules[:i], a.rules[i+1:]...)
			if e := a.persist(); e != nil {
				a.rules = old
				return e
			}
			return nil
		}
	}
	return fmt.Errorf("alert not found")
}
func alertPrice(x PriceAlert, q Quote, now time.Time, c Config) (float64, bool) {
	if !q.Active || !fresh(q, now, c) || q.Volume <= 0 || norm(q.Symbol) != norm(x.Symbol) || q.Source == "" {
		return 0, false
	}
	if q.Kind != "share" && (!q.Expiry.After(now) || q.Expiry.IsZero()) {
		return 0, false
	}
	switch x.Kind {
	case "buy_zone":
		return q.Ask, q.AskSize > 0 && validPrice(q.Ask) && q.Ask >= x.Low && q.Ask <= x.High
	case "sell_zone":
		return q.Bid, q.BidSize > 0 && validPrice(q.Bid) && q.Bid >= x.Low && q.Bid <= x.High
	case "buy_last_zone", "sell_last_zone":
		return q.Last, validPrice(q.Last) && q.Last >= x.Low && q.Last <= x.High
	case "trailing_below":
		return q.Last, x.Peak > 0 && validPrice(q.Last) && q.Last <= x.Peak*(1-x.Low/100)
	case "break_even_bid":
		return q.Bid, q.BidSize > 0 && validPrice(q.Bid) && (q.Ask <= 0 || q.Ask >= q.Bid) && q.Bid >= x.Low
	case "stop_below":
		return q.Last, validPrice(q.Last) && q.Last <= x.Low
	case "stop_above":
		return q.Last, validPrice(q.Last) && q.Last >= x.Low
	}
	return 0, false
}
func (a *AlertStore) check(s Snapshot, now time.Time, c Config) error {
	if a == nil || a.demo || s.Demo {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := append([]PriceAlert(nil), a.rules...)
	changed := false
	for i, x := range a.rules {
		if !x.Triggered.IsZero() {
			continue
		}
		a.rules[i].LastCheck = now
		a.rules[i].Monitor = "No fresh usable quote"
		if !session(now, c) {
			a.rules[i].Monitor = "Market closed"
			continue
		}
		for _, q := range s.Quotes {
			if norm(q.Symbol) == x.Symbol && quoteUsableForRule(x, q, now, c) {
				a.rules[i].Monitor = "Watching fresh quote"
				if x.Kind == "trailing_below" && q.AsOf.After(x.Created) && q.AsOf.After(x.PeakAt) && validPrice(q.Last) {
					x.Peak = math.Max(x.Peak, q.Last)
					x.PeakAt = q.AsOf
					a.rules[i].Peak = x.Peak
					a.rules[i].PeakAt = x.PeakAt
					changed = true
				}
			}
			if x.Kind == "trailing_below" && (!q.AsOf.After(x.Created) || q.AsOf.Before(x.PeakAt)) {
				continue
			}
			if p, hit := alertPrice(x, q, now, c); hit {
				a.rules[i].Triggered = now
				a.rules[i].Price = p
				a.rules[i].QuoteAt = q.AsOf
				a.rules[i].Monitor = "Triggered"
				a.rules[i].Source = q.Source
				changed = true
				break
			}
		}
	}
	if changed {
		if e := a.persist(); e != nil {
			a.rules = old
			return e
		}
	}
	return nil
}
func (a *AlertStore) deliver(ctx context.Context) error {
	if a == nil || a.demo || os.Getenv("TELEGRAM_BOT_TOKEN") == "" || os.Getenv("TELEGRAM_CHAT_ID") == "" {
		return nil
	}
	for _, x := range a.list() {
		if x.Triggered.IsZero() || x.Delivered {
			continue
		}
		if e := telegram(ctx, fmt.Sprintf("Price alert only: %s %s at %.0f IRR, observed %s Tehran (%s). Single-feed observation; verify before trading. No order placed.", x.Symbol, x.Kind, x.Price, quoteTime(x.QuoteAt), x.Source)); e != nil {
			return e
		}
		a.mu.Lock()
		for i, r := range a.rules {
			if r.ID == x.ID {
				a.rules[i].Delivered = true
				if e := a.persist(); e != nil {
					a.rules[i].Delivered = false
					a.mu.Unlock()
					return e
				}
				break
			}
		}
		a.mu.Unlock()
	}
	return nil
}
func alertLink(symbol, kind string, lo, hi float64) string {
	return "/alerts?" + url.Values{"symbol": {symbol}, "kind": {kind}, "low": {strconv.FormatFloat(lo, 'f', 0, 64)}, "high": {strconv.FormatFloat(hi, 'f', 0, 64)}}.Encode()
}

type alertsView struct {
	Rules                                 []PriceAlert
	Token, Symbol, Kind, Low, High, Error string
	Demo, Telegram                        bool
}

func (a *AlertStore) handler(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "Local access only", 403)
		return
	}
	v := alertsView{Token: a.token, Demo: a.demo, Telegram: os.Getenv("TELEGRAM_BOT_TOKEN") != "" && os.Getenv("TELEGRAM_CHAT_ID") != ""}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if e := r.ParseForm(); e != nil {
			http.Error(w, "invalid form", 400)
			return
		}
		if r.Form.Get("token") != a.token {
			http.Error(w, "invalid form token", 403)
			return
		}
		var e error
		if r.Form.Get("action") == "delete" {
			e = a.remove(r.Form.Get("id"))
		} else {
			lo, _ := strconv.ParseFloat(r.Form.Get("low"), 64)
			hi, _ := strconv.ParseFloat(r.Form.Get("high"), 64)
			e = a.add(PriceAlert{Symbol: r.Form.Get("symbol"), Kind: r.Form.Get("kind"), Low: lo, High: hi})
		}
		if e == nil {
			http.Redirect(w, r, "/alerts", 303)
			return
		}
		v.Error = e.Error()
	} else if r.Method != http.MethodGet {
		http.Error(w, "GET or POST", 405)
		return
	}
	q := r.URL.Query()
	v.Symbol = norm(q.Get("symbol"))
	v.Kind = q.Get("kind")
	v.Low = q.Get("low")
	v.High = q.Get("high")
	if strings.TrimSpace(v.Kind) == "" {
		v.Kind = "buy_zone"
	}
	v.Rules = a.list()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if e := page.ExecuteTemplate(w, "alerts.html", v); e != nil {
		http.Error(w, "alert page failed", 500)
	}
}
func (a *AlertStore) api(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		http.Error(w, "Local access only", 403)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", 405)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(a.list())
}
