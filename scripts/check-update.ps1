param([string] $Path='')
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
if (-not $Path) {
 $installed=Join-Path $env:LOCALAPPDATA 'Programs/DSH-MyGo/DSH-MyGo.exe'
 $portable=Join-Path $repo 'dist/DSH-MyGo.exe'
 if (Test-Path -LiteralPath $installed) { $Path=$installed }
 elseif (Test-Path -LiteralPath $portable) { $Path=$portable }
 else { throw 'DSH-MyGo.exe not found; pass -Path to the installed or portable executable.' }
}
$Path=(Resolve-Path -LiteralPath $Path).Path
$running=@(Get-CimInstance Win32_Process -Filter "Name='DSH-MyGo.exe'" -ErrorAction SilentlyContinue | Where-Object { $_.ExecutablePath -ieq $Path })
if ($running) {
 try { (New-Object -ComObject WScript.Shell).AppActivate($running[0].ProcessId) | Out-Null } catch { }
 Write-Output "DSH-MyGo is already running; use 应用 -> 检查更新."
 exit 0
}
$log=Join-Path ([IO.Path]::GetTempPath()) 'DSH-MyGo-update-check.log'
Start-Process -FilePath $Path -ArgumentList @('-check-update') -RedirectStandardOutput $log -RedirectStandardError ($log+'.err')
Write-Output "update check requested from $Path"
