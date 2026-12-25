param(
 [ValidateSet('fresh','update','run','serve','stop','status')][string] $Action='fresh',
 [string] $Version='',
 [string] $Root='',
 [int] $Port=8765,
 [string] $Runtime=$env:DSH_MYGO_RUNTIME,
 [string] $Node=$env:DSH_MYGO_NODE,
 [switch] $Reset,
 [switch] $NoLaunch,
 [switch] $CheckUpdate,
 [switch] $Automation,
 [string] $Go='go'
)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
if (-not $Root) { $Root=Join-Path $repo '.research/test-channel' }
$Root=[IO.Path]::GetFullPath($Root)
$AppDir=Join-Path $Root 'app'
$AppExe=Join-Path $AppDir 'DSH-MyGo.exe'
$FeedDir=Join-Path $Root 'feed'
$DataDir=Join-Path $Root 'data'
$FeedPID=Join-Path $Root 'feed.pid'
$FeedLog=Join-Path $Root 'feed.log'
$FeedURL="http://127.0.0.1:$Port/latest.json"
$AppName='DSH-MyGo-Test'

function Resolve-Runtime {
 if ($Runtime) { return (Resolve-Path -LiteralPath $Runtime).Path }
 $candidates=@(Get-ChildItem 'E:\DSH-Tauri-data\dependencies' -Directory -Filter 'dsh-*' -ErrorAction SilentlyContinue | Sort-Object Name -Descending)
 foreach ($candidate in $candidates) {
  if (Test-Path -LiteralPath (Join-Path $candidate.FullName 'node_modules/@deepseek-ai/dsh/lib/profile-boot.js')) { return $candidate.FullName }
 }
 throw 'Pass -Runtime or set DSH_MYGO_RUNTIME to an installed DSH SDK root.'
}
function Resolve-Node {
 if ($Node) { return (Resolve-Path -LiteralPath $Node).Path }
 $command=Get-Command node.exe -ErrorAction SilentlyContinue
 if ($command) { return $command.Source }
 throw 'Pass -Node or set DSH_MYGO_NODE to node.exe.'
}
function Get-TestProcesses {
 @(Get-CimInstance Win32_Process -Filter "Name='DSH-MyGo.exe'" -ErrorAction SilentlyContinue | Where-Object { $_.ExecutablePath -and $_.ExecutablePath -ieq $AppExe })
}
function Stop-Feed {
 if (-not (Test-Path -LiteralPath $FeedPID)) { return }
 $id=[int](Get-Content -LiteralPath $FeedPID -Raw)
 $process=Get-Process -Id $id -ErrorAction SilentlyContinue
 if ($process) { Stop-Process -Id $id -Force }
 Remove-Item -LiteralPath $FeedPID -Force -ErrorAction SilentlyContinue
}
function Start-Feed {
 if (Test-Path -LiteralPath $FeedPID) {
  $id=[int](Get-Content -LiteralPath $FeedPID -Raw)
  if (Get-Process -Id $id -ErrorAction SilentlyContinue) {
   Write-Output "test feed already running: $FeedURL"
   return
  }
  Remove-Item -LiteralPath $FeedPID -Force -ErrorAction SilentlyContinue
 }
 New-Item -ItemType Directory -Path $FeedDir -Force | Out-Null
 Remove-Item -LiteralPath $FeedPID -Force -ErrorAction SilentlyContinue
 $node=Resolve-Node
 $feedArgs='"{0}" --dir "{1}" --port {2} --pid-file "{3}"' -f (Join-Path $PSScriptRoot 'local-release-feed.mjs'),$FeedDir,$Port,$FeedPID
 $process=Start-Process -FilePath $node -ArgumentList $feedArgs -PassThru -WindowStyle Hidden -RedirectStandardOutput $FeedLog -RedirectStandardError ($FeedLog+'.err')
 Start-Sleep -Milliseconds 700
 if ($process.HasExited) {
  throw "local feed exited: $(Get-Content -LiteralPath ($FeedLog+'.err') -Raw -ErrorAction SilentlyContinue)"
 }
 if (-not (Test-Path -LiteralPath $FeedPID)) { throw "local feed did not publish its pid file: $FeedPID" }
 Write-Output "test feed: $FeedURL"
}
function Build-TestShell([string]$Destination,[string]$BuildVersion,[switch]$E2E) {
 if (Test-Path -LiteralPath $Destination) { Remove-Item -LiteralPath $Destination -Recurse -Force }
 New-Item -ItemType Directory -Path $Destination -Force | Out-Null
 $arguments=@('-NoProfile','-ExecutionPolicy','Bypass','-File',(Join-Path $PSScriptRoot 'build-windows.ps1'),'-Go',$Go,'-Version',$BuildVersion,'-UpdateURL',$FeedURL,'-OutputDir',$Destination)
 if ($E2E) { $arguments+='-Automation' }
 & powershell.exe @arguments | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "test shell build failed with exit code $LASTEXITCODE" }
 if ($E2E) {
  $automation=Join-Path $Destination 'DSH-MyGo-automation.exe'
  if (-not (Test-Path -LiteralPath $automation)) { throw "automation shell is missing: $automation" }
  Move-Item -LiteralPath $automation -Destination (Join-Path $Destination 'DSH-MyGo.exe') -Force
 }
}
function Write-Feed([string]$FeedVersion,[string]$Executable) {
 $name="DSH-MyGo-$FeedVersion.exe"
 $target=Join-Path $FeedDir $name
 Get-ChildItem -LiteralPath $FeedDir -Filter 'DSH-MyGo-*.exe' -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -ne $name } | Remove-Item -Force -ErrorAction SilentlyContinue
 Copy-Item -LiteralPath $Executable -Destination $target -Force
 $manifest=[ordered]@{
  product='DSH-MyGo'
  format='shell'
  target='windows-amd64'
  version=$FeedVersion
  url="http://127.0.0.1:$Port/$name"
  sha256=(Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant()
  size=(Get-Item -LiteralPath $target).Length
  notes="DSH-MyGo 本地测试版 $FeedVersion"
 }
 $json=$manifest | ConvertTo-Json
 [IO.File]::WriteAllText((Join-Path $FeedDir 'latest.json'),$json,(New-Object Text.UTF8Encoding($true)))
 Write-Output "feed manifest: $FeedVersion ($($manifest.size) bytes)"
}
function Start-TestApp {
 $running=Get-TestProcesses
 if ($running) { Write-Output "test app already running: pid=$($running[0].ProcessId)"; return }
 $runtimeRoot=Resolve-Runtime
 $nodePath=Resolve-Node
 New-Item -ItemType Directory -Path $DataDir -Force | Out-Null
 $oldName=$env:DSH_MYGO_APP_NAME
 $oldData=$env:DSH_MYGO_DATA
 $oldSocket=$env:MYGO_AUTOMATION
 $oldSession=$env:MYGO_AUTOMATION_SESSION
 $env:DSH_MYGO_APP_NAME=$AppName
 $env:DSH_MYGO_DATA=$DataDir
 if ($Automation) {
  $env:MYGO_AUTOMATION=Join-Path $Root 'app.sock'
  $env:MYGO_AUTOMATION_SESSION='dsh-mygo-test'
 }
 try {
  $launchLine='-runtime "{0}" -node "{1}" -state "{2}"' -f $runtimeRoot,$nodePath,$DataDir
  if ($CheckUpdate) { $launchLine+=' -check-update' }
  $process=Start-Process -FilePath $AppExe -ArgumentList $launchLine -PassThru -RedirectStandardOutput (Join-Path $Root 'app.log') -RedirectStandardError (Join-Path $Root 'app.log.err')
 } finally {
  $env:DSH_MYGO_APP_NAME=$oldName
  $env:DSH_MYGO_DATA=$oldData
  $env:MYGO_AUTOMATION=$oldSocket
  $env:MYGO_AUTOMATION_SESSION=$oldSession
 }
 Write-Output "test app: pid=$($process.Id) data=$DataDir runtime=$runtimeRoot"
}

New-Item -ItemType Directory -Path $Root,$FeedDir,$DataDir -Force | Out-Null
if (-not $Version) { $Version='0.0.0-test.'+(Get-Date -Format 'yyyyMMddHHmmss') }

switch ($Action) {
 'fresh' {
  if (Get-TestProcesses) { throw "test app is running; run -Action stop first" }
  $build=Join-Path $Root ('.build-'+[guid]::NewGuid().ToString('N'))
  try {
   Build-TestShell -Destination $build -BuildVersion $Version -E2E:$Automation
   if ($Reset -and (Test-Path -LiteralPath $DataDir)) { Remove-Item -LiteralPath $DataDir -Recurse -Force }
   if (Test-Path -LiteralPath $AppDir) { Remove-Item -LiteralPath $AppDir -Recurse -Force }
   Move-Item -LiteralPath $build -Destination $AppDir
  } finally {
   if (Test-Path -LiteralPath $build) { Remove-Item -LiteralPath $build -Recurse -Force }
  }
  Write-Feed -FeedVersion $Version -Executable $AppExe
  Start-Feed
  if (-not $NoLaunch) { Start-TestApp }
 }
 'update' {
  $build=Join-Path $Root ('.build-'+[guid]::NewGuid().ToString('N'))
  try {
   Build-TestShell -Destination $build -BuildVersion $Version -E2E:$Automation
   Write-Feed -FeedVersion $Version -Executable (Join-Path $build 'DSH-MyGo.exe')
  } finally {
   if (Test-Path -LiteralPath $build) { Remove-Item -LiteralPath $build -Recurse -Force }
  }
  Start-Feed
  Write-Output "in the running test window: 应用 -> 检查更新 (current feed $Version)"
  if (-not (Get-TestProcesses)) { Write-Output 'test app is not running; start it with -Action run or -Action fresh.' }
 }
 'run' {
  if (-not (Test-Path -LiteralPath $AppExe)) { throw "test app is missing: $AppExe (run -Action fresh)" }
  Start-Feed
  Start-TestApp
 }
 'serve' { Start-Feed }
 'stop' {
  $processes=Get-TestProcesses
  foreach ($process in $processes) { Stop-Process -Id $process.ProcessId -Force }
  Stop-Feed
  Write-Output "stopped $($processes.Count) test app process(es) and the local feed"
 }
 'status' {
  $processes=Get-TestProcesses
  $feed='stopped'
  if (Test-Path -LiteralPath $FeedPID) {
   $id=[int](Get-Content -LiteralPath $FeedPID -Raw)
   if (Get-Process -Id $id -ErrorAction SilentlyContinue) { $feed="running (pid $id)" }
  }
  Write-Output "root=$Root"
  Write-Output "app=$AppExe exists=$(Test-Path -LiteralPath $AppExe)"
  Write-Output "feed=$feed url=$FeedURL"
  Write-Output "apps=$($processes.Count)"
  if (Test-Path -LiteralPath (Join-Path $FeedDir 'latest.json')) { Get-Content -LiteralPath (Join-Path $FeedDir 'latest.json') -Raw | Out-Host }
 }
}
