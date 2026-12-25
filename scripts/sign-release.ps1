#requires -Version 5.1
[CmdletBinding()]
param(
 [string]$Thumbprint=$env:DSH_SIGN_THUMBPRINT,
 [Parameter(Mandatory=$true)][string]$PayloadDir,
 [string]$Version='dev',
 [string]$OutputDir='',
 [string]$TimestampUrl='http://timestamp.digicert.com',
 [string]$MakeNSIS='',
 [switch]$MachineStore,
 [switch]$NoTimestamp
)
$ErrorActionPreference='Stop'
if($NoTimestamp){$TimestampUrl=''}
$root=Split-Path -Parent $PSScriptRoot
if(-not $OutputDir){$OutputDir=Join-Path $root 'dist'}
if(-not $MakeNSIS){$MakeNSIS=Join-Path $root '.cache/tools/Bin/makensis.exe'}
if($Thumbprint -notmatch '^[0-9A-Fa-f]{40}$'){throw 'Supply -Thumbprint with a 40 hex character code-signing certificate thumbprint (or set DSH_SIGN_THUMBPRINT).'}
$Thumbprint=$Thumbprint.ToUpperInvariant()
$cert=@(Get-ChildItem Cert:\CurrentUser\My,Cert:\LocalMachine\My -CodeSigningCert -ErrorAction SilentlyContinue | Where-Object { $_.Thumbprint -eq $Thumbprint } | Select-Object -First 1)
if($cert.Count -eq 0){throw ('No code-signing certificate with thumbprint '+$Thumbprint+' is installed for this user or machine.')}
if(-not $cert[0].HasPrivateKey){throw 'The selected certificate has no private key in this session (USB token not inserted, or cloud key not signed in).'}
$PayloadDir=[IO.Path]::GetFullPath($PayloadDir)
$OutputDir=[IO.Path]::GetFullPath($OutputDir)
if(-not(Test-Path -LiteralPath $MakeNSIS -PathType Leaf)){throw ('makensis not found: '+$MakeNSIS)}
foreach($required in @('DSH-MyGo.exe','runtime\MYGO-OVERLAY.md','runtime\node\bin\node.exe','runtime\node_modules\@deepseek-ai\dsh\lib\profile-boot.js')){
 if(-not(Test-Path -LiteralPath (Join-Path $PayloadDir $required) -PathType Leaf)){throw ('Payload is incomplete: missing '+$required)}
}
function Resolve-SignTool {
 $found=Get-Command signtool.exe -ErrorAction SilentlyContinue
 if($found){return $found.Source}
 $kits='C:\Program Files (x86)\Windows Kits\10\bin'
 if(Test-Path $kits){
  $candidate=Get-ChildItem $kits -Directory | Where-Object { $_.Name -match '^\d+(\.\d+){1,3}$' } | Sort-Object { [version]$_.Name } -Descending |
   ForEach-Object { Join-Path $_.FullName 'x64\signtool.exe' } | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -First 1
  if($candidate){return $candidate}
 }
 throw 'signtool.exe was not found. Install the Windows SDK, or put signtool on PATH.'
}
$signTool=Resolve-SignTool
function Invoke-Sign([string]$file){
 $arguments=@('sign','/fd','SHA256')
 if($TimestampUrl){ $arguments+=@('/tr',$TimestampUrl,'/td','SHA256') }
 $arguments+=@('/sha1',$Thumbprint)
 if($MachineStore){$arguments+='/sm'}
 $arguments+=$file
 & $signTool @arguments | Out-Host
 if($LASTEXITCODE -ne 0){throw ('signtool failed with exit code '+$LASTEXITCODE+': '+$file)}
 $signature=Get-AuthenticodeSignature -LiteralPath $file
 if($null -eq $signature.SignerCertificate -or $signature.Status -eq 'NotSigned' -or $signature.Status -eq 'HashMismatch'){
  throw ('Signature is not usable for '+$file+': '+$signature.Status)
 }
 if($signature.Status -ne 'Valid'){Write-Warning ('Signature status is '+$signature.Status+' (expected Valid only when the signing chain is trusted on this machine).')}
 if($TimestampUrl -and $null -eq $signature.TimeStamperCertificate){Write-Warning ('No timestamp countersignature on '+$file)}
 return $signature
}
$payloadExe=Join-Path $PayloadDir 'DSH-MyGo.exe'
Write-Host ('[1/5] signing payload executable: '+$payloadExe)
$exeSignature=Invoke-Sign $payloadExe
New-Item -ItemType Directory -Path $OutputDir -Force | Out-Null
$ownedFilesInclude=Join-Path $OutputDir ('installer-owned-'+[guid]::NewGuid().ToString('N')+'.nsh')
Write-Host '[2/5] generating the uninstall ownership list'
& (Join-Path $PSScriptRoot 'generate-installer-owned-files.ps1') -PayloadDir $PayloadDir -OutputPath $ownedFilesInclude | Out-Null
$installer=Join-Path $OutputDir ('DSH-MyGo-Setup-'+$Version+'.exe')
Write-Host ('[3/5] compiling installer: '+$installer)
& $MakeNSIS /INPUTCHARSET UTF8 /V2 "/DVERSION=$Version" "/DPAYLOAD_DIR=$PayloadDir" "/DOUTPUT_FILE=$installer" "/DOWNED_FILES_INCLUDE=$ownedFilesInclude" (Join-Path $root 'ops/installer.nsi') | Out-Host
if($LASTEXITCODE -ne 0){throw ('makensis failed with exit code '+$LASTEXITCODE)}
if(-not(Test-Path -LiteralPath $installer -PathType Leaf)){throw 'makensis reported success but produced no installer'}
Write-Host ('[4/5] signing installer: '+$installer)
$installerSignature=Invoke-Sign $installer
Write-Host '[5/5] writing the build audit'
$payloadFiles=Get-ChildItem -LiteralPath $PayloadDir -Recurse -File
$audit=[ordered]@{
 product='DSH-MyGo'; version=$Version
 source=@{path=(Join-Path $root 'ops/installer.nsi');sha256=(Get-FileHash -LiteralPath (Join-Path $root 'ops/installer.nsi') -Algorithm SHA256).Hash.ToLowerInvariant()}
 payload=@{path=$PayloadDir;files=@($payloadFiles).Count;bytes=(@($payloadFiles|Measure-Object Length -Sum)[0].Sum);executableSHA256=(Get-FileHash -LiteralPath $payloadExe -Algorithm SHA256).Hash.ToLowerInvariant()}
 installer=@{path=$installer;bytes=(Get-Item -LiteralPath $installer).Length;sha256=(Get-FileHash -LiteralPath $installer -Algorithm SHA256).Hash.ToLowerInvariant();signerSubject=$installerSignature.SignerCertificate.Subject;signerThumbprint=$installerSignature.SignerCertificate.Thumbprint;timestamped=($null -ne $installerSignature.TimeStamperCertificate);timestampUrl=$TimestampUrl;signed=$true}
 signedAt=(Get-Date).ToString('o')
}
$auditPath=Join-Path $OutputDir ('DSH-MyGo-Setup-'+$Version+'.audit.json')
$audit | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $auditPath -Encoding UTF8
Remove-Item -LiteralPath $ownedFilesInclude -Force -ErrorAction SilentlyContinue
[ordered]@{installer=$installer;bytes=$audit.installer.bytes;sha256=$audit.installer.sha256;signatureStatus=$installerSignature.Status;timestamped=$audit.installer.timestamped;audit=$auditPath} | Format-List
