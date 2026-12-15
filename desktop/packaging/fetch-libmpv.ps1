param(
    [string]$OutDir = "$PSScriptRoot\..\third_party\libmpv",
    [string]$Tag = "20261210"
)

$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$dllPath = Join-Path $OutDir "libmpv-2.dll"
$hdrPath = Join-Path $OutDir "include\mpv\client.h"
if ((Test-Path $dllPath) -and (Test-Path $hdrPath)) {
    $len = (Get-Item $dllPath).Length
    if ($len -gt 50MB) {
        Write-Host "libmpv already present at $OutDir ($len bytes)."
        exit 0
    }
}

$assetPattern = "mpv-dev-x86_64-*.7z"
$tmpArcDir = Join-Path $env:TEMP ("auroraplay-libmpv-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $tmpArcDir | Out-Null

try {
    if (Get-Command gh -ErrorAction SilentlyContinue) {
        gh release download $Tag --repo shinchiro/mpv-winbuild-cmake --pattern $assetPattern --dir $tmpArcDir --clobber
    } else {
        $relJson = Invoke-RestMethod -Uri "https://api.github.com/repos/shinchiro/mpv-winbuild-cmake/releases/tags/$Tag" -Headers @{ "User-Agent" = "AuroraPlay-Build" }
        $asset = $relJson.assets | Where-Object { $_.name -like "mpv-dev-x86_64-*.7z" -and $_.name -notlike "*v3*" } | Select-Object -First 1
        if (-not $asset) { throw "Could not find mpv-dev-x86_64 asset in release $Tag" }
        Invoke-WebRequest -Uri $asset.browser_download_url -OutFile (Join-Path $tmpArcDir $asset.name)
    }

    $arc = Get-ChildItem $tmpArcDir -Filter "mpv-dev-x86_64-*.7z" | Where-Object { $_.Name -notlike "*-v3-*" } | Select-Object -First 1
    if (-not $arc) { $arc = Get-ChildItem $tmpArcDir -Filter "*.7z" | Select-Object -First 1 }
    if (-not $arc) { throw "Downloaded archive missing in $tmpArcDir" }

    $sevenZ = (Get-Command 7z -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source)
    if (-not $sevenZ -and (Test-Path "$env:ProgramFiles\7-Zip\7z.exe")) {
        $sevenZ = "$env:ProgramFiles\7-Zip\7z.exe"
    }
    if (-not $sevenZ) {
        throw "7z.exe is required to extract $arc (py7zr fails on BCJ2 archives). Install 7-Zip cleanly."
    }

    & $sevenZ x $arc.FullName "-o$OutDir" -y | Out-Null
    if (-not (Test-Path $dllPath) -or (Get-Item $dllPath).Length -lt 50MB) {
        throw "Extraction failed or libmpv-2.dll incomplete at $dllPath"
    }
    Write-Host "Extracted libmpv cleanly to $OutDir ($((Get-Item $dllPath).Length) bytes)."
} finally {
    Remove-Item $tmpArcDir -Recurse -Force -ErrorAction SilentlyContinue
}
