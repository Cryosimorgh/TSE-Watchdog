package main
import("context";"testing";"time")
func TestClosedMarketCollectsLastBoard(t *testing.T){
 c:=defaults();c.SecondaryURL="independent"
 now:=time.Date(2026,12,9,18,0,0,0,tehran);at:=now.Add(-6*time.Hour)
 called:=false
 s,second:=collectMarket(context.Background(),c,now,func(ctx context.Context,c Config)(Snapshot,[]Quote){called=true;if c.SecondaryURL!=""{t.Fatal("unneeded secondary")};return Snapshot{Quotes:[]Quote{{ID:"1",Symbol:"X",AsOf:at,Last:100}}},[]Quote{{ID:"1"}}})
 if !called||len(s.Quotes)!=1||!s.Quotes[0].AsOf.Equal(at)||len(second)!=0{t.Fatal(s,second)}
}
func TestCodalMetadataAndLinks(t *testing.T){
 raw:=map[string]any{"Letters":[]any{map[string]any{"TracingNo":"123","Symbol":"فولاد","Title":"گزارش فعالیت ماهانه","PublishDateTime":"۱۴۰۵/۰۹/۱۸ ۱۰:۰۰","Url":"/Reports/Decision.aspx?x=1","PdfUrl":"https://evil.example/file.pdf"}}}
 xs,e:=codalParse(raw);if e!=nil||len(xs)!=1||xs[0].Category!="Monthly activity"||xs[0].Published!="1405/09/18 10:00"||xs[0].PDF!=""{t.Fatal(xs,e)}
}
