package main
import (
 "math"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)
func TestQuantReplayNoLookahead(t *testing.T) {
 var bars []dailyBar
 start:=time.Date(2025,1,1,0,0,0,0,time.UTC)
 for i:=0;i<130;i++ {
  d:=start.AddDate(0,0,i).Format("2006-01-02")
  bars=append(bars,dailyBar{Date:d,Open:100,Close:102,Last:102,High:103,Low:99,Volume:10000})
 }
 day:=bars[120].Date
 q:=Quote{Symbol:"T",ID:"1",Kind:"share"}
 c:=defaults()
 a:=quantEvaluate(q,bars,day,c,start,true)
 bars[120].Last=99;bars[120].Close=99
 for i:=121;i<len(bars);i++ {bars[i].Last=1;bars[i].Close=1}
 b:=quantEvaluate(q,bars,day,c,start,true)
 if !a.HasModel||!b.HasModel||a.Score!=b.Score||a.Expected!=b.Expected||a.ActualReturn==b.ActualReturn {t.Fatalf("lookahead or no outcome: %+v %+v",a,b)}
 if math.Abs(b.ErrorPP-(b.ActualReturn-b.Expected))>1e-9 {t.Fatal("wrong error")}
}
func TestQuantEdgeCeilingAndRisk(t *testing.T) {
 e:=quantEstimate{Mean:1.05,Tail:.97,SE:.001,Samples:60}
 _,s,_,cap:=quantEdge(e,10000,10000,.003)
 if s<=0||cap<=10000 {t.Fatal(s,cap)}
 _,s2,_,_:=quantEdge(e,10000,cap+1,.003)
 if s2>=0 {t.Fatal("ceiling not conservative",s2)}
}
func TestQuantMissingHistoryStillShowsHindsight(t *testing.T) {
 q:=Quote{ID:"1",Kind:"share"}
 bars:=[]dailyBar{{Date:"2026-12-08",Open:100,Close:105,Last:105,High:106,Low:99,Volume:500}}
 r:=quantEvaluate(q,bars,"2026-12-08",defaults(),time.Now(),true)
 if r.HasModel||!r.Observed||r.ActualReturn<=0 {t.Fatalf("%+v",r)}
}
func TestQuantClosedSessionDate(t *testing.T) {
 c:=defaults()
 for _,x:=range []struct{at time.Time;want string}{
  {time.Date(2026,12,8,15,0,0,0,tehran),"2026-12-08"},
  {time.Date(2026,12,8,8,0,0,0,tehran),"2026-12-07"},
  {time.Date(2026,12,11,15,0,0,0,tehran),"2026-12-09"},
 } {if got:=quantDay(x.at,c);got!=x.want {t.Fatalf("%s want %s",got,x.want)}}
}

func TestQuantAssessment(t *testing.T) {
 rows:=make([]quantRow,12)
 for i:=range rows {rows[i]=quantRow{ID:string(rune('a'+i)),HasModel:true,Observed:true,Score:float64(i),Expected:float64(i),ActualReturn:float64(11-i)}}
 a:=assessQuant(rows,false)
 if a.Matched!=12||a.TopN!=10||a.TopOverlap!=8||math.Abs(a.TopRegretPP-2)>1e-9||math.Abs(a.MAEPP-6)>1e-9||a.BiasPP!=0 {t.Fatalf("%+v",a)}
 if f:=assessQuant(rows,true);f.Matched!=0 {t.Fatalf("fabricated frozen evaluation %+v",f)}
}

func TestQuantDecisionRecapRoutes(t *testing.T) {
 mux:=dashboardRoutes(&App{},nil,true,defaults())
 for _,tc:=range []struct{path string;markers []string}{
  {"/opportunities",[]string{"Market recap","Forecast accountability","Hindsight leaderboard","SYNTHETIC"}},
  {"/api/opportunities",[]string{quantVersion,"RECAP","ReplayEvaluation","FrozenEvaluation"}},
 } {
  w:=httptest.NewRecorder()
  mux.ServeHTTP(w,httptest.NewRequest("GET",tc.path,nil))
  body:=w.Body.String()
  if w.Code!=200||strings.Contains(body,"ZgotmplZ"){t.Fatalf("%s status=%d",tc.path,w.Code)}
  for _,marker:=range tc.markers {if !strings.Contains(strings.ToUpper(body),strings.ToUpper(marker)){t.Fatalf("%s missing %q",tc.path,marker)}}
 }
}
