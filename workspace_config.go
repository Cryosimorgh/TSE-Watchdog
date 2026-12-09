package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Config edits are opt-in and restart-only. They do not change the running scanner.
func localRequest(r *http.Request) bool {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	h := r.Host
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	h = strings.Trim(h, "[]")
	return strings.EqualFold(h, "localhost") || net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback()
}
func configDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readConfigRaw(path string) ([]byte, error) {
	f, e := os.Open(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if len(b) > 1<<20 {
		return nil, fmt.Errorf("config exceeds 1 MiB")
	}
	return b, e
}
func validateWorkspaceConfig(b []byte) (Config, error) {
	c := defaults()
	c.Plans = nil
	c.RequireLineage = true
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(&c); e != nil {
		return c, e
	}
	var trailing any
	if e := d.Decode(&trailing); e != io.EOF {
		return c, fmt.Errorf("trailing JSON data")
	}
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '{' {
		return c, fmt.Errorf("config must be an object")
	}
	if c.PollSeconds < 30 || c.PollSeconds > 86400 || c.MaxAgeSeconds < 10 || c.MaxAgeSeconds > 86400 || c.FeeRate < 0 || c.FeeRate >= .1 || !validPrice(c.PortfolioToman) || c.RiskFraction <= 0 || c.RiskFraction > .01 {
		return c, fmt.Errorf("invalid limits: poll 30–86400s, age 10–86400s, fee [0,0.1), portfolio >0, risk >0 and <=1%%")
	}
	if c.ScoutLimit < 0 || c.ScoutLimit > 64 || c.OptionScoutLimit < 0 || c.OptionScoutLimit > 30 || c.ScoutWorkers < 0 || c.ScoutWorkers > 8 {
		return c, fmt.Errorf("scout limits: shares 0–64, options 0–30, workers 0–8; 0 means defaults")
	}
	if c.ModelRate != nil && (*c.ModelRate < -2 || *c.ModelRate > 2) {
		return c, fmt.Errorf("ModelRate outside supported range")
	}
	if c.ModelYield != nil && (*c.ModelYield < 0 || *c.ModelYield > 2) {
		return c, fmt.Errorf("ModelYield outside supported range")
	}
	if c.HistoryBatch < 0 || c.HistoryBatch > 16 || c.HistoryBatch > 0 && c.HistoryCacheDir == "" {
		return c, fmt.Errorf("HistoryBatch 0–16 requires HistoryCacheDir when enabled")
	}
	c.RequireLineage = true
	if e := validateQuantConfig(c); e != nil { return c, e }
	if e := validateCalendar(c); e != nil {
		return c, e
	}
	for _, h := range c.Holidays {
		if _, e := time.Parse("2006-01-02", h); e != nil {
			return c, fmt.Errorf("invalid holiday %q", h)
		}
	}
	for _, p := range c.Plans {
		if strings.TrimSpace(p.Symbol) == "" || !validPrice(p.TriggerLow) || p.TriggerHigh < p.TriggerLow || !validPrice(p.EntryLow) || p.EntryMax < p.EntryLow || !validPrice(p.Stop) || !validPrice(p.Target1) || !validPrice(p.Target2) {
			return c, fmt.Errorf("invalid plan for %q", p.Symbol)
		}
	}
	return c, nil
}
func configHandler(path string, demo bool) http.HandlerFunc {
	token := randomToken()
	var mu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		fail := func(code int, e error) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": e.Error()})
		}
		if path == "" || !localRequest(r) {
			fail(403, fmt.Errorf("configuration editor is available only on a local application instance"))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			fail(405, fmt.Errorf("GET or POST only"))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		raw, e := readConfigRaw(path)
		if e != nil {
			fail(500, e)
			return
		}
		if r.Method == http.MethodGet {
			c := defaults()
			c.Plans = nil
			if len(raw) > 0 {
				if e = json.Unmarshal(raw, &c); e != nil {
					fail(400, e)
					return
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": c, "revision": configDigest(raw), "token": token, "demo": demo, "path": path})
			return
		}
		if demo {
			fail(403, fmt.Errorf("configuration writes disabled in demo mode"))
			return
		}
		if r.Header.Get("X-Watchdog-Token") != token || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			fail(403, fmt.Errorf("invalid configuration request"))
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			fail(403, fmt.Errorf("origin mismatch"))
			return
		}
		var req struct {
			Revision string
			Config   json.RawMessage
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		d.DisallowUnknownFields()
		if e = d.Decode(&req); e != nil {
			fail(400, e)
			return
		}
		var trailing any
		if e = d.Decode(&trailing); e != io.EOF {
			fail(400, fmt.Errorf("trailing JSON data"))
			return
		}
		if req.Revision != configDigest(raw) {
			fail(409, fmt.Errorf("config changed on disk; reload before saving"))
			return
		}
		c, e := validateWorkspaceConfig(req.Config)
		if e != nil {
			fail(400, e)
			return
		}
		b, e := json.MarshalIndent(c, "", "  ")
		if e != nil {
			fail(400, e)
			return
		}
		b = append(b, '\n')
		// Back up the original before writing; do not publish partially written config.
		if len(raw) > 0 {
			if e = os.WriteFile(path+".bak", raw, 0600); e != nil {
				fail(500, e)
				return
			}
		}
		f, e := os.CreateTemp(filepath.Dir(path), ".watchdog-config-*")
		if e != nil {
			fail(500, e)
			return
		}
		defer os.Remove(f.Name())
		if _, e = f.Write(b); e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e == nil {
			e = os.Rename(f.Name(), path)
		}
		if e != nil {
			fail(500, e)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revision": configDigest(b), "restartRequired": true, "message": "Saved. Restart Watchdog to apply engine settings."})
	}
}
