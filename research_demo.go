package main

import (
	"context"
	"fmt"
	"math"
	"time"
)

func researchDemoBoard() Snapshot {
	n := time.Now().In(tehran)
	d := demo(n)
	for i := range d.Quotes {
		q := &d.Quotes[i]
		q.ID = fmt.Sprint(i + 1)
		q.Source = "SYNTHETIC DEMO"
		if q.Kind != "share" {
			for j, u := range d.Quotes {
				if u.Symbol == q.Underlying && u.Kind == "share" {
					q.UnderlyingID = fmt.Sprint(j + 1)
					break
				}
			}
		}
	}
	return d
}
func researchDemoBars(symbol string) ([]dailyBar, error) {
	d := researchDemoBoard()
	var spot float64
	for _, q := range d.Quotes {
		if norm(q.Symbol) == norm(symbol) {
			spot = q.Last
			break
		}
	}
	if spot <= 0 {
		return nil, fmt.Errorf("ticker not in synthetic demo universe")
	}
	n := time.Now().In(tehran).AddDate(0, 0, -1)
	dates := []time.Time{}
	for len(dates) < 180 {
		if n.Weekday() != time.Thursday && n.Weekday() != time.Friday {
			dates = append(dates, n)
		}
		n = n.AddDate(0, 0, -1)
	}
	out := []dailyBar{}
	prev := spot * .8
	phase := float64(len([]rune(symbol)))
	for i := 0; i < len(dates); i++ {
		f := float64(i)
		close := math.Max(1, spot*(.85+.001*f+.12*math.Sin(f/12+phase)+.035*math.Sin(f/2.7)))
		op := prev * (1 + .005*math.Sin(f*1.8))
		high := math.Max(close, op) * 1.012
		low := math.Min(close, op) * .988
		out = append(out, dailyBar{Date: scanDay(dates[len(dates)-1-i]), Last: close, Close: close, Open: op, Low: low, High: high, Volume: 100000 * (1.5 + .6*math.Sin(f/7) + .4*math.Abs(math.Sin(f)))})
		prev = close
	}
	return out, nil
}
func demoBrowser() *marketBrowser {
	return &marketBrowser{demo: true, load: func(context.Context, Config) (Snapshot, []Quote) { return researchDemoBoard(), nil }, fetch: func(context.Context, string) (any, error) { return nil, fmt.Errorf("demo external network disabled") }}
}
