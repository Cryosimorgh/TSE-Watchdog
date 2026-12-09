package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
 "net/url"
 "time"
 "sort"
	"strconv"
	"strings"
)

// Legacy snapshots have no independently verified Gregorian trade date. Never stamp retrieval time on them.
func legacyBoard(ctx context.Context) ([]Quote, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", "https://old.tsetmc.com/tsev2/data/MarketWatchInit.aspx?h=0&r=0", nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, e := providerHTTP().Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 24<<20))
	if e != nil {
		return nil, e
	}
	return parseLegacy(string(raw))
}
func parseLegacy(s string) ([]Quote, error) {
	p := strings.Split(s, "@")
	if len(p) < 4 {
		return nil, fmt.Errorf("unrecognized legacy market envelope")
	}
	n := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
	out := []Quote{}
	ids := map[string]int{}
	for _, line := range strings.Split(p[2], ";") {
		a := strings.Split(line, ",")
		if len(a) < 23 || !validCode(a[0]) {
			continue
		}
		typ := a[22]
		kind := "share"
		sym := norm(a[2])
		if optionTicker(sym) && strings.HasPrefix(sym, "ض") {
			kind = "call"
		} else if optionTicker(sym) && strings.HasPrefix(sym, "ط") {
			kind = "put"
		} else if typ != "300" && typ != "303" && typ != "305" && typ != "307" && typ != "309" && typ != "306" {
			continue
		}
		if sym == "" || n(a[7]) <= 0 {
			continue
		}
		ids[a[0]] = len(out)
		out = append(out, Quote{Symbol: sym, Kind: kind, ID: a[0], Source: "TSETMC legacy (undated)", Last: n(a[7]), Close: n(a[6]), Open: n(a[5]), Volume: n(a[9]), Turnover: n(a[10]), Low: n(a[11]), High: n(a[12]), Prev: n(a[13])})
	}
	for _, line := range strings.Split(p[3], ";") {
		a := strings.Split(line, ",")
		if len(a) < 8 || a[1] != "1" {
			continue
		}
		if i, ok := ids[a[0]]; ok {
			q := &out[i]
			q.Bid = n(a[4])
			q.Ask = n(a[5])
			q.BidSize = n(a[6])
			q.AskSize = n(a[7])
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no recognized legacy instruments")
	}
	return out, nil
}

func optionTicker(s string) bool {
	r := []rune(s)
	if len(r) < 3 || (r[0] != 'ض' && r[0] != 'ط') {
		return false
	}
	c := r[len(r)-1]
	return c >= '0' && c <= '9' || c >= '۰' && c <= '۹' || c >= '٠' && c <= '٩'
}

func legacyText(ctx context.Context,path string)(string,error){
 req,e:=http.NewRequestWithContext(ctx,"GET","https://old.tsetmc.com/tsev2/data/"+path,nil);if e!=nil{return "",e}
 req.Header.Set("User-Agent","Mozilla/5.0")
 res,e:=providerHTTP().Do(req);if e!=nil{return "",e};defer res.Body.Close()
 if res.StatusCode!=200{return "",fmt.Errorf("legacy HTTP %d",res.StatusCode)}
 b,e:=io.ReadAll(io.LimitReader(res.Body,8<<20));return string(b),e
}
func legacyResolve(ctx context.Context,symbol string)(string,error){
 raw,e:=legacyText(ctx,"search.aspx?skey="+url.QueryEscape(symbol));if e!=nil{return "",e}
 ids:=map[string]bool{}
 for _,line:=range strings.Split(raw,";"){a:=strings.Split(line,",");if len(a)>=3&&norm(a[0])==norm(symbol)&&validCode(a[2]){ids[a[2]]=true}}
 if len(ids)==1{for id:=range ids{return id,nil}}
 return "",fmt.Errorf("legacy exact ticker lookup: %d matches",len(ids))
}
func parseLegacyHistory(raw string)([]dailyBar,error){
 var bars []dailyBar;seen:=map[string]bool{}
 for _,line:=range strings.Split(raw,";"){
  a:=strings.Split(strings.TrimSpace(line),",");if len(a)<10{continue}
  d,e:=time.Parse("20060102",a[0]);if e!=nil{continue}
  date:=d.Format("2006-01-02");if seen[date]{continue}
  n:=func(i int)float64{v,_:=strconv.ParseFloat(a[i],64);return v}
  b:=dailyBar{Date:date,High:n(1),Low:n(2),Close:n(3),Last:n(4),Open:n(5),Volume:n(8),NoTrades:n(9)==0}
  if !quantBarOK(b){continue};seen[date]=true;bars=append(bars,b)
 }
 if len(bars)==0{return nil,fmt.Errorf("legacy history: no valid dated OHLC rows")}
 sort.Slice(bars,func(i,j int)bool{return bars[i].Date<bars[j].Date})
 return bars,nil
}
func legacyHistory(ctx context.Context,id string)([]dailyBar,error){
 if !validCode(id){return nil,fmt.Errorf("invalid exact instrument ID")}
 raw,e:=legacyText(ctx,"InstTradeHistory.aspx?i="+id+"&Top=400&A=0");if e!=nil{return nil,e};return parseLegacyHistory(raw)
}
