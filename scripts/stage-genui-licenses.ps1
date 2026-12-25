#requires -Version 5.1
param(
 [Parameter(Mandatory=$true)][string] $Destination,
 [string] $SourceRoot=''
)
$ErrorActionPreference='Stop'
Set-StrictMode -Version 2.0
if (-not $SourceRoot) { $SourceRoot=Split-Path -Parent $PSScriptRoot }
$source=(Resolve-Path -LiteralPath $SourceRoot).Path.TrimEnd('\','/')
$inventoryPath=Join-Path $source 'licenses/genui-vendors.json'
$inventory=[IO.File]::ReadAllText($inventoryPath) | ConvertFrom-Json
if ($inventory.schemaVersion -ne 1 -or @($inventory.components).Count -eq 0) { throw 'Invalid GenUI license inventory.' }

function Resolve-VendoredFiles([string]$Relative) {
 # Build/staging may use only checked-in vendored inputs, never a developer's
 # temporary checkout, dependency install or network connection.
 if ([IO.Path]::IsPathRooted($Relative) -or $Relative -match '(^|[/\\])(\.\.?|node_modules)([/\\]|$)' -or $Relative -match '(^|[/\\])\.') { throw "Invalid vendored license input: $Relative" }
 $absolute=Join-Path $source $Relative
 $parent=[IO.Path]::GetFullPath((Split-Path -Parent $absolute))
 if ($parent -ne $source -and -not $parent.StartsWith($source+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)) { throw "Vendored input escaped source root: $Relative" }
 if ([Management.Automation.WildcardPattern]::ContainsWildcardCharacters($Relative)) {
  $leaf=Split-Path -Leaf $absolute
  if ([Management.Automation.WildcardPattern]::ContainsWildcardCharacters($parent)) { throw "Only filename wildcards are supported: $Relative" }
  $files=@(Get-ChildItem -LiteralPath $parent -Filter $leaf -File | Sort-Object Name)
 } else {
  if (-not (Test-Path -LiteralPath $absolute -PathType Leaf)) { throw "Missing vendored asset/license: $Relative" }
  $files=@(Get-Item -LiteralPath $absolute)
 }
 if ($files.Count -eq 0) { throw "Missing vendored asset/license: $Relative" }
 return $files
}
function Get-VendoredRecord($File) {
 return [ordered]@{
  path=$File.FullName.Substring($source.Length+1).Replace('\','/')
  bytes=$File.Length
  sha256=(Get-FileHash -LiteralPath $File.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
 }
}
function Write-ChangedText([string]$Path,[string]$Text) {
 if ((Test-Path -LiteralPath $Path -PathType Leaf) -and [IO.File]::ReadAllText($Path) -ceq $Text) { return }
 [IO.File]::WriteAllText($Path,$Text,[Text.UTF8Encoding]::new($false))
}

$text=[Text.StringBuilder]::new()
[void]$text.Append("DSH-MyGo GenUI third-party notices`n=================================`n`n")
[void]$text.Append($inventory.scope+"`n`n")
[void]$text.Append("The following original license and notice texts accompany the embedded assets.`nExact asset and notice hashes are recorded in THIRD-PARTY-LICENSES.json.`n`n")
$components=@()
$seen=@{}
foreach ($component in $inventory.components) {
 if (-not $component.id -or $seen.ContainsKey($component.id) -or -not $component.version -or @($component.sources).Count -eq 0 -or @($component.assets).Count -eq 0 -or @($component.notices).Count -eq 0) { throw 'Incomplete or duplicate component in GenUI license inventory.' }
 $seen[$component.id]=$true
 $assets=@()
 foreach ($pattern in $component.assets) {
  foreach ($file in @(Resolve-VendoredFiles $pattern)) { $assets+=Get-VendoredRecord $file }
 }
 [void]$text.Append("======================================================================`n$($component.name)`nVersion: $($component.version)`nLicense: $($component.license)`n")
 foreach ($url in $component.sources) { [void]$text.Append("Source: $url`n") }
 [void]$text.Append("`n")
 $notices=@()
 foreach ($relative in $component.notices) {
  foreach ($file in @(Resolve-VendoredFiles $relative)) {
   $body=[IO.File]::ReadAllText($file.FullName).Replace("`r`n","`n")
   if ([string]::IsNullOrWhiteSpace($body) -or $body.Length -lt 128) { throw "Incomplete license text: $relative" }
   $notices+=Get-VendoredRecord $file
   [void]$text.Append("----- $relative -----`n$($body.TrimEnd())`n`n")
  }
 }
 $components+=[ordered]@{id=$component.id;name=$component.name;version=$component.version;license=$component.license;sources=@($component.sources);assets=$assets;notices=$notices}
}
# Validate every source before creating output. Runtime staging publishes this
# directory atomically; dev refreshes these text files without restarting a GUI.
$output=[IO.Path]::GetFullPath($Destination)
New-Item -ItemType Directory -Path $output -Force | Out-Null
$noticePath=Join-Path $output 'THIRD-PARTY-NOTICES.txt'
Write-ChangedText $noticePath $text.ToString()
$manifest=[ordered]@{
 schemaVersion=1
 scope=$inventory.scope
 inventory=[ordered]@{path='licenses/genui-vendors.json';sha256=(Get-FileHash -LiteralPath $inventoryPath -Algorithm SHA256).Hash.ToLowerInvariant()}
 notice=[ordered]@{path='THIRD-PARTY-NOTICES.txt';sha256=(Get-FileHash -LiteralPath $noticePath -Algorithm SHA256).Hash.ToLowerInvariant()}
 components=$components
}
Write-ChangedText (Join-Path $output 'THIRD-PARTY-LICENSES.json') (($manifest | ConvertTo-Json -Depth 12)+"`n")
$global:LASTEXITCODE=0
Write-Output $noticePath
