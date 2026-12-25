#requires -Version 5.1
param(
 [Parameter(Mandatory=$true)][string] $Source,
 [Parameter(Mandatory=$true)][string] $Destination
)
$ErrorActionPreference='Stop'

# A correctly labelled payload can still contain an interpreter for another
# architecture. Inspect the PE headers without executing the supplied files.
function Assert-PrimaryRuntimeExecutable {
 param([string]$Path)
 $reader=[IO.BinaryReader]::new([IO.File]::OpenRead($Path))
 try {
  if ($reader.BaseStream.Length -ge 64 -and $reader.ReadUInt16() -eq 0x5a4d) {
   $reader.BaseStream.Position=60
   $pe=$reader.ReadUInt32()
   if ($pe -ge 64 -and $pe -le ($reader.BaseStream.Length-6)) {
    $reader.BaseStream.Position=$pe
    if ($reader.ReadUInt32() -eq 0x4550 -and $reader.ReadUInt16() -eq 0x8664) { return }
   }
  }
  throw "Expected a Windows x64 primary runtime executable: $Path"
 } finally { $reader.Dispose() }
}

# Check the Windows entries consumed by dsh-tool-workspace-dependencies.
# payloadDigest identifies the upstream build inputs, not a hash of this tree.
function Assert-PrimaryRuntime {
 param([string]$Directory)
 $manifest=Join-Path $Directory 'runtime.json'
 if (-not (Test-Path -LiteralPath $manifest -PathType Leaf)) { throw "Missing primary runtime manifest: $manifest" }
 $info=Get-Content -LiteralPath $manifest -Raw -Encoding UTF8 | ConvertFrom-Json
 if ($info -isnot [pscustomobject] -or $info.platform -isnot [string] -or $info.platform -cne 'win32' -or
     $info.arch -isnot [string] -or $info.arch -cne 'x64') {
  throw "Expected a win32/x64 primary runtime: $manifest"
 }
 if ($info.desktopVersion -isnot [string] -or [string]::IsNullOrWhiteSpace($info.desktopVersion) -or
     ($info.PSObject.Properties['payloadDigest'] -and ($info.payloadDigest -isnot [string] -or $info.payloadDigest -cnotmatch '^[0-9a-f]{64}$'))) {
  throw "Invalid primary runtime metadata: $manifest"
 }
 $versions=$info
 $legacy=$info.PSObject.Properties['components']
 if ($legacy) {
  if ($info.components -isnot [pscustomobject] -or $info.PSObject.Properties['python'] -or
      $info.PSObject.Properties['node'] -or $info.PSObject.Properties['pnpm']) {
   throw "Invalid primary runtime components: $manifest"
  }
  $versions=$info.components
 }
 $required=@('python')
 if ($legacy) { $required+=@('numpy','pandas') }
 if ($versions.PSObject.Properties['node'] -or $versions.PSObject.Properties['pnpm']) { $required+='node' }
 if ($versions.PSObject.Properties['pnpm']) { $required+='pnpm' }
 foreach ($component in $required) {
  if ($versions.$component -isnot [string] -or $versions.$component -notmatch '^\d+\.\d+\.\d+(?:[-+][\w.-]+)?$') {
   throw "Invalid primary runtime $component version: $manifest"
  }
 }
 if (-not $legacy -or $info.PSObject.Properties['pythonPackages']) {
  if ($info.pythonPackages -isnot [pscustomobject]) { throw "Invalid pythonPackages in $manifest" }
  $names=@{}
  foreach ($pkg in $info.pythonPackages.PSObject.Properties) {
   $name=$pkg.Name -replace '[-_.]+','-'
   if ($pkg.Name -notmatch '^[a-z0-9][a-z0-9._-]*$' -or $pkg.Value -isnot [string] -or
       $pkg.Value -notmatch '^\d[\w.!+-]*$' -or $names.ContainsKey($name) -or
       ($legacy -and $name -in @('numpy','pandas') -and $versions.$name -cne $pkg.Value)) {
    throw "Invalid Python distribution in $manifest"
   }
   $names[$name]=$true
  }
 }
 $files=@('dependencies/python/python.exe')
 $dirs=@('dependencies/python/Lib/site-packages')
 if ('node' -in $required) {
  $files+='dependencies/node/bin/node.exe'
  $dirs+='dependencies/node/node_modules'
 }
 if ('pnpm' -in $required) { $files+='dependencies/pnpm/bin/pnpm.mjs' }
 foreach ($entry in $files) {
  $path=Join-Path $Directory $entry
  if (-not (Test-Path -LiteralPath $path -PathType Leaf) -or (Get-Item -LiteralPath $path).Length -eq 0) {
   throw "Missing or empty primary runtime file: $path"
  }
  if ($entry.EndsWith('.exe')) { Assert-PrimaryRuntimeExecutable $path }
 }
 foreach ($entry in $dirs) {
  if (-not (Test-Path -LiteralPath (Join-Path $Directory $entry) -PathType Container)) {
   throw "Missing primary runtime directory: $entry"
  }
 }
}

if ($Source -notmatch '^(?:[A-Za-z]:[\\/]|[\\/]{2}[^\\/]+[\\/][^\\/]+[\\/])') {
 throw 'DSH_PRIMARY_RUNTIME must be an absolute Windows path.'
}
$from=(Get-Item -LiteralPath $Source -Force)
$to=[IO.Path]::GetFullPath($Destination)
if (-not $from.PSIsContainer -or $to.StartsWith($from.FullName.TrimEnd('\')+'\',[StringComparison]::OrdinalIgnoreCase)) {
 throw 'Primary runtime source must be a directory separate from its destination.'
}
if (Test-Path -LiteralPath $to) { throw "Primary runtime destination already exists: $to" }
if (($from.Attributes -band [IO.FileAttributes]::ReparsePoint) -or
    (Get-ChildItem -LiteralPath $from.FullName -Recurse -Force -Attributes ReparsePoint | Select-Object -First 1)) {
 throw "Primary runtime must not contain filesystem links: $Source"
}
Assert-PrimaryRuntime $from.FullName
$parent=Split-Path -Parent $to
New-Item -ItemType Directory -Path $parent -Force | Out-Null
$privatePath=Join-Path $parent ('.stage-primary-'+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $privatePath | Out-Null
try {
 & robocopy.exe $from.FullName $privatePath /E /XJ /COPY:DAT /DCOPY:DAT /R:1 /W:1 /NFL /NDL /NJH /NJS /NP | Out-Host
 if ($LASTEXITCODE -gt 7) { throw "Primary runtime copy failed with exit code $LASTEXITCODE." }
 Assert-PrimaryRuntime $privatePath
 [IO.Directory]::Move($privatePath,$to)
} finally {
 if (Test-Path -LiteralPath $privatePath) { Remove-Item -LiteralPath $privatePath -Recurse -Force }
}
$global:LASTEXITCODE=0
Write-Output $to
