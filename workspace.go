package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Workspace modules are declarative, read-only UI components. No executable plugins.
type ModuleField struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Format string `json:"format,omitempty"`
}
type WorkspaceModule struct {
	ID     string        `json:"id"`
	Title  string        `json:"title"`
	Type   string        `json:"type"`
	Source string        `json:"source"`
	Pages  []string      `json:"pages"`
	Fields []ModuleField `json:"fields,omitempty"`
	Text   string        `json:"text,omitempty"`
	Limit  int           `json:"limit,omitempty"`
	Order  int           `json:"order,omitempty"`
}
type ModuleRegistry struct {
	Modules []WorkspaceModule `json:"modules"`
	Errors  []string          `json:"errors"`
}

var moduleID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
var moduleFields = map[string]string{
	"report.rows":    "Symbol Underlying Kind Status Spot Ask Bid EntryLow EntryMax TriggerLow TriggerHigh Stop Target1 Target2 Gap Return1 Return2 RR Spread Intrinsic Extrinsic BreakEven Contracts Score Days Verified Reason",
	"report.liquid":  "Symbol Underlying Kind Status Spot Ask Bid EntryLow EntryMax TriggerLow TriggerHigh Stop Target1 Target2 Gap Return1 Return2 RR Spread Intrinsic Extrinsic BreakEven Contracts Score Days Verified Reason",
	"research.rows":  "Symbol Underlying Kind Date Trend Status Reason Source RiskRank Last Ask EntryLow EntryHigh Stop Target1 Target2 Gap RR RSI RVOL Ret1 Ret2 Strike Spread Intrinsic Extrinsic BreakEven Volume OI Multiplier Score Days Outcome.Ready Outcome.High Outcome.Median Outcome.Low Outcome.Min Outcome.Positive Outcome.Samples",
	"bookmarks":      "Symbol List Note Added",
	"report.summary": "At Demo RowCount LiquidCount",
	"ticker.tech":    "Date Close Open High Low Volume EMA20 EMA50 RSI MACD Signal ATR Regime RSIReady MACDReady",
	"ticker.outcome": "Date Reference Low Median High Min Max Positive WilsonLow WilsonHigh Samples Wins Ready",
	"ticker.chain":   "Symbol Underlying Kind AsOf Expiry Last Close Bid Ask BidSize AskSize Volume Turnover OI Strike Multiplier Active Source",
	"news.items":     "Title Source Date URL Symbol Topic",
	"news.macro":     "Name Unit Source URL Value AsOf",
	"alerts.rules":   "Symbol Kind Low High Created Triggered QuoteAt LastCheck Monitor Price Source Delivered",
}

func validateModule(m *WorkspaceModule) error {
	if !moduleID.MatchString(m.ID) || len(m.Title) == 0 || len(m.Title) > 120 {
		return fmt.Errorf("invalid id/title")
	}
	if len(m.Pages) == 0 || len(m.Pages) > 10 {
		return fmt.Errorf("pages required (max 10)")
	}
	for _, p := range m.Pages {
		switch p {
		case "all", "live", "research-simple", "research-advanced", "ticker-simple", "ticker-advanced", "history", "news", "alerts", "bookmarks", "overview", "portfolio", "signals", "options-lab", "options", "lab", "paper":
		default:
			return fmt.Errorf("unsupported page %q", p)
		}
	}
	if m.Limit == 0 {
		m.Limit = 10
	}
	if m.Limit < 1 || m.Limit > 100 {
		return fmt.Errorf("limit must be 1–100")
	}
	if len(m.Text) > 4000 {
		return fmt.Errorf("text too long")
	}
	if m.Type == "text" {
		if m.Source != "static" || len(m.Fields) != 0 {
			return fmt.Errorf("text requires static source and no fields")
		}
		return nil
	}
	if m.Type != "table" && m.Type != "metrics" {
		return fmt.Errorf("type must be table, metrics or text")
	}
	allowed, ok := moduleFields[m.Source]
	if !ok {
		return fmt.Errorf("unsupported data source")
	}
	if len(m.Fields) == 0 || len(m.Fields) > 24 {
		return fmt.Errorf("fields required (max 24)")
	}
	used := map[string]bool{}
	for _, f := range m.Fields {
		if used[f.Key] || !strings.Contains(" "+allowed+" ", " "+f.Key+" ") || f.Key == "" || strings.ContainsAny(f.Key, " \t\n") || len(f.Label) == 0 || len(f.Label) > 100 {
			return fmt.Errorf("invalid or duplicate field %q", f.Key)
		}
		used[f.Key] = true
		switch f.Format {
		case "", "text", "number", "irr", "percent", "score":
		default:
			return fmt.Errorf("unsupported format %q", f.Format)
		}
	}
	return nil
}
func readModules(dir string) ModuleRegistry {
	r := ModuleRegistry{Modules: []WorkspaceModule{}, Errors: []string{}}
	entries, e := os.ReadDir(dir)
	if os.IsNotExist(e) {
		return r
	}
	if e != nil {
		r.Errors = append(r.Errors, "module directory: "+e.Error())
		return r
	}
	used := map[string]bool{}
	count := 0
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		count++
		if count > 128 {
			r.Errors = append(r.Errors, "module file limit reached (128)")
			break
		}
		err := func() error {
			info, e := entry.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() || info.Size() > 65536 {
				return fmt.Errorf("only regular JSON files up to 64 KiB allowed")
			}
			f, e := os.Open(filepath.Join(dir, entry.Name()))
			if e != nil {
				return e
			}
			defer f.Close()
			d := json.NewDecoder(io.LimitReader(f, 65537))
			d.DisallowUnknownFields()
			var m WorkspaceModule
			if e = d.Decode(&m); e != nil {
				return e
			}
			var tail any
			if e = d.Decode(&tail); e != io.EOF {
				return fmt.Errorf("trailing JSON data")
			}
			if e = validateModule(&m); e != nil {
				return e
			}
			if used[m.ID] {
				return fmt.Errorf("duplicate id %q", m.ID)
			}
			used[m.ID] = true
			r.Modules = append(r.Modules, m)
			return nil
		}()
		if err != nil {
			r.Errors = append(r.Errors, entry.Name()+": "+err.Error())
		}
	}
	sort.SliceStable(r.Modules, func(i, j int) bool {
		if r.Modules[i].Order != r.Modules[j].Order {
			return r.Modules[i].Order < r.Modules[j].Order
		}
		return r.Modules[i].ID < r.Modules[j].ID
	})
	return r
}
func workspaceRoutes(mux *http.ServeMux, c Config) {
	dir := c.ModuleDir
	if dir == "" {
		dir = "modules"
	}
	mux.HandleFunc("/api/modules", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET only", 405)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(readModules(dir))
	})
	for _, route := range []string{"/settings", "/bookmarks"} {
		name := strings.TrimPrefix(route, "/") + ".html"
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if e := page.ExecuteTemplate(w, name, nil); e != nil {
				fmt.Printf("workspace render: %v\n", e)
			}
		})
	}
}
