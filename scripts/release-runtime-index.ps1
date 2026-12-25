# Shared release-runtime catalog logic used by release.ps1 and its integration test.

function Get-ReleaseVersionParts([string]$Value) {
 if ($Value -notmatch '^(?<major>0|[1-9][0-9]*)\.(?<minor>0|[1-9][0-9]*)\.(?<patch>0|[1-9][0-9]*)(?:-(?<channel>beta|rc)\.(?<pre>0|[1-9][0-9]*))?$') {
  throw "Invalid application compatibility version: $Value"
 }
 $rank=2
 if ($Matches.channel -eq 'beta') { $rank=0 }
 elseif ($Matches.channel -eq 'rc') { $rank=1 }
 [pscustomobject]@{ major=$Matches.major; minor=$Matches.minor; patch=$Matches.patch; rank=$rank; prerelease=$Matches.pre }
}

function Compare-ReleaseVersion([string]$Left,[string]$Right) {
 $a=Get-ReleaseVersionParts $Left
 $b=Get-ReleaseVersionParts $Right
 foreach ($part in @('major','minor','patch')) {
  $x=([string]$a.$part).TrimStart([char[]]@('0'))
  $y=([string]$b.$part).TrimStart([char[]]@('0'))
  if (-not $x) { $x='0' }
  if (-not $y) { $y='0' }
  if ($x.Length -lt $y.Length) { return -1 }
  if ($x.Length -gt $y.Length) { return 1 }
  $comparison=[string]::CompareOrdinal($x,$y)
  if ($comparison -lt 0) { return -1 }
  if ($comparison -gt 0) { return 1 }
 }
 if ($a.rank -lt $b.rank) { return -1 }
 if ($a.rank -gt $b.rank) { return 1 }
 if ($a.rank -eq 2) { return 0 }
 $x=([string]$a.prerelease).TrimStart([char[]]@('0'))
 $y=([string]$b.prerelease).TrimStart([char[]]@('0'))
 if (-not $x) { $x='0' }
 if (-not $y) { $y='0' }
 if ($x.Length -lt $y.Length) { return -1 }
 if ($x.Length -gt $y.Length) { return 1 }
 return [string]::CompareOrdinal($x,$y)
}

function Get-PinnedMinimumAppVersion([string]$PackageManifestPath) {
 if (-not (Test-Path -LiteralPath $PackageManifestPath -PathType Leaf)) {
  throw "Runtime pin manifest is missing: $PackageManifestPath"
 }
 $manifest=Get-Content -LiteralPath $PackageManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
 $version=[string]$manifest.mygo.minimumAppVersion
 if (-not $version) { throw "Runtime pin must declare mygo.minimumAppVersion: $PackageManifestPath" }
 $null=Get-ReleaseVersionParts $version
 return $version
}

function Merge-RuntimeIndexEntries([object[]]$PreviousEntries,[object]$CurrentEntry) {
 $result=[System.Collections.Generic.List[object]]::new()
 $currentKernel=[string]$CurrentEntry.kernel
 $currentURL=[string]$CurrentEntry.url
 $result.Add($CurrentEntry) # current variant first: Go keeps the first equal-kernel candidate
 $byKey=[System.Collections.Generic.Dictionary[string,object]]::new([StringComparer]::Ordinal)
 foreach ($entry in @($PreviousEntries)) {
  if ($null -eq $entry) { continue }
  $kernel=[string]$entry.kernel
  $url=[string]$entry.url
  $sha=[string]$entry.sha256
  if (-not $kernel -or -not $url -or $sha -notmatch '^[0-9a-fA-F]{64}$') {
   throw 'Previous runtime catalog contains an incomplete entry; refusing to publish a catalog that could lose a compatible runtime.'
  }
  $uri=$null
  if (-not [uri]::TryCreate($url,[UriKind]::Absolute,[ref]$uri) -or $uri.Scheme -notin @('http','https')) {
   throw "Previous runtime catalog has an invalid URL for kernel $kernel."
  }
  $minApp=[string]$entry.minApp
  if ($minApp) { $null=Get-ReleaseVersionParts $minApp }

  # Same kernel + same URL denotes the same channel asset. The new release
  # replaces that row (and its old hash) because the asset may be --clobber'd.
  if ($kernel -ieq $currentKernel -and $url -ceq $currentURL) { continue }
  $key=$kernel+"`n"+$url
  if ($byKey.ContainsKey($key)) {
   $prior=$byKey[$key]
   if ($prior.sha256 -cne $sha) {
    throw "Previous runtime catalog has conflicting hashes for kernel $kernel at URL $url; repair it before publishing."
   }
   # Same bytes with duplicate declarations use the stricter compatibility floor.
   if ($minApp -and (-not $prior.minApp -or (Compare-ReleaseVersion $minApp ([string]$prior.minApp)) -gt 0)) {
    $prior.minApp=$minApp
   }
   continue
  }
  $normalized=[pscustomobject]@{kernel=$kernel;url=$url;sha256=$sha;size=[long]$entry.size;minApp=$minApp}
  $byKey.Add($key,$normalized)
  $result.Add($normalized)
 }
 return $result.ToArray()
}

function Get-RuntimeIndexAssetNames([object]$RuntimeIndex,[string]$Target) {
 $names=[System.Collections.Generic.List[string]]::new()
 foreach ($entry in @($RuntimeIndex.versions)) {
  $uri=$null
  if (-not [uri]::TryCreate([string]$entry.url,[UriKind]::Absolute,[ref]$uri) -or $uri.Scheme -notin @('http','https')) { continue }
  $name=[uri]::UnescapeDataString(($uri.AbsolutePath -split '/')[-1])
  if ($name -match ('^DSH-MyGo-runtime-dsh-.+-'+[regex]::Escape($Target)+'\.zip$') -and -not $names.Contains($name)) {
   $names.Add($name)
  }
 }
 return $names.ToArray()
}
