# Puts the dev build on the desktop, beside the release app.
#
#   release: E:\mygodsh\DSH-MyGo\DSH-MyGo.exe      identity DSH-MyGo
#   dev:     <workspace>\.research\builds\dev.exe  identity DSH-MyGo-dev
#
# The identity travels as -app-name: a .lnk cannot set an environment variable,
# and a .cmd wrapper would give the app a console that dies with the wrapper.
#
#   ops\desktop-shortcut.cmd
#   ops\desktop-shortcut.cmd -Name "dev-mygo-2"
param(
    [string]$Name = 'dev-mygo',
    [string]$AppName = 'DSH-MyGo-dev',
    [string]$Runtime,
    [string]$Node
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root '.research\builds\dev.exe'
if (-not (Test-Path $exe)) { throw "no dev build at $exe; run ops\dev.cmd first" }

. (Join-Path $PSScriptRoot 'dev-runtime.ps1')
$runtimeArgs = Get-MyGoDevRuntimeArguments -Root $root -Runtime $Runtime -Node $Node -AllowDiscovery
$state = Join-Path $root '.research\dev-data'
New-Item -ItemType Directory -Force -Path $state | Out-Null

$args = "-app-name $AppName -state `"$state`"$runtimeArgs"

$desktop = [Environment]::GetFolderPath('Desktop')
$lnk = Join-Path $desktop "$Name.lnk"
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($lnk)
$shortcut.TargetPath = $exe
$shortcut.Arguments = $args
$shortcut.WorkingDirectory = Split-Path -Parent $exe
$shortcut.IconLocation = "$exe,0"
$shortcut.Description = 'DSH-MyGo dev build: the version being changed'
$shortcut.Save()

"shortcut: $lnk"
"target:   $exe"
"args:     $args"
