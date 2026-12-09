package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
)

func defaults() Config {
	return Config{PollSeconds: 60, MaxAgeSeconds: 180, FeeRate: .003, QuantSharpeWeight: .25, PortfolioToman: 100000000, RiskFraction: .005, Plans: []Plan{{"ضخود1320", 790, 800, 110, 120, 780, 880, 920}, {"طهرم9033", 104000, 106000, 7500, 8000, 108000, 98000, 94000}, {"فولاد", 5900, 5950, 5900, 5950, 5780, 6300, 6500}, {"ضهرم1039", 103000, 104000, 27000, 28000, 100000, 120000, 125000}, {"ضملی1004", 25500, 26500, 3000, 3300, 25000, 29000, 30000}}}
}
func demo(now time.Time) Snapshot {
	q := []Quote{}
	for _, x := range []struct {
		s                         string
		last, low, high, prev, bp float64
	}{{"خودرو", 790, 780, 820, 810, 1.3}, {"اهرم", 105000, 102000, 108000, 106000, .65}, {"فملی", 26000, 25500, 27000, 26800, 1.4}, {"فولاد", 5950, 5900, 6080, 6020, 1.3}, {"فزر", 300000, 295000, 310000, 305000, .7}, {"وبملت", 1500, 1450, 1530, 1490, 1.2}, {"شستا", 3600, 3500, 3700, 3550, 1.1}} {
		q = append(q, Quote{Symbol: x.s, Kind: "share", Source: "synthetic", AsOf: now, Active: true, Last: x.last, Close: x.last, Prev: x.prev, Low: x.low, High: x.high, Open: x.prev, Bid: x.last - 1, Ask: x.last, BidSize: 100000, AskSize: 100000, Volume: 10000000, Turnover: 1e10, BuyerPower: x.bp})
	}
	for i, x := range []struct {
		s, u, k          string
		strike, bid, ask float64
		days             int
	}{{"ضخود1320", "خودرو", "call", 700, 118, 120, 29}, {"طهرم9033", "اهرم", "put", 110000, 7900, 7982, 15}, {"ضملی1004", "فملی", "call", 24000, 3200, 3300, 29}, {"ضهرم1039", "اهرم", "call", 80000, 27000, 28000, 50}, {"طخود1322", "خودرو", "put", 800, 38, 39, 29}, {"طملی1006", "فملی", "put", 28000, 2400, 2440, 29}} {
		q = append(q, Quote{Symbol: x.s, Underlying: x.u, Kind: x.k, Source: "synthetic", AsOf: now, Active: true, Expiry: now.AddDate(0, 0, x.days), Strike: x.strike, Multiplier: 1000, Bid: x.bid, Ask: x.ask, Last: x.ask, BidSize: 10000, AskSize: 10000, Volume: 100000, OI: 500000, Turnover: float64(6-i) * 1e10})
	}
	return Snapshot{AsOf: now, Quotes: q, Demo: true, Notes: []string{"SYNTHETIC DEMO — not market prices or trading signals."}}
}
func load(path string) (Config, error) {
	c := defaults()
	c.Plans = nil           // historical manual plans only used in demo unless explicitly configured
	c.RequireLineage = true // explicit lineage declarations required in real configuration
	b, e := os.ReadFile(path)
	if e != nil {
		if os.IsNotExist(e) {
			return c, nil
		}
		return c, e
	}
	e = json.Unmarshal(b, &c)
	if c.PollSeconds < 30 || c.MaxAgeSeconds < 10 || c.FeeRate < 0 || c.FeeRate >= .1 || c.PortfolioToman <= 0 || c.RiskFraction <= 0 || c.RiskFraction > .01 {
		return c, fmt.Errorf("invalid config: poll >=30s, risk <=1%%, positive portfolio and valid fee")
	}
	if e == nil {
		c.RequireLineage = true
		e = validateCalendar(c)
		if e == nil { e = validateQuantConfig(c) }
		if c.HistoryBatch < 0 || c.HistoryBatch > 16 || c.HistoryBatch > 0 && c.HistoryCacheDir == "" {
			e = fmt.Errorf("HistoryBatch 0–16 requires HistoryCacheDir when enabled")
		}
	}
	return c, e
}
func printReport(r Report) {
	fmt.Printf("\n%s Tehran | IRR (10 IRR = 1 toman)\n", r.At.Format("2006-01-02 15:04:05"))
	if r.Demo {
		fmt.Println("DEMO — NOT LIVE")
	}
	fmt.Println("TICKER\tSPOT\tBID/ASK\tENTRY\tGAP\tSTOP\tSPOT TARGETS\tRETURN\tR/R\tSCORE\tSTATUS")
	for _, x := range r.Rows {
		color := "\033[33m"
		if x.Status == "AVOID" {
			color = "\033[31m"
		}
		if x.Status == "DEMO" {
			color = "\033[36m"
		}
		gap := "\033[32m"
		switch moveClass(x.Gap) {
		case "warn":
			gap = "\033[33m"
		case "bad":
			gap = "\033[31m"
		case "near":
			gap = "\033[33m"
		case "neutral":
			gap = "\033[90m"
		}
		fmt.Printf("%s\t%.0f\t%.0f/%.0f\t%.0f–%.0f\t%s%+.1f%%\033[0m\t%.0f\t%.0f/%.0f\t%+.0f/%+.0f%%\t%.2f\t%d/100\t%s%s\033[0m\n", x.Symbol, x.Spot, x.Bid, x.Ask, x.EntryLow, x.EntryMax, gap, x.Gap, x.Stop, x.Target1, x.Target2, x.Return1, x.Return2, x.RR, x.Score, color, x.Status)
	}
	for _, n := range r.Notes {
		fmt.Println(n)
	}
	if len(r.Rows) == 0 {
		fmt.Println("No qualified watchlist; no entry.")
	}
}

type App struct {
	engineContext context.Context
	history    *HistoryCache
	configPath string
	alerts     *AlertStore
	ledger     *Ledger

	mu sync.RWMutex
	r  Report
	marketSnapshot Snapshot
	marketReceived time.Time
}

func (a *App) report() Report { a.mu.RLock(); defer a.mu.RUnlock(); return a.r }
func telegram(ctx context.Context, message string) error {
	token, id := os.Getenv("TELEGRAM_BOT_TOKEN"), os.Getenv("TELEGRAM_CHAT_ID")
	if token == "" || id == "" {
		return nil
	}
	f := url.Values{"chat_id": {id}, "text": {message}}
	req, e := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+token+"/sendMessage", strings.NewReader(f.Encode()))
	if e != nil {
		return fmt.Errorf("telegram request failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("telegram network failure")
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode != 200 {
		return fmt.Errorf("telegram HTTP %d", res.StatusCode)
	}
	return nil
}
func main() {
	mode := flag.String("mode", "once", "once | watch | serve | probe | compact | verify-release")
	retention := flag.Int("retain-days", 365, "compact mode: keep this many days; stop every other process first")
	demoMode := flag.Bool("demo", false, "synthetic offline example")
	cfg := flag.String("config", "config.json", "config file")
	db := flag.String("db", defaultDB, "history database ("+storageName+")")
	addr := flag.String("listen", "127.0.0.1:8080", "web listen address")
	manifest := flag.String("manifest", "", "verify-release: signed JSON manifest")
	signature := flag.String("signature", "", "verify-release: base64 signature file")
	pubkey := flag.String("pubkey", "", "verify-release: trusted base64 Ed25519 public key file")
	artifact := flag.String("artifact", "", "verify-release: artifact file")
	flag.Parse()
	if *mode == "verify-release" {
		if e := verifyRelease(*manifest, *signature, *pubkey, *artifact); e != nil {
			log.Fatal(e)
		}
		fmt.Println("Signed manifest and artifact digest verified. No files installed.")
		return
	}
	if *mode == "compact" {
		if *demoMode {
			log.Fatal("compact acts on the full archive; omit demo flag")
		}
		msg, e := maintainArchive(*db, *retention, time.Now())
		if e != nil {
			log.Fatal(e)
		}
		fmt.Println(msg)
		return
	}
	c, e := load(*cfg)
	if e != nil {
		log.Fatal(e)
	}
	if *demoMode && len(c.Plans) == 0 {
		c.Plans = defaults().Plans
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if *mode == "probe" {
		if e := probe(ctx); e != nil {
			log.Fatal(e)
		}
		return
	}
	if *mode != "once" && *mode != "watch" && *mode != "serve" {
		log.Fatal("invalid mode")
	}
	store, e := openStore(*db)
	if e != nil {
		log.Fatal(e)
	}
	defer store.close()
	alertPath := *db + ".alerts.json"
	if *demoMode {
		alertPath += ".demo"
	}
	alerts, e := openAlerts(alertPath, *demoMode)
	if e != nil {
		log.Fatal(e)
	}
	ledgerPath := *db + ".intelligence.json"
	if *demoMode {
		ledgerPath += ".demo"
	}
	ledger, e := openLedger(ledgerPath, *demoMode)
	if e != nil {
		log.Fatal(e)
	}
	a := &App{alerts: alerts, configPath: *cfg, ledger: ledger, engineContext:ctx}
	if !*demoMode && c.HistoryCacheDir == "" { c.HistoryCacheDir = *db + ".histories" }
	if !*demoMode && c.HistoryCacheDir != "" {
		a.history = &HistoryCache{Dir: c.HistoryCacheDir}
	}
	notified := map[string]bool{}
	demoSaved := false
	scan := func() {
		now := time.Now()
		var s Snapshot
		var secondary []Quote
		if *demoMode { // fixed synthetic session date to make output deterministic
			now = time.Date(2026, 12, 2, 9, 30, 0, 0, tehran)
			s = demo(now)
		} else {
			s, secondary = collectMarket(ctx,c,now,live)
			now = time.Now()
		}
		received:=time.Now()
		var prev []Quote
		if len(s.Quotes) > 0 {
			prev = store.previous(s.Demo)
		}
		r := build(s, secondary, prev, c, now)
 if !s.Demo&&!session(now,c){r.Rows=nil;r.Liquid=nil}
		if len(s.Quotes) > 0 && (s.Demo && !demoSaved || !s.Demo && session(now,c)) {
			if e := store.save(s, r); e != nil {
				r.Notes = append(r.Notes, "History write failed: "+e.Error())
			} else if s.Demo {
				demoSaved = true
			}
		}
		a.mu.Lock()
		a.r = r
		if len(s.Quotes)>0 { a.marketSnapshot=s; a.marketReceived=received }
		a.mu.Unlock()
		printReport(r)
		if *demoMode {
			if e := ledger.captureBrowse(researchDemoBoard(), c, time.Now()); e != nil {
				log.Print("catalog: ", e)
			}
		} else if !session(now,c) {
 if e:=ledger.captureBrowse(s,c,now);e!=nil{log.Print("closed market catalog: ",e)}
 } else if e := ledger.observe(s, secondary, r, c, now); e != nil {
			log.Print("ledger: ", e)
		}
		if !*demoMode {
			if e := ledger.reminders(now); e != nil {
				log.Print("reminders: ", e)
			} else if e := ledger.deliverReminders(ctx); e != nil {
				log.Print("reminders: ", e)
			}
			if session(now,c){
			if e := ledger.recordIV(s, secondary, c, now); e != nil {
				log.Print("iv archive: ", e)
			}
			if e := ledger.paperObserve(s, secondary, c, now); e != nil {
				log.Print("paper: ", e)
			}
			}
		}
		alertSnapshot := alerts.withFallback(ctx, s, time.Now(), c)
		if e := alerts.check(alertSnapshot, time.Now(), c); e != nil {
			log.Print("alert save: ", e)
		}
		if !r.Demo && session(now, c) {
			if e := alerts.deliver(ctx); e != nil {
				log.Print(e)
			}
		}
		if !r.Demo && session(now, c) {
			for _, x := range r.Rows {
				if x.Verified && x.Reason == "price checks pass; manual news, fees, trading permission and execution review required" {
					key := now.In(tehran).Format("2006-01-02") + x.Symbol
					if !notified[key] {
						if e := telegram(ctx, fmt.Sprintf("WATCH ONLY %s: spot %.0f ask %.0f; manual review required", x.Symbol, x.Spot, x.Ask)); e != nil {
							log.Print(e)
						} else {
							notified[key] = true
						}
					}
				}
			}
		}
	}
	if *mode == "once" { scan();return }
	if *mode == "serve" {
		mux := dashboardRoutes(a, store, *demoMode, c)
		srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			log.Printf("dashboard http://%s", *addr)
			if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
				log.Print(e)
				cancel()
			}
		}()
		defer srv.Close()
	}
	scan()
	if a.history != nil {
 backfill:=c;if backfill.HistoryBatch==0{backfill.HistoryBatch=8};go collectHistory(ctx,ledger,backfill,a.history)
 }
	ticker := time.NewTicker(time.Duration(c.PollSeconds) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			scan()
		}
	}
}
