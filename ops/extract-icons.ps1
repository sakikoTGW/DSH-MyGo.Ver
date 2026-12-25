<#
.SYNOPSIS
    Exports the official product icon artwork as standalone SVG files.

.DESCRIPTION
    Reads ICON_ARTWORK from
    .research\upstream\dsh-full\packages\client\ui-primitives\src\icons\artwork.ts
    and writes one file per glyph and stroke weight:

        assets\official\<glyph>-regular.svg    strokeWidth = 1   (ICON_REGULAR_STROKE)
        assets\official\<glyph>-medium.svg     strokeWidth = 1.3 (ICON_MEDIUM_STROKE)

    The glyph key is kept verbatim, so the sprite symbol id
    `dsw-icon-<glyph>-<weight>` maps to `assets/official/<glyph>-<weight>.svg`
    (see internal/plugins/shared/primitives/icons.go, which also accepts the
    `dsh-icon-` prefix).

    Two artwork entries branch on the stroke weight
    (`svg: strokeWidth => strokeWidth === ICON_MEDIUM_STROKE ? <medium> : <regular>`);
    for those the first SVG string is the medium geometry and the last one the
    regular geometry. Entries whose geometry is fill-only (`svg: () => '...'`)
    carry no stroke width, so both weights are byte-identical.

    Existing files are only rewritten when the artwork differs; every rewrite is
    reported so an asset owned by someone else cannot change silently.

.PARAMETER Glyphs
    Glyph keys to export. Defaults to every key in ICON_ARTWORK.

.PARAMETER Base
    Repository root. Defaults to E:\mygo-desktop-dsh.

.PARAMETER DryRun
    Report what would be written without touching assets\official.

.EXAMPLE
    .\ops\extract-icons.ps1

.EXAMPLE
    .\ops\extract-icons.ps1 -Glyphs plus-outline,close-outline -DryRun
#>
[CmdletBinding()]
param(
    [string[]] $Glyphs,
    [string] $Base = 'E:\mygo-desktop-dsh',
    [switch] $DryRun
)

$ErrorActionPreference = 'Stop'

$artPath = Join-Path $Base '.research\upstream\dsh-full\packages\client\ui-primitives\src\icons\artwork.ts'
$outDir = Join-Path $Base 'assets\official'
if (-not (Test-Path -LiteralPath $artPath)) { throw "artwork.ts not found: $artPath" }
if (-not (Test-Path -LiteralPath $outDir)) { throw "asset directory not found: $outDir" }

$utf8 = New-Object Text.UTF8Encoding($false)
$text = [IO.File]::ReadAllText($artPath, [Text.Encoding]::UTF8)

$bodyStart = $text.IndexOf('export const ICON_ARTWORK = {')
if ($bodyStart -lt 0) { throw 'ICON_ARTWORK is not declared in artwork.ts' }
$bodyEnd = $text.IndexOf('} satisfies Record<string, IconArtwork>', $bodyStart)
if ($bodyEnd -lt 0) { throw 'ICON_ARTWORK has no closing satisfies clause' }
$body = $text.Substring($bodyStart, $bodyEnd - $bodyStart)

# Split the object into one text block per glyph entry, so an entry's SVG
# templates are never confused with its neighbours'.
$entryMatches = [regex]::Matches($body, "(?m)^  '([a-z0-9-]+)': \{")
if ($entryMatches.Count -eq 0) { throw 'ICON_ARTWORK holds no glyph entries' }
$entries = [ordered]@{}
for ($i = 0; $i -lt $entryMatches.Count; $i++) {
    $start = $entryMatches[$i].Index
    $end = if ($i + 1 -lt $entryMatches.Count) { $entryMatches[$i + 1].Index } else { $body.Length }
    $entries[$entryMatches[$i].Groups[1].Value] = $body.Substring($start, $end - $start)
}
Write-Output ("artwork glyphs: " + $entries.Count)

function Get-SVGStrings([string] $entryText) {
    # Templates first: they are the ones that interpolate ${strokeWidth}.
    $found = New-Object System.Collections.ArrayList
    foreach ($m in [regex]::Matches($entryText, '`([^`]*)`')) {
        if ($m.Groups[1].Value.TrimStart().StartsWith('<svg')) { [void]$found.Add($m.Groups[1].Value) }
    }
    if ($found.Count -gt 0) { return $found.ToArray() }
    foreach ($m in [regex]::Matches($entryText, "'(<svg[\s\S]*?)'")) {
        [void]$found.Add($m.Groups[1].Value)
    }
    return $found.ToArray()
}

$targets = if ($Glyphs -and $Glyphs.Count -gt 0) { $Glyphs } else { @($entries.Keys) }
$weights = [ordered]@{ regular = '1'; medium = '1.3' }

$written = 0
$same = 0
$missing = New-Object System.Collections.ArrayList
$collisions = New-Object System.Collections.ArrayList
$failures = New-Object System.Collections.ArrayList
$bytes = 0

foreach ($glyph in $targets) {
    if (-not $entries.Contains($glyph)) { [void]$missing.Add($glyph); continue }
    $sources = @(Get-SVGStrings $entries[$glyph])
    if ($sources.Count -eq 0) { [void]$failures.Add("$glyph has no <svg> string"); continue }
    # A weight-branching entry lists the medium geometry first: `cond ? medium : regular`.
    $regularSource = $sources[$sources.Count - 1]
    $mediumSource = $sources[0]

    foreach ($weight in $weights.Keys) {
        $source = if ($weight -eq 'regular') { $regularSource } else { $mediumSource }
        $svg = $source.Replace('${strokeWidth}', $weights[$weight])
        if (-not $svg.Contains('</svg>')) { [void]$failures.Add("$glyph-$weight is truncated"); continue }
        $name = "$glyph-$weight.svg"
        $path = Join-Path $outDir $name
        if (Test-Path -LiteralPath $path) {
            $existing = [IO.File]::ReadAllText($path, [Text.Encoding]::UTF8)
            if ($existing -ceq $svg) { $same++; continue }
            [void]$collisions.Add($name)
        }
        if (-not $DryRun) {
            [IO.File]::WriteAllText($path, $svg, $utf8)
        }
        $written++
        $bytes += $svg.Length
    }
}

Write-Output ("wrote " + $written + " files (" + $bytes + " bytes), unchanged " + $same)
if ($collisions.Count -gt 0) {
    Write-Output ("rewritten existing files: " + $collisions.Count)
    foreach ($c in $collisions) { Write-Output ("  ~ " + $c) }
}
if ($missing.Count -gt 0) {
    Write-Output ("MISSING glyphs: " + $missing.Count)
    foreach ($g in $missing) { Write-Output ("  ! " + $g) }
}
if ($failures.Count -gt 0) {
    Write-Output ("FAILED entries: " + $failures.Count)
    foreach ($f in $failures) { Write-Output ("  ! " + $f) }
    exit 1
}
Write-Output 'ok'
