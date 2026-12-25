param(
 [string] $Version='dev',
 [string] $UpdateURL=$env:DSH_MYGO_APP_UPDATE_URL,
 [ValidateSet('','stable','nightly')][string] $DefaultUpdateChannel='',
 [string] $OutputDir='',
 [string] $Go='go',
 [string] $DownloadURL=''
)
$ErrorActionPreference='Stop'
# The desktop package carries only the shell and its terminal renderer. The DSH
# runtime is a separate artifact (scripts/build-runtime.ps1); a shell that finds
# no runtime installs one through the channel's runtime.json. DownloadURL is the
# published address of this archive and only lands in the manifest; the build
# itself embeds UpdateURL, the app's update feed template.
$root=Split-Path -Parent $PSScriptRoot
if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Invalid release version.' }
# build-windows sources this per-shell Go environment in its own process; this
# script also runs `go version -m`, so it needs the same toolchain on PATH.
$environmentFile=Join-Path $root 'ops/go-env.ps1'
if (-not (Get-Command $Go -ErrorAction SilentlyContinue) -and (Test-Path -LiteralPath $environmentFile -PathType Leaf)) { . $environmentFile }
if (-not (Get-Command $Go -ErrorAction SilentlyContinue)) { throw "Go toolchain is not available: $Go" }
if ($DownloadURL) {
 $uri=[uri]$DownloadURL
 if ($uri.Scheme -notin @('http','https')) { throw 'DownloadURL must use HTTP or HTTPS.' }
}
if ($OutputDir -eq '') { $OutputDir=Join-Path $root 'dist' }
$OutputDir=[IO.Path]::GetFullPath($OutputDir)
New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
$archivePath=Join-Path $OutputDir "DSH-MyGo-$Version-windows-amd64.zip"
if (Test-Path -LiteralPath $archivePath) { throw "Archive already exists: $archivePath" }
$work=Join-Path $root ('.cache/desktop-'+[guid]::NewGuid().ToString('N'))
$buildDir=Join-Path $work 'build'
$packageDir=Join-Path $work 'package'
try {
 New-Item -ItemType Directory -Path $buildDir -Force | Out-Null
 $buildArguments=@('-NoProfile','-ExecutionPolicy','Bypass','-File',(Join-Path $PSScriptRoot 'build-windows.ps1'),'-Go',$Go,'-Version',$Version,'-OutputDir',$buildDir)
 if ($UpdateURL) { $buildArguments+=@('-UpdateURL',$UpdateURL) }
 if ($DefaultUpdateChannel) { $buildArguments+=@('-DefaultUpdateChannel',$DefaultUpdateChannel) }
 & powershell.exe @buildArguments | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "Windows build failed with exit code $LASTEXITCODE." }
 $executable=Join-Path $buildDir 'DSH-MyGo.exe'
 if (-not (Test-Path -LiteralPath $executable -PathType Leaf)) { throw "Go build product is missing: $executable" }
 $versionInfo=(& $Go version -m $executable) -join "`n"
 if ($LASTEXITCODE -ne 0) { throw "Build product has no Go build info: $executable" }
 if ($versionInfo -notmatch '(?m)^\s*path\s+dsh-mygo(/cmd/dsh-mygo)?\s*$') { throw "Build product is not a DSH-MyGo binary: $executable" }
 if ($versionInfo -notmatch '(?m)^\s*build\s+GOOS=windows\s*$' -or $versionInfo -notmatch '(?m)^\s*build\s+GOARCH=amd64\s*$') { throw "Build product is not a windows/amd64 binary: $executable" }
 $terminal=Join-Path $buildDir 'ghostty-vt.dll'
 if (-not (Test-Path -LiteralPath $terminal -PathType Leaf)) { throw "Terminal renderer is missing: $terminal" }
 New-Item -ItemType Directory -Path $packageDir -Force | Out-Null
 Copy-Item -LiteralPath $executable -Destination $packageDir
 Get-ChildItem -LiteralPath $buildDir -Filter '*.dll' -File | Copy-Item -Destination $packageDir
 foreach ($notice in @('THIRD-PARTY-NOTICES.txt','THIRD-PARTY-LICENSES.json')) { Copy-Item -LiteralPath (Join-Path $buildDir $notice) -Destination $packageDir }
 # Same archive writer as build-bundle.ps1: forward-slash entry names and
 # explicit ExternalAttributes, so the archive unpacks identically everywhere.
 Add-Type -AssemblyName System.IO.Compression
 $file=[IO.File]::Open($archivePath,[IO.FileMode]::CreateNew)
 $archive=[IO.Compression.ZipArchive]::new($file,[IO.Compression.ZipArchiveMode]::Create,$false)
 $count=0
 $queue=[Collections.Generic.Queue[object]]::new()
 $queue.Enqueue(@{path=$packageDir;relative='';depth=0})
 $total=[long]0
 try {
  while ($queue.Count) {
   $directory=$queue.Dequeue()
   if ($directory.depth -gt 8) { throw 'Desktop package directory nesting exceeds the supported depth.' }
   foreach ($item in (Get-ChildItem -LiteralPath $directory.path -Force)) {
    $relative=if ($directory.relative) {$directory.relative+'/'+$item.Name} else {$item.Name}
    if ($item.PSIsContainer) { $queue.Enqueue(@{path=$item.FullName;relative=$relative;depth=$directory.depth+1}); continue }
    $total+=$item.Length
    if ($count -ge 1000 -or $total -gt 1GB -or $item.Length -gt 512MB) { throw 'Desktop package exceeds its supported file count or size.' }
    $entry=$archive.CreateEntry($relative,[IO.Compression.CompressionLevel]::Optimal)
    $mode=if ($item.Extension -eq '' -or $item.Extension -eq '.sh') {33261} else {33188}
    $entry.ExternalAttributes=$mode -shl 16
    $inputFile=[IO.File]::OpenRead($item.FullName); $outputFile=$entry.Open()
    try { $inputFile.CopyTo($outputFile) } finally { $outputFile.Dispose(); $inputFile.Dispose() }
    $count++
   }
  }
 } finally { $archive.Dispose(); $file.Dispose() }
 $inputArchive=[IO.File]::OpenRead($archivePath)
 $check=[IO.Compression.ZipArchive]::new($inputArchive,[IO.Compression.ZipArchiveMode]::Read)
 try {
  foreach ($required in @('DSH-MyGo.exe','ghostty-vt.dll','THIRD-PARTY-NOTICES.txt','THIRD-PARTY-LICENSES.json')) {
   if ($null -eq $check.GetEntry($required)) { throw "Archive omitted required desktop file: $required" }
  }
  foreach ($entry in $check.Entries) {
   if ($entry.FullName -match '/') { throw "Desktop package must keep its files at the archive root: $($entry.FullName)" }
  }
 } finally { $check.Dispose(); $inputArchive.Dispose() }
 $manifest=[ordered]@{
  product='DSH-MyGo'
  format='app'
  target='windows-amd64'
  version=$Version
  url=$DownloadURL
  sha256=(Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  size=(Get-Item -LiteralPath $archivePath).Length
  entries=$count
 }
 [IO.File]::WriteAllText(($archivePath+'.manifest.json'),($manifest | ConvertTo-Json),[Text.UTF8Encoding]::new($false))
 $global:LASTEXITCODE=0
 Write-Output $archivePath
} finally {
 if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue }
}
