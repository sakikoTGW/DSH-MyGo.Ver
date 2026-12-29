param([switch]$Run)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'go-env.ps1')
$out = Join-Path $workspaceRoot '.research\builds\crychic'
$previousFlags = $env:GOFLAGS
try {
    $env:GOFLAGS += ' -tags=dsh_reference'
    $exe = Invoke-MyGoBuild -Name 'DSH-CRYCHIC' -Development -OutputDirectory $out
} finally {
    $env:GOFLAGS = $previousFlags
}
Write-Output $exe
if ($Run) {
    . (Join-Path $PSScriptRoot 'dev-runtime.ps1')
    $runtimeArgs = Get-MyGoDevRuntimeArguments -Root $workspaceRoot -PrepareDesktop
    Start-Process -FilePath $exe -ArgumentList $runtimeArgs -WorkingDirectory $out
}
