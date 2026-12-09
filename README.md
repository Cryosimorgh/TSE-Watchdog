# TSE Watchdog — v0.8 research, validation and execution simulation

**Quantitative scanner and closed-market recap:** [opening-edge v1](QUANT-DECISIONS.md). The landing page is now `/opportunities`; previous research tools remain available.

### Four-tab workspace

Shares, Options, Mock trading, Alerts. The root redirects to Shares. Advanced research, full contract matrices and existing tools remain available through contextual details/secondary links rather than navigation tabs. The new isolated mock account uses the configured portfolio value as starting cash, the most recently fetched board during the session, displayed bid/ask/depth and estimated fees; undated quotes are explicitly unverified. It does not modify existing actual or strict paper positions, infer exchange timestamps, settle expired options automatically, or send brokerage orders. Old mock trades remain in the ledger. Changing configured starting capital changes available mock cash.\n
**Live-page recorded market panel:** the verified priority watchlist and fresh liquidity screen retain their strict quote checks. A separate auto-refreshing research-only panel displays up to 12 equities and 12 unexpired options even when the exchange board omits quote timestamps or active status. It ranks two-sided books first, then reported turnover and volume, displays original quote time and status, and exports its displayed observations separately. It does not feed signals, alerts or paper execution. Use `/options` for full contract ranking and entry ceilings.

### Market-wide options ranking

**Conditional entry pricing:** the scanner includes Buy around, Max buy, Ask reduction and Entry assessment columns. Defaults are a 5% favorable underlying move at expiry, 25% required net return and 10% independent model haircut; all are adjustable assumptions, not forecasts. The scenario cap is fee-adjusted terminal intrinsic payoff divided by the desired gross return factor. Optional European BSM cap uses explicit or cached underlying historical volatility with configured ModelRate/ModelYield; contract IV inferred from the quote is not used to value the same quote. Recorded references are provisional. Buy around uses a bid-side limit constrained by the cap, not a guaranteed fill. Filters, CSV and ceiling-alert shortcuts are included.


Open `/options` to evaluate every recorded unexpired call and put before filtering. Default: all underlyings, minimum 14 calendar days to expiry, buy-quality score descending. Filter by call/put, moneyness, days, spread, volume, open interest, score, available two-sided book and fresh active quotes. Export the same filtered rows to CSV. The score is a transparent 0–5 contract-quality heuristic (spread 1.25, depth/activity 1, expiry 1, moneyness 1, estimated break-even distance 0.75), not a directional prediction or win probability. Unknown spot factors earn no points, and moneyness filters reject unknown spots. Undated or unsynchronized spot references are explicitly provisional; execution gates remain unchanged. The scanner covers the stored catalog, not contracts absent from the provider/catalog. Save the filter URL as a bookmark for reuse.


**Latest portable release: v0.8.** Read [Quick start](QUICKSTART-v0.8.md) and [remaining-backlog ledger](BACKLOG-v0.8.md) before upgrading. New capabilities include date-stepped research replay, multi-asset walk-forward diagnostics, paper buy/sell limit and stop-limit simulation, partial exits, trailing/expiry alerts, historical IV samples, timeframes, fundamental/event imports, snapshot book history, optional persistent history cache, a signed-manifest verifier and browser workspace controls. Code-level features do not certify provider data or trading profitability. Independent source-lineage declarations are required for live corroboration; no automatic broker orders. Prior gallery screenshots below are older-version demonstrations.


Read the **[detailed engineering backlog](BACKLOG-v0.7.md)**, [quick start](QUICKSTART-v0.7.md) and [validation record](TESTING-v0.7.txt). This release implements the first major intelligence and portfolio slices of that backlog; it is not a completed production trading platform.

- **Research:** risk-aware historical ranking with upside still sortable, fixed-rule chronological holdout validation, decision evidence and contrary evidence. No trade-specific calibrated probabilities.
- **Overview:** persistent instrument catalog, coverage counts, source diagnostics, turnover-ranked tiles, catalog CSV. Catalog fallback supports closed-market discovery.
- **Options:** expiry/strike comparison, OI bars and conditional IV, standalone fee-aware expiry and BSM scenario lab.
- **Portfolio:** separate actual/manual paper entries and full exits, cash P&L, estimated fresh bid marks, open-cost exposure and premium-risk warnings. Local-only, no brokerage connection.
- **Signals:** verified watch-candidate audit ledger, deduplication, observed spot targets/stops and CSV. A target observation is not a trade win.
- **News:** exact-title evidence groups with original dates and links. Optional LLM remains unchanged.
- **Config:** ScoutLimit, OptionScoutLimit and ScoutWorkers control bounded discovery; 0 uses defaults. New pages use existing workspace settings.

The portable build requires no external Go modules. No trade execution, live data claims, or automatic strategy promotion. Actual provider validation and full calibration are still required. CI workflow is supplied but not run on GitHub in this release. Existing screenshots below document previous versions (synthetic demo).

---

# TSE Watchdog v0.6 — modular workspace

## Workspace update

**Watchlists:** bookmark any ticker via its star, create named lists, add private notes, sort and filter, export CSV, and jump to research or price alerts. Settings and lists persist in browser-local storage; export/import JSON for backups.

**Settings:** individual semantic and chart colors, light/dark presets, font family and scale, density, page width, corner radius, chart layers/range, browser refresh interval, page-specific component and column visibility/order, and saved table sorts. Visit a page to discover its components. Local engine config can be edited as JSON and saved with a backup; restart to apply. No API keys in settings.

**Modules:** add, edit or remove declarative manifests in `modules/` without rebuilding. Registry is checked every five seconds in visible tabs. Supports tables, metric cards and text on existing page data. Invalid modules are isolated and reported; no arbitrary executable plugins. See [MODULES.md](MODULES.md) and [Quick start](QUICKSTART-v0.6.md).

Existing technical analysis, alerts, and research safety rules are unchanged. See previous release documentation below. Screenshots use synthetic demo data.

![Watchlists](docs/images/workspace-watchlists.png)

![Page and column customization](docs/images/workspace-settings.png)


See [v0.5 quick start](QUICKSTART-v0.5.md) and [validation report](TESTING-v0.5.txt). The earlier v0.4 screenshots and implementation details below are retained for context.

## Simple research mode (default)

![Simple ranked historical scenarios](docs/images/simple-v05.png)

Ranked dry-run historical upside, typical and adverse scenarios, positive-period frequency and alert links. All screenshots show synthetic demo data. Historical positive periods are not a calibrated trade win probability.

## Advanced research: interactive chart

![Advanced interactive chart and indicator explanations](docs/images/interactive-v05.png)

Zoom, drag, inspect synchronized price/indicator crosshairs, and pin readings. CSV export, persistent one-shot buy/sell/stop alerts and Telegram/browser notification options are documented in the quick start. The underlying provider and independent verification limitations still apply.

---

# TSE Watchdog v0.4 — market intelligence release

Start with [QUICKSTART-v0.4.md](QUICKSTART-v0.4.md) and [ROADMAP.md](ROADMAP.md) for current features and limitations. The historical v0.3.1 documentation below is retained for storage, configuration and prior architecture details; newer release notes supersede it.


Read-only research application for Tehran/IFB equities, purchased calls (ض), and purchased puts (ط). Not an execution system. The primary interface is a compact color-coded watchlist: current underlying, bid/ask, trigger, entry range, move needed, stop, expiry scenario targets, return, R/R, score and illustrative size. No current quotes are bundled. Demo data is explicitly synthetic.

## Feature gallery

Screenshots below are rendered from the actual v0.4 application in **synthetic demo mode**. Prices, scores, and scenarios are illustrative, not live market observations or trading recommendations. No API keys or private trading history are included.

### Automatic market scout

Scans the available universe and ranks equities and options without requiring a ticker first. Compare reference prices, displayed asks, conditional entry zones, required moves, stops, targets and quality scores. Coverage and feed diagnostics remain visible.

![Market scout showing automatically ranked synthetic equity and option candidates](docs/images/market-scout.png)

### Technical regions and indicator charts

Inspect a candidate using color-coded rising, falling and ranging regimes; support and resistance hypotheses; candlesticks; EMA20/50; volume; RSI14; MACD; and the five-session empirical scenario band. The chart separates historical observations from modeled scenarios.

![Technical chart with regime shading, price zones, moving averages, forecast band, volume, RSI and MACD](docs/images/technical-chart.png)

### Forecast validation and historical replay

Read the technical explanation, empirical bear/median/bull cases, walk-forward band coverage and forecast errors against a baseline, and fee-aware fixed-strategy replay. The option valuation panel stays unavailable until explicit model assumptions and suitable quotes are supplied. Scores and historical win rates are not calibrated probabilities of profit.

![Technical explanation, empirical scenarios, historical strategy replay and option valuation panel](docs/images/analysis-models.png)

### Option-chain inspection

Compare related calls and puts, including strike, expiry, multiplier, reported volume, open interest, displayed depth and provider timestamp. Closed-market quotes are not executable.

![Related call and put option contracts with liquidity and contract metadata](docs/images/option-chain.png)

### Live watchlist and graphical help

The compact session scanner groups current price, entry range and required move. Color distinguishes direction and conditional status; explanatory header tooltips and small diagrams help interpret the columns. Collapsible sections retain their state across partial refreshes.

![Live watchlist showing an expanded move-to-entry explanatory tooltip and price-zone diagram](docs/images/live-watchlist-tooltip.png)

### News, disclosures and optional LLM analysis

Browse retrieved headlines and CODAL disclosures, filter by ticker, inspect configured macro feeds and optionally request LLM synthesis. This screenshot deliberately shows the demo's unconfigured state: external feeds and LLM calls are disabled in demo mode. Live provider validation is still outstanding.

![News and catalysts page showing headline filtering, macro prices and optional LLM configuration](docs/images/news-catalysts.png)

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

### Provider access and responsiveness
Shares now renders cached results immediately; refresh and ticker history retrieval run in bounded background workers. The legacy TSETMC exact ticker/daily OHLC endpoints are fallback paths. If the CDN is inaccessible, configure a trusted compatible API gateway via `WATCHDOG_TSETMC_BASE` (full API base URL) or a provider-only HTTP proxy via `WATCHDOG_TSETMC_PROXY` (e.g. `http://127.0.0.1:8081`); restart Watchdog. No bypass of TLS certificate checks. Feed access depends on the local network. Original observation dates are preserved; stale caches are research only. `-mode probe` reports provider connectivity. Trade decisions use the same shared navigation and theme as other pages.

### Closed-market collection and CODAL
Market data is retrieved outside sessions in once/watch/serve modes. Closed-market observations update the persistent catalog, while only in-session snapshots enter the intraday archive; this avoids assigning yesterday's prices to today's trade date. Daily history backfill runs in bounded batches and cached equity histories can support research when the board is unavailable. Live verification still requires fresh active in-session quotes. The CODAL tab maintains a persistent rolling disclosure index with exact ticker search, category filters, original publication date strings and official report/PDF/Excel links. Search uses the public website endpoint (not a documented stable API), sequential requests with a 2-second gap, no captcha bypass. API references: https://github.com/amirziveh/codal-skill (MIT), https://github.com/sepehr071/codal-mcp, https://github.com/dadjoyan/iranquant. Native Go implementation; no third-party source copied. Financial statement numeric extraction and point-in-time scoring are not implemented yet.
