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

Write-Host "==> Building Go personal-proxy sidecar..."
Push-Location $RepoRoot
try {
    New-Item -ItemType Directory -Force -Path $BuildDir | Out-Null
    go build -trimpath -ldflags="-s -w" -o (Join-Path $BuildDir "personal-proxy.exe") ./cmd/personal-proxy
    if ($LASTEXITCODE -ne 0) { throw "personal-proxy Go build failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}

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
$imgPluginSrc = Join-Path $QtPrefix "plugins\imageformats"
if (Test-Path $imgPluginSrc) {
    $imgPluginDst = Join-Path $BuildDir "imageformats"
    New-Item -ItemType Directory -Force -Path $imgPluginDst | Out-Null
    Get-ChildItem $imgPluginSrc -Filter "*.dll" | Where-Object { $_.Name -notmatch 'd\.dll$' } | Copy-Item -Destination $imgPluginDst -Force -ErrorAction SilentlyContinue
    Write-Host ("    Imageformats deployed for tests: " + ((Get-ChildItem $imgPluginDst -Filter "*.dll" | Select-Object -ExpandProperty Name) -join ", "))
}
$prevTestQpa = $env:QT_QPA_PLATFORM
$prevTestQpaDir = $env:QT_QPA_PLATFORM_PLUGIN_PATH
$prevTestPluginPath = $env:QT_PLUGIN_PATH
$env:QT_QPA_PLATFORM = "offscreen"
$env:QT_PLUGIN_PATH = Join-Path $QtPrefix "plugins"
$env:QT_QPA_PLATFORM_PLUGIN_PATH = Join-Path $QtPrefix "plugins\platforms"
try {
    $testExe = Join-Path $BuildDir "auroraplay_tests.exe"
    $testReport = Join-Path $BuildDir "qttest-report.txt"
    if (Test-Path $testExe) {
        if (Test-Path $testReport) { Remove-Item $testReport -Force }
        & $testExe -o "$testReport,txt"
        $testExit = $LASTEXITCODE
        if (Test-Path $testReport) { Get-Content $testReport }
        if ($testExit -ne 0) { throw "Desktop tests failed with exit code $testExit" }
    } else {
        ctest --test-dir "$BuildDir" --output-on-failure
        if ($LASTEXITCODE -ne 0) { throw "Desktop tests failed with exit code $LASTEXITCODE" }
    }
} finally {
    if ($null -eq $prevTestQpa) { Remove-Item Env:QT_QPA_PLATFORM -ErrorAction SilentlyContinue } else { $env:QT_QPA_PLATFORM = $prevTestQpa }
    if ($null -eq $prevTestQpaDir) { Remove-Item Env:QT_QPA_PLATFORM_PLUGIN_PATH -ErrorAction SilentlyContinue } else { $env:QT_QPA_PLATFORM_PLUGIN_PATH = $prevTestQpaDir }
    if ($null -eq $prevTestPluginPath) { Remove-Item Env:QT_PLUGIN_PATH -ErrorAction SilentlyContinue } else { $env:QT_PLUGIN_PATH = $prevTestPluginPath }
}

Write-Host "==> Staging distribution binaries..."
if (Test-Path $StageDir) { Remove-Item $StageDir -Recurse -Force }
New-Item -ItemType Directory -Force -Path $StageDir, $DistDir | Out-Null

$builtExe = Join-Path $BuildDir "AuroraPlay.exe"
if (-not (Test-Path $builtExe)) { throw "Missing compiled $builtExe" }

Write-Host "==> Verifying compiled QML components..."
$prevQpa = $env:QT_QPA_PLATFORM
$prevQpaDir = $env:QT_QPA_PLATFORM_PLUGIN_PATH
$env:QT_QPA_PLATFORM = "offscreen"
$env:QT_QPA_PLATFORM_PLUGIN_PATH = Join-Path $QtPrefix "plugins\platforms"
try {
    & $builtExe --verify-qml
    if ($LASTEXITCODE -ne 0) { throw "QML runtime verification failed with exit code $LASTEXITCODE" }
} finally {
    if ($null -eq $prevQpa) { Remove-Item Env:QT_QPA_PLATFORM -ErrorAction SilentlyContinue } else { $env:QT_QPA_PLATFORM = $prevQpa }
    if ($null -eq $prevQpaDir) { Remove-Item Env:QT_QPA_PLATFORM_PLUGIN_PATH -ErrorAction SilentlyContinue } else { $env:QT_QPA_PLATFORM_PLUGIN_PATH = $prevQpaDir }
}

Copy-Item $builtExe $StageDir -Force
$sidecarExe = Join-Path $BuildDir "personal-proxy.exe"
if (-not (Test-Path $sidecarExe)) { throw "Missing compiled $sidecarExe" }
Copy-Item $sidecarExe $StageDir -Force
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

# Optional Authenticode signing of app binaries BEFORE packaging archives & installers
& (Join-Path $PSScriptRoot "sign-artifacts.ps1") -Paths @(
    (Join-Path $StageDir "AuroraPlay.exe"),
    (Join-Path $StageDir "personal-proxy.exe")
) -Description "AuroraPlay Desktop v$Version"

$zipPath = Join-Path $DistDir ("AuroraPlay-v{0}-win-x64.zip" -f $Version)
if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
Compress-Archive -Path (Join-Path $StageDir "*") -DestinationPath $zipPath -CompressionLevel Optimal
$zipSha = (Get-FileHash $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
"$zipSha *$(Split-Path $zipPath -Leaf)" | Set-Content -Path ($zipPath + ".sha256.txt") -Encoding ASCII
Write-Host "Portable ZIP: $zipPath ($((Get-Item $zipPath).Length) bytes, SHA256=$zipSha)"

if (-not $SkipInstaller) {
    # 1. Build clean Windows Installer (.msi via WiX v5) — executed natively by msiexec.exe with zero SFX dropper stub
    $wixCmd = Get-Command wix -ErrorAction SilentlyContinue
    if (-not $wixCmd) {
        $dotnetWix = Join-Path $env:USERPROFILE ".dotnet\tools\wix.exe"
        if (Test-Path $dotnetWix) { $wixCmd = Get-Command $dotnetWix }
    }
    if (-not $wixCmd -and (Get-Command dotnet -ErrorAction SilentlyContinue)) {
        Write-Host "==> Installing WiX Toolset CLI v5..."
        dotnet tool install --global wix --version 5.* | Out-Null
        $env:PATH = "$env:USERPROFILE\.dotnet\tools;$env:PATH"
        $wixCmd = Get-Command wix -ErrorAction SilentlyContinue
    }
    if ($wixCmd) {
        $setupMsi = Join-Path $DistDir ("AuroraPlay-Setup-v{0}.msi" -f $Version)
        Write-Host "==> Compiling Windows Installer MSI via $($wixCmd.Source)..."
        & $wixCmd.Source build (Join-Path $PSScriptRoot "AuroraPlay.wxs") `
            -arch x64 `
            -d ("MyAppVersion=$Version") `
            -d ("StageDir=$StageDir") `
            -d ("IconPath=" + (Join-Path $DesktopDir "resources\icons\auroraplay.ico")) `
            -o $setupMsi
        if ($LASTEXITCODE -ne 0) { throw "WiX build failed with exit code $LASTEXITCODE" }
        & (Join-Path $PSScriptRoot "sign-artifacts.ps1") -Paths @($setupMsi) -Description "AuroraPlay Desktop v$Version Installer"
        $msiSha = (Get-FileHash $setupMsi -Algorithm SHA256).Hash.ToLowerInvariant()
        "$msiSha *$(Split-Path $setupMsi -Leaf)" | Set-Content -Path ($setupMsi + ".sha256.txt") -Encoding ASCII
        Write-Host "Installer MSI: $setupMsi ($((Get-Item $setupMsi).Length) bytes, SHA256=$msiSha)"
    } else {
        Write-Warning "WiX CLI unavailable; skipping .msi packaging."
    }

    # 2. Build hardened non-solid Inno Setup EXE (legacy OTA compatibility for v1.0.3 clients)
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

    Write-Host "==> Compiling Windows Setup Installer EXE via $iscc..."
    $isccArgs = @("/DMyAppVersion=$Version", "/DStageDir=$StageDir", "/DOutputDir=$DistDir")
    if ($env:SIGNING_PFX_B64 -or ($env:AZURE_SIGNING_ENDPOINT -and $env:AZURE_SIGNING_ACCOUNT)) {
        $signPs = (Resolve-Path (Join-Path $PSScriptRoot "sign-artifacts.ps1")).Path
        $isccArgs += "/DSignCmd=1"
        $isccArgs += "/Sauroraplay_sign=powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$signPs`" -Paths `$f"
    }
    $isccArgs += (Join-Path $PSScriptRoot "auroraplay.iss")
    & $iscc @isccArgs
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed with exit code $LASTEXITCODE" }

    $setupExe = Join-Path $DistDir ("AuroraPlay-Setup-v{0}.exe" -f $Version)
    & (Join-Path $PSScriptRoot "sign-artifacts.ps1") -Paths @($setupExe) -Description "AuroraPlay Desktop v$Version Setup"
    $sha = (Get-FileHash $setupExe -Algorithm SHA256).Hash.ToLowerInvariant()
    "$sha *$(Split-Path $setupExe -Leaf)" | Set-Content -Path ($setupExe + ".sha256.txt") -Encoding ASCII
    Write-Host "Installer EXE: $setupExe ($((Get-Item $setupExe).Length) bytes, SHA256=$sha)"
}
