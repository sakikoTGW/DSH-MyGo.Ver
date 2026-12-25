# Real-process regression for the dev launcher's orchestration. The isolated
# fixture compiles a small Windows Forms app with the .NET compiler; no user's
# dev executable, runtime, credentials or workspace is changed.
param([string]$DevScript = '')
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
. (Join-Path $root 'ops\go-env.ps1')
if (-not $DevScript) { $DevScript = Join-Path $root 'ops\dev.ps1' }
$fixture = Join-Path $root ('.research\dev-loop-test-' + [guid]::NewGuid().ToString('N'))
$ops = Join-Path $fixture 'ops'
$state = Join-Path $fixture '.research\dev-data'
$builds = Join-Path $fixture '.research\builds'
$sdk = Join-Path $fixture 'fixture sdk'
$node = Join-Path $fixture 'fixture node.exe'
$lib = Join-Path $sdk 'node_modules\@deepseek-ai\dsh\lib'
New-Item -ItemType Directory -Force -Path $ops, $state, $builds, $lib | Out-Null
Copy-Item -LiteralPath $DevScript -Destination (Join-Path $ops 'dev.ps1')
Copy-Item -LiteralPath (Join-Path $root 'ops\dev-runtime.ps1') -Destination $ops
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'windows-executable-integrity.ps1') -Destination (Join-Path $ops 'windows-executable-integrity.ps1')
$encoding = [Text.UTF8Encoding]::new($false)
# The fixture only records launcher arguments. It never executes the SDK or Node.
[IO.File]::WriteAllText((Join-Path $lib 'profile-boot.js'), '', $encoding)
[IO.File]::WriteAllText($node, '', $encoding)
[IO.File]::WriteAllText((Join-Path $fixture '.research\dev-runtime.json'), '{"runtime":"fixture sdk/","node":"fixture node.exe"}', $encoding)
$source = @'
using System;
using System.IO;
using System.Windows.Forms;
class FixtureForm : Form {
    protected override bool ShowWithoutActivation { get { return true; } }
}
class DevFixture {
    [STAThread] static void Main(string[] args) {
        string state = "";
        for (int i=0; i+1<args.Length; i++) if (args[i] == "-state") state=args[i+1];
        Directory.CreateDirectory(state);
        File.WriteAllLines(Path.Combine(state,"launch-"+System.Diagnostics.Process.GetCurrentProcess().Id+".txt"),args);
        // Keep a real, visible, ownerless window for FindWindow and WM_CLOSE.
        // Do not steal focus or put the test window under the user's cursor.
        var form = new FixtureForm { Text="DSH-MyGo-dev", Width=420, Height=180, StartPosition=FormStartPosition.Manual, Left=SystemInformation.VirtualScreen.Left-480, Top=SystemInformation.VirtualScreen.Top-240 };
        form.Controls.Add(new Label { Text="Dev loop regression fixture", Dock=DockStyle.Fill });
        // Reproduce a visible process-owned helper that MainWindowHandle can choose.
        var helper = new FixtureForm { Text="Fixture auxiliary window", Width=1, Height=1, ShowInTaskbar=false, TopMost=true, FormBorderStyle=FormBorderStyle.None, StartPosition=FormStartPosition.Manual, Left=-2000, Top=-2000 };
        helper.FormClosing += delegate(object sender, FormClosingEventArgs e) { e.Cancel=true; };
        form.Shown += delegate { helper.Show(); };
        form.FormClosing += delegate(object sender, FormClosingEventArgs e) {
            if (File.Exists(Path.Combine(state,"refuse-close"))) { e.Cancel=true; return; }
            File.WriteAllText(Path.Combine(state,"closed-"+System.Diagnostics.Process.GetCurrentProcess().Id),"normal close");
        };
        // Reproduces Windows' locked terminal DLL while the previous app runs.
        using (var held = File.Open(Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"fixture.dll"),FileMode.Open,FileAccess.Read,FileShare.Read)) {
            Application.Run(form);
        }
    }
}
'@
$sourcePath = Join-Path $fixture 'fixture.cs'
[IO.File]::WriteAllText($sourcePath, $source, $encoding)
$builder = @'
$workspaceRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'windows-executable-integrity.ps1')
function global:Invoke-MyGoBuild {
    param([string]$Name, [switch]$Development, [string]$OutputDirectory)
    $clock = [Diagnostics.Stopwatch]::StartNew()
    if (Test-Path -LiteralPath (Join-Path $workspaceRoot 'gate')) {
        [IO.File]::WriteAllText((Join-Path $workspaceRoot 'building'), 'ready')
        while (-not (Test-Path -LiteralPath (Join-Path $workspaceRoot 'allow-build'))) {
            if ($clock.Elapsed.TotalSeconds -gt 60) { throw 'Build gate timed out.' }
            Start-Sleep -Milliseconds 25
        }
    }
    New-Item -ItemType Directory -Force -Path $OutputDirectory | Out-Null
    $licenseRevision = Join-Path $workspaceRoot 'license-revision'
    $licenseText = if (Test-Path -LiteralPath $licenseRevision) { [IO.File]::ReadAllText($licenseRevision) } else { 'fixture license v1' }
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'THIRD-PARTY-NOTICES.txt'), $licenseText)
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'THIRD-PARTY-LICENSES.json'), '{}')
    $exe = Join-Path $OutputDirectory ($Name+'.exe')
    $sourceHash = (Get-FileHash -LiteralPath (Join-Path $workspaceRoot 'fixture.cs')).Hash
    $hashFile = Join-Path $OutputDirectory 'fixture-source.sha256'
    if ((Test-Path -LiteralPath $exe) -and (Test-Path -LiteralPath $hashFile) -and [IO.File]::ReadAllText($hashFile) -eq $sourceHash) { return $exe }
    $csc = Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
    & $csc /nologo /target:winexe /reference:System.Windows.Forms.dll /reference:System.Drawing.dll "/out:$exe" (Join-Path $workspaceRoot 'fixture.cs') | ForEach-Object { Write-Host $_ }
    if ($LASTEXITCODE -ne 0) { throw "fixture compilation failed: $LASTEXITCODE" }
    [IO.File]::WriteAllText($hashFile, $sourceHash)
    [IO.File]::WriteAllText((Join-Path $OutputDirectory 'fixture.dll'), 'fixture terminal library')
    $exe
}
'@
[IO.File]::WriteAllText((Join-Path $ops 'go-env.ps1'), $builder, $encoding)
$counter = 0
$passed = @()
$children = @()
function Assert-Dev($Condition, [string]$Message) { if (-not $Condition) { throw $Message } }
function Wait-Condition([scriptblock]$Condition, [string]$Message) {
    $clock = [Diagnostics.Stopwatch]::StartNew()
    while (-not (& $Condition)) {
        if ($clock.Elapsed.TotalSeconds -gt 60) { throw $Message }
        Start-Sleep -Milliseconds 50
    }
}
function Start-Loop([string]$Extra = '') {
    $script:counter++
    $log = Join-Path $fixture ("run-$script:counter")
    $arguments = '-NoProfile -ExecutionPolicy Bypass -File "{0}" {1}' -f (Join-Path $ops 'dev.ps1'), $Extra
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = 'powershell.exe'
    $start.Arguments = $arguments
    $start.UseShellExecute = $false
    $start.EnvironmentVariables.Remove('DSH_MYGO_DEV_RUNTIME')
    $start.EnvironmentVariables.Remove('DSH_MYGO_DEV_NODE')
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $process = [Diagnostics.Process]::Start($start)
    $script:children += $process
    return @{ process=$process; log=$log; stdout=$process.StandardOutput.ReadToEndAsync(); stderr=$process.StandardError.ReadToEndAsync() }
}
function Finish-Loop($Run, [bool]$Success = $true) {
    Assert-Dev ($Run.process.WaitForExit(60000)) 'Launcher did not finish.'
    Assert-Dev ($Run.stdout.Wait(5000) -and $Run.stderr.Wait(5000)) 'Launcher output streams did not close.'
    [IO.File]::WriteAllText($Run.log+'.out', $Run.stdout.Result, $encoding)
    [IO.File]::WriteAllText($Run.log+'.err', $Run.stderr.Result, $encoding)
    $output = $Run.stdout.Result + $Run.stderr.Result
    Assert-Dev (($Run.process.ExitCode -eq 0) -eq $Success) ("Unexpected launcher exit $($Run.process.ExitCode):`n$output")
    return $output
}
function Current-Dev {
    $id = [int][IO.File]::ReadAllText((Join-Path $state 'dev.pid'))
    return Get-Process -Id $id -ErrorAction Stop
}
function Pass([string]$Name) { $script:passed += $Name; Write-Host "PASS $Name" }
function Clear-Marker([string]$Name) {
    $path = Join-Path $fixture $Name
    if (Test-Path -LiteralPath $path) { [IO.File]::Delete($path) }
}
try {
    $run = Start-Loop
    Finish-Loop $run | Write-Host
    $old = Current-Dev
    $script:children += $old
    Assert-Dev ($old.MainWindowHandle -ne [IntPtr]::Zero) 'First launch has no real window.'
    $workspace = Join-Path $state 'workspace.json'
    $workspaceBytes = '{"selectedPath":"C:\\project","projects":[{"path":"C:\\project","sessionId":"same-session","draft":"keep this draft"}]}'
    [IO.File]::WriteAllText($workspace, $workspaceBytes, $encoding)
    Pass 'first launch opens a real window'

    # Wait at a build gate and check the previous process remains usable. Then
    # feed invalid source to the real compiler and check it was never closed.
    [IO.File]::WriteAllText((Join-Path $fixture 'gate'), '1')
    [IO.File]::WriteAllText($sourcePath, 'invalid C# source', $encoding)
    $run = Start-Loop
    Wait-Condition { Test-Path -LiteralPath (Join-Path $fixture 'building') } 'Build never reached its gate.'
    $old.Refresh()
    Assert-Dev (-not $old.HasExited -and $old.MainWindowHandle -ne [IntPtr]::Zero) 'Old window was closed before compilation finished.'
    [IO.File]::WriteAllText((Join-Path $fixture 'allow-build'), '1')
    Finish-Loop $run $false | Write-Host
    $old.Refresh()
    Assert-Dev (-not $old.HasExited) 'Failed build stopped the old process.'
    Assert-Dev (-not (Test-Path -LiteralPath (Join-Path $state ("closed-"+$old.Id)))) 'Failed build sent a close request.'
    Assert-Dev ([IO.File]::ReadAllText($workspace) -eq $workspaceBytes) 'Failed build changed workspace data.'
    Pass 'compile failure preserves the running window and workspace'
    foreach ($marker in @('gate','building','allow-build')) { Clear-Marker $marker }
    [IO.File]::WriteAllText($sourcePath, $source, $encoding)

    # A successful changed build switches only after compilation, including a
    # terminal DLL that was locked by the previous real process.
    [IO.File]::WriteAllText($sourcePath, ($source.Replace('regression fixture','regression fixture version two')), $encoding)
    $run = Start-Loop
    Finish-Loop $run | Write-Host
    $next = Current-Dev
    $script:children += $next
    $old.Refresh()
    Assert-Dev ($old.HasExited -and $next.Id -ne $old.Id) 'Successful build did not switch processes.'
    Assert-Dev (Test-Path -LiteralPath (Join-Path $state ("closed-"+$old.Id))) 'Previous process was killed instead of closing normally.'
    Assert-Dev ([IO.File]::ReadAllText($workspace) -eq $workspaceBytes) 'Switch changed persisted workspace/session/draft.'
    $argsText = [IO.File]::ReadAllLines((Join-Path $state ("launch-"+$next.Id+'.txt')))
    Assert-Dev ($argsText -contains $state -and $argsText -contains 'DSH-MyGo-dev') 'Switch changed the state directory or instance identity.'
    Assert-Dev ($argsText -contains $sdk -and $argsText -contains $node) 'Switch lost the pinned development SDK or Node executable.'
    Assert-Dev (Test-Path -LiteralPath (Join-Path $builds 'dev-prev.exe')) 'Previous executable was not retained.'
    Pass 'changed build switches normally with identical state and identity'

    # The fixture compiler cache returns the same executable for unchanged source.
    $run = Start-Loop
    Finish-Loop $run | Write-Host
    Assert-Dev ((Current-Dev).Id -eq $next.Id) 'Unchanged build unnecessarily restarted the app.'
    Pass 'unchanged build keeps the existing process'

    [IO.File]::WriteAllText((Join-Path $fixture 'license-revision'), 'fixture license v2', $encoding)
    $run = Start-Loop
    Finish-Loop $run | Write-Host
    Assert-Dev ((Current-Dev).Id -eq $next.Id) 'License-only refresh unnecessarily restarted the app.'
    Assert-Dev ([IO.File]::ReadAllText((Join-Path $builds 'THIRD-PARTY-NOTICES.txt')) -eq 'fixture license v2') 'License-only refresh did not install the new notice.'
    Pass 'license refresh keeps the existing process'

    [IO.File]::WriteAllText((Join-Path $fixture 'license-revision'), 'fixture license v3', $encoding)
    $run = Start-Loop '-BuildOnly'
    Finish-Loop $run | Write-Host
    Assert-Dev ((Current-Dev).Id -eq $next.Id) 'BuildOnly restarted the app.'
    Assert-Dev ([IO.File]::ReadAllText((Join-Path $builds 'THIRD-PARTY-NOTICES.txt')) -eq 'fixture license v2') 'BuildOnly installed companion files.'
    Pass 'build-only leaves the current app running'

    $run = Start-Loop '-NoBuild'
    Finish-Loop $run | Write-Host
    $restarted = Current-Dev
    $script:children += $restarted
    Assert-Dev ($restarted.Id -ne $next.Id) 'NoBuild did not restart the existing executable.'
    Assert-Dev ([IO.File]::ReadAllText($workspace) -eq $workspaceBytes) 'NoBuild changed persisted state.'
    Pass 'no-build restarts without changing workspace data'

    # A cancelled quit must never turn into force-kill or artifact replacement.
    $refusal = Join-Path $state 'refuse-close'
    [IO.File]::WriteAllText($refusal, '1')
    try {
        $before = (Get-FileHash -LiteralPath (Join-Path $builds 'dev.exe')).Hash
        $run = Start-Loop '-NoBuild'
        Finish-Loop $run $false | Write-Host
        $restarted.Refresh()
        Assert-Dev (-not $restarted.HasExited) 'Refused close force-killed the running app.'
        Assert-Dev ((Get-FileHash -LiteralPath (Join-Path $builds 'dev.exe')).Hash -eq $before) 'Refused close replaced the installed executable.'
        Assert-Dev (-not (Test-Path -LiteralPath (Join-Path $state 'dev-restart.request'))) 'Refused close left a restart request behind.'
        Pass 'refused quit preserves the app and removes the restart request'
    } finally { [IO.File]::Delete($refusal) }

    # A stale PID may point at an unrelated process. The executable path guard
    # must leave it alone and still discover the actual dev window.
    [IO.File]::WriteAllText((Join-Path $state 'dev.pid'), [string]$PID)
    $run = Start-Loop
    Finish-Loop $run | Write-Host
    Assert-Dev ((Get-Process -Id $PID).Id -eq $PID) 'Stale PID targeted an unrelated process.'
    $restarted.Refresh()
    Assert-Dev (-not $restarted.HasExited) 'Stale PID lost the actual running window.'
    Pass 'stale PID cannot close an unrelated process'

    $result = @{ passed=$passed; failed=0; fixture=$fixture }
    [IO.File]::WriteAllText((Join-Path $fixture 'results.json'), ($result | ConvertTo-Json), $encoding)
    Write-Host ("GREEN dev loop: {0} passed, 0 failed; evidence: {1}" -f $passed.Count, $fixture)
} finally {
    foreach ($candidateProcess in @(Get-Process -Name dev -ErrorAction SilentlyContinue)) {
        try { if ($candidateProcess.Path -eq (Join-Path $builds 'dev.exe')) { $children += $candidateProcess } } catch { }
    }
    # Only recorded test children under this unique fixture may be stopped.
    foreach ($process in $children) {
        try {
            $process.Refresh()
            if (-not $process.HasExited) {
                $path = $process.Path
                if ($path -eq (Join-Path $builds 'dev.exe')) { $process.CloseMainWindow() | Out-Null; $process.WaitForExit(5000) | Out-Null }
                if (-not $process.HasExited -and ($path.StartsWith($fixture,[StringComparison]::OrdinalIgnoreCase) -or $process.ProcessName -eq 'powershell')) { $process.Kill() }
            }
        } catch { }
    }
}
