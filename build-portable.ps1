$ErrorActionPreference = 'Stop'
$env:CGO_ENABLED = '0'
$env:GOTOOLCHAIN = 'local'
go test -tags portable ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
go build -tags portable -trimpath -o watchdog.exe .
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
