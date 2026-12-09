package main
import("context";"testing";"time";"net/http/httptest")
func TestResearchRouteDoesNotWaitForProvider(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 b:=&marketBrowser{ui:newResearchCache(ctx),load:func(ctx context.Context,c Config)(Snapshot,[]Quote){<-ctx.Done();return Snapshot{},nil}}
 h:=latestHandler(b,nil,defaults())
 start:=time.Now();w:=httptest.NewRecorder();h(w,httptest.NewRequest("GET","/research",nil))
 if w.Code!=200||time.Since(start)>time.Second{t.Fatalf("blocking request: %v %d",time.Since(start),w.Code)}
}
func TestLegacyDailyParsing(t *testing.T){
 b,e:=parseLegacyHistory("20261208,110,95,104,105,100,99,100000,1000,10;20261207,101,90,98,99,95,94,90000,900,8;bad")
 if e!=nil||len(b)!=2||b[1].Last!=105||b[1].Open!=100||b[1].Volume!=1000||b[0].Date!="2026-12-07"{t.Fatal(b,e)}
}
