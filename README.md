# TSE Watchdog — v0.3.1 latest-market lookup

<!-- watchdog-gallery:start -->
## Feature gallery — v0.4–v0.6 previews

These screenshots show newer local development builds using synthetic demo data. The application source currently on this branch is v0.3.1; the features pictured below are previews of later versions, not a claim that those releases are already published here.

| Simple market research (v0.5) | Technical chart (v0.4) |
| --- | --- |
| ![Ranked upside and downside scenarios](docs/images/simple-preview.webp) | ![Price chart with technical regions and forecast bands](docs/images/chart-preview.webp) |
| Historical return scenarios and positive-period frequency. | Price structure, support/resistance and trend shading. |

| Watchlists (v0.6) | Workspace settings (v0.6) |
| --- | --- |
| ![Named watchlists and ticker bookmarks](docs/images/watchlists-preview.webp) | ![Customizable workspace settings](docs/images/settings-preview.webp) |
| Bookmarks, named lists, notes and alert shortcuts. | Page layout, column visibility and appearance preferences. |

Preview images are reduced in size for the README. Historical scenarios are not calibrated probabilities of profit.
<!-- watchdog-gallery:end -->


Read-only research application for Tehran/IFB equities, purchased calls (ض), and purchased puts (ط). Not an execution system. The primary interface is a compact color-coded watchlist: current underlying, bid/ask, trigger, entry range, move needed, stop, expiry scenario targets, return, R/R, score and illustrative size. No current quotes are bundled. Demo data is explicitly synthetic.

## v0.3.1: Browse without recording a session

- **Latest market** (`/browse`) requests the provider market board even outside trading hours. A 60-second cache limits repeat bulk requests; reload after one minute to retry. Feed errors remain visible. On total failure, it may show explicitly labeled cached or local archived quotes.
- Enter an exact ticker (e.g. `ضملت9041`). If the bulk board does not contain it, the app uses TSETMC instrument search and requests the latest 400 daily records. Select an optional Gregorian Tehran date for an exact daily record. The chart displays up to 90 daily closing prices, not intraday candles. A missing date is never silently substituted.
- **Local history** (`/history`) still browses previously recorded snapshots. Demo mode stays isolated from network data. The latest-market page does not change the trading engine, write trading snapshots or send alerts. Closed-market bids are not executable.
- The provider endpoints are documented but live validation is blocked by DNS/network restrictions in the build environment. If a provider denies access, the app reports the error; it cannot guarantee data for all or expired contracts.

## v0.3: dashboard and browsing

- Live view uses partial refresh every 30 seconds, without replacing the collapsible sections or column headers. Open/closed states persist in local storage. Browse/history pages do not auto-refresh.
- Decision columns are first: status, ticker/type, ask, entry zone, move to entry; underlying spot and trigger have their own directional gap. Yellow positive percentages mean price must rise; green in-zone does **not** mean a buy signal. Hover or click/tap the question marks and use Escape to close. Selected tooltips include illustrative payoff diagrams and actual ask-versus-entry range diagrams.
- `/history` supports manual session date, ticker search, saved snapshot selection, all recorded instruments, related option chain and a timestamped historical last-price chart. Works when market is closed. The chart shows stored observations, not downloaded candles or invented prices; one observation is not a trend. At most 200 snapshots from a selected session are shown. Prior snapshots are not replaced by empty closed-session scans.
- Two builds use the same application and analysis code: default SQLite (ncruces v0.25.0, compatible schema) and **portable** (`-tags portable`, standard library only). Portable is an explicit alternative with append-only `watchdog-history.jsonl`. It cannot read the existing SQLite database; retain that file and use the SQLite build for old history. Portable storage is for one process at a time and has no retention/indexed historical queries; browsing scans the JSONL file. Back up the history and archive old data periodically.

### Prebuilt Windows x64 portable edition

Place `watchdog-windows-amd64.exe` in your project folder. Keep `config.json` if you have one. No Go install, compiler, SQLite headers or module downloads needed. In PowerShell:

```powershell
.\watchdog-windows-amd64.exe -demo -mode serve
# For live monitoring (after stopping demo with Ctrl+C):
.\watchdog-windows-amd64.exe -mode serve
```

Open `http://127.0.0.1:8080`. The portable edition uses separate JSONL storage and does not modify `watchdog.sqlite`. To rebuild offline from source:

```powershell
$env:CGO_ENABLED = "0"
go test -tags portable ./...
go build -tags portable -trimpath -o watchdog.exe .
```

Do not run `go mod tidy` for the dependency-free portable build; it considers the SQLite build too. For the SQLite edition, use the following instructions.

## Quick start

Prerequisites: Go 1.23+ and network access to download Go modules on first build. Uses ncruces/go-sqlite3 v0.25.0 via database/sql, with embedded SQLite WASM. No C compiler, SQLite headers or system SQLite library required. This migration retains the v0.1 database schema. The pinned version is for Go 1.23 compatibility, not a claim that it is the latest release. The dependency could not be downloaded in the authoring environment, so the SQLite build and tests must be run locally. The portable build was compiled and tested.

Windows PowerShell (from the extracted project folder):

```powershell
$env:CGO_ENABLED = "0"
go mod tidy
go test ./...
go build -o watchdog.exe .
.\watchdog.exe -demo -mode serve -db demo.sqlite
```

Back up any existing SQLite database after stopping the old app before reuse. Keep your existing config.json. Do not delete existing database files.

```sh
cp config.example.json config.json
export CGO_ENABLED=0
go mod tidy
go test ./...
go build -o watchdog .
./watchdog -demo -mode serve -db demo.sqlite
```

Open **http://127.0.0.1:8080**. Ctrl+C stops the app. Other modes:

```sh
./watchdog -demo -mode once     # one terminal report
./watchdog -mode once          # real scan during configured Tehran session
./watchdog -mode watch         # periodic terminal scans
./watchdog -mode serve         # terminal + local web dashboard and /api/report JSON
./watchdog -mode probe         # fetch raw provider JSON for inspecting schema
```

`probe` writes `equities-raw.json` and `options-raw.json` in the current directory, when available. It can run outside the session. It is a diagnostic, not proof of fresh data. Live network access is required. TSETMC may restrict geographic access; respect its access rules. The demo uses a fixed illustrative timestamp and cannot deliver Telegram notifications. Docker recipe is supplied but was not built in the restricted build environment. Example: `docker build -t tse-watchdog .` then `docker run --rm -p 127.0.0.1:8080:8080 tse-watchdog -demo -mode serve -listen 0.0.0.0:8080`. Use a writable mounted directory at `/data` for persistence (container UID 65534).

## Data and safety boundaries

- Direct HTTP adapters target TSETMC bulk market watch and paired option chain for all markets. They use bounded requests, JSON numeric IDs without float rounding, explicit aliases and rejection of unknown schemas. **Real endpoint payloads were NOT reachable in the development environment** (DNS/network restrictions). The option mapping is provisional, not a certified live adapter. Market-watch envelopes, status codes, instrument type coverage and per-quote dates must be verified against real captured payloads. The exchange holiday calendar is a manually maintained Gregorian `Holidays` list; hours assume Sat–Wed, 09:00–12:30 Asia/Tehran. Official holiday/early-close and instrument-state integrations are unfinished.
- Optional `PrimaryURL` and `SecondaryURL` accept normalized JSON over HTTP(S). Set the former to override direct TSETMC ingestion. The second must be genuinely independent; a different name is not proof of independent lineage. No BourseEye/TabloKhani/CODAL/TGJU scraper ships in this version. Do not relabel a copy of TSETMC as independent. Provider terms/licensing and authorized access must be checked before adding adapters. A provider quote must include its actual source timestamp, not retrieval time.
- The normalized schema is the Go `Snapshot` / `Quote` model in `model.go`; see `provider.example.json` for an illustration. Set `Demo:false` only for actual verified market data. `Kind` is `share`, `call` or `put`; timestamps RFC3339, prices IRR per unit, volume contracts for options and shares for equity, Turnover IRR, multiplier shares per contract. Underlying must be the exact underlying ticker; option expiry and multiplier must come from contract terms. Active must reflect actual exchange status. Missing information must be omitted/zero, never invented. JSON defaults are case-insensitive.
- For a live quote the engine requires fresh timestamps and synchronized underlying data, positive executable bid/ask depth, traded volume, acceptable spread, valid terms, and, for review, independently corroborated quotes. It deliberately rejects locked books conservatively. It never substitutes a last trade for an executable ask. Stale quote rows are omitted. No BUY status is implemented: the highest state is **WAIT**, with hover reason stating manual review needed if checks pass. This is intentional until live validation, official status/calendar, news and fee validation are done.
- Optional Telegram alerts are watch-only when independent quote and simple reversal checks pass; once per symbol/day in the running process. Set `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` environment variables. No secrets in config or logs. Notifications are disabled without both; restart resets deduplication. Telegram integration not live-tested.

## Engine

`model.go` implements deterministic intrinsic/extrinsic, spread, break-even, full-premium risk, fee-adjusted expiry payoff and position sizing. The 0.3% each-side fee default is an **illustrative placeholder**, not an Iranian exchange fee schedule. Set actual product-specific costs before relying on returns. Exercise, tax, settlement, dividend and delivery effects are not modeled. Equity stop risk is planned only; gaps/queues can prevent exit. Options use full premium risk. Option R/R uses the second underlying expiry target; this is conservative compared with a hypothetical pre-expiry stop and does not forecast implied volatility or time value.

The automatic scanner derives provisional support/rejection zones from observed intraday range and uses a payoff budget to derive entry ceilings (not price forecasts). The targets are range extensions, not validated technical levels. It screens 14–90 calendar days with preference for >=20, bid/ask spread <=5%, turnover sorting and limits the liquidity list to two contracts per underlying. The five displayed rows are sorted by transparent heuristic quality and diversified by underlying/direction; they are not five buy recommendations. A simple two-snapshot reversal test uses buyer power if supplied by a normalized feed. Direct TSETMC buyer-power ingestion is not wired yet. Quality components: active/fresh tradability 10, narrow spread 10, volume 10, duration 10, second-target R/R 20, source cross-check 15, reversal 15; maximum 90 until additional evidence is implemented. No percentage is a win probability. Score 0 can mean data unavailable, not a proven bad asset. No live IV/Greeks or AI estimates are produced: defensible rates, dividends, settlement and calibrated historical evidence are prerequisites.

`Plans` overrides automatic hypotheses for named instruments (all price values in IRR; `Target1/2` and `Stop` are **underlying** prices). Example only, NOT current advice: `{"Symbol":"ضخود1320","TriggerLow":790,"TriggerHigh":800,"EntryLow":110,"EntryMax":120,"Stop":780,"Target1":880,"Target2":920}`. Historic plans from the conversation appear in demo mode only. In live mode, manually configure and revalidate plans; do not leave stale target levels unattended. The original فملی bands 25,500–26,500 and 23,500–24,500 should be reviewed as manual strategy inputs, not automatically forced into every scan.

`watchdog.sqlite` stores each nonempty scan's normalized primary snapshot and report in SQLite, with demo/live isolation. This is a historical audit trail, not a completed backtester. Example SQL: `SELECT at, json_extract(report,'$.Rows') FROM scans WHERE demo=0 ORDER BY id DESC LIMIT 10;`. The table can grow indefinitely; set retention/archiving before long-term deployment. The MVP uses a color-coded terminal table, not Bubble Tea, and standard Go templates, not HTMX or a JS chart library; web listens on loopback by default and has no authentication. Do not expose it publicly without an authenticated reverse proxy.

## Validation and next milestones

Local checks: Go unit/integration-style fixture tests (payoff, stale data, session/holiday, cross-source checks, SQLite isolation, HTML render, HTTP parsing), `go vet`, native Linux build and demo run. No real market prices or win rates verified. See TESTING.txt for actual output.

Next steps, in order: (1) capture TSETMC real schemas from an authorized network and validate against known broker quotes, then build genuine independent source adapter and status/calendar/flow adapters; (2) ingest licensed market history, corporate actions, macro feeds and CODAL notices, add historical technical levels and bid/ask replay; (3) add walk-forward backtests with fees/slippage/expiry, out-of-sample calibration and signal outcome ledger; (4) optional LLM event summaries with citations, without allowing an LLM to fabricate prices or override risk gates; (5) only after validation consider confirmed entry alerts. No auto-execution planned.

Endpoint references (community documentation, not guarantees):
- https://github.com/solitraderbusiness/tsetmc-mcp/blob/main/docs/endpoints.md
- https://github.com/hemoboghosian/fima/blob/master/docs/options.md
- https://github.com/5j9/tsetmc/blob/main/tsetmc/market_watch.py
