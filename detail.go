package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type InstrumentDetail struct {
	Name, Sector, AsOf   string
	EPS, NAV, PE, Shares float64
	Ready                bool
}
type FlowDetail struct {
	Date                                                   string
	BuyVolume, SellVolume, NetVolume, NetToman, BuyerPower float64
	Ready, HasValue, HasPower                              bool
}

func objField(v any, k string) (obj, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	x, ok := field(m, k).(map[string]any)
	return x, ok
}
func parseDetail(v any, spot float64) (InstrumentDetail, error) {
	m, ok := objField(v, "instrumentInfo")
	if !ok {
		return InstrumentDetail{}, fmt.Errorf("unrecognized instrumentInfo envelope")
	}
	d := InstrumentDetail{Name: str(m, "lVal30"), Shares: num(m, "zTitad"), NAV: num(m, "nav"), AsOf: str(m, "dEven"), Ready: true}
	if d.AsOf == "0" || d.AsOf == "" {
		d.AsOf = "unavailable"
	}
	if x, ok := field(m, "sector").(map[string]any); ok {
		d.Sector = str(x, "lSecVal")
	}
	if x, ok := field(m, "eps").(map[string]any); ok {
		d.EPS = num(x, "epsValue")
		if d.EPS > 0 && spot > 0 {
			d.PE = spot / d.EPS
		}
	}
	return d, nil
}
func parseFlow(v any, day string) (FlowDetail, error) {
	m, ok := objField(v, "clientType")
	if !ok {
		return FlowDetail{}, fmt.Errorf("unrecognized clientType envelope")
	}
	date := strings.ReplaceAll(day, "-", "")
	if str(m, "recDate") != date {
		return FlowDetail{}, fmt.Errorf("client-type date mismatch or unavailable")
	}
	if field(m, "buy_I_Volume") == nil || field(m, "sell_I_Volume") == nil {
		return FlowDetail{}, fmt.Errorf("missing retail flow fields")
	}
	b, s := num(m, "buy_I_Volume"), num(m, "sell_I_Volume")
	if b == 0 && s == 0 {
		return FlowDetail{}, fmt.Errorf("provider returned zero retail buy/sell; participation not established")
	}
	f := FlowDetail{Date: day, BuyVolume: b, SellVolume: s, NetVolume: b - s, Ready: true}
	if field(m, "buy_I_Value") != nil && field(m, "sell_I_Value") != nil {
		f.HasValue = true
		f.NetToman = (num(m, "buy_I_Value") - num(m, "sell_I_Value")) / 10
	}
	bc, sc := num(m, "buy_I_Count", "buy_CountI"), num(m, "sell_I_Count", "sell_CountI")
	if b > 0 && s > 0 && bc > 0 && sc > 0 {
		f.HasPower = true
		f.BuyerPower = (b / bc) / (s / sc)
	}
	return f, nil
}
func (b *marketBrowser) details(ctx context.Context, v *latestView, id string) {
	if b.demo || v.Daily == nil {
		return
	}
	var wg sync.WaitGroup
	var de, fe error
	wg.Add(2)
	go func() {
		defer wg.Done()
		raw, e := b.fetch(ctx, base+"Instrument/GetInstrumentInfo/"+id)
		if e == nil {
			v.Detail, e = parseDetail(raw, v.Daily.Close)
		}
		de = e
	}()
	go func() {
		defer wg.Done()
		raw, e := b.fetch(ctx, base+"ClientType/GetClientTypeHistory/"+id+"/"+strings.ReplaceAll(v.Daily.Date, "-", ""))
		if e == nil {
			v.Flow, e = parseFlow(raw, v.Daily.Date)
		}
		fe = e
	}()
	wg.Wait()
	if de != nil {
		v.DetailNotes = append(v.DetailNotes, "Instrument metadata: "+de.Error())
	}
	if fe != nil {
		v.DetailNotes = append(v.DetailNotes, "Dated retail flows: "+fe.Error())
	}
}
