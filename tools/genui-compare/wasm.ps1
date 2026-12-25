$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '..\..\ops\go-env.ps1')
gofmt -w internal/features/genui/render.go cmd/genui-browser/main_js.go cmd/genui-browser/main_other.go
if ($LASTEXITCODE) { exit $LASTEXITCODE }
$env:GOOS = 'js'
$env:GOARCH = 'wasm'
go build -o .tmp/genui-catalog/native.wasm ./cmd/genui-browser
if ($LASTEXITCODE) { exit $LASTEXITCODE }
Copy-Item (Join-Path (go env GOROOT) 'lib/wasm/wasm_exec.js') .tmp/genui-catalog/wasm_exec.js -Force
Get-Item .tmp/genui-catalog/native.wasm | Select-Object Name,Length
