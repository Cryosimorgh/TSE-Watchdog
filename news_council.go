package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
)

type NewsPerspective struct {
	Role    string `json:"role"`
	Summary string `json:"summary"`
	Sources []int  `json:"sources"`
}
type NewsCouncil struct {
	Perspectives []NewsPerspective `json:"perspectives"`
	Uncertainty  string            `json:"uncertainty"`
}

// Strict output shape, citations must refer to supplied article indexes. A
// structured LLM analysis is still a hypothesis, not independently verified fact.
func validateNewsCouncil(raw string, items []NewsItem) (NewsCouncil, error) {
	var v NewsCouncil
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 30000 || d.Decode(&v) != nil || len(v.Perspectives) != 3 || len(v.Uncertainty) == 0 || len(v.Uncertainty) > 3000 {
		return NewsCouncil{}, fmt.Errorf("invalid structured council response")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return NewsCouncil{}, fmt.Errorf("unexpected additional JSON")
	}
	roles := map[string]bool{}
	for _, p := range v.Perspectives {
		if (p.Role != "bullish" && p.Role != "bearish" && p.Role != "risk") || roles[p.Role] || len(p.Summary) == 0 || len(p.Summary) > 4000 || len(p.Sources) == 0 || len(p.Sources) > 25 {
			return NewsCouncil{}, fmt.Errorf("invalid council perspective")
		}
		roles[p.Role] = true
		seen := map[int]bool{}
		for _, i := range p.Sources {
			if i < 1 || i > len(items) || seen[i] || safeLink(items[i-1].URL) == "" {
				return NewsCouncil{}, fmt.Errorf("invalid council source")
			}
			seen[i] = true
		}
	}
	return v, nil
}

type EventStudy struct {
	Title, Source, Symbol, EventDate, Start, End string
	Return, Benchmark, Excess                    float64
	Ready, HasBenchmark                          bool
}

// Begin at the first recorded open strictly after the event's Tehran date.
// The event timestamp may be operator-entered, not independently verified.
func eventStudy(e CalendarEvent, raw, benchmark []dailyBar) EventStudy {
	x := EventStudy{Title: e.Title, Source: e.Source, Symbol: e.Symbol, EventDate: quoteTime(e.At)}
	if e.Source == "" || e.At.IsZero() {
		return x
	}
	b, _ := tradedBars(raw)
	for i := 0; i+5 < len(b); i++ {
		if b[i].Date <= scanDay(e.At) {
			continue
		}
		if !validPrice(b[i].Open) || !validPrice(b[i+5].Close) {
			return x
		}
		x.Start, x.End = b[i].Date, b[i+5].Date
		x.Return = pctChange(b[i+5].Close, b[i].Open)
		x.Ready = true
		bb, _ := tradedBars(benchmark)
		a, z := 0., 0.
		for _, p := range bb {
			if p.Date == x.Start {
				a = p.Open
			}
			if p.Date == x.End {
				z = p.Close
			}
		}
		if validPrice(a) && validPrice(z) {
			x.Benchmark = pctChange(z, a)
			x.Excess = x.Return - x.Benchmark
			x.HasBenchmark = !math.IsNaN(x.Excess)
		}
		return x
	}
	return x
}
func validateEvents(c Config) error {
	if len(c.CalendarEvents) > 1000 || len(c.CorporateActions) > 10000 || len(c.SectorMap) > 20000 {
		return fmt.Errorf("data input limit exceeded")
	}
	for _, e := range c.CalendarEvents {
		if strings.TrimSpace(e.Title) == "" || len(e.Title) > 500 || e.Source == "" || e.At.IsZero() {
			return fmt.Errorf("invalid calendar event")
		}
	}
	for _, x := range c.CorporateActions {
		if x.Symbol == "" || x.Source == "" || x.KnownAt.IsZero() || !validPrice(x.PriceFactor) || x.PriceFactor > 100 {
			return fmt.Errorf("invalid corporate action")
		}
		if _, e := time.Parse("2006-01-02", x.ExDate); e != nil {
			return e
		}
	}
	return nil
}
