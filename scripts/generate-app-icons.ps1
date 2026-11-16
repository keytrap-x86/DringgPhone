# Rebuild committed native icons from assets/icons/dringg.svg using Windows' built-in GDI+.
# No dependency is added to app builds. Run on Windows: pwsh -File scripts/generate-app-icons.ps1
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
$repoRoot = Split-Path -Parent $PSScriptRoot
$iconDirectory = Join-Path $repoRoot 'assets/icons'
$iosDirectory = Join-Path $repoRoot 'apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset'
[xml]$source = Get-Content -LiteralPath (Join-Path $iconDirectory 'dringg.svg') -Raw
$invariant = [Globalization.CultureInfo]::InvariantCulture

# The shared mark uses absolute move, line and cubic commands only.
function New-HandsetPath {
    $path = [Drawing.Drawing2D.GraphicsPath]::new()
    $tokens = [regex]::Matches($source.svg.path.d, '[A-Za-z]|-?\d+(?:\.\d+)?') | ForEach-Object { $_.Value }
    $index = 0
    [single]$x = 0; [single]$y = 0
    while ($index -lt $tokens.Count) {
        $command = $tokens[$index++]
        $count = switch ($command) { 'M' { 2 } 'L' { 2 } 'H' { 1 } 'V' { 1 } 'C' { 6 } 'Z' { 0 } default { throw "Unsupported SVG command: $command" } }
        $v = @()
        for ($n = 0; $n -lt $count; $n++) { $v += [single]::Parse($tokens[$index++], $invariant) }
        switch ($command) {
            'M' { $path.StartFigure(); $x = $v[0]; $y = $v[1] }
            'L' { $path.AddLine($x, $y, $v[0], $v[1]); $x = $v[0]; $y = $v[1] }
            'H' { $path.AddLine($x, $y, $v[0], $y); $x = $v[0] }
            'V' { $path.AddLine($x, $y, $x, $v[0]); $y = $v[0] }
            'C' { $path.AddBezier($x, $y, $v[0], $v[1], $v[2], $v[3], $v[4], $v[5]); $x = $v[4]; $y = $v[5] }
            'Z' { $path.CloseFigure() }
        }
    }
    return $path
}

function New-IconPng([int]$size, [bool]$desktop, [bool]$dark = $false) {
    # Supersampling keeps the handset and transparent rounded corners crisp at small sizes.
    $renderSize = $size * 4
    $canvas = [Drawing.Bitmap]::new($renderSize, $renderSize)
    $graphics = [Drawing.Graphics]::FromImage($canvas)
    $graphics.SmoothingMode = [Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $graphics.ScaleTransform($renderSize / 1024.0, $renderSize / 1024.0)
    [single]$inset = if ($desktop) { 64 } else { 0 }
    [single]$edge = 1024 - 2 * $inset
    $background = [Drawing.Drawing2D.GraphicsPath]::new()
    if ($desktop) {
        [single]$diameter = 400
        $background.AddArc($inset, $inset, $diameter, $diameter, 180, 90)
        $background.AddArc($inset + $edge - $diameter, $inset, $diameter, $diameter, 270, 90)
        $background.AddArc($inset + $edge - $diameter, $inset + $edge - $diameter, $diameter, $diameter, 0, 90)
        $background.AddArc($inset, $inset + $edge - $diameter, $diameter, $diameter, 90, 90)
        $background.CloseFigure()
    } else {
        $background.AddRectangle([Drawing.RectangleF]::new(0, 0, 1024, 1024))
    }
    $stops = @($source.svg.defs.linearGradient.stop)
    $hexColors = if ($dark) { @('#142D62', '#163B87', '#0E2254') } else { $stops | ForEach-Object { $_.'stop-color' } }
    $colors = [Drawing.Color[]]@($hexColors | ForEach-Object { [Drawing.ColorTranslator]::FromHtml($_) })
    $gradient = [Drawing.Drawing2D.LinearGradientBrush]::new(
        [Drawing.PointF]::new($inset, $inset), [Drawing.PointF]::new($inset + $edge, $inset + $edge), $colors[0], $colors[2])
    $blend = [Drawing.Drawing2D.ColorBlend]::new(3)
    $blend.Colors = $colors
    $blend.Positions = [single[]]@($stops | ForEach-Object { [single]::Parse($_.offset, $invariant) })
    $gradient.InterpolationColors = $blend
    $graphics.FillPath($gradient, $background)

    $handset = New-HandsetPath
    $transform = [regex]::Match($source.svg.path.transform, '^translate\(([\d.]+) ([\d.]+)\) scale\(([\d.]+)\)$')
    if (!$transform.Success) { throw 'Expected a translate + scale transform on the SVG handset.' }
    [single]$scale = [single]::Parse($transform.Groups[3].Value, $invariant) * $edge / 1024
    [single]$tx = $inset + [single]::Parse($transform.Groups[1].Value, $invariant) * $edge / 1024
    [single]$ty = $inset + [single]::Parse($transform.Groups[2].Value, $invariant) * $edge / 1024
    $matrix = [Drawing.Drawing2D.Matrix]::new($scale, 0, 0, $scale, $tx, $ty)
    $handset.Transform($matrix)
    $graphics.FillPath([Drawing.Brushes]::White, $handset)

    # App Store icons must have no alpha channel, even when every pixel is opaque.
    $pixelFormat = if ($desktop) { [Drawing.Imaging.PixelFormat]::Format32bppArgb } else { [Drawing.Imaging.PixelFormat]::Format24bppRgb }
    $output = [Drawing.Bitmap]::new($size, $size, $pixelFormat)
    $resizer = [Drawing.Graphics]::FromImage($output)
    $resizer.InterpolationMode = [Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $resizer.PixelOffsetMode = [Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $resizer.DrawImage($canvas, [Drawing.Rectangle]::new(0, 0, $size, $size), 0, 0, $renderSize, $renderSize, [Drawing.GraphicsUnit]::Pixel)
    $stream = [IO.MemoryStream]::new()
    $output.Save($stream, [Drawing.Imaging.ImageFormat]::Png)
    $bytes = $stream.ToArray()
    $stream.Dispose(); $resizer.Dispose(); $output.Dispose(); $matrix.Dispose()
    $handset.Dispose(); $gradient.Dispose(); $background.Dispose(); $graphics.Dispose(); $canvas.Dispose()
    return ,$bytes
}

$images = @{}
foreach ($size in @(16, 24, 32, 48, 64, 128, 256, 512, 1024)) { $images[$size] = New-IconPng $size $true }
[IO.File]::WriteAllBytes((Join-Path $iconDirectory 'app-icon.png'), $images[1024])
[IO.File]::WriteAllBytes((Join-Path $iconDirectory 'app-icon-256.png'), $images[256])

# PNG-compressed ICO entries are supported by all supported Windows releases.
$stream = [IO.MemoryStream]::new()
$writer = [IO.BinaryWriter]::new($stream)
$icoSizes = @(16, 24, 32, 48, 64, 128, 256)
$writer.Write([uint16]0); $writer.Write([uint16]1); $writer.Write([uint16]$icoSizes.Count)
$offset = 6 + 16 * $icoSizes.Count
foreach ($size in $icoSizes) {
    $dimension = if ($size -eq 256) { 0 } else { $size }
    $writer.Write([byte]$dimension); $writer.Write([byte]$dimension)
    $writer.Write([byte]0); $writer.Write([byte]0); $writer.Write([uint16]1); $writer.Write([uint16]32)
    $writer.Write([uint32]$images[$size].Length); $writer.Write([uint32]$offset)
    $offset += $images[$size].Length
}
foreach ($size in $icoSizes) { $writer.Write([byte[]]$images[$size]) }
[IO.File]::WriteAllBytes((Join-Path $iconDirectory 'app-icon.ico'), $stream.ToArray())
$writer.Dispose(); $stream.Dispose()

function Write-BigEndian32($writer, [uint32]$value) {
    $bytes = [BitConverter]::GetBytes($value)
    if ([BitConverter]::IsLittleEndian) { [Array]::Reverse($bytes) }
    $writer.Write($bytes)
}
# Native ICNS entries include standard and Retina representations.
$entries = @(@('icp4', 16), @('icp5', 32), @('icp6', 64), @('ic07', 128), @('ic08', 256), @('ic09', 512), @('ic10', 1024), @('ic11', 32), @('ic12', 64), @('ic13', 256), @('ic14', 512))
$length = 8
foreach ($entry in $entries) { $length += 8 + $images[$entry[1]].Length }
$stream = [IO.MemoryStream]::new()
$writer = [IO.BinaryWriter]::new($stream)
$writer.Write([Text.Encoding]::ASCII.GetBytes('icns')); Write-BigEndian32 $writer $length
foreach ($entry in $entries) {
    $bytes = $images[$entry[1]]
    $writer.Write([Text.Encoding]::ASCII.GetBytes($entry[0])); Write-BigEndian32 $writer ($bytes.Length + 8)
    $writer.Write([byte[]]$bytes)
}
[IO.File]::WriteAllBytes((Join-Path $iconDirectory 'app-icon.icns'), $stream.ToArray())
$writer.Dispose(); $stream.Dispose()

# iOS applies its own mask; both appearance variants must remain opaque and full bleed.
[IO.File]::WriteAllBytes((Join-Path $iosDirectory 'AppIcon-1024.png'), (New-IconPng 1024 $false))
[IO.File]::WriteAllBytes((Join-Path $iosDirectory 'AppIcon-1024-dark.png'), (New-IconPng 1024 $false $true))
Write-Output 'Generated desktop PNG/ICO/ICNS and iOS light/dark app icons.'
