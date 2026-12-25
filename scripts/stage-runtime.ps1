param(
 [Parameter(Mandatory=$true)][string] $RuntimeSource,
 [Parameter(Mandatory=$true)][string] $NodeSource,
 [Parameter(Mandatory=$true)][string] $Destination,
 [ValidateSet('windows-amd64','darwin-arm64','darwin-amd64')][string] $Target='windows-amd64',
 [AllowEmptyString()][string] $PrimaryRuntimeSource
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'release-runtime-index.ps1')
$minimumAppVersion=Get-PinnedMinimumAppVersion (Join-Path (Split-Path -Parent $PSScriptRoot) 'ops/release-runtime/package.json')
$source=(Resolve-Path -LiteralPath $RuntimeSource).Path
$boot=Join-Path $source 'node_modules/@deepseek-ai/dsh/lib/profile-boot.js'
if (-not (Test-Path -LiteralPath $boot -PathType Leaf)) { throw "RuntimeSource must be an installed SDK root: $boot" }
$node=(Resolve-Path -LiteralPath $NodeSource).Path
if (Test-Path -LiteralPath $node -PathType Container) {
 $relative=if ($Target -eq 'windows-amd64' -and (Test-Path -LiteralPath (Join-Path $node 'node.exe'))) {'node.exe'} elseif ($Target -eq 'windows-amd64') {'bin/node.exe'} else {'bin/node'}
 $node=Join-Path $node $relative
}
if (-not (Test-Path -LiteralPath $node -PathType Leaf)) { throw "Node executable is missing: $node" }
$stream=[IO.File]::OpenRead($node)
$reader=[IO.BinaryReader]::new($stream)
try {
 if ($stream.Length -lt 64) { throw 'Node executable has an incomplete header.' }
 $magic=$reader.ReadUInt32()
 if ($Target -eq 'windows-amd64') {
  if (($magic -band 65535) -ne 23117) { throw 'Windows package requires a Windows Node executable.' }
  $stream.Position=60; $pe=$reader.ReadUInt32()
  if ($pe -gt ($stream.Length-6)) { throw 'Invalid Node PE header.' }
  $stream.Position=$pe
  if ($reader.ReadUInt32() -ne 17744 -or $reader.ReadUInt16() -ne 34404) { throw 'Windows package requires x64 Node.' }
 } else {
  if ($magic -ne 4277009103) { throw 'macOS package requires a 64-bit Mach-O Node executable.' }
  $cpu=$reader.ReadUInt32()
  $expected=if ($Target -eq 'darwin-arm64') {16777228} else {16777223}
  if ($cpu -ne $expected) { throw "Node architecture does not match $Target." }
 }
} finally { $reader.Dispose(); $stream.Dispose() }
$architecture=if ($Target -eq 'darwin-arm64') {'arm64'} else {'x64'}
if ($Target.StartsWith('darwin')) {
 $native=Join-Path $source "node_modules/@deepseek-ai/node-addon-system-darwin-$architecture/bin/system.node"
 if (-not (Test-Path -LiteralPath $native -PathType Leaf)) { throw "RuntimeSource must include the target macOS native dependencies: $native" }
}
# Runtime updates install the DSH kernel through npm next to the bundled Node.
# A node-only bundle would appear healthy until the first runtime update.
$nodeBase=Split-Path -Parent $node
$nodeHome=if ((Split-Path -Leaf $nodeBase) -eq 'bin') {Split-Path -Parent $nodeBase} else {$nodeBase}
$npmRelative=if ($Target -eq 'windows-amd64') {'node_modules/npm/bin/npm-cli.js'} else {'lib/node_modules/npm/bin/npm-cli.js'}
$npmSource=if ($Target -eq 'windows-amd64') {Join-Path $nodeBase $npmRelative} else {Join-Path $nodeHome $npmRelative}
if (-not (Test-Path -LiteralPath $npmSource -PathType Leaf)) { throw "A complete app requires Node with npm for runtime updates: $npmSource" }
$destinationPath=[IO.Path]::GetFullPath($Destination)
if ($destinationPath -eq $source -or $destinationPath.StartsWith($source+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase) -or $source.StartsWith($destinationPath+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)) { throw 'Destination must be separate from RuntimeSource.' }
if (Test-Path -LiteralPath $destinationPath) { throw "Runtime staging destination already exists: $destinationPath" }
$destinationParent=Split-Path -Parent $destinationPath
New-Item -ItemType Directory -Path $destinationParent -Force | Out-Null
$workingDestination=Join-Path $destinationParent ('.stage-runtime-'+[guid]::NewGuid().ToString('N'))
try {
 New-Item -ItemType Directory -Path $workingDestination | Out-Null
 Copy-Item -LiteralPath (Join-Path $source 'package.json') -Destination $workingDestination
# The overlay note travels with the kernel so an installed MyGo can explain its
# DSH-boundary changes without the source tree.
$overlay=Join-Path (Split-Path -Parent $PSScriptRoot) 'docs/dsh-overlay.md'
if (-not (Test-Path -LiteralPath $overlay -PathType Leaf)) { throw "MyGo DSH overlay is missing: $overlay" }
Copy-Item -LiteralPath $overlay -Destination (Join-Path $workingDestination 'MYGO-OVERLAY.md')
& (Join-Path $PSScriptRoot 'stage-genui-licenses.ps1') -Destination $workingDestination | Out-Null
# Preserve the installed dependency tree, including nested optional native packages.
if ($env:OS -eq 'Windows_NT') {
 & robocopy.exe (Join-Path $source 'node_modules') (Join-Path $workingDestination 'node_modules') /E /COPY:DAT /DCOPY:DAT /R:1 /W:1 /NFL /NDL /NJH /NJS /NP | Out-Host
 if ($LASTEXITCODE -gt 7) { throw "Runtime copy failed with exit code $LASTEXITCODE." }
} else { Copy-Item -LiteralPath (Join-Path $source 'node_modules') -Destination $workingDestination -Recurse }
$nodeRoot=Join-Path $workingDestination 'node'
$nodeDir=Join-Path $nodeRoot 'bin'
New-Item -ItemType Directory -Path $nodeDir -Force | Out-Null
Copy-Item -LiteralPath $node -Destination (Join-Path $nodeDir $(if ($Target -eq 'windows-amd64') {'node.exe'} else {'node'}))
if ($Target -eq 'windows-amd64') {
 foreach ($entry in @('node_modules','npm','npm.cmd','npx','npx.cmd','corepack','corepack.cmd')) {
  $candidate=Join-Path $nodeBase $entry
  if (Test-Path -LiteralPath $candidate) { Copy-Item -LiteralPath $candidate -Destination $nodeDir -Recurse -Force }
 }
} else {
 $modules=Join-Path $nodeHome 'lib/node_modules'
 if (Test-Path -LiteralPath $modules) {
  New-Item -ItemType Directory -Path (Join-Path $nodeRoot 'lib') -Force | Out-Null
  Copy-Item -LiteralPath $modules -Destination (Join-Path $nodeRoot 'lib') -Recurse -Force
  foreach ($name in @('npm','npx')) {
   $launcher='#!/bin/sh'+"
"+'exec "$(dirname "$0")/node" "$(dirname "$0")/../lib/node_modules/npm/bin/'+$name+'-cli.js" "$@"'+"
"
   [IO.File]::WriteAllText((Join-Path $nodeDir $name),$launcher,[Text.UTF8Encoding]::new($false))
  }
 }
}
foreach ($entry in @('LICENSE','LICENSE.txt')) {
 $candidate=Join-Path $nodeHome $entry
 if (Test-Path -LiteralPath $candidate) { Copy-Item -LiteralPath $candidate -Destination $nodeRoot -Force }
}
if ($Target -eq 'windows-amd64') {
 # An explicit empty value opts out. Windows PowerShell 5.1 removes empty
 # environment variables, so callers can also pass -PrimaryRuntimeSource ''.
 if (-not $PSBoundParameters.ContainsKey('PrimaryRuntimeSource')) {
  $candidate=Join-Path $source 'primary-runtime'
  if (Test-Path Env:DSH_PRIMARY_RUNTIME) { $PrimaryRuntimeSource=$env:DSH_PRIMARY_RUNTIME }
  elseif (Test-Path -LiteralPath $candidate) { $PrimaryRuntimeSource=$candidate }
 }
 if ($PrimaryRuntimeSource) {
  & (Join-Path $PSScriptRoot 'stage-primary-runtime.ps1') -Source $PrimaryRuntimeSource -Destination (Join-Path $workingDestination 'primary-runtime') | Out-Null
 }
}
$manifest=Get-Content -LiteralPath (Join-Path $source 'node_modules/@deepseek-ai/dsh/package.json') -Raw | ConvertFrom-Json
$metadata=@{ product='DSH-MyGo'; target=$Target; runtimeVersion=$manifest.version; minApp=$minimumAppVersion; nodeSHA256=(Get-FileHash -LiteralPath $node -Algorithm SHA256).Hash.ToLowerInvariant(); npmIncluded=(Test-Path -LiteralPath $(if ($Target -eq 'windows-amd64') {Join-Path $nodeDir 'node_modules/npm/bin/npm-cli.js'} else {Join-Path $nodeRoot 'lib/node_modules/npm/bin/npm-cli.js'})); createdAt=[datetime]::UtcNow.ToString('o') }
[IO.File]::WriteAllText((Join-Path $workingDestination 'mygo-runtime.json'),($metadata | ConvertTo-Json),[Text.UTF8Encoding]::new($false))
 [IO.Directory]::Move($workingDestination,$destinationPath)
} finally {
 if (Test-Path -LiteralPath $workingDestination) { Remove-Item -LiteralPath $workingDestination -Recurse -Force -ErrorAction SilentlyContinue }
}
$global:LASTEXITCODE=0
Write-Output $destinationPath
