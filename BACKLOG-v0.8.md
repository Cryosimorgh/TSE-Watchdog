# TSE Watchdog v0.8 — Remaining-backlog implementation ledger

This file reconciles the 35 unchecked items in the preceding 50/85 checklist. Status meanings: **Implemented** = a working code-level feature, tested with fixtures unless stated otherwise. **Partial** = a working bounded subset; the listed acceptance gap is not met. **Blocked** = an external dependency or validation requirement prevents responsible completion. These statuses are not evidence of profitability or production readiness. See `BACKLOG-v0.7.md` for original detailed acceptance requirements. None of the features executes broker orders.

## A. Data infrastructure (5)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Independent provider integration | Partial | Existing normalized HTTPS feed adapters now require declared different source lineages and consistent IDs/terms/books. Actual independence, provider payload and broker agreement still require authorized providers. Source declarations alone do not establish independent origin. |
| Official trading calendar | Partial | `SessionOverrides` supports dated closed/early-close/open exceptions with source reference; used by session and completed-bar gates. Official automatic calendar ingestion and suspension validation remain. |
| Corporate-action-adjusted history | Partial | `CorporateActions` imports known-at timestamps and explicit adjustment factors; research lab keeps raw data separate and excludes future-known adjustments. No automatic exchange corporate-action feed or full point-in-time revision dataset; historical replay is not certified adjusted data. |
| Historical order-book collection | Partial | Existing archived snapshot data now indexed by day/mode and visualized as sampled top-of-book history, imbalance, depth changes, volume changes and approximate same-time volume. Full L2 snapshots, sequence gaps, cancellations, queue duration and transaction-level sides not supplied. |
| Historical fundamental database | Partial | `FundamentalHistory` imports dated EPS basis, NAV, revenue and profit; as-of retrieval, annual/TTM EPS ratio, NAV premium/discount and margins. No automatic historical CODAL statement ingestion or revision validation. |

Additional completed infrastructure: optional persistent raw daily-history cache, bounded incremental collector, persistent cursor, per-instrument ID, source and retrieval time; capped 2,000 daily records per ID. Archive reads use in-memory byte offsets rebuilt on startup. Explicit offline compaction preserves original backup. No certified full-universe history.

## B. Trading intelligence (3)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Intraday accumulation detection | Partial | Top-of-book imbalance, VWAP when turnover/volume is consistent with daily bounds, sampled depth and volume changes, same-time volume ratio. None is proof of accumulation, selling exhaustion, or queue absorption; require sequence/trade-side feed and validation. |
| Sector rotation | Partial | Configured sector map and dated equal-weight return, breadth and turnover tiles; cannot infer net flows or rotation from turnover. Real sector mapping and dated flow series needed. |
| Multi-timeframe candle analysis | Partial | Completed daily, Tehran Saturday-start weekly and Gregorian monthly resampling, RSI/trend/return comparisons, last incomplete bucket excluded. Intraday true OHLC bars unavailable; archive samples are not candles. |

## C. Prediction and validation (4)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Calibrated trade probability | Blocked | Still withheld. Need sufficiently large independent point-in-time datasets, executable bid/ask outcomes, fees, settlement and untouched prospective validation; positive-frequency statistics are not probability of winning today's trade. |
| Multi-asset walk-forward validation | Implemented | Up to four equities, three fixed strategies, common date-based expanding folds, labels ending before training cutoff, no cross-boundary test exits, 0.1% assumed each-side slippage plus fees, final diagnostic fold, reliability bins, Brier/log loss and sample counts. Preliminary research only; no strategy tuning or model promotion. |
| Model drift detection | Partial | First-vs-final held-out Brier change with ≥20 samples in each; sample and correlation caveats. Persistent rolling prospective monitoring, significance, promotion/rollback thresholds remain. |
| Historical execution replay | Partial | Date-stepped as-of research replay, conditional next-open trades, slippage, fees and CSV. Actual queue/limit historical execution, options expiry settlement, replay across a complete survivorship-free universe and fully automated continuous replay are not available. |

## D. Portfolio and signal tracking (4)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Trailing stops | Implemented | Persistent high-water mark, threshold percentage, fresh session quote checks, restart persistence, alert only. Break-even bid alerts and persistent option expiry reminders also included. No guarantee of execution. |
| Partial profit-taking | Implemented | Manual partial closes allocate entry fees pro rata. Simulated sell orders support partial fills, quantity reservation, limit and stop-limit activation. Actual trades are recorded manually only. |
| Automatic simulated fills | Implemented | Explicit paper limit entries and exits use a later fresh, source-corroborated exact-ID book; conservative worse-of-two price, min depth, persisted consumption, partial quantities, fees, per-order/underlying full-cash risk cap, deadline and expiry cancellation. These are hypothetical fills, not actual orders or verified historical execution. No settlement inferred. |
| Portfolio correlation and Greeks | Partial | Pairwise aligned-date log-return correlation; conditional option Greeks and spot/IV stress per position and grouped by underlying/book. Complete group totals withheld if inputs missing. Full portfolio correlation matrix, multi-leg margin/hedges and joint risk model remain. |

## E. Options intelligence (4)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| IV surface | Partial | Observed strike/expiry IV grid with explicit unavailable cells and reported OI, no fabricated interpolation. A fully interactive surface and independently certified inputs remain. |
| IV rank and historical volatility | Implemented | Annualized 20-day realized volatility, one source-corroborated daily IV sample per exact contract with supplied rate/yield assumptions; contract-local rank/percentile ≥20 observations, OI change when both observations exist; bounded storage. Do not equate with cross-series 52-week IV rank. |
| Theta decay curve | Implemented | Tabulated constant-spot/constant-IV European model scenario from present duration to expiry, with inputs gated on synchronized quotes. No prediction of future premium. |
| Rollover recommendations | Partial | Same-underlying, same strike/type/multiplier, later expiry candidate comparison with active, fresh, narrow spread and sufficient depth, fee-adjusted cash difference. Not a recommendation; actual settlement, independent validation and alternative-strike optimization remain. |

## F. News and market intelligence (5)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Numerical macro feed validation | Partial | Existing normalized macro adapter validates name, source, unit, positive numerical value and timestamps. No authorized FX/copper/gold provider is bundled; exact instruments/units/freshness and lineage require validation. |
| Economic event calendar | Implemented | Operator-supplied dated, sourced events stored in validated config and displayed in lab. Automatic official releases ingestion not claimed. |
| Event impact modeling | Partial | Observed event-window returns and aligned benchmark comparison from supplied event timestamps; cannot infer causality, future event impact, or calibrated estimates. |
| LLM analytical council | Partial | Optional explicit paid action requests three structured perspectives in one call; schema, allowed roles and source indexes validated, URLs tied to retrieved items, no impact on trade gates. Not three independent models; semantic accuracy and actual API delivery untested. |
| Historical event comparison | Implemented | Event-window comparisons for supplied events, first recorded open after event date to fifth subsequent close, benchmark only on matched dates, no future bars in replay. Sources and limitations visible. |

## G. Extensibility and workspace (6)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Computational plugin interface | Partial | `modules/compute/*.json` API-versioned declarative SMA, return, relative-volume and above/below SMA conditions. Manifest validation, bounded windows, limits and errors, reload on request. No arbitrary code execution or network, no full typed strategy/provider API. |
| Sandboxed strategy plugins | Partial | Restricted declarative calculation and threshold conditions only; no native plugin or WASM runtime. Arbitrary custom strategy logic, dependency graph and resource isolation still needed. No module can bypass core gates. |
| Hot-swappable provider plugins | Blocked | No executable provider runtime. Existing normalized providers and restart-only config remain; arbitrary provider modules would need isolated process/WASM and genuine provider contracts. |
| Dockable and resizable workspace | Partial | Opt-in top-level panel drag reordering and vertical resize, persisted browser state, chart fullscreen and chart-date annotations. Not a full multi-window dock manager; docking/annotations remain browser-local and may differ from previous page-order settings. Browser interactions not end-to-end tested in this release. |
| Command palette | Implemented | Ctrl/Cmd+K navigation/search to ticker, button access, native dialog. JS syntax validated; browser behavior still requires testing. |
| Server-side workspace synchronization | Implemented | Explicit save/load server backup, loopback-only, versioned data, revision conflict detection, atomic writes and backup, browser sanitization on load. Not automatic cross-device sync, no remote authentication. |

## H. Infrastructure and release (4)

| Item | Status | Delivered / remaining acceptance requirement |
|---|---|---|
| Database migrations and retention | Partial | Backward-compatible additive JSON fields, in-memory archive index and offline portable JSONL compaction with original backup, fixture tests. Existing JSONL and ledger schemas retained; full SQLite migration/index/retention and corruption recovery tooling not complete. |
| Live provider certification | Blocked | No actual provider/broker verification in this environment; do not represent simulated fixtures as actual market validation. |
| Native Windows validation | Blocked | Windows cross-compiled; native Windows CI job configured but not executed here. |
| Signed automatic updates | Partial | Offline Ed25519 signed-manifest + SHA256 artifact verifier, tamper test. No production signing key or signed release, no automatic installation or updater. Current package checksums are integrity checks only. |

## Practical acceptance gates before production trading signals

1. Acquire and verify actual timestamped source payloads, lineage, contract specs, trading permissions and official calendar. Populate configuration with actual source names and references. `RequireLineage` is enforced for real configurations.
2. Capture historical independently validated order books, trade events, corporate actions, filings, macro and sector data. Compare against broker execution conditions, fees, limits and settlement.
3. Run multi-asset and prospective simulation for a sufficiently large number of independent samples; record fills and outcomes with model version, cost and uncertainty. Keep probability withheld until this is achieved. Do not optimize using final holdout.
4. Test native Windows, end-to-end browser UI, notification delivery and external LLM with credentials. Validate backup/restore on actual user archives.
5. Publish and test CI artifacts via authorized repository workflow. Sign releases with the owner's trusted private key, distribute verification key separately; only then design safe automatic updates. Complete sandbox runtime before admitting arbitrary computational/provider code.
