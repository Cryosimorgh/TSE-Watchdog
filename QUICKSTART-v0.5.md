# TSE Watchdog v0.5 quick start

Stop the previous executable, then extract the new portable package. Keep your existing config.json, history and SQLite files. The portable build uses JSONL as before. Launch from PowerShell:

```powershell
.\watchdog-windows-amd64.exe -mode serve
```

Open http://127.0.0.1:8080/research . Simple mode is default; Advanced shows full available data, explanations, chart and replay. No ticker required for automatic scouting. Export CSV downloads the ranked result or, for a selected ticker, all retrieved daily records through the selected date (up to 400 provider records), with computed indicators for valid completed traded observations. Live has its own CSV button.

Ranking uses P90 of fee-adjusted, non-overlapping five-traded-observation historical close-to-close returns. The dry run is bounded to 16 equity histories and 10 options selected by turnover/diversification; candidates without >=61 traded bars remain unranked. It is not an exhaustive market scan. Reference closes are not executable quotes. P10/P50/P90, worst observed result, and historical positive-period frequency are not calibrated odds or maximum possible outcomes. Approximate Wilson intervals assume independent observations. Options use their own premium histories; exercise and expiry outcomes require the separate advanced payoff model. Corporate actions, fees beyond the configured estimate, spread and slippage are not fully modeled.

Advanced chart controls: mouse wheel/+/− zoom, drag to pan, history slider, click to pin/unpin, arrow keys inspect, Escape unpins, Reset returns to latest 90 observations. Crosshair follows price, volume, RSI and MACD. Forecast and current support/resistance hypotheses are hidden when panning away from the latest window. Hover/click indicator question marks for definitions.

## Alerts

Open `/alerts` or use an Alert link. Save an exact ticker and lower/upper price levels in IRR. Buy zone monitors ask with depth; sell zone monitors bid with depth. Last-trade buy/sell zones are explicitly price-only. Loss cut below / invalidation above use last trade. For an underlying-based put invalidation choose the underlying ticker and stop-above. Conditions are one-shot, evaluated during configured open sessions on fresh active observations. Alerts save alongside the database as `<db>.alerts.json`. No auto-execution. App must remain running. Browser notifications require permission and an open tab; the page and saved list show triggered conditions even without notification permission. Browser polling is every 15 seconds; underlying provider scans default to 60 seconds. A missed interval, quote outage, queue or gap can delay or prevent detection. The app cannot guarantee a fill or a stop loss.

Optional Telegram delivery:

```powershell
$env:TELEGRAM_BOT_TOKEN = 'YOUR_TOKEN'
$env:TELEGRAM_CHAT_ID = 'YOUR_CHAT_ID'
.\watchdog-windows-amd64.exe -mode serve
```

Do not commit tokens, config, history or alerts. Telegram sends single-source price observations, not buy/sell recommendations. Delivery retries pending alerts on subsequent configured sessions (possible duplicate on delivery acknowledgement failure). Freshness and session checks remain separate from research. For built-in TSETMC, a bounded direct quote fallback checks up to eight missing/undated monitored symbols per scan; options require known active expiry terms; buy/sell book alerts need dated depth. Undated or missing information fails closed. Last-trade rules may work when book timestamps are absent. Provider schema/network and Telegram live delivery are unverified in this build environment.

For a demo use `-demo -mode serve`; real notifications and changes to live alert rules are disabled. Build from source: `go test -tags portable ./...` and `go build -tags portable -o watchdog.exe .` with CGO_ENABLED=0. No module downloads required for portable builds. Keep localhost binding; there is no full authentication system.
