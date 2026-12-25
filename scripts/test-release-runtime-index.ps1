param(
 [string] $SourceVersionDirectory=(Join-Path $PSScriptRoot '../dist/releases/test/0.1.0-beta.2')
)
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.IO.Compression
. (Join-Path $PSScriptRoot 'release-runtime-index.ps1')
$repo=Split-Path -Parent $PSScriptRoot
$releaseScript=Join-Path $PSScriptRoot 'release.ps1'
$SourceVersionDirectory=[IO.Path]::GetFullPath($SourceVersionDirectory)
$sourceVersion=Split-Path -Leaf $SourceVersionDirectory
$sourceMatch=[regex]::Match($sourceVersion,'^(?<core>(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))-beta\.(?<n>[2-9][0-9]*)$')
if (-not $sourceMatch.Success) { throw 'Use a real 0.1.0-beta.N release directory with N >= 2 as SourceVersionDirectory.' }
$sourceAppVersion=$sourceVersion
$nextVersion="$($sourceMatch.Groups['core'].Value)-beta.$([int]::Parse($sourceMatch.Groups['n'].Value)+1)"
$kernelMetadataPath=Join-Path $SourceVersionDirectory 'payload/runtime/mygo-runtime.json'
$sourceIndexPath=Join-Path $SourceVersionDirectory 'runtime.json'
if (-not (Test-Path -LiteralPath $kernelMetadataPath -PathType Leaf) -or -not (Test-Path -LiteralPath $sourceIndexPath -PathType Leaf)) {
 throw "SourceVersionDirectory must contain the real runtime metadata and runtime.json: $SourceVersionDirectory"
}
$metadata=Get-Content -LiteralPath $kernelMetadataPath -Raw -Encoding UTF8 | ConvertFrom-Json
$kernel=[string]$metadata.runtimeVersion
$runtimeName="DSH-MyGo-runtime-dsh-$kernel-windows-amd64.zip"
$sourceRuntime=Join-Path $SourceVersionDirectory $runtimeName
$sourceDesktop=Join-Path $SourceVersionDirectory "DSH-MyGo-$sourceAppVersion-windows-amd64.zip"
$sourceBundle=Join-Path $SourceVersionDirectory "DSH-MyGo-$sourceAppVersion+dsh-$kernel-windows-amd64.zip"
foreach ($path in @($sourceRuntime,$sourceDesktop,$sourceBundle)) {
 if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing real release artifact: $path" }
}

# Pin the regression to an actual old runtime.json emitted by the release script:
# the then-current shell version is too new for the previous shell's first run.
$legacyChannelCatalog=Join-Path (Split-Path -Parent $SourceVersionDirectory) 'runtime.json'
if (-not (Test-Path -LiteralPath $legacyChannelCatalog -PathType Leaf)) { throw "Missing real legacy channel catalog: $legacyChannelCatalog" }
$legacyCatalog=Get-Content -LiteralPath $legacyChannelCatalog -Raw -Encoding UTF8 | ConvertFrom-Json
$legacyUsable=@($legacyCatalog.versions | Where-Object {
 -not $_.minApp -or (Compare-ReleaseVersion ([string]$_.minApp) $sourceAppVersion) -le 0
})
if ($legacyUsable.Count -ne 0) {
 throw "The real legacy catalog no longer reproduces the minApp regression for $sourceAppVersion; got $($legacyUsable.Count) compatible entries."
}

# Exercise duplicate-kernel rules directly: the current archive overrides an old
# hash for the same stable asset name, but conflicting historical bytes fail closed.
$currentHash=(Get-FileHash -LiteralPath $sourceRuntime -Algorithm SHA256).Hash.ToLowerInvariant()
$currentAssetName="DSH-MyGo-runtime-dsh-$kernel-$currentHash-windows-amd64.zip"
$currentUrl="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/$currentAssetName"
$currentEntry=[pscustomobject]@{kernel=$kernel;url=$currentUrl;sha256=$currentHash;size=(Get-Item -LiteralPath $sourceRuntime).Length;minApp='0.1.0-beta.2'}
$oldSameKernel=[pscustomobject]@{kernel=$kernel;url=$currentUrl;sha256=('0'*64);size=1;minApp=$sourceAppVersion}
$overridden=@(Merge-RuntimeIndexEntries @($oldSameKernel) $currentEntry)
if ($overridden.Count -ne 1 -or $overridden[0].sha256 -ne $currentHash -or $overridden[0].minApp -ne '0.1.0-beta.2') {
 throw 'The current same-kernel archive did not replace its stale URL/hash/minApp entry.'
}
$oldVariant=[pscustomobject]@{kernel=$kernel;url="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/$runtimeName";sha256=$currentHash;size=(Get-Item -LiteralPath $sourceRuntime).Length;minApp='0.1.0-beta.2'}
$futureVariant=[pscustomobject]@{kernel=$kernel;url=$currentUrl;sha256=('a'*64);size=1;minApp='0.1.0-beta.3'}
$variants=@(Merge-RuntimeIndexEntries @($oldVariant) $futureVariant)
if ($variants.Count -ne 2 -or $variants[0].url -ne $currentUrl -or $variants[1].minApp -ne '0.1.0-beta.2') {
 throw 'A newer same-kernel variant did not precede and preserve its older compatible archive.'
}
$conflicting=[pscustomobject]@{kernel='0.2.1-rc.5';url='https://example.invalid/old.zip';sha256=('1'*64);size=1;minApp='0.1.0-beta.2'}
$conflictingAgain=[pscustomobject]@{kernel='0.2.1-rc.5';url='https://example.invalid/old.zip';sha256=('2'*64);size=1;minApp='0.1.0-beta.2'}
$conflictRejected=$false
try { $null=Merge-RuntimeIndexEntries @($conflicting,$conflictingAgain) $currentEntry } catch { $conflictRejected=$true }
if (-not $conflictRejected) { throw 'Conflicting historical hashes for one kernel were not rejected.' }

# Build the next feed with SkipBuild from real previously published ZIPs. Hard
# links avoid duplicating the large runtime archive on the same volume.
$sourceChannel=Split-Path -Parent $SourceVersionDirectory
$testRoot=Join-Path $sourceChannel ('.runtime-index-integration-'+[guid]::NewGuid().ToString('N'))
$testRoot=[IO.Path]::GetFullPath($testRoot)
$testChannel=Join-Path $testRoot 'nightly'
$testVersionDir=Join-Path $testChannel $nextVersion
$separator=[IO.Path]::DirectorySeparatorChar
$rootPrefix=$testRoot.TrimEnd('\','/')+$separator
if (Test-Path -LiteralPath $testRoot) { throw "Refusing to use an existing test path: $testRoot" }
try {
 New-Item -ItemType Directory -Path (Join-Path $testVersionDir 'payload/runtime') -Force | Out-Null
 foreach ($pair in @(
  @{source=$sourceRuntime;name=$runtimeName},
  @{source=$sourceDesktop;name="DSH-MyGo-$nextVersion-windows-amd64.zip"},
  @{source=$sourceBundle;name="DSH-MyGo-$nextVersion+dsh-$kernel-windows-amd64.zip"}
 )) {
  $destination=Join-Path $testVersionDir $pair.name
  try { New-Item -ItemType HardLink -Path $destination -Target $pair.source -ErrorAction Stop | Out-Null }
  catch { Copy-Item -LiteralPath $pair.source -Destination $destination }
 }
 Copy-Item -LiteralPath $kernelMetadataPath -Destination (Join-Path $testVersionDir 'payload/runtime/mygo-runtime.json')

 # Start with the actual older catalog, then add an older compatible runtime
 # archive asset to model the history a later kernel upgrade must preserve.
 $previous=Get-Content -LiteralPath $sourceIndexPath -Raw -Encoding UTF8 | ConvertFrom-Json
 $oldKernel='0.2.1-rc.5'
 $oldAsset="DSH-MyGo-runtime-dsh-$oldKernel-windows-amd64.zip"
 $oldAssetPath=Join-Path $testChannel $oldAsset
 $file=[IO.File]::Open($oldAssetPath,[IO.FileMode]::CreateNew)
 $zip=[IO.Compression.ZipArchive]::new($file,[IO.Compression.ZipArchiveMode]::Create,$false)
 try {
  $oldMetadata=(@{product='DSH-MyGo';target='windows-amd64';runtimeVersion=$oldKernel;minApp='0.1.0-beta.2'} | ConvertTo-Json -Compress)
  foreach ($entryData in @(
   @{name='mygo-runtime.json';content=$oldMetadata},
   @{name='package.json';content='{}'},
   @{name='node_modules/@deepseek-ai/dsh/lib/profile-boot.js';content='// historical test fixture'},
   @{name='node/bin/node.exe';content='test executable marker'}
  )) {
   $entry=$zip.CreateEntry($entryData.name)
   $writer=[IO.StreamWriter]::new($entry.Open())
   try { $writer.Write($entryData.content) } finally { $writer.Dispose() }
  }
 } finally { $zip.Dispose(); $file.Dispose() }
 $oldHash=(Get-FileHash -LiteralPath $oldAssetPath -Algorithm SHA256).Hash.ToLowerInvariant()
 $oldUrl="https://github.com/sakikoTGW/DSH-MyGo.Ver/releases/download/nightly/$oldAsset"
 $historical=[pscustomobject]@{kernel=$oldKernel;url=$oldUrl;sha256=$oldHash;size=(Get-Item -LiteralPath $oldAssetPath).Length;minApp='0.1.0-beta.2'}
 $previous.versions=@($previous.versions)+@($historical)
 $previous | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $testChannel 'runtime.json') -Encoding UTF8

 & $releaseScript -Channel nightly -Version $nextVersion -OutputDir $testRoot -SkipBuild
 $runtimeIndex=Get-Content -LiteralPath (Join-Path $testVersionDir 'runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
 $pinnedMinimum=Get-PinnedMinimumAppVersion (Join-Path $repo 'ops/release-runtime/package.json')
 $newKernelEntries=@($runtimeIndex.versions | Where-Object { $_.kernel -eq $kernel })
 if ($newKernelEntries.Count -lt 2 -or $newKernelEntries[0].url -notlike "*/$currentAssetName" -or $newKernelEntries[0].sha256 -ne $currentHash -or $newKernelEntries[0].minApp -ne $pinnedMinimum) {
  throw "The current hash-addressed runtime must lead compatible same-kernel variants with pinned minApp $pinnedMinimum."
 }
 $oldShellEntries=@($runtimeIndex.versions | Where-Object {
  -not $_.minApp -or (Compare-ReleaseVersion ([string]$_.minApp) $sourceAppVersion) -le 0
 })
 if (-not ($oldShellEntries | Where-Object { $_.kernel -eq $kernel })) {
  throw "The previous shell $sourceAppVersion cannot use the new runtime catalog."
 }
 $historicalEntries=@($runtimeIndex.versions | Where-Object { $_.kernel -eq $oldKernel })
 if ($historicalEntries.Count -ne 1 -or $historicalEntries[0].sha256 -ne $oldHash) {
  throw 'A still-compatible historical runtime entry or its asset hash was lost.'
 }
 $referencedAssets=@(Get-RuntimeIndexAssetNames $runtimeIndex 'windows-amd64')
 foreach ($asset in @($runtimeName,$currentAssetName,$oldAsset)) {
  if ($referencedAssets -notcontains $asset) { throw "PruneOldAssets would not protect referenced runtime asset $asset." }
 }
 if ((Get-FileHash -LiteralPath $oldAssetPath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $historicalEntries[0].sha256) {
  throw 'The historical runtime index hash does not match its retained asset.'
 }
 Write-Output "PASS: actual legacy catalog rejects $sourceAppVersion; SkipBuild output accepts it with minApp=$pinnedMinimum and retains $oldKernel asset."
} finally {
 if (Test-Path -LiteralPath $testRoot) {
  $resolved=[IO.Path]::GetFullPath((Resolve-Path -LiteralPath $testRoot).Path)
  if (-not [string]::Equals($resolved,$testRoot,[StringComparison]::OrdinalIgnoreCase) -or (Split-Path -Leaf $resolved) -notlike '.runtime-index-integration-*') {
   throw "Refusing to remove unexpected integration-test path: $resolved"
  }
  Remove-Item -LiteralPath $resolved -Recurse -Force
 }
}
