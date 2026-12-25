# Build while the current dev app stays usable, then switch the same instance.
#   ops\dev.cmd             build and switch (unchanged builds keep running)
#   ops\dev.cmd -NoBuild    restart the existing executable
#   ops\dev.cmd -BuildOnly build and measure without touching the running app
param(
    [switch]$NoBuild,
    [switch]$BuildOnly,
    [string]$Runtime,
    [string]$Node
)

$ErrorActionPreference = 'Stop'
if ($NoBuild -and $BuildOnly) { throw '-NoBuild and -BuildOnly cannot be combined.' }
$root = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'go-env.ps1')
$name = 'DSH-MyGo-dev'
$state = Join-Path $root '.research\dev-data'
$builds = Join-Path $root '.research\builds'
$stage = Join-Path $builds 'dev-stage'
$devExe = Join-Path $builds 'dev.exe'
$prevExe = Join-Path $builds 'dev-prev.exe'
$pidFile = Join-Path $state 'dev.pid'
$restartFile = Join-Path $state 'dev-restart.request'
$timingsFile = Join-Path $state 'dev-timings.json'
$totalClock = [Diagnostics.Stopwatch]::StartNew()
$timings = [ordered]@{ status = 'starting'; buildSeconds = 0.0; stopSeconds = 0.0; installSeconds = 0.0; windowSeconds = 0.0; totalSeconds = 0.0 }
New-Item -ItemType Directory -Force -Path $builds, $state, $stage | Out-Null

function Save-DevTimings([string]$Status) {
    $timings.status = $Status
    $timings.totalSeconds = $totalClock.Elapsed.TotalSeconds
    [IO.File]::WriteAllText($timingsFile, ($timings | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
    Write-Host ('{0}: build {1:N2}s | stop {2:N2}s | install {3:N2}s | window {4:N2}s | total {5:N2}s' -f $Status, $timings.buildSeconds, $timings.stopSeconds, $timings.installSeconds, $timings.windowSeconds, $timings.totalSeconds)
}

function Find-DevProcess {
    # Prefer the PID we recorded, but also find a shortcut launch or lost PID file.
    if (Test-Path -LiteralPath $pidFile) {
        $recorded = 0
        if ([int]::TryParse([IO.File]::ReadAllText($pidFile).Trim(), [ref]$recorded)) {
            $process = Get-Process -Id $recorded -ErrorAction SilentlyContinue
            if ($process) {
                try { if ($process.Path -eq $devExe) { return $process } } catch { }
            }
        }
    }
    foreach ($process in @(Get-Process -Name dev -ErrorAction SilentlyContinue)) {
        try { if ($process.Path -eq $devExe) { return $process } } catch { }
    }
}

function Initialize-DevProcess {
    # Framework Process.Start inherits handles even with CreateNoWindow. A GUI
    # can then keep a calling terminal's output pipe alive after this script
    # exits. Explicitly disable handle inheritance when creating the process.
    if (-not ('MyGoDevProcess' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Text;
public static class MyGoDevProcess {
    [StructLayout(LayoutKind.Sequential, CharSet=CharSet.Unicode)]
    struct StartupInfo {
        public int size;
        public string reserved, desktop, title;
        public int x, y, width, height, xChars, yChars, fill, flags;
        public short showWindow, reservedSize;
        public IntPtr reservedBytes, stdin, stdout, stderr;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct ProcessInfo { public IntPtr process, thread; public int pid, tid; }
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    static extern bool CreateProcessW(string app, StringBuilder command,
        IntPtr processSecurity, IntPtr threadSecurity, bool inheritHandles,
        uint flags, IntPtr environment, string directory,
        ref StartupInfo startup, out ProcessInfo info);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
    delegate bool EnumWindow(IntPtr window, IntPtr parameter);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindow callback, IntPtr parameter);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint process);
    [DllImport("user32.dll")] static extern IntPtr GetWindow(IntPtr window, uint command);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll")] static extern bool IsWindowEnabled(IntPtr window);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr window, StringBuilder text, int count);
    [DllImport("user32.dll", SetLastError=true)] static extern bool PostMessageW(IntPtr window, uint message, IntPtr w, IntPtr l);
    public static IntPtr FindWindow(int pid, string title) {
        // MainWindowHandle can select an input-method overlay owned by this PID.
        IntPtr found = IntPtr.Zero;
        EnumWindows(delegate(IntPtr window, IntPtr parameter) {
            uint owner; GetWindowThreadProcessId(window, out owner);
            if (owner != (uint)pid || !IsWindowVisible(window) || GetWindow(window, 4) != IntPtr.Zero) return true;
            var text = new StringBuilder(512); GetWindowText(window, text, text.Capacity);
            if (!String.Equals(text.ToString(), title, StringComparison.Ordinal)) return true;
            found = window; return false;
        }, IntPtr.Zero);
        return found;
    }
    public static bool RequestClose(int pid, string title) {
        IntPtr window = FindWindow(pid, title);
        if (window == IntPtr.Zero || !IsWindowEnabled(window)) return false;
        if (!PostMessageW(window, 0x0010, IntPtr.Zero, IntPtr.Zero))
            throw new Win32Exception(Marshal.GetLastWin32Error());
        return true;
    }
    public static Process Start(string executable, string arguments) {
        var startup = new StartupInfo();
        startup.size = Marshal.SizeOf(startup);
        ProcessInfo info;
        if (!CreateProcessW(executable, new StringBuilder("\""+executable+"\" "+arguments),
            IntPtr.Zero, IntPtr.Zero, false, 0x08000000, IntPtr.Zero, null, ref startup, out info))
            throw new Win32Exception(Marshal.GetLastWin32Error());
        try {
            var process = Process.GetProcessById(info.pid);
            var retainedHandle = process.Handle;
            return process;
        } finally { CloseHandle(info.thread); CloseHandle(info.process); }
    }
}
'@
    }
}

function Start-DevProcess([string]$Executable, [string]$Arguments) {
    Initialize-DevProcess
    return [MyGoDevProcess]::Start($Executable, $Arguments)
}

function Find-DevWindow($Process) {
    Initialize-DevProcess
    return [MyGoDevProcess]::FindWindow($Process.Id, $name)
}

function Wait-DevWindow($Process) {
    $clock = [Diagnostics.Stopwatch]::StartNew()
    # This is a hang guard, not an unconditional delay. It measures a window,
    # not DSH readiness; the app continues showing its normal startup state.
    while ($clock.Elapsed.TotalSeconds -lt 30) {
        $Process.Refresh()
        if ($Process.HasExited) {
            $log = Join-Path $state 'logs\startup-error.log'
            if (Test-Path -LiteralPath $log) { Write-Host ([IO.File]::ReadAllText($log)) }
            throw ('dev app exited before a window appeared (exit {0}). Previous executable: {1}' -f $Process.ExitCode, $prevExe)
        }
        if ((Find-DevWindow $Process) -ne [IntPtr]::Zero) { return }
        Start-Sleep -Milliseconds 100
    }
    throw 'Dev app is running but no window appeared within 30 seconds; inspect logs\startup-error.log.'
}

# Keep two invocations from overwriting each other's staging files or PID.
$lock = $null
try {
    try { $lock = [IO.File]::Open((Join-Path $builds 'dev-loop.lock'), 'OpenOrCreate', 'ReadWrite', 'None') }
    catch { throw 'Another dev build/switch is already running. Wait for that command to finish.' }

    # Compilation and DLL staging happen in a separate directory: Windows may
    # keep the running app's executable and terminal DLL locked until it exits.
    $candidate = $devExe
    if (-not $NoBuild) {
        Write-Host 'building (the current dev window stays running)...'
        $clock = [Diagnostics.Stopwatch]::StartNew()
        try { $candidate = Invoke-MyGoBuild -Name dev-build -Development -OutputDirectory $stage }
        finally { $timings.buildSeconds = $clock.Elapsed.TotalSeconds }
        if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'Build returned no executable; the running app was left untouched.' }
    } elseif (-not (Test-Path -LiteralPath $devExe -PathType Leaf)) {
        throw 'No dev build exists; run ops\dev.cmd without -NoBuild first.'
    }
    Set-MyGoExecutableIntegrity $candidate
    if ($BuildOnly) {
        Write-Host "built: $candidate"
        Save-DevTimings 'built only'
        return
    }

    . (Join-Path $PSScriptRoot 'dev-runtime.ps1')
    $argLine = "-app-name $name -state `"$state`""
    $argLine += Get-MyGoDevRuntimeArguments -Root $root -Runtime $Runtime -Node $Node -PrepareDesktop
    # License-only changes refresh companion text without closing a dev window.
    if (-not $NoBuild) {
        foreach ($notice in @('THIRD-PARTY-NOTICES.txt','THIRD-PARTY-LICENSES.json')) {
            Copy-Item -LiteralPath (Join-Path $stage $notice) -Destination (Join-Path $builds $notice) -Force
        }
    }
    $old = Find-DevProcess
    $artifacts = @()
    if (-not $NoBuild) {
        $artifacts += @{ source = $candidate; target = $devExe }
        foreach ($dll in @(Get-ChildItem -LiteralPath $stage -Filter '*.dll' -File)) {
            $artifacts += @{ source = $dll.FullName; target = (Join-Path $builds $dll.Name) }
        }
        $changed = @($artifacts | Where-Object {
            -not (Test-Path -LiteralPath $_.target -PathType Leaf) -or
                (Get-FileHash -LiteralPath $_.source -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath $_.target -Algorithm SHA256).Hash
        })
        if ($old -and $changed.Count -eq 0) {
            Write-Host "unchanged: keeping dev window (pid $($old.Id))"
            Save-DevTimings 'unchanged'
            return
        }
    }

    if ($old) {
        Write-Host "switching dev window (pid $($old.Id))..."
        $clock = [Diagnostics.Stopwatch]::StartNew()
        try {
            [IO.File]::WriteAllText($restartFile, [string]$old.Id)
            $old.Refresh()
            if ((Find-DevWindow $old) -eq [IntPtr]::Zero) {
                # A tray-hidden app has no visible application window. Its normal
                # second-instance activation brings the existing window back.
                $activation = Start-DevProcess $devExe $argLine
                while (-not $old.HasExited -and (Find-DevWindow $old) -eq [IntPtr]::Zero -and $clock.Elapsed.TotalSeconds -lt 10) {
                    Start-Sleep -Milliseconds 100
                    $old.Refresh()
                }
            }
            if (-not $old.HasExited) {
                if (-not [MyGoDevProcess]::RequestClose($old.Id, $name)) { throw 'Could not request a normal dev exit. Exit it from the application menu, then rerun ops\dev.cmd.' }
                if (-not $old.WaitForExit(30000)) {
                    throw 'Dev app did not exit (a task confirmation may be open). It was not killed. Cancel/finish its tasks or exit from the application menu, then rerun ops\dev.cmd. Older dev builds need one manual exit.'
                }
            }
        } finally {
            $timings.stopSeconds = $clock.Elapsed.TotalSeconds
            # This exact file belongs to this locked invocation, never a computed directory.
            if (Test-Path -LiteralPath $restartFile) { [IO.File]::Delete($restartFile) }
        }
    }

    $clock = [Diagnostics.Stopwatch]::StartNew()
    if (-not $NoBuild) {
        if (Test-Path -LiteralPath $devExe) { Copy-Item -LiteralPath $devExe -Destination $prevExe -Force }
        foreach ($artifact in $artifacts) {
            # Unchanged DLLs need not be rewritten even after the old process exits.
            if ((Test-Path -LiteralPath $artifact.target) -and
                (Get-FileHash -LiteralPath $artifact.source).Hash -eq (Get-FileHash -LiteralPath $artifact.target).Hash) { continue }
            Copy-Item -LiteralPath $artifact.source -Destination $artifact.target -Force
        }
    }
    Set-MyGoExecutableIntegrity $devExe
    $timings.installSeconds = $clock.Elapsed.TotalSeconds
    $clock.Restart()
    $previousDev = $env:DSH_MYGO_DEV
    try {
        $env:DSH_MYGO_DEV = '1'
        $process = Start-DevProcess $devExe $argLine
    } finally { $env:DSH_MYGO_DEV = $previousDev }
    [IO.File]::WriteAllText($pidFile, [string]$process.Id)
    try { Wait-DevWindow $process }
    finally { $timings.windowSeconds = $clock.Elapsed.TotalSeconds }
    Write-Host "started: $name (pid $($process.Id))"
    Write-Host "state:   $state"
    Save-DevTimings 'window ready'
} catch {
    if ($lock) { Save-DevTimings 'failed' }
    throw
} finally {
    if ($lock) { $lock.Dispose() }
}
