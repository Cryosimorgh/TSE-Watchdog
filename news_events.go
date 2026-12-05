package main

import (
	"net/url"
	"sort"
	"strings"
)

type EventCluster struct {
	Title, Topic, Symbol string
	Items                []NewsItem
	Sources, Dated       int
	HasOfficial          bool
}

// Exact-title grouping only. Do not infer that similarly worded or differently dated
// headlines describe the same event; keep all distinct URLs and original dates.
func eventClusters(items []NewsItem) []EventCluster {
	by := map[string]*EventCluster{}
	order := []string{}
	seen := map[string]bool{}
	for _, x := range items {
		if safeLink(x.URL) == "" || seen[x.URL] {
			continue
		}
		seen[x.URL] = true
		k := strings.ToLower(strings.Join(strings.Fields(norm(x.Title)), " ")) + "\x00" + norm(x.Symbol)
		if k == "\x00" {
			continue
		}
		g := by[k]
		if g == nil {
			g = &EventCluster{Title: x.Title, Topic: x.Topic, Symbol: x.Symbol}
			by[k] = g
			order = append(order, k)
		}
		g.Items = append(g.Items, x)
		if strings.TrimSpace(x.Date) != "" {
			g.Dated++
		}
		u, _ := url.Parse(x.URL)
		host := strings.ToLower(u.Hostname())
		if x.Source == "CODAL" && (host == "codal.ir" || strings.HasSuffix(host, ".codal.ir")) {
			g.HasOfficial = true
		}
	}
	out := []EventCluster{}
	for _, k := range order {
		g := by[k]
		sources := map[string]bool{}
		for _, i := range g.Items {
			u, _ := url.Parse(i.URL)
			sources[strings.ToLower(u.Hostname())] = true
		}
		g.Sources = len(sources)
		out = append(out, *g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].HasOfficial != out[j].HasOfficial {
			return out[i].HasOfficial
		}
		return out[i].Sources > out[j].Sources
	})
	return out
}
