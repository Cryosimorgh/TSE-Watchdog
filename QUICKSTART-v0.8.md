# Watchdog v0.8 quick start

Stop any running v0.7 process before replacing files. Back up your config, archive, alerts, intelligence and workspace files. The release retains existing portable JSONL and additive ledger fields. Do not delete or overwrite your private files. No new Go dependencies in portable mode.

Windows PowerShell:

```powershell
.\watchdog-windows-amd64.exe -mode serve
# Synthetic UI test (separate demo data):
.\watchdog-windows-amd64.exe -demo -mode serve
```

Open http://127.0.0.1:8080/research. New navigation: **Research lab** (`/lab`) and **Paper orders** (`/paper`). The lab supports point-in-time date cutoffs, CSV/JSON export, up to four equities in validation, timeframe and correlation comparisons, historical IV/decay, snapshot history, dated fundamental inputs, calendar, events and stress. Do not treat any of the outputs as a calibrated trade probability.

## Required change for cross-source checks

Real configuration now enforces distinct declared source lineages. Configure the existing independent normalized `SecondaryURL` and `SourceLineage` map (use exact `Source` fields emitted by the providers). Names shown below are placeholders, not provided independent data feeds. A republisher of TSETMC is not a separate origin simply because it has another name.

```json
{"SourceLineage":{"TSETMC":"exchange-feed-origin","actual-authorized-independent-feed":"separately-validated-origin"},"RequireLineage":true}
```

Until both lineages and contemporaneous matching source data are available, paper orders, verified watch-candidate creation, and IV history may have no eligible observations. Ordinary research and single-source price alerts still work under their existing rules. This gate intentionally fails closed; there is no automated broker execution.

## New engine settings (merge into existing config, do not replace it)

- `HistoryCacheDir`: set a writable local folder (e.g. `history-cache`) for a raw daily-history cache. Set `HistoryBatch` to 1–16 for optional incremental collection, every 10 minutes, with 12h per-instrument recency check and one-second pacing. `0` disables background collection; daily lookups may still use/write cache. Cache is revised provider history, not a certified point-in-time dataset.
- `SessionOverrides`: entries like `{ "Date":"2026-12-05", "Source":"operator-entered notice reference", "Closed":true }` (format example, not an actual holiday). For open exceptions set `OpenMinute`/`CloseMinute` to minutes since midnight Tehran. Existing `Holidays` overrides all. Actual official calendar still needs verification.
- `SectorMap`: ticker-to-sector mapping supplied by operator, no invented sectors.
- `CorporateActions`: entries with `Symbol`, `ExDate`, positive `PriceFactor`, `KnownAt` (RFC3339), and `Source`. Price factors are explicit back-adjustment ratios; do not infer from gaps. Use only verified notices. Applies to the lab, not a claim that the live engine uses a certified adjusted series.
- `FundamentalHistory`: entries with `Symbol`, `PeriodEnd`, `KnownAt`, `Source`, optional `EPS`, `EPSBasis` (`annual` or `TTM` to permit P/E), `NAV`, `Revenue`, `Profit`. IRR with consistent accounting units; null means missing. Actual disclosures not bundled.
- `CalendarEvents`: entries with `Title`, `Symbol`, `Kind`, `At` (RFC3339 Tehran offset), and `Source`. Historical event study uses the first recorded open after the event date and later close; not causal impact.
- LLM: existing `WATCHDOG_LLM_API_KEY`, `LLMModel`, `LLMURL`. On News page explicitly request council analysis. Three perspectives from one model; source-index validation does not verify semantic factual accuracy. Never store keys in config, modules or repo.

## Paper orders and alerts

Use `Paper orders` to queue a limit buy by exact catalog instrument ID; future verified ask, matched terms, depth and budget are required. Sell/stop-limit uses an open paper lot and exact ID; after the trigger it still requires a bid at or above limit. Quote observations are hypothetical simulated fills, not guaranteed or real executions. Partial fills conserve entry fees; paper orders expire without assuming settlement. Actual positions are manual records. `Portfolio` now permits partial exits and shows expiry reminders (7, 3, 1, 0 days while running), with optional Telegram delivery if configured. Alerts support a percentage trailing drop from a persistent observed high and a minimum-bid break-even threshold (set the fee-adjusted price yourself). These are not real stop orders.

## Workspace and modules

Ctrl/Cmd+K opens a command palette. Edit panel layout to drag top-level sections or vertically resize; finish to persist. Existing Settings retains appearance, visibility and table settings. Server workspace save/load is explicit and loopback-only; compare revisions before overwrite. Docking and chart notes are browser-local; export previous workspace before changing browsers. In advanced chart, select a candle and add a note, or delete the selected note; use fullscreen chart button. Browser interactions in this release need end-to-end validation.

Drop API v1 JSON files into `modules/compute/`. Two examples are shipped. Operators: `sma`, `return`, `volume_ratio`, `above_sma`, `below_sma`; window 2–200, optional numeric threshold. Read on lab reload, no compile required. This is a bounded declarative extension mechanism, not arbitrary executable Go, JS, WASM or provider plugins.

## Archive maintenance (portable only)

Stop **every** Watchdog process using the archive first. Then optionally:

```powershell
.\watchdog-windows-amd64.exe -mode compact -db watchdog-history.jsonl -retain-days 365
```

Creates a full timestamped backup before replacement, refuses malformed rows, retains both modes and only removes older dated snapshots. No automatic destructive retention. Rebuilds index on next start. Do not run on SQLite. Test on a copy before use.

## Signed manifest verification (optional, not automatic update)

The current release has SHA256 checksums but is not signed by an independently trusted project key. Future publishers can sign the exact UTF-8 bytes of a JSON file containing `{"version":"...","files":{"watchdog-windows-amd64.exe":"<64 hex digest>"}}` with Ed25519. Store public key (32 bytes) and signature (64 bytes) in separate base64 files. Obtain the trusted public key independently of the downloaded release. Verify using:

```powershell
.\watchdog-windows-amd64.exe -mode verify-release -manifest manifest.json -signature signature.txt -pubkey trusted-public-key.txt -artifact watchdog-windows-amd64.exe
```

Verification checks the signature and exact artifact hash. It installs nothing. Never trust a public key delivered by an untrusted release as its own proof of authenticity.

## Build from source

```powershell
$env:CGO_ENABLED = "0"
go test -tags portable ./...
go build -tags portable -trimpath -o watchdog.exe .
```

See BACKLOG-v0.8.md for the complete 35-item reconciliation and acceptance gaps; TESTING-v0.8.txt for measured validation. Native Windows, actual live feeds, SQLite edition, real notifications and LLM API delivery remain unverified.
