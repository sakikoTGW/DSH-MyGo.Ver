# Per-shell Go environment for this workspace. Dot-source it first:
#   . .\ops\go-env.ps1
# Every agent shell needs it: the machine's default Go/TEMP are not writable
# from confined processes, so builds use the workspace toolchain and caches.

$workspaceRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $workspaceRoot 'scripts\windows-executable-integrity.ps1')
$env:GOTOOLCHAIN = 'local'
$env:GOMODCACHE = Join-Path $workspaceRoot '.research\windows-probe\go-mod'
$env:GOCACHE = Join-Path $workspaceRoot '.research\go-build'
$env:GOPATH = Join-Path $workspaceRoot '.research\go-path'
$env:GOPROXY = 'off'
$env:GOFLAGS = '-mod=mod'
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:TEMP = Join-Path $workspaceRoot '.research\tmp'
$env:TMP = $env:TEMP
$env:PATH = "$(Join-Path $workspaceRoot '.research\windows-probe\toolchain-950351860e524ba29a6aa554cf2e6127\go\bin');$env:PATH"
$env:MYGO_GO_ROOT = Join-Path $workspaceRoot '.research\windows-probe\toolchain-950351860e524ba29a6aa554cf2e6127\go'
$env:MYGO_DRIVER = Join-Path $workspaceRoot '.research\windows-probe\mygo-automation.exe'
New-Item -ItemType Directory -Force -Path $env:TEMP | Out-Null

function global:Invoke-MyGoBuild {
    <#
    .SYNOPSIS
    Builds the workspace into a path owned by the caller.
    .DESCRIPTION
    Agents never write dist\*.exe; they build into .research\builds\<name>.exe.
    The canonical dist binaries are produced only by the build lock holder.
    #>
    param(
        [string]$Name = 'agent',
        [switch]$Automation,
        [switch]$Canonical,
        [switch]$Development,
        [string]$OutputDirectory = ''
    )
    $outDir = if ($OutputDirectory) { $OutputDirectory } elseif ($Canonical) { Join-Path $workspaceRoot 'dist' } else { Join-Path $workspaceRoot '.research\builds' }
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    $suffix = if ($Automation) { '-automation' } else { '' }
    $output = if ($Canonical) {
        if ($Automation) { Join-Path $outDir 'DSH-MyGo-automation.exe' } else { Join-Path $outDir 'DSH-MyGo.exe' }
    } else {
        Join-Path $outDir "$Name$suffix.exe"
    }
    $buildClock = [Diagnostics.Stopwatch]::StartNew()
    Push-Location $workspaceRoot
    try {
        if ($Automation) {
            & go build -tags e2e -o $output ./cmd/dsh-mygo 2>&1 | ForEach-Object { Write-Host $_ }
        } else {
            $buildArguments = @('build', '-trimpath', '-ldflags', '-s -w -H windowsgui -X github.com/egoist/mygo.production=1')
            # This large UI package takes much longer to inline after each edit.
            # Keep its normal optimizations in release and automation builds.
            if ($Development) { $buildArguments += '-gcflags=dsh-mygo/internal/app=-l' }
            $buildArguments += @('-o', $output, './cmd/dsh-mygo')
            & go @buildArguments 2>&1 | ForEach-Object { Write-Host $_ }
        }
        $code = $LASTEXITCODE
        if ($Development) { Write-Host ('compile: {0:N2}s' -f $buildClock.Elapsed.TotalSeconds) }
        if ($code -eq 0) {
            Set-MyGoExecutableIntegrity $output
            $buildClock.Restart()
            $nativeCache = $env:LOCALAPPDATA
            try {
                $env:LOCALAPPDATA = Join-Path $workspaceRoot '.research\native-cache'
                & go run ./tools/terminal-library $outDir 2>&1 | ForEach-Object { Write-Host $_ }
                $code = $LASTEXITCODE
            } finally {
                $env:LOCALAPPDATA = $nativeCache
            }
            if ($Development) { Write-Host ('terminal library: {0:N2}s' -f $buildClock.Elapsed.TotalSeconds) }
            if ($code -eq 0) { & (Join-Path $workspaceRoot 'scripts/stage-genui-licenses.ps1') -Destination $outDir | Out-Null }
        }
    } finally {
        Pop-Location
    }
    if ($code -ne 0) { throw "build failed with exit code $code" }
    $output
}
