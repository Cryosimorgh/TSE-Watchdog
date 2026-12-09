package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const base = "https://cdn.tsetmc.com/api/"

var client = &http.Client{Timeout: 12 * time.Second}
 var providerOnce sync.Once
 var providerClient *http.Client
 func providerHTTP()*http.Client {providerOnce.Do(func(){tr:=http.DefaultTransport.(*http.Transport).Clone();tr.MaxIdleConnsPerHost=12;tr.ResponseHeaderTimeout=8*time.Second;if p:=os.Getenv("WATCHDOG_TSETMC_PROXY");p!=""{if u,e:=url.Parse(p);e==nil&&u.Host!=""{tr.Proxy=http.ProxyURL(u)}};providerClient=&http.Client{Timeout:10*time.Second,Transport:tr}});return providerClient}

type obj map[string]any

func get(ctx context.Context, u string) (any, error) {
 isProvider:=strings.HasPrefix(u,base)
 if isProvider {if alt:=strings.TrimSpace(os.Getenv("WATCHDOG_TSETMC_BASE"));alt!=""{u=strings.TrimRight(alt,"/")+"/"+strings.TrimPrefix(u,base)}}
 req, e := http.NewRequestWithContext(ctx, "GET", u, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 TSE-Watchdog/0.1")
	req.Header.Set("Accept", "application/json")
	hc:=client;if isProvider{hc=providerHTTP()};res,e:=hc.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s HTTP %d", req.URL.Host, res.StatusCode)
	}
	d := json.NewDecoder(io.LimitReader(res.Body, 32<<20))
	d.UseNumber()
	var v any
	e = d.Decode(&v)
	return v, e
}
func field(m obj, keys ...string) any {
	for _, k := range keys {
		for a, v := range m {
			if strings.EqualFold(a, k) {
				return v
			}
		}
	}
	return nil
}
func str(m obj, keys ...string) string {
	v := field(m, keys...)
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}
func num(m obj, keys ...string) float64 {
	v := field(m, keys...)
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}
func rows(v any, keys ...string) ([]obj, error) {
	if m, ok := v.(map[string]any); ok {
		v = field(m, keys...)
	}
	a, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("unrecognized provider envelope")
	}
	out := []obj{}
	for _, x := range a {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}
func timestamp(m obj) time.Time {
	date := str(m, "dEven", "finalLastDate")
	h := str(m, "hEven", "lastHEven")
	if len(date) != 8 || len(h) == 0 {
		return time.Time{}
	}
	i, e := strconv.Atoi(h)
	if e != nil {
		return time.Time{}
	}
	t, e := time.ParseInLocation("20060102150405", fmt.Sprintf("%s%06d", date, i), tehran)
	if e != nil {
		return time.Time{}
	}
	return t
}
func expiry(m obj) time.Time {
	d := str(m, "endGregorianDate", "endDEven", "endDate", "maturityDate", "expiryDate")
	d = strings.ReplaceAll(strings.ReplaceAll(d, "-", ""), "/", "")
	if len(d) != 8 || d < "20000101" || d > "21000101" {
		return time.Time{}
	}
	t, err := time.ParseInLocation("20060102", d, tehran)
	if err != nil {
		return time.Time{}
	}
	return t.Add(12*time.Hour + 30*time.Minute)
}
// MarketWatch exposes compact quote fields alongside zero-valued long-form
// placeholders. Prefer a present compact field (including a genuine zero).
// Never interpret compact pc (price change) as an absolute closing price.
func compactNumber(m obj, key string, fallback ...string) float64 {
	if field(m, key) != nil {
		return num(m, key)
	}
	return num(m, fallback...)
}

func stock(m obj) Quote {
	compact := field(m, "pdv") != nil || field(m, "pcl") != nil
	q := Quote{
		Symbol: norm(str(m, "lVal18AFC", "lva", "symbol")),
		ID: str(m, "insCode"), Kind: "share", Source: "TSETMC",
		AsOf: timestamp(m),
		Last: num(m, "pl", "pDrCotVal"), Close: num(m, "pClosing", "pc"),
		Prev: num(m, "py", "priceYesterday"), Open: num(m, "pf", "priceFirst"),
		Low: num(m, "priceMin", "pmn", "pmin"), High: num(m, "priceMax", "pmx", "pmax"),
		Volume: num(m, "qTotTran5J", "tvol"), Turnover: num(m, "qTotCap", "tval"),
		Bid: num(m, "pMeDem", "pd"), Ask: num(m, "pMeOf", "po"),
		BidSize: num(m, "qTitMeDem", "qd"), AskSize: num(m, "qTitMeOf", "qo"),
	}
	if compact {
		q.Last = compactNumber(m, "pdv", "pDrCotVal", "pl")
		q.Close = compactNumber(m, "pcl", "pClosing")
		q.Low = compactNumber(m, "pmn", "priceMin", "pmin")
		q.High = compactNumber(m, "pmx", "priceMax", "pmax")
		q.Volume = compactNumber(m, "qtj", "qTotTran5J", "tvol")
		q.Turnover = compactNumber(m, "qtc", "qTotCap", "tval")
		q.Bid = compactNumber(m, "pmd", "pMeDem", "pd")
		q.Ask = compactNumber(m, "pmo", "pMeOf", "po")
		q.BidSize = compactNumber(m, "qmd", "qTitMeDem", "qd")
		q.AskSize = compactNumber(m, "qmo", "qTitMeOf", "qo")
	}
	q.Active = str(m, "cEtaval") == "A"
	// Compact and long-form order books use different level and depth names.
	// Prefer the compact envelope when present; a zero depth is meaningful.
	book := field(m, "blDs")
	if book == nil {
		book = field(m, "bestLimits")
	}
	if levels, ok := book.([]any); ok {
		for _, v := range levels {
			x, ok := v.(map[string]any)
			if !ok || compactNumber(x, "n", "number") != 1 {
				continue
			}
			q.Bid = compactNumber(x, "pmd", "pMeDem")
			q.Ask = compactNumber(x, "pmo", "pMeOf")
			q.BidSize = compactNumber(x, "qmd", "qTitMeDem")
			q.AskSize = compactNumber(x, "qmo", "qTitMeOf")
			break
		}
	}
	return q
}
func parseStocks(v any) ([]Quote, error) {
	rs, e := rows(v, "marketwatch", "marketWatch")
	if e != nil {
		return nil, e
	}
	out := []Quote{}
	var noSymbol, badID, noLast, wrongType int
	for _, m := range rs {
		q := stock(m)
		typ := strings.TrimSpace(str(m, "yVal"))
		switch {
		case q.Symbol == "":
			noSymbol++
		case !validCode(q.ID):
			badID++
		case !(typ == "300" || typ == "303" || typ == "305" || typ == "309" || typ == "307" || typ == "306") || optionTicker(q.Symbol):
			wrongType++
		case q.Last <= 0:
			noLast++
		default:
			out = append(out, q)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no recognized equity/ETF rows (%d returned; missing symbol=%d, invalid ID=%d, excluded type=%d, missing/zero last=%d); run -mode probe", len(rs), noSymbol, badID, wrongType, noLast)
	}
	return out, nil
}

// Paired option rows: aliases are explicit, unknown fields fail closed. Live payload validation required.
func parseOptions(v any) ([]Quote, error) {
	rs, e := rows(v, "instrumentOptMarketWatch", "instrumentOptionMarketWatch", "instrumentOptionMarketWatchDto", "optionMarketWatch", "records")
	if e != nil {
		return nil, e
	}
	out := []Quote{}
	for _, m := range rs {
		for _, side := range []string{"call", "put"} {
			p, suf, prefix := "1", "_C", "ض"
			if side == "put" {
				p, suf, prefix = "2", "_P", "ط"
			}
			q := Quote{Kind: side, Source: "TSETMC", Symbol: norm(str(m, "lVal18AFC"+suf, side+"Ticker", "lVal18AFC"+p)), ID: str(m, "insCode"+suf, side+"InstrumentCode", "insCode"+p), Underlying: norm(str(m, "lval30_UA", "underlyingTicker", "uaLVal18AFC", "lVal18AFCBase")), UnderlyingID: str(m, "uaInsCode", "underlyingInstrumentCode"), AsOf: timestamp(m), Expiry: expiry(m), Strike: num(m, "strikePrice", "strike"), Multiplier: num(m, "contractSize"), Last: num(m, "pDrCotVal"+suf, side+"LastPrice", "pDrCotVal"+p), Close: num(m, "pClosing"+suf, side+"ClosingPrice", "pClosing"+p), Bid: num(m, "pMeDem"+suf, side+"BidPrice", "pMeDem"+p), Ask: num(m, "pMeOf"+suf, side+"AskPrice", "pMeOf"+p), BidSize: num(m, "qTitMeDem"+suf, side+"BidVolume", "qTitMeDem"+p), AskSize: num(m, "qTitMeOf"+suf, side+"AskVolume", "qTitMeOf"+p), Volume: num(m, "qTotTran5J"+suf, side+"TradeVolume", "qTotTran5J"+p), Turnover: num(m, "qTotCap"+suf, side+"TradeValue", "qTotCap"+p), OI: num(m, "oP"+suf, side+"OpenPositions", "openPosition"+p)}
			// The official paired board commonly has no trade date/time or exchange state. Keep such quotes undated/inactive for live gates.
			q.Active = str(m, "cEtaval"+suf, "cEtaval"+p) == "A"
			if strings.HasPrefix(q.Symbol, prefix) && validCode(q.ID) && q.Underlying != "" && q.Strike > 0 && q.Multiplier > 0 && !q.Expiry.IsZero() {
				out = append(out, q)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("option board: %d provider rows, no recognized contracts; inspect raw response", len(rs))
	}
	return out, nil
}
func normalized(v any) ([]Quote, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	var x Snapshot
	if e = json.Unmarshal(b, &x); e != nil {
		return nil, e
	}
	if x.Demo {
		return nil, fmt.Errorf("demo rejected")
	}
	for _, q := range x.Quotes {
		if q.Source == "" || q.Symbol == "" || q.AsOf.IsZero() || (q.Kind != "share" && q.Kind != "put" && q.Kind != "call") {
			return nil, fmt.Errorf("invalid normalized quote")
		}
	}
	return x.Quotes, nil
}
func live(ctx context.Context, c Config) (Snapshot, []Quote) {
	s := Snapshot{AsOf: time.Now()}
	var secondary []Quote
	var mu sync.Mutex
	var wg sync.WaitGroup
	tasks := []struct {
		name, url string
		parse     func(any) ([]Quote, error)
	}{{"equities", marketURL(), parseStocks}, {"options", base + "Instrument/GetInstrumentOptionMarketWatch/0", parseOptions}}
	if c.PrimaryURL != "" {
		tasks = []struct {
			name, url string
			parse     func(any) ([]Quote, error)
		}{{"primary", c.PrimaryURL, normalized}}
	}
	if c.SecondaryURL != "" {
		tasks = append(tasks, struct {
			name, url string
			parse     func(any) ([]Quote, error)
		}{"secondary", c.SecondaryURL, normalized})
	}

	for _, task := range tasks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := get(ctx, task.url)
			var q []Quote
			if e == nil {
				q, e = task.parse(v)
			}
			mu.Lock()
			defer mu.Unlock()
			if e != nil {
				s.Notes = append(s.Notes, task.name+": "+e.Error())
				return
			}
			if task.name == "secondary" {
				secondary = q
			} else {
				s.Quotes = append(s.Quotes, q...)
				s.Notes = append(s.Notes, fmt.Sprintf("%s: %d parsed instruments", task.name, len(q)))
			}
		}()
	}
	wg.Wait()
	if c.PrimaryURL == "" {
		hasShare, hasOption := false, false
		for _, q := range s.Quotes {
			if q.Kind == "share" {
				hasShare = true
			} else {
				hasOption = true
			}
		}
		if !hasShare {
			q, e := legacyBoard(ctx)
			if e != nil {
				s.Notes = append(s.Notes, "Legacy board: "+e.Error())
			} else {
				s.Quotes = append(s.Quotes, q...)
				s.Notes = append(s.Notes, "Legacy board: timestamps unavailable; research only.")
			}
		}
		if !hasOption {
			for _, market := range []string{"1", "2"} {
				v, e := get(ctx, base+"Instrument/GetInstrumentOptionMarketWatch/"+market)
				var q []Quote
				if e == nil {
					q, e = parseOptions(v)
				}
				if e != nil {
					s.Notes = append(s.Notes, "Option board /"+market+": "+e.Error())
				} else {
					s.Quotes = append(s.Quotes, q...)
				}
			}
		}
	}
	for _, group := range []string{"equities", "options"} {
		var total, undated, stale, active, book int
		for _, q := range s.Quotes {
			if (q.Kind == "share") != (group == "equities") {
				continue
			}
			total++
			if q.AsOf.IsZero() {
				undated++
			} else if !fresh(q, s.AsOf, c) {
				stale++
			}
			if q.Active {
				active++
			}
			if q.Bid > 0 && q.Ask > q.Bid && q.BidSize > 0 && q.AskSize > 0 {
				book++
			}
		}
		s.Notes = append(s.Notes, fmt.Sprintf("%s quote health: %d total, %d undated, %d stale/future, %d explicitly active, %d two-sided books. Browse /research or /options for unverified data.", group, total, undated, stale, active, book))
	}
	if c.SecondaryURL == "" {
		s.Notes = append(s.Notes, "Independent source not configured; no verified entry.")
	}
	return s, secondary
}
func marketURL() string {
	p := url.Values{"market": {"0"}, "industrialGroup": {""}, "withBestLimits": {"true"}, "showTraded": {"false"}, "hEven": {"0"}, "RefID": {"0"}}
	for i := 0; i < 9; i++ {
		p.Set(fmt.Sprintf("paperTypes[%d]", i), strconv.Itoa(i+1))
	}
	return base + "ClosingPrice/GetMarketWatch?" + p.Encode()
}
func probe(ctx context.Context) error {
	failures := []string{}
	endpoints := []struct{ name, url string }{{"equities", marketURL()}, {"options", base + "Instrument/GetInstrumentOptionMarketWatch/0"}, {"options-tse", base + "Instrument/GetInstrumentOptionMarketWatch/1"}, {"options-ifb", base + "Instrument/GetInstrumentOptionMarketWatch/2"}}
	for _, ep := range endpoints {
		v, e := get(ctx, ep.url)
		if e == nil {
			var raw []byte
			raw, e = json.MarshalIndent(v, "", "  ")
			if e == nil {
				e = os.WriteFile(ep.name+"-raw.json", raw, 0600)
			}
		}
		if e != nil {
			failures = append(failures, ep.name+": "+e.Error())
			fmt.Println(ep.name + ": " + e.Error())
		} else {
			fmt.Println(ep.name + ": raw response saved")
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("partial probe failures (%d/%d); successful raw files retained", len(failures), len(endpoints))
	}
	return nil
}
