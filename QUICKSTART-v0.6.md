# TSE Watchdog v0.6 — modular workspace

Stop the old executable. Extract the package and retain your existing `config.json`, history and alert files. Launch from the package directory so `modules/` is available.

```powershell
.\watchdog-windows-amd64.exe -mode serve
```

Open http://127.0.0.1:8080/research . For a synthetic, offline demonstration add `-demo`. Default listener is localhost only; do not expose this app publicly.

- ☆ beside a ticker: save to one or more named lists. Use **Watchlists** to add, remove, rename, filter, add notes, export CSV or open a ticker/alert.
- ↕ beside a table heading: sort ascending/descending. Question-mark tooltips remain independent.
- **Settings**: palette, colors, typography, row density, chart settings, per-page module/card/column visibility and ordering, saved sorts, backup/import JSON, and a local engine config JSON editor (save + restart).
- `modules/`: add/edit/remove a manifest; visible browser tabs refresh registry every five seconds. Examples included. See MODULES.md.
- Preserve your local browser address/port to retain preferences, or export/import workspace JSON. Existing v0.5 alert rules and history are separate and unchanged.

Portable build from source: `go test -tags portable ./...`, `go build -tags portable -o watchdog.exe .` with `CGO_ENABLED=0`. No external module downloads are required for this build. Default SQLite edition retains ncruces and requires downloaded modules; not validated in this environment. The app does not place orders.
