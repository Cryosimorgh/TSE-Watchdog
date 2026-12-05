package main

import (
	"fmt"
	"math"
	"time"
)

// A partial exit is stored as a closed lot. The remaining lot keeps its ID;
// entry fees are allocated pro rata so total cash cost is conserved.
func (l *Ledger) partialClose(id string, qty, price, fee float64, at, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !validPrice(qty) || qty != math.Trunc(qty) || !finiteNonneg(price) || price > 1e12 || !finiteNonneg(fee) || fee > 1e18 || at.IsZero() || at.After(now) {
		return fmt.Errorf("invalid partial exit")
	}
	d := copyLedger(l.data)
	for i := range d.Positions {
		p := &d.Positions[i]
		if p.ID != id {
			continue
		}
		if !p.ExitAt.IsZero() || at.Before(p.EntryAt) || qty > p.Qty {
			return fmt.Errorf("invalid quantity or date")
		}
		if qty == p.Qty {
			p.Exit, p.ExitFee, p.ExitAt = price, fee, at
			return l.commit(d)
		}
		if len(d.Positions) >= tradeLimit {
			return fmt.Errorf("journal limit")
		}
		closed := *p
		closed.ID = randomToken()
		closed.Qty = qty
		closed.EntryFee = p.EntryFee * qty / p.Qty
		closed.Exit, closed.ExitFee, closed.ExitAt = price, fee, at
		p.Qty -= qty
		p.EntryFee -= closed.EntryFee
		d.Positions = append(d.Positions, closed)
		return l.commit(d)
	}
	return fmt.Errorf("position not found")
}

type PaperOrder struct {
	Side, PositionID                                   string
	Trigger                                            float64
	Proceeds                                           float64
	ID, Symbol, Kind, Underlying, InstrumentID, Status string
	Created, Deadline, Expiry, LastFill                time.Time
	Qty, Filled, Limit, Multiplier, Strike, Cost       float64
}

func (l *Ledger) addPaper(o PaperOrder, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	o.Symbol = norm(o.Symbol)
	o.Underlying = norm(o.Underlying)
	if o.Kind == "share" {
		o.Multiplier = 1
		o.Underlying = o.Symbol
	}
	if l.data.Demo {
		return fmt.Errorf("automated paper execution disabled in demo")
	}
	if !validCode(o.InstrumentID) || o.Symbol == "" || !validPrice(o.Qty) || o.Qty != math.Trunc(o.Qty) || o.Qty > 1e9 || !validPrice(o.Limit) || o.Limit > 1e12 || !o.Deadline.After(now) || o.Deadline.Sub(now) > 30*24*time.Hour || !validPosition(Position{Symbol: o.Symbol, Kind: o.Kind, Underlying: o.Underlying, Book: "paper", EntryAt: now, Entry: o.Limit, Qty: o.Qty, Multiplier: o.Multiplier, Strike: o.Strike, Expiry: o.Expiry}, now) {
		return fmt.Errorf("invalid paper order identity, terms or deadline")
	}
	if o.Side != "" && o.Side != "buy" {
		return fmt.Errorf("invalid buy order side")
	}
	if len(l.data.PaperOrders) >= 1000 {
		return fmt.Errorf("paper order limit")
	}
	d := copyLedger(l.data)
	o.ID = randomToken()
	o.Created = now
	o.Status = "Pending"
	if o.Side == "" {
		o.Side = "buy"
	}
	o.Filled = 0
	o.Cost = 0
	d.PaperOrders = append(d.PaperOrders, o)
	return l.commit(d)
}
func (l *Ledger) cancelPaper(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := copyLedger(l.data)
	for i := range d.PaperOrders {
		o := &d.PaperOrders[i]
		if o.ID == id && (o.Status == "Pending" || o.Status == "Partial") {
			o.Status = "Canceled"
			return l.commit(d)
		}
	}
	return fmt.Errorf("open paper order not found")
}

// Only a future, independently corroborated executable ask observation can
// produce an explicitly hypothetical fill. Reserve displayed liquidity across
// orders in this scan; never use a single quote twice after restart.
func (l *Ledger) paperObserve(s Snapshot, other []Quote, c Config, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.Demo || l.data.Demo {
		return nil
	}
	d := copyLedger(l.data)
	changed := false
	if d.PaperConsumed == nil {
		d.PaperConsumed = map[string]PaperDepth{}
	}
	for i := range d.PaperOrders {
		o := &d.PaperOrders[i]
		if o.Status != "Pending" && o.Status != "Partial" {
			continue
		}
		if !now.Before(o.Deadline) || o.Kind != "share" && !now.Before(o.Expiry) {
			o.Status = "Expired / remainder canceled"
			changed = true
			continue
		}
		if !session(now, c) || len(d.Positions) >= tradeLimit {
			continue
		}
		q, ok := uniqueQuote(s.Quotes, o.Symbol, o.Kind, o.InstrumentID)
		if !ok || q.ID != o.InstrumentID || !verifiedBook(q, other, c, now) || !q.AsOf.After(o.Created) || !q.AsOf.After(o.LastFill) || (o.Side != "sell" && q.Ask > o.Limit) || q.Multiplier != o.Multiplier && o.Kind != "share" || q.Kind != "share" && (q.Strike != o.Strike || !q.Expiry.Equal(o.Expiry) || norm(q.Underlying) != o.Underlying) {
			continue
		}
		if o.Side == "sell" {
			if paperSell(&d, o, q, other, c, now) {
				changed = true
			}
			continue
		}
		key := quoteKey(q)
		used := d.PaperConsumed[key]
		if q.AsOf.Before(used.At) {
			continue
		}
		if q.AsOf.After(used.At) {
			used = PaperDepth{At: q.AsOf}
		}
		available := math.Floor(math.Max(0, q.AskSize-used.Units))
		price := q.Ask
		matched := false
		for _, x := range other {
			if x.ID == q.ID && corroborate(q, []Quote{x}, now, c) {
				matched = true
				available = math.Min(available, math.Floor(math.Max(0, x.AskSize-used.Units)))
				price = math.Max(price, x.Ask)
			}
		}
		if !matched || price > o.Limit {
			continue
		}
		qty := math.Min(o.Qty-o.Filled, available)
		// Conservative cash-risk budget shared by paper positions on the same underlying.
		exposure := 0.
		for _, p := range d.Positions {
			if p.Book == "paper" && p.ExitAt.IsZero() && p.Underlying == o.Underlying {
				exposure += p.cost()
			}
		}
		budget := c.PortfolioToman*10*c.RiskFraction - math.Max(exposure, o.Cost)
		qty = math.Min(qty, math.Floor(budget/(o.Multiplier*price*(1+c.FeeRate))))
		if qty < 1 {
			continue
		}
		fee := qty * o.Multiplier * price * c.FeeRate
		cost := qty*o.Multiplier*price + fee

		used.Units += qty
		d.PaperConsumed[key] = used
		o.Filled += qty
		o.Cost += cost
		o.LastFill = q.AsOf
		o.Status = "Partial"
		if o.Filled >= o.Qty {
			o.Status = "Filled (hypothetical)"
		}
		d.Positions = append(d.Positions, Position{ID: randomToken(), Symbol: o.Symbol, Underlying: o.Underlying, Kind: o.Kind, Book: "paper", Note: "Simulated ask observation; not actual execution. Order " + o.ID, Qty: qty, Multiplier: o.Multiplier, Entry: price, EntryFee: fee, EntryAt: q.AsOf, Expiry: o.Expiry, Strike: o.Strike})
		changed = true
	}
	if changed {
		return l.commit(d)
	}
	return nil
}

type PaperDepth struct {
	At    time.Time
	Units float64
}

func (l *Ledger) addPaperExit(positionID, instrumentID string, qty, limit, trigger float64, deadline, now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.data.Demo {
		return fmt.Errorf("demo cannot simulate live orders")
	}
	if !validCode(instrumentID) || !validPrice(qty) || qty != math.Trunc(qty) || !validPrice(limit) || !finiteNonneg(trigger) || !deadline.After(now) || deadline.Sub(now) > 30*24*time.Hour {
		return fmt.Errorf("invalid sell order")
	}
	d := copyLedger(l.data)
	if len(d.PaperOrders) >= 1000 {
		return fmt.Errorf("paper order limit")
	}
	for _, p := range d.Positions {
		if p.ID != positionID {
			continue
		}
		if p.Book != "paper" || !p.ExitAt.IsZero() || qty > p.Qty {
			return fmt.Errorf("only open paper positions can be simulated")
		}
		q, ok := uniqueQuote(catalogQuotes(d), p.Symbol, p.Kind, instrumentID)
		if !ok || q.ID != instrumentID || p.Kind != "share" && (q.Strike != p.Strike || q.Multiplier != p.Multiplier || !q.Expiry.Equal(p.Expiry) || norm(q.Underlying) != p.Underlying) {
			return fmt.Errorf("instrument identity or terms mismatch")
		}
		reserved := 0.
		for _, o := range d.PaperOrders {
			if o.Side == "sell" && o.PositionID == positionID && (o.Status == "Pending" || o.Status == "Partial") {
				reserved += o.Qty - o.Filled
			}
		}
		if qty+reserved > p.Qty {
			return fmt.Errorf("existing paper exit reserves part of this position")
		}
		d.PaperOrders = append(d.PaperOrders, PaperOrder{ID: randomToken(), Side: "sell", PositionID: p.ID, Symbol: p.Symbol, Kind: p.Kind, Underlying: p.Underlying, InstrumentID: instrumentID, Status: "Pending", Qty: qty, Limit: limit, Trigger: trigger, Multiplier: p.Multiplier, Strike: p.Strike, Expiry: p.Expiry, Deadline: deadline, Created: now})
		return l.commit(d)
	}
	return fmt.Errorf("paper position not found")
}
func paperSell(d *LedgerData, o *PaperOrder, q Quote, other []Quote, c Config, now time.Time) bool {
	// Optional stop-limit: wait until a fresh observed last is at/below trigger;
	// then persist activation. A bid below limit cannot fill even after activation.
	changed := false
	if o.Trigger > 0 {
		matched := false
		for _, x := range other {
			if x.ID == q.ID && corroborate(q, []Quote{x}, now, c) && x.Last <= o.Trigger {
				matched = true
			}
		}
		if q.Last > o.Trigger || !matched {
			return false
		}
		o.Trigger = 0
		changed = true
	}
	var p *Position
	for i := range d.Positions {
		if d.Positions[i].ID == o.PositionID {
			p = &d.Positions[i]
			break
		}
	}
	if p == nil || p.Book != "paper" || !p.ExitAt.IsZero() {
		o.Status = "Position closed / canceled"
		return true
	}
	if q.AsOf.Before(p.EntryAt) {
		return changed
	}
	key := quoteKey(q) + ":sell"
	used := d.PaperConsumed[key]
	if q.AsOf.Before(used.At) {
		return changed
	}
	if q.AsOf.After(used.At) {
		used = PaperDepth{At: q.AsOf}
	}
	price := q.Bid
	avail := math.Floor(math.Max(0, q.BidSize-used.Units))
	matched := false
	for _, x := range other {
		if x.ID == q.ID && corroborate(q, []Quote{x}, now, c) {
			matched = true
			price = math.Min(price, x.Bid)
			avail = math.Min(avail, math.Floor(math.Max(0, x.BidSize-used.Units)))
		}
	}
	if !matched || price < o.Limit {
		return changed
	}
	qty := math.Min(p.Qty, math.Min(o.Qty-o.Filled, avail))
	if qty < 1 {
		return changed
	}
	fee := qty * p.Multiplier * price * c.FeeRate
	if qty == p.Qty {
		p.Exit, p.ExitFee, p.ExitAt = price, fee, q.AsOf
	} else {
		if len(d.Positions) >= tradeLimit {
			return changed
		}
		closed := *p
		closed.ID = randomToken()
		closed.Qty = qty
		closed.EntryFee = p.EntryFee * qty / p.Qty
		closed.Exit, closed.ExitFee, closed.ExitAt = price, fee, q.AsOf
		p.Qty -= qty
		p.EntryFee -= closed.EntryFee
		d.Positions = append(d.Positions, closed)
	}
	used.Units += qty
	d.PaperConsumed[key] = used
	o.Filled += qty
	o.Proceeds += qty*o.Multiplier*price - fee
	o.LastFill = q.AsOf
	o.Status = "Partial"
	if o.Filled >= o.Qty {
		o.Status = "Filled (hypothetical)"
	}
	return true
}
