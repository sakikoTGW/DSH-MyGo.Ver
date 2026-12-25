param([switch]$BuildOnly)
$ErrorActionPreference = 'Stop'
$workspace = Split-Path -Parent $PSScriptRoot
. (Join-Path $workspace 'ops\go-env.ps1')
$buildDir = Join-Path $workspace '.research\builds'
$stateDir = Join-Path $workspace '.research\plugin-sandbox'
New-Item -ItemType Directory -Force -Path $buildDir, $stateDir | Out-Null
$executable = Join-Path $buildDir ('plugin-sandbox-{0}.exe' -f (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
$arguments = @('build', '-trimpath', '-ldflags', '-s -w -H windowsgui -X github.com/egoist/mygo.production=1', '-o', $executable, './cmd/plugin-sandbox')
Push-Location $workspace
try {
    & go @arguments
    if ($LASTEXITCODE -ne 0) { throw "Sandbox build failed: $LASTEXITCODE" }
    Set-MyGoExecutableIntegrity $executable
} finally {
    Pop-Location
}
if ($BuildOnly) { Write-Output "Built: $executable"; exit 0 }
$socket = Join-Path $stateDir 'automation.sock'
$previousAutomation = $env:MYGO_AUTOMATION
try {
    $env:MYGO_AUTOMATION = $socket
    $launch = New-Object System.Diagnostics.ProcessStartInfo
    $launch.FileName = $executable
    $launch.Arguments = ('-state "{0}"' -f $stateDir)
    $launch.WorkingDirectory = $workspace
    # ShellExecute inherits the native environment without rebuilding PS5's
    # case-insensitive dictionary (NO_PROXY/no_proxy can both be present).
    $launch.UseShellExecute = $true
    $process = [System.Diagnostics.Process]::Start($launch)
    Write-Output "Sandbox PID: $($process.Id)"
    Write-Output "Data directory: $stateDir"
    Write-Output "Automation: $socket"
} finally {
    $env:MYGO_AUTOMATION = $previousAutomation
}
