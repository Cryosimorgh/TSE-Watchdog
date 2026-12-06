package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const ledgerVersion = 1
const catalogLimit = 20000
const signalLimit = 5000
const tradeLimit = 5000

type Position struct {
	ID, Symbol, Underlying, Kind, Book, Note                string
	EntryAt, ExitAt, Expiry                                 time.Time
	Qty, Multiplier, Strike, Entry, EntryFee, Exit, ExitFee float64 // fee amounts in IRR
}
type SignalRecord struct {
	ID, Symbol, Underlying, Kind, Version, Status, Source, InstrumentID, UnderlyingID string
	Created, QuoteAt, Deadline, Expiry, ObservedAt                                    time.Time
	EntryLow, EntryHigh, Stop, Target1, Target2, Ask, Spot, ObservedSpot              float64
}
type FeedHealth struct {
	Mode                                                                          string
	At                                                                            time.Time
	Total, Dated, Undated, Fresh, Active, Depth, Agreed, Shares, Options, Invalid int
	Notes                                                                         []string
}
type LedgerData struct {
	Reminders     []ExpiryReminder
	IVHistory     map[string][]IVSample
	Version       int
	Demo          bool
	Catalog       map[string]Quote
	Health        FeedHealth
	Positions     []Position
	Signals       []SignalRecord
	PaperOrders   []PaperOrder
	MockLots []MockLot
	PaperConsumed map[string]PaperDepth
}
type Ledger struct {
	mu          sync.Mutex
	path, token string
	data        LedgerData
	lastCatalog time.Time
}

func openLedger(path string, demo bool) (*Ledger, error) {
	l := &Ledger{path: path, token: randomToken(), data: LedgerData{Version: ledgerVersion, Demo: demo, Catalog: map[string]Quote{}}}
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) || path == "" {
		return l, nil
	}
	if e != nil {
		return nil, e
	}
	if len(b) > 64<<20 {
		return nil, fmt.Errorf("ledger exceeds 64 MiB")
	}
	if e = json.Unmarshal(b, &l.data); e != nil {
		return nil, e
	}
	if l.data.Version != ledgerVersion || l.data.Demo != demo {
		return nil, fmt.Errorf("ledger version or demo/live mismatch")
	}
	if l.data.Catalog == nil {
		l.data.Catalog = map[string]Quote{}
	}
	return l, nil
}
func copyLedger(d LedgerData) LedgerData {
	x := d
	x.Reminders = append([]ExpiryReminder(nil), d.Reminders...)
	x.IVHistory = make(map[string][]IVSample, len(d.IVHistory))
	for k, v := range d.IVHistory {
		x.IVHistory[k] = append([]IVSample(nil), v...)
	}
	x.Catalog = make(map[string]Quote, len(d.Catalog))
	for k, q := range d.Catalog {
		x.Catalog[k] = q
	}
	x.Positions = append([]Position(nil), d.Positions...)
	x.Signals = append([]SignalRecord(nil), d.Signals...)
	x.PaperOrders = append([]PaperOrder(nil), d.PaperOrders...)
	x.MockLots=append([]MockLot(nil),d.MockLots...)
	x.PaperConsumed = make(map[string]PaperDepth, len(d.PaperConsumed))
	for k, v := range d.PaperConsumed {
		x.PaperConsumed[k] = v
	}
	x.Health.Notes = append([]string(nil), d.Health.Notes...)
	return x
}
func (l *Ledger) snapshot() LedgerData { l.mu.Lock(); defer l.mu.Unlock(); return copyLedger(l.data) }
func atomicWrite(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".watchdog-ledger-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	return os.Rename(name, path)
}

// Save a complete candidate state before replacing the in-memory state. Previous disk
// version stays available for explicit recovery. No automatic destructive migration.
func (l *Ledger) commit(d LedgerData) error {
	if l.path != "" {
		b, e := json.Marshal(d)
		if e != nil {
			return e
		}
		if len(b) > 64<<20 {
			return fmt.Errorf("ledger size limit")
		}
		old, e := os.ReadFile(l.path)
		if e == nil {
			if e = atomicWrite(l.path+".bak", old); e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		if e = atomicWrite(l.path, b); e != nil {
			return e
		}
	}
	l.data = d
	return nil
}
func quoteKey(q Quote) string {
	if validCode(q.ID) {
		return "id:" + q.ID
	}
	return "symbol:" + norm(q.Symbol) + ":" + q.Kind
}
func usableQuote(q Quote) bool {
	return q.Symbol != "" && len(q.Symbol) <= 128 && validPrice(q.Last) && (q.Kind == "share" || q.Kind == "call" || q.Kind == "put")
}
func boardHealth(s Snapshot, secondary []Quote, c Config, now time.Time) FeedHealth {
	h := FeedHealth{At: now, Total: len(s.Quotes), Notes: append([]string(nil), s.Notes...)}
	for _, q := range s.Quotes {
		if !usableQuote(q) {
			h.Invalid++
			continue
		}
		if q.Kind == "share" {
			h.Shares++
		} else {
			h.Options++
		}
		if q.AsOf.IsZero() {
			h.Undated++
		} else {
			h.Dated++
		}
		if q.Active {
			h.Active++
		}
		if fresh(q, now, c) {
			h.Fresh++
		}
		if q.BidSize > 0 && q.AskSize > 0 && spread(q) >= 0 && spread(q) <= 5 {
			h.Depth++
		}
		if corroborate(q, secondary, now, c) {
			h.Agreed++
		}
	}
	return h
}
func updateCatalog(d *LedgerData, s Snapshot) {
	for _, q := range s.Quotes {
		if !usableQuote(q) {
			continue
		}
		key := quoteKey(q)
		old, ok := d.Catalog[key]
		if ok && !old.AsOf.IsZero() && (q.AsOf.IsZero() || q.AsOf.Before(old.AsOf)) {
			continue
		}
		if !ok && len(d.Catalog) >= catalogLimit {
			continue
		}
		d.Catalog[key] = q
	}
}
func (l *Ledger) captureBrowse(s Snapshot, c Config, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.Demo != l.data.Demo {
		return nil
	}
	if !l.lastCatalog.IsZero() && now.Sub(l.lastCatalog) < time.Minute {
		return nil
	}
	d := copyLedger(l.data)
	updateCatalog(&d, s)
	d.Health = boardHealth(s, nil, c, now)
	d.Health.Mode = "Browse (independent check not requested)"
	if e := l.commit(d); e != nil {
		return e
	}
	l.lastCatalog = now
	return nil
}
func uniqueQuote(qs []Quote, symbol, kind, id string) (Quote, bool) {
	var out Quote
	n := 0
	for _, q := range qs {
		if norm(q.Symbol) != norm(symbol) || kind != "" && q.Kind != kind || id != "" && q.ID != id {
			continue
		}
		out = q
		n++
	}
	return out, n == 1
}
func verifiedBook(q Quote, others []Quote, c Config, now time.Time) bool {
	return usableQuote(q) && q.Active && fresh(q, now, c) && q.Source != "" && spread(q) >= 0 && spread(q) <= 5 && q.Volume > 0 && corroborate(q, others, now, c)
}

// This is a watch-candidate ledger, not a simulated trade. A later target touch
// does not prove entry or exit, and therefore is never counted as a win.
func (l *Ledger) observe(s Snapshot, other []Quote, r Report, c Config, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.Demo || l.data.Demo || r.Demo || !session(now, c) {
		return nil
	}
	d := copyLedger(l.data)
	changed := false
	for i := range d.Signals {
		x := &d.Signals[i]
		if x.Status != "Watching" {
			continue
		}
		if !now.Before(x.Deadline) {
			x.Status = "Window ended / no fill inferred"
			x.ObservedAt = now
			changed = true
			continue
		}
		u, ok := uniqueQuote(s.Quotes, x.Underlying, "share", x.UnderlyingID)
		if !ok || !verifiedBook(u, other, c, now) || !u.AsOf.After(x.QuoteAt) {
			continue
		}
		status := ""
		if x.Kind == "put" {
			if u.Last >= x.Stop {
				status = "Stop observed"
			} else if u.Last <= x.Target2 {
				status = "Target 2 observed"
			}
		} else {
			if u.Last <= x.Stop {
				status = "Stop observed"
			} else if u.Last >= x.Target2 {
				status = "Target 2 observed"
			}
		}
		if status != "" {
			x.Status = status
			x.ObservedAt = u.AsOf
			x.ObservedSpot = u.Last
			changed = true
		}
	}
	seen := map[string]bool{}
	for _, x := range d.Signals {
		seen[x.ID] = true
	}
	for _, x := range r.Rows {
		if !x.Verified || x.Status != "WAIT" || x.Reason != "price checks pass; manual news, fees, trading permission and execution review required" || x.RR < 2 || len(d.Signals) >= signalLimit {
			continue
		}
		q, ok := uniqueQuote(s.Quotes, x.Symbol, x.Kind, "")
		u, uok := uniqueQuote(s.Quotes, x.Underlying, "share", "")
		if !ok || !uok || !verifiedBook(q, other, c, now) || !verifiedBook(u, other, c, now) || (q.Kind != "share" && (q.Expiry.IsZero() || !q.Expiry.After(now) || !validPrice(q.Strike) || !validPrice(q.Multiplier))) || math.Abs(q.AsOf.Sub(u.AsOf).Seconds()) > 60 {
			continue
		}
		key := scanDay(now) + ":" + quoteKey(q)
		if seen[key] {
			continue
		}
		deadline := now.AddDate(0, 0, 7)
		if q.Kind != "share" && !q.Expiry.IsZero() && q.Expiry.Before(deadline) {
			deadline = q.Expiry
		}
		d.Signals = append(d.Signals, SignalRecord{ID: key, Symbol: x.Symbol, Underlying: x.Underlying, Kind: x.Kind, Version: intelligenceVersion, Status: "Watching", Source: q.Source, InstrumentID: q.ID, UnderlyingID: u.ID, Created: now, QuoteAt: q.AsOf, Deadline: deadline, Expiry: q.Expiry, EntryLow: x.EntryLow, EntryHigh: x.EntryMax, Stop: x.Stop, Target1: x.Target1, Target2: x.Target2, Ask: q.Ask, Spot: u.Last})
		seen[key] = true
		changed = true
	}
	if l.lastCatalog.IsZero() || now.Sub(l.lastCatalog) >= time.Minute {
		updateCatalog(&d, s)
		d.Health = boardHealth(s, other, c, now)
		d.Health.Mode = "Live scan"
		changed = true
	}
	if !changed {
		return nil
	}
	if e := l.commit(d); e != nil {
		return e
	}
	l.lastCatalog = now
	return nil
}
func finiteNonneg(x float64) bool { return x >= 0 && !math.IsNaN(x) && !math.IsInf(x, 0) }
func validPosition(p Position, now time.Time) bool {
	if p.Symbol == "" || len(p.Symbol) > 128 || len(p.Underlying) > 128 || len(p.Note) > 2000 || p.Book != "actual" && p.Book != "paper" || !validPrice(p.Qty) || p.Qty != math.Trunc(p.Qty) || p.Qty > 1e12 || !validPrice(p.Entry) || p.Entry > 1e12 || !finiteNonneg(p.EntryFee) || p.EntryFee > 1e18 || p.EntryAt.IsZero() || p.EntryAt.After(now) {
		return false
	}
	if p.Kind == "share" {
		return p.Multiplier == 1 && p.Strike == 0 && p.Expiry.IsZero()
	}
	return (p.Kind == "call" || p.Kind == "put") && p.Underlying != "" && validPrice(p.Strike) && validPrice(p.Multiplier) && p.Multiplier == math.Trunc(p.Multiplier) && p.Multiplier <= 1e8 && !p.Expiry.IsZero() && p.Expiry.After(p.EntryAt) && p.Expiry.Sub(p.EntryAt) < 10*365*24*time.Hour && validPrice(p.Qty*p.Multiplier*p.Entry)
}
func (l *Ledger) addPosition(p Position, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	p.Symbol = norm(p.Symbol)
	p.Underlying = norm(p.Underlying)
	if p.Kind == "share" {
		p.Underlying = p.Symbol
		p.Multiplier = 1
	}
	if l.data.Demo && p.Book != "paper" {
		return fmt.Errorf("demo accepts paper entries only")
	}
	if !validPosition(p, now) {
		return fmt.Errorf("invalid position: check dates, quantity, terms and cash fees")
	}
	if len(l.data.Positions) >= tradeLimit {
		return fmt.Errorf("journal limit reached")
	}
	p.ID = randomToken()
	p.Exit, p.ExitFee, p.ExitAt = 0, 0, time.Time{}
	d := copyLedger(l.data)
	d.Positions = append(d.Positions, p)
	return l.commit(d)
}
func (l *Ledger) closePosition(id string, price, fee float64, at, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !finiteNonneg(price) || price > 1e12 || !finiteNonneg(fee) || fee > 1e18 || at.IsZero() || at.After(now) {
		return fmt.Errorf("invalid exit price, date or fee")
	}
	d := copyLedger(l.data)
	for i := range d.Positions {
		p := &d.Positions[i]
		if p.ID != id {
			continue
		}
		if !p.ExitAt.IsZero() || at.Before(p.EntryAt) {
			return fmt.Errorf("position already closed or date precedes entry")
		}
		p.Exit, p.ExitFee, p.ExitAt = price, fee, at
		return l.commit(d)
	}
	return fmt.Errorf("position not found")
}
func (p Position) cost() float64                  { return p.Entry*p.Multiplier*p.Qty + p.EntryFee }
func (p Position) pnl(price, fee float64) float64 { return price*p.Multiplier*p.Qty - fee - p.cost() }

type PositionView struct {
	OverBudget bool
	Position
	Cost, Realized, Unrealized float64
	Marked, Closed             bool
	MarkReason                 string
}
type Exposure struct {
	Book, Underlying string
	Cost, Percent    float64
}
type PortfolioView struct {
	Reminders                                            []ExpiryReminder
	Demo                                                 bool
	Token, Error                                         string
	Rows                                                 []PositionView
	Exposure                                             []Exposure
	ActualRealized, PaperRealized, ActualCost, PaperCost float64
}

func portfolioView(d LedgerData, c Config, now time.Time) PortfolioView {
	v := PortfolioView{Demo: d.Demo, Reminders: d.Reminders}
	qs := []Quote{}
	for _, q := range d.Catalog {
		qs = append(qs, q)
	}
	exp := map[string]Exposure{}
	for _, p := range d.Positions {
		x := PositionView{Position: p, Cost: p.cost(), Closed: !p.ExitAt.IsZero(), MarkReason: "No fresh matching executable bid"}
		if x.Closed {
			x.Realized = p.pnl(p.Exit, p.ExitFee)
			if p.Book == "actual" {
				v.ActualRealized += x.Realized
			} else {
				v.PaperRealized += x.Realized
			}
		} else {
			if p.Book == "actual" {
				v.ActualCost += x.Cost
			} else {
				v.PaperCost += x.Cost
			}
			x.OverBudget = p.Kind != "share" && x.Cost > c.PortfolioToman*10*c.RiskFraction
			key := p.Book + ":" + p.Underlying
			e := exp[key]
			e.Book, e.Underlying = p.Book, p.Underlying
			e.Cost += x.Cost
			exp[key] = e
			q, ok := uniqueQuote(qs, p.Symbol, p.Kind, "")
			if ok && !d.Demo && session(now, c) && fresh(q, now, c) && q.Active && validPrice(q.Bid) && q.BidSize >= p.Qty && (q.Ask <= 0 || q.Ask >= q.Bid) && (p.Kind == "share" || q.Strike == p.Strike && q.Multiplier == p.Multiplier && q.Expiry.Equal(p.Expiry) && norm(q.Underlying) == p.Underlying && q.Expiry.After(now)) {
				x.Marked = true
				x.Unrealized = p.pnl(q.Bid, q.Bid*p.Qty*p.Multiplier*c.FeeRate)
				x.MarkReason = "Single-source executable bid estimate; estimated exit fee"
			}
		}
		v.Rows = append(v.Rows, x)
	}
	for _, e := range exp {
		e.Percent = 100 * e.Cost / (c.PortfolioToman * 10)
		v.Exposure = append(v.Exposure, e)
	}
	sort.Slice(v.Exposure, func(i, j int) bool { return v.Exposure[i].Cost > v.Exposure[j].Cost })
	return v
}
func catalogQuotes(d LedgerData) []Quote {
	qs := []Quote{}
	for _, q := range d.Catalog {
		qs = append(qs, q)
	}
	sort.Slice(qs, func(i, j int) bool {
		if qs[i].Turnover != qs[j].Turnover {
			return qs[i].Turnover > qs[j].Turnover
		}
		return strings.Compare(quoteKey(qs[i]), quoteKey(qs[j])) < 0
	})
	return qs
}
