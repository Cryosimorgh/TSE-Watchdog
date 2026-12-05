# TSE Watchdog v0.4 quick start

Extract the Windows package into a folder. Keep your existing `config.json` and history files. If you already use SQLite, the portable executable uses **separate** `watchdog-history.jsonl`; it does not migrate or replace the SQLite database. Stop the previous executable first.

```powershell
.\watchdog-windows-amd64.exe -mode serve
```

Open http://127.0.0.1:8080/research . No ticker entry is required to start a scan. If the exchange is closed the root page redirects to the scout. The automatic scout can take a while on a slow provider connection; it has a bounded request timeout. Results depend on actual provider availability, and fallback coverage is disclosed. Click any candidate to see its price structure, indicators, forecast and backtest panels. `/live` is the original session-specific scanner, `/history` is local history, `/news` is the new news desk. No automatic orders or confirmed buy alerts are enabled.

To inspect the new chart UI with synthetic data:

```powershell
.\watchdog-windows-amd64.exe -demo -mode serve
```

Go to `/research`, select a candidate; `/news` in demo mode deliberately performs no external requests. Demo prices/history are not market observations.

If market board is empty:

```powershell
.\watchdog-windows-amd64.exe -mode probe
```

Expand Feed diagnostics in the research page. Probe prints errors separately and retains successful raw JSON files. Do not post credentials or personal trading data. `PrimaryURL`/`SecondaryURL` can be configured using the normalized schema in README. This release fixes concrete option parser errors, but live TSETMC responses were not reachable in the build environment.

## Optional macro and LLM setup

Copy new fields from `config.example.json` into your **existing** config, rather than replacing your settings. `NewsFeeds` can list authorized RSS/Atom sources. `ScoutSymbols` sets the equity fallback; empty uses the built-in list. `MacroURL` accepts a JSON array such as the following **schema illustration only**, not actual prices:

```json
[{"Name":"USD/IRR","Unit":"IRR per USD","Value":1,"Source":"your authorized provider","URL":"https://example.com/quote","AsOf":"2026-12-01T12:00:00+03:30"}]
```

`ModelRate` and `ModelYield` are optional explicit continuous annual decimal assumptions; null means disabled. The model rejects stale or incompatible input. Do not set arbitrary rates simply to get an IV number.

LLM is off until you specify a model in `config.json` and set a key in your own PowerShell session. `LLMURL` is optional (defaults to OpenAI-compatible chat completions endpoint); only use a trusted HTTPS provider you intend to send the key to. The news page uses the API only when you click Analyze retrieved headlines. It sends source headlines, dates and URLs, not trading history or account data; API charges may apply. Keep the app bound to loopback.

```powershell
$env:WATCHDOG_LLM_API_KEY = 'YOUR_KEY_HERE'
.\watchdog-windows-amd64.exe -mode serve
```

Set `"LLMModel": "your-provider-model-id"` in the local config. Never commit your key or paste it into a chat. Remove the environment variable after use if desired. The adapter does not execute trades or change signals.

## Source build / update

```powershell
$env:CGO_ENABLED = '0'
go test -tags portable ./...
go build -tags portable -trimpath -o watchdog.exe .
.\watchdog.exe -mode serve
```

No `go mod tidy` or module downloads required for portable build. Default SQLite edition still requires the pinned ncruces dependency. For a Git checkout at v0.3.1, copy the contents of the v0.4 source directory over the checkout (do not overwrite your personal config/database), review `git diff` and `git status`, run tests and commit. The full source ZIP is authoritative for this build. See `ROADMAP.md` for all implemented and remaining work.
