param(
 [Parameter(Mandatory=$true)][string] $RuntimeSource,
 [Parameter(Mandatory=$true)][string] $NodeSource,
 [ValidateSet('windows-amd64','darwin-arm64','darwin-amd64')][string] $Target='windows-amd64',
 [Parameter(Mandatory=$true)][string] $Destination,
 [string] $DownloadURL=''
)
$ErrorActionPreference='Stop'
# The runtime package holds the staged kernel at the archive root:
# mygo-runtime.json, node/ and node_modules/. It never wraps that content in a
# directory of its own, so it unpacks in place beside the desktop shell. The
# shell is a separate artifact (scripts/build-desktop.ps1); a release renames
# this file DSH-MyGo-runtime-dsh-<kernel>-<target>.zip and indexes it in
# runtime.json.
$root=Split-Path -Parent $PSScriptRoot
if ($DownloadURL) {
 $uri=[uri]$DownloadURL
 if ($uri.Scheme -notin @('http','https')) { throw 'DownloadURL must use HTTP or HTTPS.' }
}
$destinationPath=[IO.Path]::GetFullPath($Destination)
if (Test-Path -LiteralPath $destinationPath -PathType Leaf) { throw "Destination must be a directory: $destinationPath" }
New-Item -ItemType Directory -Path $destinationPath -Force | Out-Null
$work=Join-Path $root ('.cache/runtime-'+[guid]::NewGuid().ToString('N'))
$staged=Join-Path $work 'runtime'
try {
 & (Join-Path $PSScriptRoot 'stage-runtime.ps1') -RuntimeSource $RuntimeSource -NodeSource $NodeSource -Destination $staged -Target $Target | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "Runtime staging failed with exit code $LASTEXITCODE." }
 $metadata=Get-Content -LiteralPath (Join-Path $staged 'mygo-runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
 if ($metadata.product -ne 'DSH-MyGo' -or $metadata.target -ne $Target) { throw 'Runtime metadata does not match the target.' }
 $kernel=[string]$metadata.runtimeVersion
 if ($kernel -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Runtime metadata has no valid runtimeVersion.' }
 $archiveName="DSH-MyGo-runtime-dsh-$kernel-$Target.zip"
 $archivePath=Join-Path $destinationPath $archiveName
 if (Test-Path -LiteralPath $archivePath) { throw "Runtime archive already exists: $archivePath" }
 $credentials=@(Get-ChildItem -LiteralPath $staged -Recurse -Force -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -eq '.credentials.yaml' -or $_.Name -like '.credentials.yaml.bak*' })
 if ($credentials.Count -gt 0) { throw "Runtime package must not contain local credentials: $($credentials[0].FullName)" }
 # Same archive writer as build-bundle.ps1: forward-slash entry names and
 # explicit ExternalAttributes. The staged directory itself is never an entry.
 Add-Type -AssemblyName System.IO.Compression
 $file=[IO.File]::Open($archivePath,[IO.FileMode]::CreateNew)
 $archive=[IO.Compression.ZipArchive]::new($file,[IO.Compression.ZipArchiveMode]::Create,$false)
 $count=0
 $queue=[Collections.Generic.Queue[object]]::new()
 $queue.Enqueue(@{path=$staged;relative='';depth=0})
 $total=[long]0
 try {
  while ($queue.Count) {
   $directory=$queue.Dequeue()
   if ($directory.depth -gt 64) { throw 'Runtime package directory nesting exceeds the supported depth.' }
   foreach ($item in (Get-ChildItem -LiteralPath $directory.path -Force)) {
    $relative=if ($directory.relative) {$directory.relative+'/'+$item.Name} else {$item.Name}
    if ($item.PSIsContainer) { $queue.Enqueue(@{path=$item.FullName;relative=$relative;depth=$directory.depth+1}); continue }
    $total+=$item.Length
    if ($count -ge 200000 -or $total -gt 8GB -or $item.Length -gt 1GB) { throw 'Runtime package exceeds its supported file count or size.' }
    $entry=$archive.CreateEntry($relative,[IO.Compression.CompressionLevel]::Optimal)
    $mode=if ($item.Extension -eq '' -or $item.Extension -eq '.sh') {33261} else {33188}
    $entry.ExternalAttributes=$mode -shl 16
    $inputFile=[IO.File]::OpenRead($item.FullName); $outputFile=$entry.Open()
    try { $inputFile.CopyTo($outputFile) } finally { $outputFile.Dispose(); $inputFile.Dispose() }
    $count++
   }
  }
 } finally { $archive.Dispose(); $file.Dispose() }
 $nodeName=if ($Target -eq 'windows-amd64') {'node.exe'} else {'node'}
 $inputArchive=[IO.File]::OpenRead($archivePath)
 $check=[IO.Compression.ZipArchive]::new($inputArchive,[IO.Compression.ZipArchiveMode]::Read)
 try {
  foreach ($required in @('mygo-runtime.json','MYGO-OVERLAY.md','THIRD-PARTY-NOTICES.txt','THIRD-PARTY-LICENSES.json','package.json','node_modules/@deepseek-ai/dsh/lib/profile-boot.js',('node/bin/'+$nodeName))) {
   if ($null -eq $check.GetEntry($required)) { throw "Archive omitted required runtime file: $required" }
  }
  foreach ($entry in $check.Entries) {
   if ($entry.FullName.StartsWith('runtime/',[StringComparison]::OrdinalIgnoreCase)) { throw "Runtime package must keep its files at the archive root: $($entry.FullName)" }
  }
 } finally { $check.Dispose(); $inputArchive.Dispose() }
 $manifest=[ordered]@{
  product='DSH-MyGo'
  format='runtime'
  target=$Target
  kernel=$kernel
  sha256=(Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  size=(Get-Item -LiteralPath $archivePath).Length
  entries=$count
  url=$DownloadURL
 }
 [IO.File]::WriteAllText(($archivePath+'.manifest.json'),($manifest | ConvertTo-Json),[Text.UTF8Encoding]::new($false))
 $global:LASTEXITCODE=0
 Write-Output $archivePath
} finally {
 if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue }
}
