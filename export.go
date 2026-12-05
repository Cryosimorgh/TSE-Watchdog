package main

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func fcsv(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

// Prevent spreadsheet formula execution from untrusted provider ticker/source strings.
func safeCSV(s string) string {
	t := strings.TrimLeft(s, " \t\r\n")
	if t != "" && strings.ContainsAny(t[:1], "=+-@") || strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") {
		return "'" + s
	}
	return s
}
func csvWriter(w http.ResponseWriter, name string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\xef\xbb\xbf"))
	return csv.NewWriter(w)
}
func outcomeCells(o Outcome) []string {
	if !o.Ready {
		return []string{"", "", "", "", "", "", "", strconv.Itoa(o.Samples)}
	}
	return []string{fcsv(o.Low), fcsv(o.Median), fcsv(o.High), fcsv(o.Min), fcsv(o.Positive), fcsv(o.WilsonLow), fcsv(o.WilsonHigh), strconv.Itoa(o.Samples)}
}
func writeResearchCSV(w http.ResponseWriter, v latestView) {
	name := "watchdog-ranked.csv"
	if v.Symbol != "" {
		name = "watchdog-daily.csv"
	}
	cw := csvWriter(w, name)
	defer cw.Flush()
	demo := strconv.FormatBool(v.Demo)
	if v.Symbol != "" {
		cw.Write([]string{"demo", "symbol", "date", "open_irr", "high_irr", "low_irr", "close_irr", "last_irr", "volume", "no_trades", "ema20", "ema50", "rsi14", "atr14", "macd", "macd_signal", "regime"})
		bars := v.ExportBars
		if bars == nil {
			bars = v.Bars
		}
		points := map[string]TechPoint{}
		for _, p := range v.Tech.Points {
			points[p.Date] = p
		}
		for _, b := range bars {
			row := []string{demo, safeCSV(v.Symbol), b.Date, fcsv(b.Open), fcsv(b.High), fcsv(b.Low), fcsv(b.Close), fcsv(b.Last), fcsv(b.Volume), strconv.FormatBool(b.NoTrades)}
			metrics := make([]string, 7)
			if p, ok := points[b.Date]; ok {
				metrics[0], metrics[1], metrics[3], metrics[6] = fcsv(p.EMA20), fcsv(p.EMA50), fcsv(p.ATR), p.Regime
				if p.RSIReady {
					metrics[2] = fcsv(p.RSI)
				}
				if p.MACDReady {
					metrics[4], metrics[5] = fcsv(p.MACD), fcsv(p.Signal)
				}
			}
			cw.Write(append(row, metrics...))
		}
		return
	}
	cw.Write([]string{"demo", "rank", "symbol", "kind", "underlying", "source", "quote_date", "reference_close_irr", "ask_irr", "entry_low_irr", "entry_high_irr", "underlying_stop_irr", "underlying_target1_irr", "underlying_target2_irr", "quality", "historical_p10_net_pct", "historical_p50_net_pct", "historical_p90_net_pct", "historical_min_net_pct", "historical_positive_pct", "wilson_low_pct", "wilson_high_pct", "samples", "risk_rank_points"})
	for i, r := range v.ResearchRows {
		rank := ""
		if r.Outcome.Ready {
			rank = strconv.Itoa(i + 1)
		}
		row := []string{demo, rank, safeCSV(r.Symbol), safeCSV(r.Kind), safeCSV(r.Underlying), safeCSV(r.Source), r.Outcome.Date, fcsv(r.Outcome.Reference), fcsv(r.Ask), fcsv(r.EntryLow), fcsv(r.EntryHigh), fcsv(r.Stop), fcsv(r.Target1), fcsv(r.Target2), strconv.Itoa(r.Score)}
		row = append(row, outcomeCells(r.Outcome)...)
		rankValue := ""
		if r.Outcome.Ready {
			rankValue = fcsv(r.RiskRank)
		}
		cw.Write(append(row, rankValue))
	}
}
func reportCSV(w http.ResponseWriter, r Report) {
	cw := csvWriter(w, "watchdog-live.csv")
	defer cw.Flush()
	cw.Write([]string{"demo", "time_tehran", "symbol", "kind", "spot_irr", "bid_irr", "ask_irr", "entry_low_irr", "entry_max_irr", "spot_stop_irr", "spot_target1_irr", "spot_target2_irr", "return1_pct", "return2_pct", "RR", "quality", "status"})
	for _, x := range r.Rows {
		cw.Write([]string{strconv.FormatBool(r.Demo), r.At.In(tehran).Format(time.RFC3339), safeCSV(x.Symbol), safeCSV(x.Kind), fcsv(x.Spot), fcsv(x.Bid), fcsv(x.Ask), fcsv(x.EntryLow), fcsv(x.EntryMax), fcsv(x.Stop), fcsv(x.Target1), fcsv(x.Target2), fcsv(x.Return1), fcsv(x.Return2), fcsv(x.RR), strconv.Itoa(x.Score), safeCSV(x.Status)})
	}
}
