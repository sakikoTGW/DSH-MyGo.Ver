$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'windows-executable-integrity.ps1')
$repo = Split-Path -Parent $PSScriptRoot
$fixtureDir = Join-Path $repo ('.research\integrity-regression-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $fixtureDir | Out-Null
$fixture = Join-Path $fixtureDir 'integrity-probe.exe'
Copy-Item -LiteralPath (Join-Path $env:SystemRoot 'System32\whoami.exe') -Destination $fixture
$userSid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
& icacls.exe $fixture /grant ('*' + $userSid + ':(F)') | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Cannot prepare the test executable ownership rights.' }
& icacls.exe $fixture /setintegritylevel L | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Cannot construct the observed Low executable fixture.' }
$before = (& $fixture /groups /fo csv) -join "`n"
if ($LASTEXITCODE -ne 0 -or $before -notmatch 'S-1-16-4096') { throw 'Negative control did not reproduce a Low-integrity launch.' }
# The file from the real incident would fail the requirement above. Fix only
# this one executable, then run the identical child process behavior again.
Set-MyGoExecutableIntegrity $fixture
$after = (& $fixture /groups /fo csv) -join "`n"
if ($LASTEXITCODE -ne 0 -or $after -notmatch 'S-1-16-8192' -or $after -match 'S-1-16-4096') { throw 'Normalized executable still launches at Low integrity; use a normal desktop build process.' }
Write-Host 'PASS: observed Low launch reproduced; the same executable launches at Medium after normalization.'
Write-Host "Fixture: $fixture"
