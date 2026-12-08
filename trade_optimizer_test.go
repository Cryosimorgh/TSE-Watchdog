package main
import("testing";"time";"math")
func TestTradeConservativeFill(t *testing.T){
 c:=defaults()
 b:=[]dailyBar{{Last:100},{Open:100,Low:99,High:130,Last:120},{Open:98,Low:80,High:140,Last:130}}
 r:=tradeRule{2,1,.9,1.2}
 o,ok:=tradeSim(b,1,r,c)
 if !ok||!o.Filled||o.Exit!=90||o.Net>=0{t.Fatal(o,ok)}
 b[1].Low=100
 o,ok=tradeSim(b,1,r,c);if !ok||o.Filled||o.Net!=0{t.Fatal("touch is not fill",o)}
}
func TestTradeNoLookahead(t *testing.T){
 b:=[]dailyBar{};v:=100.
 for i:=0;i<400;i++{open:=v;v*=1+.004+.01*math.Sin(float64(i));b=append(b,dailyBar{Date:time.Date(2024,1,1,0,0,0,0,time.UTC).AddDate(0,0,i).Format("2006-01-02"),Open:open,Last:v,Close:v,Low:math.Min(open,v)*.98,High:math.Max(open,v)*1.02,Volume:10000})}
 c:=defaults();r,s,ok:=tradeFit(b,350,5,c);if !ok{t.Fatal("missing model")}
 for i:=350;i<len(b);i++{b[i].Last*=10;b[i].Low=1}
 r2,s2,ok2:=tradeFit(b,350,5,c);if !ok2||r!=r2||s!=s2{t.Fatal("lookahead")}
}
func TestTradeSharedRisk(t *testing.T){
 c:=defaults();p:=tradePlan{ID:"1",Group:"1",Rule:tradeRule{Horizon:5},Validated:true,Verified:true,Score:500,Expected:20,Stress:.1,UnitCost:100,QtyCap:100000,Daily:map[string]float64{}}
 for i:=0;i<60;i++{p.Daily[time.Date(2025,1,1,0,0,0,0,time.UTC).AddDate(0,0,i).Format("2006-01-02")]=.01*math.Sin(float64(i))}
 q:=p;q.ID="2";q.Group="2"
 a:=tradeAllocate([]tradePlan{p,q},c,true)
 if len(a.Plans)==0||a.RiskToman>c.PortfolioToman*c.RiskFraction+1e-6||a.CapitalToman>c.PortfolioToman||!a.HasSharpe{t.Fatal(a)}
 p.Verified=false;q.Verified=false
 if a:=tradeAllocate([]tradePlan{p,q},c,true);len(a.Plans)!=0{t.Fatal("unverified allocation")}
}
