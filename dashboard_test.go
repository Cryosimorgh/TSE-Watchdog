package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectionColors(t *testing.T) {
	for _, x := range []struct {
		spot, lo, hi float64
		class        string
	}{{790, 810, 820, "warn"}, {820, 790, 800, "bad"}, {800, 790, 800, "good"}, {801, 790, 800, "near"}, {0, 790, 800, "neutral"}} {
		if got := gapClass(move(x.spot, x.lo, x.hi)); got != x.class {
			t.Fatalf("%+v got %s", x, got)
		}
	}
}
func TestArchiveRoutes(t *testing.T) {
	s, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	c := defaults()
	n := testTime()
	d := demo(n)
	r := build(d, nil, nil, c, n)
	if e = s.save(d, r); e != nil {
		t.Fatal(e)
	}
	d2 := demo(n.Add(time.Minute))
	d2.Quotes[0].Last = 800
	r2 := build(d2, nil, nil, c, n.Add(time.Minute))
	if e = s.save(d2, r2); e != nil {
		t.Fatal(e)
	}
	closed := Snapshot{AsOf: n.Add(5 * time.Hour), Demo: true}
	if e = s.save(closed, Report{At: closed.AsOf, Demo: true}); e != nil {
		t.Fatal(e)
	}
	v, e := archiveView(s, true, "", "خودرو", "")
	if e != nil || len(v.Points) != 2 || len(v.Chain) != 2 || v.Selected == nil || v.Selected.Last != 800 {
		t.Fatalf("archive: %+v %v", v, e)
	}
	if len(s.previous(true)) != len(d2.Quotes) {
		t.Fatal("empty closed snapshot masked history")
	}
	old, e := archiveView(s, true, "2026-12-02", "خودرو", "1")
	if e != nil || old.Selected == nil || old.Selected.Last != 790 {
		t.Fatalf("snapshot selection: %+v %v", old, e)
	}
	none, e := archiveView(s, false, "", "خودرو", "")
	if e != nil || len(none.Scans) != 0 {
		t.Fatal("demo leaked into live archive")
	}
	mux := dashboardRoutes(&App{r: r}, s, true, c)
	for path, markers := range map[string][]string{"/live": {"id=\"liquidity\"", "data-persist-open", "data-diagram=\"zone\"", "id=\"watchrows\"", "Spot to trigger"}, "/api/fragment": {"id=\"watchrows\"", "id=\"liqrows\"", "id=\"scanmeta\""}, "/browse?symbol=خودرو": {"ARCHIVE ONLY", "polyline points=", "800", "Option chain", "All recorded instruments", "data-title=\"Source / time\""}, "/web/ui.js": {"localStorage", "/api/fragment", "replaceChildren"}, "/web/style.css": {"position:sticky", "#tooltip"}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		mux.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "ZgotmplZ") {
			t.Fatalf("%s render issue: %d %s", path, w.Code, body)
		}
		for _, m := range markers {
			if !strings.Contains(body, m) {
				t.Fatalf("%s missing %q", path, m)
			}
		}
		if strings.Contains(body, "http-equiv=\"refresh\"") {
			t.Fatal("full-page refresh returned")
		}
	}
}

func TestFiveTabNavigation(t *testing.T){
	var b strings.Builder
	if err:=page.ExecuteTemplate(&b,"nav",nil);err!=nil{t.Fatal(err)}
	s:=b.String()
	if strings.Count(s,"<a ")!=5 {t.Fatal(s)}
	for _,p:=range []string{"/opportunities","/research","/options","/mock","/alerts"}{if !strings.Contains(s,p){t.Fatal(p)}}
}

func TestHomeOpensTradeDecisions(t *testing.T){
	m:=dashboardRoutes(&App{},nil,false,defaults())
	w:=httptest.NewRecorder()
	m.ServeHTTP(w,httptest.NewRequest("GET","/",nil))
	if w.Code!=303||w.Header().Get("Location")!="/opportunities"{t.Fatalf("home: %d %s",w.Code,w.Header().Get("Location"))}
}
