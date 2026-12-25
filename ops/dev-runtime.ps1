# Both dev launchers use .research/dev-runtime.json. Its runtime and node
# paths are absolute or relative to the repository, independent of the cwd.
function Get-MyGoDevRuntimeArguments {
    param([string]$Root, [string]$Runtime, [string]$Node, [switch]$AllowDiscovery, [switch]$PrepareDesktop)

    if (-not $Runtime) { $Runtime = $env:DSH_MYGO_DEV_RUNTIME }
    if (-not $Node) { $Node = $env:DSH_MYGO_DEV_NODE }
    $pin = Join-Path $Root '.research\dev-runtime.json'
    if ((-not $Runtime -or -not $Node) -and (Test-Path -LiteralPath $pin)) {
        $config = Get-Content -LiteralPath $pin -Raw -Encoding UTF8 | ConvertFrom-Json -ErrorAction Stop
        # An incomplete pin must not silently fall back to a different SDK or Node.
        foreach ($key in 'runtime', 'node') {
            if (($key -eq 'runtime' -and $Runtime) -or ($key -eq 'node' -and $Node)) { continue }
            $value = $config.$key
            if ($value -isnot [string] -or [string]::IsNullOrWhiteSpace($value)) {
                throw "Missing or invalid '$key' in $pin"
            }
            if (-not [IO.Path]::IsPathRooted($value)) { $value = Join-Path $Root $value }
            if ($key -eq 'runtime') { $Runtime = $value } else { $Node = $value }
        }
    }
    if (-not $Runtime) {
        $found = Get-ChildItem 'E:\DSH-Tauri-data\dependencies' -Directory -Filter 'dsh-*' -ErrorAction SilentlyContinue |
            Sort-Object Name -Descending | Select-Object -First 1
        if ($found) { $Runtime = $found.FullName }
    }
    $line = ''
    if ($Runtime) {
        if (-not (Test-Path -LiteralPath (Join-Path $Runtime 'node_modules\@deepseek-ai\dsh\lib\profile-boot.js') -PathType Leaf)) {
            throw "No DSH SDK found at $Runtime. Check -Runtime, DSH_MYGO_DEV_RUNTIME or $pin."
        }
        # A trailing backslash would escape the closing quote in the Windows command line.
        $directory = Get-Item -LiteralPath $Runtime
        $path = $directory.FullName.TrimEnd('\')
        if ($directory.FullName -eq $directory.Root.FullName) { $path += '\.' }
        $line += ' -runtime "' + $path + '"'
    } elseif (-not $AllowDiscovery) {
        throw "No DSH SDK found. Set DSH_MYGO_DEV_RUNTIME or configure $pin."
    }
    if ($Node) {
        if ($Node -in 'node', 'node.exe') {
            $Node = (Get-Command -Name $Node -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
        }
        if (-not (Test-Path -LiteralPath $Node -PathType Leaf)) {
            throw "Node executable missing at $Node. Check -Node, DSH_MYGO_DEV_NODE or $pin."
        }
        $line += ' -node "' + (Get-Item -LiteralPath $Node).FullName + '"'
    }
    if ($PrepareDesktop -and $Runtime -and $Node) {
        $helper = Join-Path $Runtime 'node_modules\@deepseek-ai\dsh-cua-windows\native\bin\win-x64\dsh-cua-windows.exe'
        if (Test-Path -LiteralPath $helper -PathType Leaf) {
            # Both ends of the Windows helper connection need ordinary desktop
            # integrity. A freshly unpacked SDK can inherit Low from the workspace.
            Set-MyGoLocalRuntimeIntegrity $Root $Node 'node.exe' 'OpenJS Foundation'
            Set-MyGoLocalRuntimeIntegrity $Root $helper 'dsh-cua-windows.exe' 'Hangzhou DeepSeek Artificial Intelligence Co., Ltd.'
        }
    }
    return $line
}

function Set-MyGoLocalRuntimeIntegrity([string]$Root, [string]$Path, [string]$Name, [string]$Publisher) {
    $owned = [IO.Path]::GetFullPath((Join-Path $Root '.research')).TrimEnd('\') + '\'
    $file = Get-Item -LiteralPath $Path -Force -ErrorAction Stop
    # Leave system Node, user-provided SDKs outside the workspace and linked
    # packages alone. No folder, policy or inherited permissions are changed.
    if ($file.Name -ne $Name -or !$file.FullName.StartsWith($owned, [StringComparison]::OrdinalIgnoreCase)) { return }
    if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) { return }
    for ($dir = $file.Directory; $null -ne $dir; $dir = $dir.Parent) {
        if ($dir.Attributes -band [IO.FileAttributes]::ReparsePoint) { return }
    }
    $signature = Get-AuthenticodeSignature -LiteralPath $file.FullName
    if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.GetNameInfo('SimpleName', $false) -ne $Publisher) {
        Write-Warning "Skipping integrity adjustment for unrecognized $Name publisher."
        return
    }
    Set-MyGoExecutableIntegrity $file.FullName
}
