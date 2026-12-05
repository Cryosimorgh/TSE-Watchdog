# v0.7 quick start

Stop the previous Watchdog process before copying the new executable and assets. Keep `config.json`, your previous history, alert files and browser workspace. Do not overwrite your existing SQLite database. The supplied binaries use the portable JSONL edition.

```powershell
.\watchdog-windows-amd64.exe -mode serve
```

Open http://127.0.0.1:8080/research. For synthetic, offline testing, use `-demo -mode serve`. Demo has a separate catalog and paper journal and cannot create actual positions or live signals. Existing alert/notification gates are unchanged.

## New pages
- `/research`: risk-aware ranked research; sort by upside for the old view. Old browser sort preferences may override the new server default until reset. Choose advanced mode on a ticker to see evidence and holdout diagnostics. All histories are unadjusted provider observations, and actual win probability is withheld.
- `/overview`: last recorded raw board diagnostics, catalog and turnover tiles. Visit Market scout to refresh closed-market observations. Tile dates may differ; neutral tiles mean undated or flat. `/export/catalog.csv` exports the complete persisted catalog. Empty/partial boards and history-fetch failures remain visible.
- `/options`: choose an underlying and compare recorded unexpired contracts. No extrapolated IV. Fresh IV is only available with synchronized active quotes and configured annual decimal ModelRate and ModelYield. `/options-lab` accepts explicit terms, quantity and fee assumptions; expiry payoff ignores exercise/settlement costs other than the assumed proportional fee. For BSM enter annual decimal volatility, continuous rate, dividend yield, current days to expiry and scenario days remaining. It is a European model, not an actual fill or prediction.
- `/portfolio`: record actual positions already purchased or manual paper simulations, including quantity, multiplier, dates, IRR entry premium, total actual fees in IRR and notes. Enter full exit manually. Cash totals in toman. No automatic broker actions. No automatic expiry settlement, partial fills, commissions other than provided fees or live portfolio synchronization. Missing fresh matching bids give unknown unrealized P&L; single-source bid mark is an estimate, not verified execution. Use alert links for loss-cut and take-profit monitoring. Demo allows only paper records.
- `/signals`: log existing independently corroborated live watch candidates only after price/risk gates pass. The ledger tracks later verified spot observations within 7 calendar days or expiry, whichever comes first. Only observations during a configured session are used. Targets may be touched without any fill; no win rate is claimed. `/export/signals.csv` preserves plan and observation dates. Ledger and portfolio pages/exports are loopback-only. Do not expose the service to the internet.
- `/news`: exact-title groups keep distinct original links, publication dates and official CODAL domain labels; source count is not proof of independence or verified event impact.
- `/settings`: existing theme, column and panel controls include the new pages. Engine config changes need restart. New `ScoutLimit` (1–64, default 16), `OptionScoutLimit` (1–30, default 10), `ScoutWorkers` (1–8, default 4); zero uses defaults. Higher limits can hit the existing 100-second request budget or provider rate limits; coverage diagnostics show failures. Existing JSON display modules can read `research.rows.RiskRank`. Arbitrary computational plugins are not supported.

## Storage and recovery
The journal, catalog and candidate observations are stored alongside the history path in `<db>.intelligence.json` (demo suffix `.demo`). A `.bak` contains the immediately preceding disk version. Back up the files only after stopping the app. This is a versioned bounded JSON store (20,000 catalog records, 5,000 positions and 5,000 candidates); no automatic deletion of records. Do not run multiple instances using one path. Do not rename demo state into live state. Existing history, alert files and browser-local settings are separate and unchanged. Recovery: stop, preserve the damaged file, copy the backup to the original name only after inspecting it, then restart. No automatic migration of other schema versions.

## Build
```powershell
$env:CGO_ENABLED = "0"
$env:GOPROXY = "off"
$env:GOTOOLCHAIN = "local"
go test -tags portable ./...
go build -tags portable -trimpath -o watchdog.exe .
```
No `go mod tidy` required. The alternate SQLite build still requires the pinned external module; not validated here. See [BACKLOG-v0.7.md](BACKLOG-v0.7.md) for every outstanding dependency and release gate.
