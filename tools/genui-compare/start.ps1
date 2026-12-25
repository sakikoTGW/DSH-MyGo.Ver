param([switch]$NoBuild)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
Push-Location $root
try {
    if (-not $NoBuild) {
        if (-not (Test-Path '.tmp\dsh-genui\src\client\embed.ts')) {
            throw 'The pinned official dsh-genui source is missing from .tmp\dsh-genui. Restore the v0.17.0 comparison dependency before building; no substitute renderer will be used.'
        }
        & bun tools/genui-compare/build.mjs
        if ($LASTEXITCODE) { throw 'Official reference build failed.' }
        & (Join-Path $PSScriptRoot 'wasm.ps1')
        if ($LASTEXITCODE) { throw 'Native MyGo WASM build failed.' }
        if (-not (Test-Path '.tmp\genui-catalog\assets\sample.mp4')) {
            & (Join-Path $PSScriptRoot 'media.ps1')
            if ($LASTEXITCODE) { throw 'Comparison media generation failed.' }
        }
    }
    try {
        $existing = Invoke-RestMethod 'http://127.0.0.1:3093/catalog.json' -TimeoutSec 2
        if (@($existing).Count -eq 65) {
            Write-Host 'Comparison already running: http://127.0.0.1:3093/components.html (reload for rebuilt assets)'
            return
        }
    } catch { }
    & bun tools/genui-compare/serve.mjs
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
