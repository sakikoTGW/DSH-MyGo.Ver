param([string]$Output = '.tmp/genui-interaction-proof/current')
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
Push-Location $root
try {
    . (Join-Path $PSScriptRoot '..\..\ops\go-env.ps1')
    $out = [IO.Path]::GetFullPath((Join-Path $root $Output))
    New-Item -ItemType Directory -Force -Path $out | Out-Null
    $env:GENUI_INTERACTION_PLAN = Join-Path $out 'plan.json'
    go test ./internal/features/genui -run '^TestInteractionBrowserPlan$' -count=1
    if ($LASTEXITCODE) { exit $LASTEXITCODE }
    $env:GENUI_CONTROL_PROOF_DIR = $out
    $env:GENUI_CONTROL_SUITE = 'interactions'
    node tools/genui-compare/verify-controls.mjs
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
