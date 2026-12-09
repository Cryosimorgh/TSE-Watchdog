package main
import("context";"time")
type boardLoader func(context.Context,Config)(Snapshot,[]Quote)
// Market hours constrain execution, not retrieval. Never rewrite exchange timestamps.
func collectMarket(ctx context.Context,c Config,now time.Time,load boardLoader)(Snapshot,[]Quote){
 if session(now,c){return load(ctx,c)}
 c.SecondaryURL=""
 s,_:=load(ctx,c)
 s.Notes=append(s.Notes,"Market closed: retrieving last available observations and completed histories; no live execution.")
 return s,nil
}
