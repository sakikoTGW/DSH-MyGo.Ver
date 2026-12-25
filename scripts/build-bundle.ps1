param(
 [Parameter(Mandatory=$true)][string] $PayloadRoot,
 [Parameter(Mandatory=$true)][string] $Destination,
 [Parameter(Mandatory=$true)][string] $Version,
 [Parameter(Mandatory=$true)][ValidateSet('windows-amd64','darwin-arm64','darwin-amd64')][string] $Target,
 [string] $UpdateURL='',
 [string] $Kernel=''
)
$ErrorActionPreference='Stop'
$payload=(Resolve-Path -LiteralPath $PayloadRoot).Path.TrimEnd('\','/')
$destinationPath=[IO.Path]::GetFullPath($Destination)
if ($destinationPath.StartsWith($payload+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)) { throw 'Bundle archive must be outside its payload tree.' }
if (Test-Path -LiteralPath $destinationPath) { throw "Archive already exists: $destinationPath" }
if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Invalid release version.' }
$credentials=@(Get-ChildItem -LiteralPath $payload -Recurse -Force -File -ErrorAction SilentlyContinue | Where-Object { $_.Name -eq '.credentials.yaml' -or $_.Name -like '.credentials.yaml.bak*' })
if ($credentials.Count -gt 0) { throw "Payload must not contain local credentials: $($credentials[0].FullName)" }
$runtime=if ($Target.StartsWith('darwin')) {Join-Path $payload 'Contents/Resources/runtime'} else {Join-Path $payload 'runtime'}
$executable=if ($Target.StartsWith('darwin')) {Join-Path $payload 'Contents/MacOS/DSH-MyGo'} else {Join-Path $payload 'DSH-MyGo.exe'}
foreach ($file in @($executable,(Join-Path $runtime 'node_modules/@deepseek-ai/dsh/lib/profile-boot.js'),(Join-Path $runtime 'mygo-runtime.json'),(Join-Path $runtime 'MYGO-OVERLAY.md'))) {
 if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw "Incomplete desktop payload: $file" }
}
$terminal=if($Target.StartsWith("darwin")){Join-Path $payload "Contents/Resources/libghostty-vt.dylib"}else{Join-Path $payload "ghostty-vt.dll"}
if(-not(Test-Path -LiteralPath $terminal -PathType Leaf)){throw "Terminal renderer is missing: $terminal"}
$runtimeMetadata=Get-Content -LiteralPath (Join-Path $runtime 'mygo-runtime.json') -Raw | ConvertFrom-Json
if ($runtimeMetadata.product -ne 'DSH-MyGo' -or $runtimeMetadata.target -ne $Target) { throw 'Runtime metadata does not match the desktop target.' }
# The kernel ships inside the bundle, so the manifest names it without a second
# build parameter. -Kernel only exists for a caller that already resolved it and
# must agree with the bundled runtime.
$kernelVersion=if ($Kernel) { $Kernel } else { [string]$runtimeMetadata.runtimeVersion }
if (-not $kernelVersion) { throw 'Bundled runtime has no runtimeVersion; pass -Kernel.' }
if ($kernelVersion -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Invalid kernel version.' }
if ($runtimeMetadata.runtimeVersion -and $runtimeMetadata.runtimeVersion -ne $kernelVersion) { throw "Kernel $kernelVersion does not match the bundled runtime $($runtimeMetadata.runtimeVersion)." }
Add-Type -AssemblyName System.IO.Compression
New-Item -ItemType Directory -Path (Split-Path -Parent $destinationPath) -Force | Out-Null
$file=[IO.File]::Open($destinationPath,[IO.FileMode]::CreateNew)
$archive=[IO.Compression.ZipArchive]::new($file,[IO.Compression.ZipArchiveMode]::Create,$false)
$count=0
$queue=[Collections.Generic.Queue[object]]::new()
$queue.Enqueue(@{path=$payload;relative='';depth=0})
$total=[long]0
try {
 while ($queue.Count) {
  $directory=$queue.Dequeue()
  if ($directory.depth -gt 64) { throw 'Bundle directory nesting exceeds the supported depth.' }
  foreach ($item in (Get-ChildItem -LiteralPath $directory.path -Force)) {
   $relative=if ($directory.relative) {$directory.relative+'/'+$item.Name} else {$item.Name}
   if ($item.PSIsContainer) { $queue.Enqueue(@{path=$item.FullName;relative=$relative;depth=$directory.depth+1}); continue }
   $total+=$item.Length
   if ($count -ge 200000 -or $total -gt 8GB -or $item.Length -gt 1GB) { throw 'Bundle exceeds its supported file count or size.' }
   if ($Target.StartsWith('darwin')) { $relative='DSH-MyGo.app/'+$relative }
   $entry=$archive.CreateEntry($relative,[IO.Compression.CompressionLevel]::Optimal)
   $mode=if ($item.Extension -eq '' -or $item.Extension -eq '.sh') {33261} else {33188}
   $entry.ExternalAttributes=$mode -shl 16
   $inputFile=[IO.File]::OpenRead($item.FullName); $outputFile=$entry.Open()
   try { $inputFile.CopyTo($outputFile) } finally { $outputFile.Dispose(); $inputFile.Dispose() }
   $count++
  }
 }
} finally { $archive.Dispose(); $file.Dispose() }
$inputArchive=[IO.File]::OpenRead($destinationPath)
$check=[IO.Compression.ZipArchive]::new($inputArchive,[IO.Compression.ZipArchiveMode]::Read)
try {
 $prefix=if($Target.StartsWith('darwin')){'DSH-MyGo.app/Contents/Resources/runtime/'}else{'runtime/'}
 $nodeName=if($Target.StartsWith('darwin')){'node'}else{'node.exe'}
 $terminalEntry=if($Target.StartsWith('darwin')){'DSH-MyGo.app/Contents/Resources/libghostty-vt.dylib'}else{'ghostty-vt.dll'}
 if($null -eq $check.GetEntry($terminalEntry)){throw 'Archive omitted terminal renderer.'}
 foreach($required in @('mygo-runtime.json','MYGO-OVERLAY.md','THIRD-PARTY-NOTICES.txt','THIRD-PARTY-LICENSES.json','node_modules/@deepseek-ai/dsh/lib/profile-boot.js',('node/bin/'+$nodeName))){
  if($null -eq $check.GetEntry($prefix+$required)){throw "Archive omitted required runtime file: $required"}
 }
}finally{$check.Dispose();$inputArchive.Dispose()}
$manifest=@{product='DSH-MyGo';version=$Version;format='bundle';target=$Target;kernel=$kernelVersion;sha256=(Get-FileHash -LiteralPath $destinationPath -Algorithm SHA256).Hash.ToLowerInvariant();size=(Get-Item -LiteralPath $destinationPath).Length;entries=$count}
if ($UpdateURL) {
 $uri=[uri]$UpdateURL
 if ($uri.Scheme -notin @('http','https')) { throw 'UpdateURL must use HTTP or HTTPS.' }
 $manifest.url=$UpdateURL
}
[IO.File]::WriteAllText(($destinationPath+'.manifest.json'),($manifest | ConvertTo-Json),[Text.UTF8Encoding]::new($false))
$global:LASTEXITCODE=0
Write-Output $destinationPath
