package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Bounded declarative computation. No filesystem/network access by the module,
// no arbitrary code, no execution authority. New definitions are read per lab view.
type CalcModule struct {
	API       int     `json:"api"`
	ID        string  `json:"id"`
	Version   string  `json:"version"`
	Title     string  `json:"title"`
	Operator  string  `json:"operator"`
	Window    int     `json:"window"`
	Threshold float64 `json:"threshold"`
}
type CalcOutput struct {
	ID, Title, Version, Operator, Symbol, State, Reason string
	Value                                               float64
	Ready                                               bool
}

func validCalc(m CalcModule) bool {
	return m.API == 1 && moduleID.MatchString(m.ID) && len(m.Version) > 0 && len(m.Version) <= 32 && len(m.Title) > 0 && len(m.Title) <= 120 && m.Window >= 2 && m.Window <= 200 && !math.IsNaN(m.Threshold) && !math.IsInf(m.Threshold, 0) && (m.Operator == "sma" || m.Operator == "return" || m.Operator == "volume_ratio" || m.Operator == "above_sma" || m.Operator == "below_sma")
}
func evalCalc(m CalcModule, symbol string, raw []dailyBar) CalcOutput {
	x := CalcOutput{ID: m.ID, Title: m.Title, Version: m.Version, Operator: m.Operator, Symbol: symbol, State: "Unavailable", Reason: "Insufficient history"}
	if !validCalc(m) {
		x.Reason = "Invalid module"
		return x
	}
	b, _ := tradedBars(raw)
	if len(b) < m.Window+1 {
		return x
	}
	p := b[len(b)-1]
	s := 0.
	for _, a := range b[len(b)-1-m.Window : len(b)-1] {
		if m.Operator == "volume_ratio" {
			if a.Volume <= 0 {
				return x
			}
			s += a.Volume
		} else {
			s += a.Close
		}
	}
	s /= float64(m.Window)
	switch m.Operator {
	case "sma":
		x.Value = s
	case "return":
		x.Value = pctChange(p.Close, b[len(b)-1-m.Window].Close)
	case "volume_ratio":
		if p.Volume <= 0 || s <= 0 {
			return x
		}
		x.Value = p.Volume / s
	case "above_sma", "below_sma":
		x.Value = pctChange(p.Close, s)
	}
	if math.IsNaN(x.Value) || math.IsInf(x.Value, 0) {
		return x
	}
	x.Ready = true
	x.State = "Calculated"
	if m.Operator == "above_sma" || m.Operator == "below_sma" {
		x.State = "Condition false"
		if m.Operator == "above_sma" && x.Value > m.Threshold || m.Operator == "below_sma" && x.Value < m.Threshold {
			x.State = "Condition true (research only)"
		}
	}
	x.Reason = "Computed from completed bars. Cannot affect trading or alerts."
	return x
}
func computeModules(c Config, symbol string, bars []dailyBar) ([]CalcOutput, []string) {
	dir := c.ModuleDir
	if dir == "" {
		dir = "modules"
	}
	dir = filepath.Join(dir, "compute")
	entries, e := os.ReadDir(dir)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, []string{e.Error()}
	}
	out := []CalcOutput{}
	errors := []string{}
	seen := map[string]bool{}
	n := 0
	for _, f := range entries {
		if !strings.EqualFold(filepath.Ext(f.Name()), ".json") {
			continue
		}
		n++
		if n > 64 {
			errors = append(errors, "64 module limit")
			break
		}
		err := func() error {
			info, e := f.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() || info.Size() > 16384 {
				return fmt.Errorf("not regular or too large")
			}
			raw, e := os.ReadFile(filepath.Join(dir, f.Name()))
			if e != nil {
				return e
			}
			var m CalcModule
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if e = d.Decode(&m); e != nil {
				return e
			}
			var v any
			if d.Decode(&v) != io.EOF || !validCalc(m) || seen[m.ID] {
				return fmt.Errorf("invalid/duplicate manifest")
			}
			seen[m.ID] = true
			out = append(out, evalCalc(m, symbol, bars))
			return nil
		}()
		if err != nil {
			errors = append(errors, f.Name()+": "+err.Error())
		}
	}
	return out, errors
}
