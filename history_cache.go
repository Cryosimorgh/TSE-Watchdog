package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Durable provider-history cache. A retrieval timestamp describes fetching,
// never the exchange's quote time. These are revised raw daily observations,
// not a certified point-in-time historical feed.
type HistoryFile struct {
	Version            int
	ID, Symbol, Source string
	Fetched            time.Time
	Bars               []dailyBar
}
type HistoryCache struct {
	Dir string
	mu  sync.Mutex
}

func (h *HistoryCache) read(id string) (HistoryFile, error) {
	var v HistoryFile
	if h == nil || h.Dir == "" || !validCode(id) {
		return v, fmt.Errorf("history cache disabled or invalid ID")
	}
	p := filepath.Join(h.Dir, id+".json")
	i, e := os.Stat(p)
	if e != nil {
		return v, e
	}
	if i.Size() > 4<<20 {
		return v, fmt.Errorf("history file too large")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return v, e
	}
	if e = json.Unmarshal(b, &v); e != nil || v.Version != 1 || v.ID != id || v.Source != "TSETMC daily history" || v.Fetched.IsZero() || v.Fetched.After(time.Now().Add(time.Minute)) || len(v.Bars) > 2000 {
		return HistoryFile{}, fmt.Errorf("invalid cached history")
	}
	return v, nil
}
func (h *HistoryCache) write(id, symbol string, bars []dailyBar, now time.Time) error {
	if h == nil || h.Dir == "" || !validCode(id) {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e := os.MkdirAll(h.Dir, 0700); e != nil {
		return e
	}
	m := map[string]dailyBar{}
	if prev, e := h.read(id); e == nil && norm(prev.Symbol) == norm(symbol) {
		for _, b := range prev.Bars {
			m[b.Date] = b
		}
	}
	for _, b := range bars {
		if _, e := time.Parse("2006-01-02", b.Date); e == nil && validPrice(b.Close) {
			m[b.Date] = b
		}
	}
	out := []dailyBar{}
	for _, b := range m {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	if len(out) > 2000 {
		out = out[len(out)-2000:]
	}
	v := HistoryFile{1, id, norm(symbol), "TSETMC daily history", now, out}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return atomicWrite(filepath.Join(h.Dir, id+".json"), raw)
}

// Incremental bounded collector. Opt-in; one background worker; reuses durable
// cache and persistent cursor. No bulk crawling or retry storms.
func collectHistory(ctx context.Context, l *Ledger, c Config, cache *HistoryCache) {
	if cache == nil || c.HistoryBatch <= 0 || l == nil || l.snapshot().Demo {
		return
	}
	if e := os.MkdirAll(cache.Dir, 0700); e != nil {
		return
	}
	cursorPath := filepath.Join(cache.Dir, "cursor.json")
	cursor := 0
	if raw, e := os.ReadFile(cursorPath); e == nil {
		_ = json.Unmarshal(raw, &cursor)
	}
	if cursor < 0 {
		cursor = 0
	}
	b := &marketBrowser{fetch: get, disk: cache, legacyFallback:true}
	run := func() {
		qs := catalogQuotes(l.snapshot())
		ids := []Quote{}
		for _, q := range qs {
			if validCode(q.ID) {
				ids = append(ids, q)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].ID < ids[j].ID })
		if len(ids) == 0 {
			return
		}
		n := c.HistoryBatch
		if n > len(ids) {
			n = len(ids)
		}
		for j := 0; j < n; j++ {
			if ctx.Err() != nil {
				return
			}
			q := ids[cursor%len(ids)]
			cursor = (cursor + 1) % len(ids)
			f, e := cache.read(q.ID)
			if e != nil || time.Since(f.Fetched) > 12*time.Hour || len(f.Bars)==0 || f.Bars[len(f.Bars)-1].Date<quantDay(time.Now(),c) {
				_, _ = b.history(ctx, q.Symbol, q.ID)
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
			raw, _ := json.Marshal(cursor)
			_ = atomicWrite(cursorPath, raw)
		}
	}
	run()
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

 // A cached daily bar is a historical price, never a live quote or option contract.
func (h *HistoryCache) catalog() []Quote {
 if h==nil{return nil}
 entries,e:=os.ReadDir(h.Dir);if e!=nil{return nil}
 var out []Quote
 for _,entry:=range entries{if entry.IsDir()||filepath.Ext(entry.Name())!=".json"{continue};id:=entry.Name()[:len(entry.Name())-5];if !validCode(id){continue}
  x,e:=h.read(id);if e!=nil||optionTicker(x.Symbol){continue}
  for i:=len(x.Bars)-1;i>=0;i--{b:=x.Bars[i];if !quantBarOK(b){continue};d,e:=time.ParseInLocation("2006-01-02",b.Date,tehran);if e!=nil{continue}
   out=append(out,Quote{ID:id,Symbol:x.Symbol,Kind:"share",Source:"Cached daily OHLC (date only)",AsOf:time.Time{},Last:b.Last,Close:b.Close,Open:b.Open,Low:b.Low,High:b.High,Volume:b.Volume});_ = d;break}
 }
 return out
}
