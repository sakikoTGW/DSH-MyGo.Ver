#requires -Version 5.1
<#
Regression test for the installer's install-directory guards.

Real bug this pins: ValidateInstallDirectory used NSIS's GetFullPathName, which
only resolves paths that already exist. Every fresh install (the directory does
not exist yet) therefore failed with exit code 3 before anything was written.
#>
[CmdletBinding()]
param(
 [string] $MakeNSIS = '',
 [string] $Include = '',
 [switch] $Legacy
)
$ErrorActionPreference='Stop'
Set-StrictMode -Version 2.0
$root=Split-Path -Parent $PSScriptRoot
if (-not $Include) { $Include=Join-Path $root 'ops/installer-directory.nsh' }
if (-not $Legacy) { $Legacy = $false }
if (-not (Test-Path -LiteralPath $Include -PathType Leaf)) { throw "Directory guard include is missing: $Include" }
if (-not $MakeNSIS) {
 $command=Get-Command makensis.exe -ErrorAction SilentlyContinue
 if ($command) { $MakeNSIS=$command.Source } elseif (Test-Path -LiteralPath 'E:\nsis-dist\Bin\makensis.exe') { $MakeNSIS='E:\nsis-dist\Bin\makensis.exe' } else { throw 'makensis.exe was not found.' }
}
$work=Join-Path ([IO.Path]::GetTempPath()) ('mygo-installer-directory-test-'+[guid]::NewGuid().ToString('N'))
$utf8=[Text.UTF8Encoding]::new($false)
try {
 New-Item -ItemType Directory -Path $work | Out-Null
 $fixture=Join-Path $work 'fixture.nsi'
 $setup=Join-Path $work 'fixture-setup.exe'
 $source=@"
Unicode true
RequestExecutionLevel user
OutFile "$($setup.Replace('\','\\'))"
InstallDir "`$LOCALAPPDATA\Fixture"
!include "$($Include.Replace('\','\\'))"
Section
 ReadEnvStr `$1 "MYGO_TEST_INSTDIR"
 StrCmp `$1 "" +2
  StrCpy `$INSTDIR `$1
 Call ValidateInstallDirectory
 SetErrorLevel 0
 Quit
SectionEnd
Section "Uninstall"
 Call un.ValidateInstallDirectory
 SetErrorLevel 0
 Quit
SectionEnd
"@
 [IO.File]::WriteAllText($fixture,$source,$utf8)
 & $MakeNSIS /INPUTCHARSET UTF8 $fixture | Out-Null
 if ($LASTEXITCODE -ne 0) { throw 'makensis failed for the directory fixture.' }
 $existing=Join-Path $work 'existing-target'
  $junctionTarget=Join-Path $work 'junction-target'
  $junction=Join-Path $work 'junction-link'
  New-Item -ItemType Directory -Path $junctionTarget | Out-Null
  & $env:ComSpec /d /c "mklink /J `"$junction`" `"$junctionTarget`"" | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not create the NTFS junction regression fixture.' }

 New-Item -ItemType Directory -Path $existing | Out-Null
 $localPrograms=Join-Path $env:LOCALAPPDATA 'Programs\DSH-MyGo'
 $cases=@(
  @{name='fresh nested directory (the default uninstaller flow)';path=(Join-Path $work 'fresh\a\b');want=0},
  @{name='existing directory';path=$existing;want=0},
   @{name='junction ancestor';path=(Join-Path $junction 'child');want=3},
  @{name='default per-user Programs path';path=$localPrograms;want=0},
  @{name='drive root';path='C:\';want=3},
  @{name='Windows System32';path=(Join-Path $env:WINDIR 'System32');want=3},
  @{name='profile ancestor';path=(Split-Path -Parent $env:USERPROFILE);want=3},
  @{name='trailing dot component';path=(Join-Path $work 'dot.\child');want=3},
  @{name='trailing space component';path=(Join-Path $work 'space \child');want=3}
 )
 $failures=0
 foreach ($case in $cases) {
  # Pass /D raw (unquoted, last): PowerShell's Start-Process argument joining
  # rewrites a trailing backslash such as C:\ and hides the real behaviour.
  # The fixture takes the candidate from MYGO_TEST_INSTDIR: NSIS cannot express a
  # bare drive root such as C:\ through /D, and env values keep trailing spaces.
  $info=[Diagnostics.ProcessStartInfo]::new()
  $info.FileName=$setup
  $info.Arguments='/S'
  $info.UseShellExecute=$false
  $env:MYGO_TEST_INSTDIR=$case.path
  $process=[Diagnostics.Process]::Start($info)
  if (-not $process.WaitForExit(60000)) { Stop-Process -Id $process.Id -Force -ErrorAction SilentlyContinue; throw ('Directory fixture did not exit: '+$case.path) }
  $code=$process.ExitCode
  $ok=$code -eq $case.want
  if (-not $ok) { $failures++ }
  Write-Output (('{0} {1}: exit {2} (want {3})' -f $(if($ok){'PASS'}else{'FAIL'}),$case.name,$code,$case.want))
 }
 Write-Output ("include=$Include")
 if ($failures) { Write-Output "FAILED: $failures directory-guard case(s)"; exit 1 }
 Write-Output 'PASS: install-directory guards accept fresh targets and reject protected ones'
} finally {
 if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue }
}
