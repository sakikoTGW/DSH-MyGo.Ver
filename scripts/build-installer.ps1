param(
 [string] $Version='dev',
 [string] $RuntimeSource=$env:DSH_MYGO_PACKAGE_RUNTIME,
 [string] $NodeSource=$env:DSH_MYGO_PACKAGE_NODE,
 [string] $UpdateURL=$env:DSH_MYGO_APP_UPDATE_URL,
 [string] $OutputDir='',
 [string] $MakeNSIS='',
 [switch] $SkipBuild
)
$ErrorActionPreference='Stop'
$root=Split-Path -Parent $PSScriptRoot
function Resolve-MakeNSIS([string]$Path) {
 # -MakeNSIS wins, then PATH, then this machine's fixed NSIS install.
 if ($Path) {
  if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { throw "makensis was not found: $Path" }
  return $Path
 }
 $command=Get-Command makensis.exe -ErrorAction SilentlyContinue
 if ($command) { return $command.Source }
 $fallback='E:\nsis-dist\Bin\makensis.exe'
 if (Test-Path -LiteralPath $fallback -PathType Leaf) { return $fallback }
 throw 'makensis.exe was not found. Pass -MakeNSIS, put makensis.exe on PATH, or install NSIS at E:\nsis-dist\Bin\makensis.exe.'
}
Push-Location -LiteralPath $root
try {
 if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Invalid Version.' }
 if ($OutputDir -eq '') { $OutputDir=Join-Path $root 'dist' }
 $OutputDir=[IO.Path]::GetFullPath($OutputDir)
 . (Join-Path $PSScriptRoot 'windows-release-integrity.ps1')
 if ((Get-WindowsReleaseProcessIntegrityRid) -lt 8192) { throw 'Build Windows releases from a normal Medium-integrity or higher Windows shell.' }
 $outputAncestor=$OutputDir
 while (-not (Test-Path -LiteralPath $outputAncestor)) {
  $outputAncestor=Split-Path -Parent $outputAncestor
  if (-not $outputAncestor) { throw 'No existing output directory ancestor.' }
 }
 Assert-WindowsReleaseIntegrity -Path $outputAncestor | Out-Null
 New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
 Assert-WindowsReleaseIntegrity -Path $OutputDir | Out-Null
 $MakeNSIS=(Resolve-Path -LiteralPath (Resolve-MakeNSIS $MakeNSIS)).Path
 Assert-WindowsReleaseIntegrity -Path $MakeNSIS | Out-Null
 if (-not $RuntimeSource) { throw 'Supply -RuntimeSource or DSH_MYGO_PACKAGE_RUNTIME with the installed SDK root.' }
 if (-not $NodeSource) { $nodeCommand=Get-Command node.exe -ErrorAction Stop; $NodeSource=$nodeCommand.Source }
 if (-not $SkipBuild) {
  $buildArgs=@('-NoProfile','-ExecutionPolicy','Bypass','-File',(Join-Path $root 'scripts/build-windows.ps1'),'-Version',$Version,'-OutputDir',$OutputDir)
  if ($UpdateURL) { $buildArgs+=@('-UpdateURL',$UpdateURL) }
  & powershell.exe @buildArgs | Out-Host
  if ($LASTEXITCODE -ne 0) { throw "Windows build failed with exit code $LASTEXITCODE." }
 }
 $stage=Join-Path $root ('.cache/release-stage-'+[guid]::NewGuid().ToString('N'))
 New-Item -ItemType Directory -Path $stage -Force | Out-Null
 Copy-Item -LiteralPath (Join-Path $OutputDir 'DSH-MyGo.exe') -Destination $stage
 Get-ChildItem -LiteralPath $OutputDir -Filter '*.dll' -File | Copy-Item -Destination $stage
 & (Join-Path $PSScriptRoot 'stage-genui-licenses.ps1') -Destination $stage | Out-Null
 & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $root 'scripts/stage-runtime.ps1') -RuntimeSource $RuntimeSource -NodeSource $NodeSource -Destination (Join-Path $stage 'runtime') -Target windows-amd64 | Out-Host
 if ($LASTEXITCODE -ne 0) { throw "Runtime staging failed with exit code $LASTEXITCODE." }
 $exe=Join-Path $stage 'DSH-MyGo.exe'
 $runtimeMetadata=Get-Content -LiteralPath (Join-Path $stage 'runtime/mygo-runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
 $kernel=[string]$runtimeMetadata.runtimeVersion
 if ($runtimeMetadata.product -ne 'DSH-MyGo' -or $runtimeMetadata.target -ne 'windows-amd64' -or $kernel -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Staged runtime metadata is invalid.' }
 # The payload stays the full package (shell plus runtime). Its name carries the
 # kernel it ships, so an installer never masquerades as a shell-only package.
 $releaseName="$Version+dsh-$kernel"
 if ($env:DSH_SIGN_THUMBPRINT) {
  $signtool=Get-Command signtool.exe -ErrorAction Stop
  & $signtool.Source sign /fd SHA256 /tr 'http://timestamp.digicert.com' /td SHA256 /sha1 $env:DSH_SIGN_THUMBPRINT $exe
  if ($LASTEXITCODE -ne 0) { throw "signtool failed with exit code $LASTEXITCODE." }
 }
 $bundle=Join-Path $OutputDir "DSH-MyGo-$releaseName-windows-amd64.zip"
 & (Join-Path $PSScriptRoot 'build-bundle.ps1') -PayloadRoot $stage -Destination $bundle -Version $Version -Target 'windows-amd64' -Kernel $kernel | Out-Host
 $ownedFilesInclude=Join-Path $root ('.cache/installer-owned-'+[guid]::NewGuid().ToString('N')+'.nsh')
 & (Join-Path $PSScriptRoot "generate-installer-owned-files.ps1") -PayloadDir $stage -OutputPath $ownedFilesInclude | Out-Null
 $installer=Join-Path $OutputDir "DSH-MyGo-Setup-$releaseName.exe"
 & $MakeNSIS /INPUTCHARSET UTF8 "/DVERSION=$Version" "/DPAYLOAD_DIR=$stage" "/DOUTPUT_FILE=$installer" "/DOWNED_FILES_INCLUDE=$ownedFilesInclude" (Join-Path $root 'ops/installer.nsi')
 if ($LASTEXITCODE -ne 0) { throw "makensis failed with exit code $LASTEXITCODE." }
 if ($env:DSH_SIGN_THUMBPRINT) {
  & $signtool.Source sign /fd SHA256 /tr 'http://timestamp.digicert.com' /td SHA256 /sha1 $env:DSH_SIGN_THUMBPRINT $installer
  if ($LASTEXITCODE -ne 0) { throw "Installer signing failed with exit code $LASTEXITCODE." }
 }
 Assert-WindowsReleaseIntegrity -Path $installer | Out-Null
 $installerIntegrityRid=Get-WindowsReleaseIntegrityRid -Path $installer
 $audit=@{installerIntegrityRid=$installerIntegrityRid; product='DSH-MyGo'; version=$Version; kernel=$kernel; runtimeSource=(Resolve-Path -LiteralPath $RuntimeSource).Path; stage=$stage; installer=$installer; executableSHA256=(Get-FileHash -LiteralPath $exe).Hash.ToLowerInvariant(); installerSHA256=(Get-FileHash -LiteralPath $installer).Hash.ToLowerInvariant(); signed=[bool]$env:DSH_SIGN_THUMBPRINT;bundle=$bundle;bundleSHA256=(Get-FileHash -LiteralPath $bundle).Hash.ToLowerInvariant() }
 $audit | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $stage 'build-audit.json') -Encoding UTF8
 Get-Item -LiteralPath $installer
} finally { Pop-Location }
