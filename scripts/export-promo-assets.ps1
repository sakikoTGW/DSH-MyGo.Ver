# Refresh promotional images from their editable sources.
# Run through ops\export-promo.cmd: the machine policy blocks unsigned .ps1 files.
$ErrorActionPreference = 'Stop'
$workspaceRoot = Split-Path -Parent $PSScriptRoot
$python = Get-Command python -ErrorAction SilentlyContinue
$node = Get-Command node -ErrorAction SilentlyContinue
if (-not $python) { throw 'Python is required: it owns browser discovery and the poster pipeline.' }
if (-not $node) { throw 'Node is required to rebuild the promotional long page.' }

function Export-Page([string]$Source, [string]$Output, [int]$Width, [int]$Height, [int]$Scale = 1) {
    & python 'promo\art\browser_export.py' $Source $Output $Width $Height $Scale
    if ($LASTEXITCODE -ne 0) { throw "Browser export failed for $Source (exit $LASTEXITCODE)." }
    if (-not (Test-Path -LiteralPath $Output)) { throw "Export did not create $Output." }
}

Push-Location $workspaceRoot
try {
    & python 'promo\art\browser_export.py' --print-browser
    if ($LASTEXITCODE -ne 0) { throw 'No usable headless Chromium was found.' }

    & node 'promo\overview\_build\build.mjs'
    if ($LASTEXITCODE -ne 0) { throw "Promotional long-page build failed (exit $LASTEXITCODE)." }

    & python 'promo\art\compose_poster.py'
    if ($LASTEXITCODE -ne 0) { throw "Main poster export failed (exit $LASTEXITCODE)." }

    Export-Page 'promo\assets\github-hero.html' 'promo\assets\github-hero.png' 1280 640
    Export-Page 'promo\assets\cover.html' 'promo\assets\cover.png' 1146 717
    Export-Page 'promo\social-preview.svg' 'promo\social-preview.png' 1280 640
    Export-Page 'promo\social-preview.svg' 'promo\social-preview@2x.png' 1280 640 2

    # Keep this legacy SVG export aligned with the current editable HTML poster.
    # Its previous SVG already embedded a raster artwork and was not a vector master.
    $posterPath = (Resolve-Path -LiteralPath 'promo\poster.png').Path
    $posterData = [Convert]::ToBase64String([System.IO.File]::ReadAllBytes($posterPath))
    $svgPath = [System.IO.Path]::GetFullPath('promo\poster-inkscape.svg')
    $svg = '<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg" width="1080" height="1350" viewBox="0 0 1080 1350"><image width="1080" height="1350" href="data:image/png;base64,' + $posterData + '"/></svg>'
    [System.IO.File]::WriteAllText($svgPath, $svg, [System.Text.UTF8Encoding]::new($false))
    Export-Page 'promo\poster-inkscape.svg' 'promo\poster-inkscape.png' 1080 1350

    & node 'scripts\record-promo-exports.mjs'
    if ($LASTEXITCODE -ne 0) { throw "Recording the export manifest failed (exit $LASTEXITCODE)." }

    Write-Host 'GREEN promo assets refreshed.' -ForegroundColor Green
} finally {
    Pop-Location
}
