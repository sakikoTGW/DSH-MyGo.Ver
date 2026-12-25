# Check that the shared tree is buildable before ending an agent turn.
$ErrorActionPreference = 'Stop'
$workspaceRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'go-env.ps1')
Push-Location $workspaceRoot
try {
    $files = @()
    $files += Get-ChildItem -Path (Join-Path $workspaceRoot '*.go') -File | ForEach-Object { $_.FullName }
    foreach ($directory in @('cmd', 'internal', 'packages', 'assets', 'testdata', 'tools', 'scripts')) {
        $files += Get-ChildItem -Path (Join-Path $workspaceRoot $directory) -Recurse -Filter '*.go' -File |
            Where-Object { $_.FullName -notmatch '\\(node_modules|dist|\.cache|\.research)\\' } |
            ForEach-Object { $_.FullName }
    }
    # Reject empty/package-only stubs that previously broke the entire package.
    foreach ($file in $files) {
        if ((Get-Item -LiteralPath $file).Length -lt 30) {
            Write-Host "RED empty stub: $file" -ForegroundColor Red
            exit 1
        }
    }
    # Mojibake gate: writing a UTF-8 Go file through Set-Content/Add-Content/Out-File
    # re-encodes Chinese text (GBK round-trip) and silently breaks literals.
    $mojibake = Select-String -Path $files -Pattern '[\uFFFD]|\u9359|\u9428|\u95BF|\u95BC|\u947D|\u9227|\u951B|\u935C|\u9286|\u9287|\u93B4|\u934F|\u6D93' -Encoding utf8 -ErrorAction SilentlyContinue
    if ($mojibake) {
        Write-Host "RED mojibake (rebuild the file from a snapshot; never Set-Content a .go file):" -ForegroundColor Red
        $mojibake | Select-Object -First 8 | ForEach-Object { Write-Host "  $($_.Path):$($_.LineNumber)" }
        exit 1
    }
    if ($files.Count -gt 0) {
        # gofmt writes parse errors to stderr; capture both streams and the exit
        # code, otherwise a syntactically broken peer file still printed GREEN.
        # Windows caps a process command line near 32k characters, so pass the
        # tree in chunks instead of splatting every path at once.
        $fmt = @()
        for ($offset = 0; $offset -lt $files.Count; $offset += 150) {
            $end = [Math]::Min($offset + 149, $files.Count - 1)
            $chunk = @($files[$offset..$end])
            $out = & gofmt -l @chunk 2>&1
            $fmt += @($out)
            if ($LASTEXITCODE -ne 0) { break }
        }
        if ($fmt.Count -gt 0) {
            Write-Host "RED gofmt:" -ForegroundColor Red
            $fmt | Select-Object -First 12 | ForEach-Object { Write-Host "  $_" }
            exit 1
        }
    }
    $architecture = & go run ./tools/check-architecture 2>&1
    if ($LASTEXITCODE -ne 0) {
        $architecture | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $architecture | ForEach-Object { Write-Host $_ }
    $pluginHierarchyTests = & go test ./internal/app -run 'TestBundledPluginRendersSettingInsidePluginCard|TestMygoSectionListsOnlyLoadedNativePlugins|TestPluginManagementUnavailableIsNotInventedAsWritable|TestGenuiFenceWithoutActivePluginKeepsCodeBlock|TestGenuiPanelSkipsWhenPluginNotActive' -count=1 2>&1
    if ($LASTEXITCODE -ne 0) {
        $pluginHierarchyTests | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $pluginHierarchyTests | ForEach-Object { Write-Host $_ }
    $build = & go build ./... 2>&1
    if ($LASTEXITCODE -ne 0) {
        Write-Host "RED build" -ForegroundColor Red
        $build | Select-Object -First 12 | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $devLoopTests = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $workspaceRoot 'scripts\test-dev-loop.ps1') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $devLoopTests | ForEach-Object { Write-Host $_ }
        exit 1
    }
    $devLoopTests | ForEach-Object { Write-Host $_ }
    $runtimeStageTests = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $workspaceRoot 'scripts\test-stage-runtime-atomic.ps1') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $runtimeStageTests | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $runtimeStageTests | ForEach-Object { Write-Host $_ }
    $makeNSISPath = ''
    $makeNSIS = Get-Command makensis.exe -ErrorAction SilentlyContinue
    if ($makeNSIS) { $makeNSISPath = $makeNSIS.Source }
    elseif (Test-Path -LiteralPath 'E:\nsis-dist\Bin\makensis.exe' -PathType Leaf) { $makeNSISPath = 'E:\nsis-dist\Bin\makensis.exe' }
    if ($makeNSISPath) {
        $installerGuardTests = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $workspaceRoot 'scripts\test-installer-directory.ps1') -MakeNSIS $makeNSISPath 2>&1
        if ($LASTEXITCODE -ne 0) {
            $installerGuardTests | ForEach-Object { Write-Host "  $_" }
            exit 1
        }
        $installerGuardTests | ForEach-Object { Write-Host $_ }
    } else {
        Write-Host 'SKIP installer junction guard test: makensis.exe is unavailable.'
    }
    $node = Get-Command node -ErrorAction SilentlyContinue
    if (-not $node) {
        Write-Host "RED update report: node is required to check updates/" -ForegroundColor Red
        exit 1
    }
    $attribution = & node (Join-Path $workspaceRoot 'scripts\check-product-attribution.mjs') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $attribution | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $attribution | ForEach-Object { Write-Host $_ }
    $attributionTests = & node (Join-Path $workspaceRoot 'scripts\test-product-attribution.mjs') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $attributionTests | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $attributionTests | ForEach-Object { Write-Host $_ }
    # An audited sentence must not keep publishing an older image or page.
    $promoExports = & node (Join-Path $workspaceRoot 'scripts\check-promo-exports.mjs') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $promoExports | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $promoExports | ForEach-Object { Write-Host $_ }
    $promoExportTests = & node (Join-Path $workspaceRoot 'scripts\test-promo-exports.mjs') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $promoExportTests | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $promoExportTests | ForEach-Object { Write-Host $_ }
    $updateReport = & node (Join-Path $workspaceRoot 'scripts\check-update-report.mjs') 2>&1
    if ($LASTEXITCODE -ne 0) {
        $updateReport | Select-Object -First 16 | ForEach-Object { Write-Host "  $_" }
        exit 1
    }
    $updateReport | ForEach-Object { Write-Host $_ }
    Write-Host "GREEN build" -ForegroundColor Green
} finally {
    Pop-Location
}