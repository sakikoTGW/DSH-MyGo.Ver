param(
 [ValidateSet('stable','nightly','test')][string] $Channel='stable',
 [string] $Version='',
 [string] $RuntimeSource=$env:DSH_MYGO_PACKAGE_RUNTIME,
 [string] $NodeSource=$env:DSH_MYGO_PACKAGE_NODE,
 [string] $Notes='',
 [string] $NotesFile='',
 [string] $OutputDir='',
 [string] $FeedBaseURL='',
 [string] $MandatoryMinVersion='',
 [string] $MandatoryMessage='',
 [switch] $SkipBuild,
 [switch] $Publish,
 [switch] $PruneOldAssets,
 [switch] $AllowDirty,
 [string] $Go='go'
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'release-runtime-index.ps1')
$repo=Split-Path -Parent $PSScriptRoot
$githubRepo='sakikoTGW/DSH-MyGo.Ver'
$github="https://github.com/$githubRepo/releases/download"
# The kernel a release ships is pinned here, not taken from whatever SDK the
# build machine has installed.
$runtimePin=Join-Path $repo 'ops/release-runtime'
$runtimePinManifest=Join-Path $runtimePin 'package.json'
$minimumAppVersion=Get-PinnedMinimumAppVersion $runtimePinManifest
# A published build needs a real version: the timestamp default sorts below
# every numbered release, so clients would never be offered it.
if ($Publish -and -not $Version) { throw '-Publish requires an explicit -Version (for example 0.1.0-beta.1).' }
$explicitVersion=[bool]$Version
if (-not $Version) { $Version='0.0.0-'+$Channel+'.'+(Get-Date -Format 'yyyyMMddHHmmss') }
if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Version may contain only letters, digits, dot, plus and hyphen.' }
# Version names: stable is MAJOR.MINOR.PATCH; the prerelease channel carries
# test builds MAJOR.MINOR.PATCH-beta.N and candidates -rc.N (ops/release-channels.md).
$core='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
if ($explicitVersion -and $Channel -eq 'stable' -and $Version -notmatch ($core+'$')) { throw 'A stable version is MAJOR.MINOR.PATCH, for example 0.1.0.' }
if ($explicitVersion -and $Channel -eq 'nightly' -and $Version -notmatch ($core+'-(beta|rc)\.[1-9][0-9]*$')) { throw 'A test version is MAJOR.MINOR.PATCH-beta.N or -rc.N, for example 0.1.0-beta.1.' }
if ($explicitVersion -and $Channel -ne 'test' -and (Compare-ReleaseVersion $minimumAppVersion $Version) -gt 0) {
 throw "This release version $Version is below the pinned runtime's minimum compatible application version $minimumAppVersion."
}
if ($Publish) {
 $dirty=& git -C $repo status --porcelain
 if ($LASTEXITCODE -ne 0) { throw 'git status failed; publish from the git checkout.' }
 if ($dirty -and -not $AllowDirty) { throw 'The working tree has uncommitted changes. Commit and push the source this release is built from (or pass -AllowDirty).' }
}
if ($Channel -eq 'test' -and -not $FeedBaseURL) { throw 'The test channel requires -FeedBaseURL (for example http://127.0.0.1:8765).' }
if ($FeedBaseURL -and $Publish) { throw '-Publish uploads to GitHub; omit -FeedBaseURL for a published channel.' }
if ($MandatoryMinVersion -and $MandatoryMinVersion -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'MandatoryMinVersion is invalid.' }
if (-not $OutputDir) { $OutputDir=Join-Path $repo 'dist/releases' }
$OutputDir=[IO.Path]::GetFullPath($OutputDir)
$tag=$Channel
$feedURL=if ($FeedBaseURL) { $FeedBaseURL.TrimEnd('/')+'/latest.json' } else { "$github/$tag/latest.json" }
$buildFeedTemplate=if ($FeedBaseURL) { $feedURL } else { "$github/{channel}/latest.json" }
# Three artifacts per release: the shell alone (latest.json), the runtime alone
# (runtime.json) and both together (the full package the installer consumes).
$desktopName="DSH-MyGo-$Version-windows-amd64.zip"
$desktopURL=if ($FeedBaseURL) { $FeedBaseURL.TrimEnd('/')+"/$desktopName" } else { "$github/$tag/$desktopName" }
$channelDir=Join-Path $OutputDir $Channel
$versionDir=Join-Path $channelDir $Version
$payload=Join-Path $versionDir 'payload'
$desktop=Join-Path $versionDir $desktopName
$feedPath=Join-Path $versionDir 'latest.json'
$runtimeFeedPath=Join-Path $versionDir 'runtime.json'

function Get-PinnedKernel {
 $manifest=Get-Content -LiteralPath (Join-Path $runtimePin 'package.json') -Raw -Encoding UTF8 | ConvertFrom-Json
 $version=$manifest.dependencies.'@deepseek-ai/dsh'
 if (-not $version) { throw "ops/release-runtime/package.json pins no @deepseek-ai/dsh" }
 return $version
}
function Get-InstalledKernel([string]$Root) {
 $path=Join-Path $Root 'node_modules/@deepseek-ai/dsh/package.json'
 if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { return '' }
 return (Get-Content -LiteralPath $path -Raw -Encoding UTF8 | ConvertFrom-Json).version
}
# Resolve-Runtime installs the pinned kernel from its lockfile into a cache
# keyed by the lockfile, so a release never packs an SDK it did not pin.
function Resolve-Runtime([string]$NodePath) {
 $pinned=Get-PinnedKernel
 if ($RuntimeSource) {
  $root=(Resolve-Path -LiteralPath $RuntimeSource).Path
  $installed=Get-InstalledKernel $root
  if ($installed -ne $pinned) { throw "RuntimeSource has DSH '$installed'; releases ship the DSH pinned in ops/release-runtime ($pinned). Change the pin to ship another kernel." }
  return $root
 }
 $lock=Join-Path $runtimePin 'package-lock.json'
 $key=(Get-FileHash -LiteralPath $lock -Algorithm SHA256).Hash.Substring(0,16).ToLowerInvariant()
 $root=Join-Path $repo ".research/release-runtime/$key"
 $done=Join-Path $root '.mygo-release-runtime'
 if ((Test-Path -LiteralPath $done -PathType Leaf) -and (Get-InstalledKernel $root) -eq $pinned) { return $root }
 if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
 New-Item -ItemType Directory -Path $root -Force | Out-Null
 Copy-Item -LiteralPath (Join-Path $runtimePin 'package.json'),$lock -Destination $root
 $npm=Join-Path (Split-Path -Parent $NodePath) 'node_modules/npm/bin/npm-cli.js'
 if (-not (Test-Path -LiteralPath $npm -PathType Leaf)) { throw "npm is missing beside Node: $npm" }
 & $NodePath $npm ci --omit=dev --no-audit --no-fund --loglevel=error --registry=https://registry.npmmirror.com --prefix $root | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "npm ci of the pinned runtime failed with exit code $LASTEXITCODE" }
 $installed=Get-InstalledKernel $root
 if ($installed -ne $pinned) { throw "the pinned runtime installed DSH '$installed', expected $pinned" }
 [IO.File]::WriteAllText($done,$pinned)
 return $root
}
function Resolve-Node {
 if ($NodeSource) { return (Resolve-Path -LiteralPath $NodeSource).Path }
 $command=Get-Command node.exe -ErrorAction SilentlyContinue
 if ($command) { return $command.Source }
 throw 'Pass -NodeSource or set DSH_MYGO_PACKAGE_NODE.'
}
function Read-Notes {
 $text=if ($NotesFile) { (Get-Content -LiteralPath $NotesFile -Raw -Encoding UTF8).Trim() } elseif ($Notes) { $Notes.Trim() } else { "DSH-MyGo $Version" }
 # The kernel and the source commit travel with every release note.
 $metadata=Join-Path $payload 'runtime/mygo-runtime.json'
 $kernel=if (Test-Path -LiteralPath $metadata) { (Get-Content -LiteralPath $metadata -Raw -Encoding UTF8 | ConvertFrom-Json).runtimeVersion } else { '' }
 $commit=(& git -C $repo rev-parse --short HEAD 2>$null)
 $modified=if (& git -C $repo status --porcelain 2>$null) { '+dirty' } else { '' }
 $line=@()
 if ($kernel) { $line+="DSH $kernel" }
 if ($commit) { $line+="source $commit$modified" }
 if ($line.Count) { $text+="`n`n"+($line -join ' | ') }
 return $text
}

function Read-PreviousRuntimeIndex {
 $localPath=Join-Path $channelDir 'runtime.json'
 if (-not $Publish) {
  if (-not (Test-Path -LiteralPath $localPath -PathType Leaf)) { return $null }
  return (Get-Content -LiteralPath $localPath -Raw -Encoding UTF8 | ConvertFrom-Json)
 }

 # A publish may run on a fresh checkout with no local dist history. Read the
 # live channel catalog before replacing it; only a genuinely absent release or
 # an older release with no runtime catalog is an empty history. API/network or
 # download errors stop the publish rather than silently dropping old entries.
 $savedPreference=$ErrorActionPreference
 $downloadDir=''
 try {
  $ErrorActionPreference='Continue'
  if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { throw 'gh is required to read the existing runtime catalog before publishing.' }
  $authOutput=& gh auth status 2>&1
  $authExit=$LASTEXITCODE
  if ($authExit -ne 0) { throw "gh is not authenticated; cannot preserve the published runtime catalog: $authOutput" }

  $viewOutput=& gh release view $tag --repo $githubRepo --json assets --jq '.assets[].name' 2>&1
  $viewExit=$LASTEXITCODE
  if ($viewExit -ne 0) {
   $detail=(@($viewOutput) -join "`n")
   if ($detail -match '(?i)release not found|HTTP 404|Not Found') { return $null }
   throw "Cannot read the existing $Channel release before updating its runtime catalog: $detail"
  }
  if (@($viewOutput | ForEach-Object { [string]$_ }) -notcontains 'runtime.json') { return $null }

  $downloadDir=Join-Path ([IO.Path]::GetTempPath()) ('dsh-mygo-runtime-index-'+[guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $downloadDir -Force | Out-Null
  $downloadOutput=& gh release download $tag --repo $githubRepo --pattern 'runtime.json' --dir $downloadDir --clobber 2>&1
  $downloadExit=$LASTEXITCODE
  if ($downloadExit -ne 0) { throw "Cannot download the existing $Channel runtime catalog: $downloadOutput" }
  $remotePath=Join-Path $downloadDir 'runtime.json'
  if (-not (Test-Path -LiteralPath $remotePath -PathType Leaf)) { throw 'GitHub reported runtime.json but did not download the asset.' }
  return (Get-Content -LiteralPath $remotePath -Raw -Encoding UTF8 | ConvertFrom-Json)
 } finally {
  $ErrorActionPreference=$savedPreference
  if ($downloadDir -and (Test-Path -LiteralPath $downloadDir)) {
   Remove-Item -LiteralPath $downloadDir -Recurse -Force -ErrorAction SilentlyContinue
  }
 }
}

New-Item -ItemType Directory -Path $channelDir -Force | Out-Null
$kernel=''
$runtime=''
$node=''
if (-not $SkipBuild) {
 if (Test-Path -LiteralPath $versionDir) { Remove-Item -LiteralPath $versionDir -Recurse -Force }
 New-Item -ItemType Directory -Path $versionDir -Force | Out-Null
 $node=Resolve-Node
 $runtime=Resolve-Runtime $node
 $kernel=Get-InstalledKernel $runtime
 $pinned=Get-PinnedKernel
 if ($kernel -ne $pinned) { throw "Runtime kernel $kernel is not the pinned DSH $pinned." }
} else {
 $metadataPath=Join-Path $payload 'runtime/mygo-runtime.json'
 if (Test-Path -LiteralPath $metadataPath) { $kernel=[string]((Get-Content -LiteralPath $metadataPath -Raw -Encoding UTF8 | ConvertFrom-Json).runtimeVersion) }
 if (-not $kernel) { throw "Kernel metadata is missing: $metadataPath (omit -SkipBuild to build the release)." }
}
if ($kernel -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Runtime kernel version is invalid.' }

$runtimeBuildName="DSH-MyGo-runtime-dsh-$kernel-windows-amd64.zip"
$runtimeName=$runtimeBuildName
$runtimeZip=Join-Path $versionDir $runtimeBuildName
$runtimeURL=if ($FeedBaseURL) { $FeedBaseURL.TrimEnd('/')+"/$runtimeBuildName" } else { "$github/$tag/$runtimeBuildName" }
$bundleName="DSH-MyGo-$Version+dsh-$kernel-windows-amd64.zip"
$bundle=Join-Path $versionDir $bundleName
$bundleURL=if ($FeedBaseURL) { $FeedBaseURL.TrimEnd('/')+"/$bundleName" } else { "$github/$tag/$bundleName" }

if (-not $SkipBuild) {
 Write-Output "runtime=$runtime kernel=$kernel"
 # Build the shell first: it is the slowest step and the one most likely to
 # fail, so the runtime staging and packing only run once it succeeded.
 $desktopArguments=@('-NoProfile','-ExecutionPolicy','Bypass','-File',(Join-Path $PSScriptRoot 'build-desktop.ps1'),'-Go',$Go,'-Version',$Version,'-UpdateURL',$buildFeedTemplate,'-OutputDir',$versionDir,'-DownloadURL',$desktopURL)
 if ($Channel -ne 'test') { $desktopArguments+=@('-DefaultUpdateChannel',$Channel) }
 & powershell.exe @desktopArguments | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "desktop package build failed with exit code $LASTEXITCODE" }
 if (-not (Test-Path -LiteralPath $desktop -PathType Leaf)) { throw "desktop package is missing: $desktop" }
 & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-runtime.ps1') -RuntimeSource $runtime -NodeSource $node -Target windows-amd64 -Destination $versionDir -DownloadURL $runtimeURL | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "runtime package build failed with exit code $LASTEXITCODE" }
 if (-not (Test-Path -LiteralPath $runtimeZip -PathType Leaf)) { throw "runtime package is missing: $runtimeZip" }
 $runtimeManifestPath=$runtimeZip+'.manifest.json'
 if (Test-Path -LiteralPath $runtimeManifestPath) {
  $runtimeManifest=Get-Content -LiteralPath $runtimeManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
  if ($runtimeManifest.kernel -ne $kernel) { throw "runtime package ships kernel $($runtimeManifest.kernel), expected $kernel" }
 }
 # The bundle is exactly the two artifacts together: the shell at the payload
 # root and the runtime beside it, the same tree the installer consumes.
 New-Item -ItemType Directory -Path $payload -Force | Out-Null
 Add-Type -AssemblyName System.IO.Compression.FileSystem
 [IO.Compression.ZipFile]::ExtractToDirectory($desktop,$payload)
 $runtimePayload=Join-Path $payload 'runtime'
 New-Item -ItemType Directory -Path $runtimePayload -Force | Out-Null
 [IO.Compression.ZipFile]::ExtractToDirectory($runtimeZip,$runtimePayload)
 & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-bundle.ps1') -PayloadRoot $payload -Destination $bundle -Version $Version -Target windows-amd64 -UpdateURL $bundleURL -Kernel $kernel | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "bundle build failed with exit code $LASTEXITCODE" }
 if (-not (Test-Path -LiteralPath $bundle -PathType Leaf)) { throw "bundle is missing: $bundle" }
} else {
 if (-not (Test-Path -LiteralPath $runtimeZip -PathType Leaf)) {
   $runtimeCandidates=@(Get-ChildItem -LiteralPath $versionDir -Filter "DSH-MyGo-runtime-dsh-$kernel-*-windows-amd64.zip" -File -ErrorAction SilentlyContinue)
   if ($runtimeCandidates.Count -ne 1) { throw "Expected one runtime archive for kernel $kernel in $versionDir; found $($runtimeCandidates.Count)." }
   $runtimeZip=$runtimeCandidates[0].FullName
  }
  foreach ($artifact in @($desktop,$bundle,$runtimeZip)) {
  if (-not (Test-Path -LiteralPath $artifact -PathType Leaf)) { throw "release artifact is missing: $artifact (omit -SkipBuild to build it)" }
 }
}

# Exercise the unpacked installer input before writing feeds or publishing.
# Offline catalog-only rebuilds can reuse metadata without a full payload.
if (-not $SkipBuild -or $Publish) {
 & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'test-release-runtime-smoke.ps1') -RuntimeRoot (Join-Path $payload 'runtime') -Go $Go | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "packaged runtime smoke test failed with exit code $LASTEXITCODE" }
}

$runtimeSourceZip=$runtimeZip
$runtimeHash=(Get-FileHash -LiteralPath $runtimeSourceZip -Algorithm SHA256).Hash.ToLowerInvariant()
$runtimeSize=(Get-Item -LiteralPath $runtimeSourceZip).Length
$runtimeName="DSH-MyGo-runtime-dsh-$kernel-$runtimeHash-windows-amd64.zip"
$runtimeZip=Join-Path $versionDir $runtimeName
$runtimeURL=if ($FeedBaseURL) { $FeedBaseURL.TrimEnd('/')+"/$runtimeName" } else { "$github/$tag/$runtimeName" }
if (-not [string]::Equals([IO.Path]::GetFullPath($runtimeSourceZip),[IO.Path]::GetFullPath($runtimeZip),[StringComparison]::OrdinalIgnoreCase)) {
 if (Test-Path -LiteralPath $runtimeZip -PathType Leaf) {
  $existingHash=(Get-FileHash -LiteralPath $runtimeZip -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($existingHash -ne $runtimeHash) { throw "Content-addressed runtime asset has the wrong hash: $runtimeZip" }
 } elseif ($SkipBuild) {
  try { New-Item -ItemType HardLink -Path $runtimeZip -Target $runtimeSourceZip -ErrorAction Stop | Out-Null }
  catch { Copy-Item -LiteralPath $runtimeSourceZip -Destination $runtimeZip }
 } else {
  Move-Item -LiteralPath $runtimeSourceZip -Destination $runtimeZip
 }
}
$runtimeManifestSource=$runtimeSourceZip+'.manifest.json'
$runtimeManifestFinal=$runtimeZip+'.manifest.json'
if (Test-Path -LiteralPath $runtimeManifestSource -PathType Leaf) {
 if (-not (Test-Path -LiteralPath $runtimeManifestFinal -PathType Leaf)) { Copy-Item -LiteralPath $runtimeManifestSource -Destination $runtimeManifestFinal }
 $runtimeManifest=Get-Content -LiteralPath $runtimeManifestFinal -Raw -Encoding UTF8 | ConvertFrom-Json
 $runtimeManifest.url=$runtimeURL
 $runtimeManifest.sha256=$runtimeHash
 $runtimeManifest.size=$runtimeSize
 [IO.File]::WriteAllText($runtimeManifestFinal,($runtimeManifest | ConvertTo-Json -Depth 4),[Text.UTF8Encoding]::new($false))
}
$desktopHash=(Get-FileHash -LiteralPath $desktop -Algorithm SHA256).Hash.ToLowerInvariant()
$desktopSize=(Get-Item -LiteralPath $desktop).Length
$runtimeHash=(Get-FileHash -LiteralPath $runtimeZip -Algorithm SHA256).Hash.ToLowerInvariant()
$runtimeSize=(Get-Item -LiteralPath $runtimeZip).Length
$bundleHash=(Get-FileHash -LiteralPath $bundle -Algorithm SHA256).Hash.ToLowerInvariant()
$manifest=[ordered]@{
 product='DSH-MyGo'
 format='app'
 target='windows-amd64'
 version=$Version
 url=$desktopURL
 sha256=$desktopHash
 size=$desktopSize
 notes=(Read-Notes)
}
if ($MandatoryMinVersion) {
 $manifest.mandatory=[ordered]@{ minVersion=$MandatoryMinVersion; message=if ($MandatoryMessage) { $MandatoryMessage } else { 'This update is required before using this build.' } }
}
$json=$manifest | ConvertTo-Json -Depth 4
$utf8BOM=New-Object Text.UTF8Encoding($true)
$utf8=New-Object Text.UTF8Encoding($false)
[IO.File]::WriteAllText($feedPath,$json,$utf8BOM)
Copy-Item -LiteralPath $feedPath -Destination (Join-Path $channelDir 'latest.json') -Force
$previousRuntimeIndex=Read-PreviousRuntimeIndex
$previousRuntimeEntries=@()
if ($null -ne $previousRuntimeIndex) {
 if ($previousRuntimeIndex.product -ne 'DSH-MyGo' -or $previousRuntimeIndex.format -ne 'runtime-index' -or $previousRuntimeIndex.target -ne 'windows-amd64') {
  throw 'The existing runtime catalog has an unexpected product, format, or target; refusing to overwrite it.'
 }
 $previousRuntimeEntries=@($previousRuntimeIndex.versions)
}
$currentRuntimeEntry=[ordered]@{kernel=$kernel;url=$runtimeURL;sha256=$runtimeHash;size=$runtimeSize;minApp=$minimumAppVersion}
# PowerShell unwraps a single pipeline result. Even the first release must
# encode versions as a JSON array for the Go runtime catalog reader.
$runtimeVersions=@(Merge-RuntimeIndexEntries $previousRuntimeEntries $currentRuntimeEntry)
$runtimeIndex=[ordered]@{
 product='DSH-MyGo'
 format='runtime-index'
 target='windows-amd64'
 versions=$runtimeVersions
}
$runtimeJson=$runtimeIndex | ConvertTo-Json -Depth 5
[IO.File]::WriteAllText($runtimeFeedPath,$runtimeJson,$utf8BOM)
Copy-Item -LiteralPath $runtimeFeedPath -Destination (Join-Path $channelDir 'runtime.json') -Force
$sums=@("$desktopHash  $desktopName","$runtimeHash  $runtimeName","$bundleHash  $bundleName")
[IO.File]::WriteAllText((Join-Path $versionDir 'SHA256SUMS'),(($sums -join "`n")+"`n"),$utf8)

Write-Output "channel=$Channel version=$Version kernel=$kernel"
Write-Output "desktop=$desktop"
Write-Output "runtime=$runtimeZip"
Write-Output "bundle=$bundle"
Write-Output "feed=$feedPath"
Write-Output "runtimeFeed=$runtimeFeedPath"
Write-Output "desktopSha256=$desktopHash size=$desktopSize"

if ($Publish) {
 # Windows PowerShell turns a native command's stderr into a terminating error
 # under -ErrorActionPreference Stop; gh reports "release not found" there.
 $ErrorActionPreference='Continue'
 $auth=& gh auth status 2>&1
 if ($LASTEXITCODE -ne 0) { throw "gh is not authenticated:`n$auth" }
 $prerelease=if ($Channel -eq 'stable') { $false } else { $true }
 $notesPath=Join-Path $versionDir 'NOTES.md'
 [IO.File]::WriteAllText($notesPath,(Read-Notes),$utf8)
 $title="DSH-MyGo $Version"
 $view=& gh release view $tag --repo $githubRepo --json tagName 2>$null
 if ($LASTEXITCODE -ne 0) {
  # The channel tag is created once, at the commit this build came from; later
  # releases on the channel name their source commit in the notes.
  $target=(& git -C $repo rev-parse HEAD).Trim()
  $ghArgs=@('release','create',$tag,'--repo',$githubRepo,'--target',$target,'--title',$title,'--notes-file',$notesPath)
  if ($prerelease) { $ghArgs+='--prerelease' } else { $ghArgs+='--latest' }
  & gh @ghArgs | Out-Host
  if ($LASTEXITCODE -ne 0) { throw "gh release create failed with exit code $LASTEXITCODE" }
 } else {
  $ghArgs=@('release','edit',$tag,'--repo',$githubRepo,'--title',$title,'--notes-file',$notesPath)
  if ($prerelease) { $ghArgs+='--prerelease' } else { $ghArgs+=@('--prerelease=false','--latest') }
  & gh @ghArgs | Out-Host
  if ($LASTEXITCODE -ne 0) { throw "gh release edit failed with exit code $LASTEXITCODE" }
 }
 # Upload every artifact before the feeds that point at them, and prune old
 # artifacts only afterwards, so a client never reads a feed whose archive is
 # gone. runtime.json goes up before latest.json: a client that follows a new
 # latest.json must find the kernel index it expects beside it.
 & gh release upload $tag $desktop $runtimeZip $bundle (Join-Path $versionDir 'SHA256SUMS') --repo $githubRepo --clobber | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "gh release upload failed with exit code $LASTEXITCODE" }
 & gh release upload $tag $runtimeFeedPath --repo $githubRepo --clobber | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "gh release upload of runtime.json failed with exit code $LASTEXITCODE" }
 & gh release upload $tag $feedPath --repo $githubRepo --clobber | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "gh release upload of latest.json failed with exit code $LASTEXITCODE" }
 if ($PruneOldAssets) {
  $assetNames=& gh release view $tag --repo $githubRepo --json assets --jq '.assets[].name' 2>$null
  # Never delete this release's three archives or either feed, whatever the
   
  # old naming scheme left behind.
  $keep=@($desktopName,$runtimeName,$bundleName,'latest.json','runtime.json','SHA256SUMS')
   $keep+=Get-RuntimeIndexAssetNames $runtimeIndex 'windows-amd64'
  foreach ($name in @($assetNames)) {
   if (-not $name) { continue }
   if ($keep -contains $name) { continue }
   if ($name -like 'DSH-MyGo-*-windows-amd64.zip' -or $name -like 'DSH-MyGo-Setup-*.exe') {
    & gh release delete-asset $tag $name --repo $githubRepo -y | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "gh release delete-asset failed for $name" }
   }
  }
 }
 Write-Output "published=https://github.com/$githubRepo/releases/tag/$tag"
}
