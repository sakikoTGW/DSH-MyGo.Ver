param(
 [string] $Go='go',
 [string] $Version='dev',
 [string] $UpdateURL=$env:DSH_MYGO_APP_UPDATE_URL,
 [string] $OutputDir='',
 [string] $RuntimeSource='',
 [string] $NodeSource='',
 [ValidateSet('','stable','nightly')][string] $DefaultUpdateChannel='',
 [switch] $Automation
)
$ErrorActionPreference='Stop'
$root=Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $root
try {
 if (Test-Path -LiteralPath (Join-Path $root 'ops/go-env.ps1')) { . (Join-Path $root 'ops/go-env.ps1') }
 $env:GOCACHE=Join-Path $root '.cache/go-build'
 if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Version may contain only letters, digits, dot, plus and hyphen.' }
 if ($UpdateURL -match '[\s"'']') { throw 'UpdateURL must be a URL without whitespace or quotes.' }
 $env:CGO_ENABLED='0'; $env:GOOS='windows'; $env:GOARCH='amd64'
 if ($OutputDir -eq '') { $OutputDir=Join-Path $root 'dist' }
 $OutputDir=[IO.Path]::GetFullPath($OutputDir)
 New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
 $output=Join-Path $OutputDir $(if ($Automation) {'DSH-MyGo-automation.exe'} else {'DSH-MyGo.exe'})
 $flags="-s -w -X dsh-mygo/internal/app.appVersion=$Version -X dsh-mygo/internal/app.defaultAppUpdateURL=$UpdateURL -X github.com/egoist/mygo.production=1"
 if ($DefaultUpdateChannel) { $flags+=" -X dsh-mygo/internal/app.defaultUpdateChannel=$DefaultUpdateChannel" }
 if (-not $Automation) { $flags+=' -H windowsgui' }
 if ($Automation) { & $Go build -trimpath -tags e2e -ldflags $flags -o $output ./cmd/dsh-mygo } else { & $Go build -trimpath -ldflags $flags -o $output ./cmd/dsh-mygo }
 if ($LASTEXITCODE -ne 0) { throw "Go build failed with exit code $LASTEXITCODE." }
 Set-MyGoExecutableIntegrity $output
 $nativeCache=$env:LOCALAPPDATA
 try {
  $env:LOCALAPPDATA=Join-Path $root ".research/native-cache"
  & $Go run ./tools/terminal-library $OutputDir
  if ($LASTEXITCODE -ne 0) { throw "Terminal library staging failed with exit code $LASTEXITCODE." }
 } finally { $env:LOCALAPPDATA=$nativeCache }
 & (Join-Path $PSScriptRoot 'stage-genui-licenses.ps1') -Destination $OutputDir | Out-Null
 if ($RuntimeSource -or $NodeSource) {
  if (-not $RuntimeSource -or -not $NodeSource -or $Automation) { throw 'A production bundle requires both RuntimeSource and NodeSource.' }
  & (Join-Path $PSScriptRoot 'stage-runtime.ps1') -Target 'windows-amd64' -RuntimeSource $RuntimeSource -NodeSource $NodeSource -Destination (Join-Path $OutputDir 'runtime') | Out-Host
  & (Join-Path $PSScriptRoot 'build-bundle.ps1') -PayloadRoot $OutputDir -Destination ($OutputDir+'-bundle.zip') -Version $Version -Target 'windows-amd64' -UpdateURL $UpdateURL | Out-Host
 }
 Get-Item -LiteralPath $output | Select-Object FullName,Length
} finally { Pop-Location }
