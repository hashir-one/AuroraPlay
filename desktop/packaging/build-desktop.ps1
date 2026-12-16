param(
    [string]$Version = "1.0.0",
    [string]$QtPrefix = "",
    [switch]$SkipInstaller
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$DesktopDir = Join-Path $RepoRoot "desktop"
$BuildDir = Join-Path $DesktopDir "build"
$StageDir = Join-Path $DesktopDir "build-dist\stage"
$DistDir = Join-Path $RepoRoot "dist"

if ([string]::IsNullOrWhiteSpace($QtPrefix)) {
    foreach ($cand in @($env:QT_ROOT_DIR, $env:Qt6_DIR, "C:\Qt\6.8.3\msvc2022_64", "C:\Qt\6.8.2\msvc2022_64")) {
        if ($cand -and (Test-Path (Join-Path $cand "bin\windeployqt.exe"))) {
            $QtPrefix = $cand
            break
        }
    }
}
if (-not $QtPrefix -or -not (Test-Path (Join-Path $QtPrefix "bin\qmake6.exe"))) {
    throw "Qt 6 MSVC SDK not found. Install Qt 6.8.3 or pass -QtPrefix."
}

& (Join-Path $PSScriptRoot "fetch-libmpv.ps1")

$vcvars = $null
foreach ($cand in @(
    "C:\Program Files\Microsoft Visual Studio\18\Community\VC\Auxiliary\Build\vcvars64.bat",
    "C:\Program Files\Microsoft Visual Studio\2022\Enterprise\VC\Auxiliary\Build\vcvars64.bat",
    "C:\Program Files\Microsoft Visual Studio\2022\Professional\VC\Auxiliary\Build\vcvars64.bat",
    "C:\Program Files\Microsoft Visual Studio\2022\Community\VC\Auxiliary\Build\vcvars64.bat",
    "C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat"
)) {
    if (Test-Path $cand) { $vcvars = $cand; break }
}

Write-Host "==> Configuring and building AuroraPlay Desktop (v$Version) with Qt at $QtPrefix..."
if ($vcvars) {
    $cmdLine = "call `"$vcvars`" && cmake -S `"$DesktopDir`" -B `"$BuildDir`" -G Ninja -DCMAKE_BUILD_TYPE=Release -DCMAKE_PREFIX_PATH=`"$QtPrefix`" && cmake --build `"$BuildDir`" --parallel"
    cmd /c $cmdLine
} else {
    cmake -S "$DesktopDir" -B "$BuildDir" -G Ninja -DCMAKE_BUILD_TYPE=Release -DCMAKE_PREFIX_PATH="$QtPrefix"
    cmake --build "$BuildDir" --parallel
}
if ($LASTEXITCODE -ne 0) { throw "Desktop CMake build failed with exit code $LASTEXITCODE" }

Write-Host "==> Running QtTest suite..."
$env:PATH = (Join-Path $QtPrefix "bin") + ";" + $env:PATH
ctest --test-dir "$BuildDir" --output-on-failure
if ($LASTEXITCODE -ne 0) { throw "Desktop tests failed with exit code $LASTEXITCODE" }

Write-Host "==> Staging distribution binaries..."
if (Test-Path $StageDir) { Remove-Item $StageDir -Recurse -Force }
New-Item -ItemType Directory -Force -Path $StageDir, $DistDir | Out-Null

$builtExe = Join-Path $BuildDir "AuroraPlay.exe"
if (-not (Test-Path $builtExe)) { throw "Missing compiled $builtExe" }

Write-Host "==> Verifying compiled QML components..."
$prevQpa = $env:QT_QPA_PLATFORM
$env:QT_QPA_PLATFORM = "offscreen"
try {
    & $builtExe --verify-qml
    if ($LASTEXITCODE -ne 0) { throw "QML runtime verification failed with exit code $LASTEXITCODE" }
} finally {
    if ($null -eq $prevQpa) { Remove-Item Env:QT_QPA_PLATFORM -ErrorAction SilentlyContinue } else { $env:QT_QPA_PLATFORM = $prevQpa }
}

Copy-Item $builtExe $StageDir -Force
Copy-Item (Join-Path $DesktopDir "third_party\libmpv\libmpv-2.dll") $StageDir -Force

$windeployqt = Join-Path $QtPrefix "bin\windeployqt.exe"
& $windeployqt --release --qmldir (Join-Path $DesktopDir "qml") --no-translations --no-opengl-sw (Join-Path $StageDir "AuroraPlay.exe")
if ($LASTEXITCODE -ne 0) { throw "windeployqt failed with exit code $LASTEXITCODE" }

# Copy MSVC runtime DLLs cleanly so end-user PCs without VS run seamlessly
$redistRoots = @(
    "C:\Program Files\Microsoft Visual Studio\18\Community\VC\Redist\MSVC",
    "C:\Program Files\Microsoft Visual Studio\2022\Enterprise\VC\Redist\MSVC",
    "C:\Program Files\Microsoft Visual Studio\2022\Community\VC\Redist\MSVC",
    "C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools\VC\Redist\MSVC"
)
foreach ($rr in $redistRoots) {
    if (Test-Path $rr) {
        $crt = Get-ChildItem $rr -Recurse -Filter "vcruntime140.dll" -ErrorAction SilentlyContinue |
               Where-Object { $_.FullName -match "\\x64\\.*CRT" } | Select-Object -First 1
        if ($crt) {
            Copy-Item (Join-Path $crt.DirectoryName "*.dll") $StageDir -Force
            break
        }
    }
}

$zipPath = Join-Path $DistDir ("AuroraPlay-v{0}-win-x64.zip" -f $Version)
if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
Compress-Archive -Path (Join-Path $StageDir "*") -DestinationPath $zipPath -CompressionLevel Optimal
Write-Host "Portable ZIP: $zipPath"

if (-not $SkipInstaller) {
    $iscc = $null
    foreach ($ic in @(
        "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
        "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe",
        "C:\Program Files\Inno Setup 6\ISCC.exe"
    )) {
        if (Test-Path $ic) { $iscc = $ic; break }
    }
    if (-not $iscc) {
        $cmdIscc = Get-Command iscc -ErrorAction SilentlyContinue
        if ($cmdIscc) { $iscc = $cmdIscc.Source }
    }
    if (-not $iscc) { throw "Inno Setup ISCC.exe not found!" }

    Write-Host "==> Compiling Windows Setup Installer via $iscc..."
    & $iscc "/DMyAppVersion=$Version" "/DStageDir=$StageDir" "/DOutputDir=$DistDir" (Join-Path $PSScriptRoot "AuroraPlay.iss")
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed with exit code $LASTEXITCODE" }

    $setupExe = Join-Path $DistDir ("AuroraPlay-Setup-v{0}.exe" -f $Version)
    $sha = (Get-FileHash $setupExe -Algorithm SHA256).Hash.ToLowerInvariant()
    "$sha *$(Split-Path $setupExe -Leaf)" | Set-Content -Path ($setupExe + ".sha256.txt") -Encoding ASCII
    Write-Host "Installer EXE: $setupExe ($((Get-Item $setupExe).Length) bytes, SHA256=$sha)"
}
