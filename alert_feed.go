package main

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Direct instrument fallback for price monitoring when the bulk board is missing or undated.
// No fallback quote is sent to the trading engine. Unknown status/expiry/book times fail closed.
func directAlertQuote(ctx context.Context, b *marketBrowser, q Quote, now time.Time, c Config, needBook bool) (Quote, error) {
	if !validCode(q.ID) {
		id, e := b.resolve(ctx, norm(q.Symbol))
		if e != nil {
			return Quote{}, e
		}
		q.ID = id
	}
	raw, e := b.fetch(ctx, base+"ClosingPrice/GetClosingPriceInfo/"+q.ID)
	if e != nil {
		return Quote{}, e
	}
	m, ok := objField(raw, "closingPriceInfo")
	if !ok {
		return Quote{}, fmt.Errorf("missing closingPriceInfo")
	}
	if id := str(m, "insCode"); id != "" && id != q.ID {
		return Quote{}, fmt.Errorf("instrument ID mismatch")
	}
	// Explicit last-trade time when available; never use retrieval time as the quote timestamp.
	stamp := timestamp(m)
	if str(m, "finalLastDate") != "" && str(m, "lastHEven") != "" {
		stamp = timestamp(obj{"dEven": str(m, "finalLastDate"), "hEven": str(m, "lastHEven")})
	}
	state, ok := field(m, "instrumentState").(map[string]any)
	if !ok || str(state, "cEtaval") != "A" || str(state, "dEven") != now.In(tehran).Format("20060102") {
		return Quote{}, fmt.Errorf("active session status unavailable")
	}
	q.Source = "TSETMC direct instrument"
	q.Active = true
	q.AsOf = stamp
	q.Last = num(m, "pDrCotVal")
	q.Close = num(m, "pClosing")
	q.Volume = num(m, "qTotTran5J")
	q.Bid, q.Ask, q.BidSize, q.AskSize = 0, 0, 0, 0
	if !fresh(q, now, c) || !validPrice(q.Last) || q.Volume <= 0 {
		return Quote{}, fmt.Errorf("missing or stale last trade")
	}
	if q.Kind != "share" && (!q.Expiry.After(now) || q.Expiry.IsZero()) {
		return Quote{}, fmt.Errorf("option expiry unavailable")
	}
	if needBook {
		raw, e = b.fetch(ctx, base+"BestLimits/"+q.ID)
		if e == nil {
			rs, e := rows(raw, "bestLimits")
			if e == nil {
				for _, row := range rs {
					if num(row, "number") != 1 {
						continue
					}
					bookTime := timestamp(row)
					if bookTime.IsZero() || now.Sub(bookTime) > time.Duration(c.MaxAgeSeconds)*time.Second || bookTime.Sub(now) > 5*time.Second || scanDay(bookTime) != scanDay(now) {
						break
					}
					q.Bid = num(row, "pMeDem")
					q.Ask = num(row, "pMeOf")
					q.BidSize = num(row, "qTitMeDem")
					q.AskSize = num(row, "qTitMeOf")
					break
				}
			}
		}
	}
	return q, nil
}
func quoteUsableForRule(x PriceAlert, q Quote, now time.Time, c Config) bool {
	if !q.Active || !fresh(q, now, c) || q.Volume <= 0 || q.Source == "" || !validPrice(q.Last) || q.Kind != "share" && !q.Expiry.After(now) {
		return false
	}
	switch x.Kind {
	case "buy_zone":
		return validPrice(q.Ask) && q.AskSize > 0
	case "sell_zone", "break_even_bid":
		return validPrice(q.Bid) && q.BidSize > 0
	}
	return true
}
func (a *AlertStore) withFallback(ctx context.Context, s Snapshot, now time.Time, c Config) Snapshot {
	if a == nil || a.demo || s.Demo || !session(now, c) || c.PrimaryURL != "" {
		return s
	}
	by := map[string]Quote{}
	for _, q := range s.Quotes {
		by[norm(q.Symbol)] = q
	}
	needed := map[string]bool{}
	for _, x := range a.list() {
		if !x.Triggered.IsZero() {
			continue
		}
		q := by[x.Symbol]
		if quoteUsableForRule(x, q, now, c) {
			continue
		}
		need := x.Kind == "buy_zone" || x.Kind == "sell_zone" || x.Kind == "break_even_bid"
		needed[x.Symbol] = needed[x.Symbol] || need
	}
	keys := []string{}
	for k := range needed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return s
	}
	// Round-robin cap on extra requests. Persist alert states, not temporary network failures.
	start := a.cursor % len(keys)
	limit := len(keys)
	if limit > 8 {
		limit = 8
	}
	a.cursor = (start + limit) % len(keys)
	b := a.browser
	if b == nil {
		b = &marketBrowser{fetch: get}
		a.browser = b
	}
	jobs := make(chan string, limit)
	for i := 0; i < limit; i++ {
		jobs <- keys[(start+i)%len(keys)]
	}
	close(jobs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	extra := []Quote{}
	for w := 0; w < 4 && w < limit; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range jobs {
				q := by[k]
				if q.Symbol == "" {
					if optionTicker(k) {
						continue
					}
					q = Quote{Symbol: k, Kind: "share"}
				}
				if q.Kind != "share" && q.Expiry.IsZero() {
					continue
				}
				result, e := directAlertQuote(ctx, b, q, time.Now(), c, needed[k])
				if e == nil {
					mu.Lock()
					extra = append(extra, result)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	s.Quotes = append(append([]Quote(nil), s.Quotes...), extra...)
	return s
}
