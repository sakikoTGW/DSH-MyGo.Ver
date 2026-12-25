param(
 [Parameter(Mandatory=$true)][string] $RuntimeRoot,
 [string] $Go='go'
)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$runtime=(Resolve-Path -LiteralPath $RuntimeRoot).Path
$nodeBin=Join-Path $runtime 'node/bin'
foreach ($required in @('mygo-runtime.json','node/bin/node.exe','node_modules/@deepseek-ai/dsh/lib/profile-boot.js')) {
 if (-not (Test-Path -LiteralPath (Join-Path $runtime $required) -PathType Leaf)) {
  throw "Missing packaged runtime file: $required"
 }
}
if (-not (Get-Command $Go -ErrorAction SilentlyContinue)) {
 . (Join-Path $repo 'ops/go-env.ps1')
}
# The smoke test uses a new temporary state and working directory. Pin both
# executables and modules to the payload, even on a machine with DSH installed.
$env:DSH_MYGO_RUNTIME_ROOT=$runtime
$env:PATH="$nodeBin;$env:PATH"
Push-Location $repo
try {
 Write-Output "Testing unpacked DSH runtime: $runtime"
 $result=& $Go test -mod=readonly -count=1 -timeout=150s -v ./internal/host/dsh -run '^TestInstalledRuntimeKeylessSessionSmoke$'
 $status=$LASTEXITCODE
 $result | Write-Output
 if ($status -ne 0 -or -not ($result -match '^--- PASS: TestInstalledRuntimeKeylessSessionSmoke ')) {
  throw 'The unpacked DSH runtime did not pass the isolated session smoke test.'
 }
} finally {
 Pop-Location
}
