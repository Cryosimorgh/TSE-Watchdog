# Workspace modules v1

Watchdog's module folder is a read-only declarative extension interface. Drop a UTF-8 `.json` manifest into `modules/` beside the executable (launch from that directory). `ModuleDir` can point to another folder. Visible browser tabs poll `/api/modules` every five seconds; add, edit or remove a manifest and the module updates without rebuilding or restarting. An invalid file produces a diagnostic in Settings without affecting other modules. An editor should write a temp file then rename it to avoid a partially written manifest being read. Up to 128 regular JSON files, max 64 KiB each. No scripts, Go plugins, remote HTML, shell commands, credentials, or arbitrary file/network access are supported.

```json
{
  "id": "my-option-monitor",
  "title": "Option liquidity",
  "type": "table",
  "source": "report.liquid",
  "pages": ["live"],
  "fields": [
    {"key": "Symbol", "label": "Contract"},
    {"key": "Ask", "label": "Ask (IRR)", "format": "irr"},
    {"key": "Spread", "label": "Spread", "format": "percent"},
    {"key": "Days", "label": "Days remaining", "format": "number"}
  ],
  "limit": 10,
  "order": 20,
  "text": "Scanner report; review quote timestamps before trading."
}
```

`id` must be unique, lowercase ASCII starting with a letter; remaining characters letters, digits, underscores or hyphens. `title` is display text. `pages` accepts `all`, `live`, `research-simple`, `research-advanced`, `ticker-simple`, `ticker-advanced`, `history`, `news`, `alerts`, `bookmarks`. `type` is `table` (rows), `metrics` (first available record, displayed as cards), or `text` (source `static`, no fields). Field keys must exist in the selected source. `format` supports `text`, `number`, `irr`, `percent` (already in percentage points), or `score`. Limits 1–100, default 10. `order` controls initial order among custom modules. Users can subsequently hide and reorder modules in Settings. JSON strings are rendered as text, not HTML. Missing values display a dash; consult data readiness and timestamps. No additional fetching is performed by a module.

## Sources

| Source | Available data |
|---|---|
| `report.rows`, `report.liquid` | Latest live scanner rows; symbol, underlying, kind, spot, bid/ask, entry/trigger, stop, targets, returns, R/R, spread, intrinsic/extrinsic, break-even, contracts, score, days, verification, reason. Original report timestamp and demo label shown. |
| `report.summary` | `At`, `Demo`, `RowCount`, `LiquidCount`. |
| `research.rows` | Ranked historical research rows on the market scout page, including `Outcome.High`, `Outcome.Median`, `Outcome.Low`, `Outcome.Min`, `Outcome.Positive`, `Outcome.Samples` and technical/payoff fields. |
| `ticker.tech` | Selected ticker's historical indicators, newest first: `Date`, `Close`, `Open`, `High`, `Low`, `Volume`, `EMA20`, `EMA50`, `RSI`, `MACD`, `Signal`, `ATR`, `Regime`, `RSIReady`, `MACDReady`. |
| `ticker.outcome` | Selected ticker's ready outcome: `Date`, `Reference`, `Low`, `Median`, `High`, `Min`, `Max`, `Positive`, `WilsonLow`, `WilsonHigh`, `Samples`, `Wins`, `Ready`. |
| `ticker.chain` | Selected ticker's available related option quotes; contract terms, volume and depth. |
| `news.items`, `news.macro` | Items from rendered news page, with source and date. |
| `alerts.rules` | Rendered alert records (no tokens), not orders. |
| `bookmarks` | `Symbol`, `List`, `Note`, `Added`, from local browser lists. |

The exact allowlist is `moduleFields` in `workspace.go`. Example manifests are included. A source may not be present on every page. Research, ticker, news and alert context is the snapshot rendered on the corresponding page; it does not silently refresh as live data. `report.*` updates from `/api/report`. Modules cannot change ranking, place orders, modify risk rules, or call the LLM. The trading engine remains compiled Go; custom computational indicators, custom data-provider adapters and executable strategy plugins require a separate future interface, not these manifests.

## Workspace settings and persistence

Click **Customize this page** or **Settings**. Page profiles separate simple/advanced and ticker/market views. Visit a page first so its rendered components and headers are discovered. Toggle cards, sections and table columns; reorder components within their layout group; set a default column sort. Use the small arrow next to each column header to sort without affecting the header tooltip. Numeric values sort numerically; text uses locale-aware natural sorting, empty cells last. Range and paired values sort on the first displayed number. Original scanner ranking and server CSV export remain unchanged by client-side ordering. Table preferences reapply after live refresh.

Appearance: dark/light presets, individual semantic colors and chart colors, font family/size, row density, page width, corner radius, chart defaults and browser refresh interval. Some intrinsic chart labels and mandatory source/risk warnings are not removable or fully themeable. Settings and named watchlists are browser-local for the address/port, not synchronized with SQLite/JSONL. Export/import the workspace JSON to back them up and move between browsers. Watchlists may include the same ticker in multiple named lists; notes are per list. Prices on the watchlist are report quotes when available, not fetched automatically for every saved ticker. Use the research or alert link to inspect or monitor one.

The local engine configuration editor exposes the known `Config` schema. Load, edit JSON and save, then manually restart. Server validates the configuration and rejects stale revisions, backs up `config.json.bak` (or `<config path>.bak`), and writes the configured file. Demo mode permits export only. It is limited to loopback requests; keep default loopback binding and do not expose through an unauthenticated proxy. Do not put secrets in configuration or modules. Environment-variable API credentials are intentionally excluded. Changing the module directory or operational settings requires restart; changing JSON manifests inside the current directory does not.

### v0.7
`research.rows` adds `RiskRank` (heuristic points, not %). New page identifiers: `overview`, `portfolio`, `signals`, `options`, `options-lab`. Existing module sources and local theme/visibility settings continue to work on these pages; private journal records are deliberately not exposed as generic module datasets. Executable plugins are still unsupported.

## v0.8 bounded computation modules

In `modules/compute/`, drop a JSON API v1 manifest with id, title, version, operator (`sma`, `return`, `volume_ratio`, `above_sma`, `below_sma`), window 2–200 and numeric threshold. See shipped examples. Lab reload reads the registry again. Invalid modules report errors without blocking valid modules. No code execution, ambient permissions, provider/network or risk-gate access. This is not a general WASM/Go plugin runtime.
