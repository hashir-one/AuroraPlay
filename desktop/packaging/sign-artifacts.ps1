param(
    [Parameter(Mandatory = $true)]
    [string[]]$Paths,
    [string]$Description = "AuroraPlay Desktop"
)

$ErrorActionPreference = "Stop"
$TimestampUrl = if ($env:SIGNING_TIMESTAMP_URL) { $env:SIGNING_TIMESTAMP_URL } else { "http://timestamp.digicert.com" }

$signtool = $null
$kits = "C:\Program Files (x86)\Windows Kits\10\bin"
if (Test-Path $kits) {
    $cand = Get-ChildItem $kits -Recurse -Filter "signtool.exe" -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -match "\\x64\\" } |
            Sort-Object FullName -Descending |
            Select-Object -First 1
    if ($cand) { $signtool = $cand.FullName }
}
if (-not $signtool) {
    $cmd = Get-Command signtool -ErrorAction SilentlyContinue
    if ($cmd) { $signtool = $cmd.Source }
}

$validPaths = @()
foreach ($p in $Paths) {
    if ($p -and (Test-Path $p)) { $validPaths += (Resolve-Path $p).Path }
}
if ($validPaths.Count -eq 0) {
    Write-Host "[sign] No existing target paths supplied; skipping."
    exit 0
}

# Option 1: Base64 PFX certificate via GitHub Secrets / CI env (SIGNING_PFX_B64 + SIGNING_PFX_PASS)
if ($env:SIGNING_PFX_B64) {
    if (-not $signtool) { throw "signtool.exe not found; cannot sign with SIGNING_PFX_B64" }
    $tmpPfx = Join-Path $env:TEMP ("auroraplay-sign-" + [Guid]::NewGuid().ToString("N") + ".pfx")
    try {
        [IO.File]::WriteAllBytes($tmpPfx, [Convert]::FromBase64String($env:SIGNING_PFX_B64))
        foreach ($target in $validPaths) {
            Write-Host "[sign] Authenticode signing (PFX): $target"
            $args = @("sign", "/fd", "SHA256", "/tr", $TimestampUrl, "/td", "SHA256", "/f", $tmpPfx, "/d", $Description)
            if ($env:SIGNING_PFX_PASS) { $args += @("/p", $env:SIGNING_PFX_PASS) }
            $args += $target
            & $signtool @args
            if ($LASTEXITCODE -ne 0) { throw "signtool failed for $target (exit $LASTEXITCODE)" }
        }
    } finally {
        Remove-Item $tmpPfx -Force -ErrorAction SilentlyContinue
    }
    exit 0
}

# Option 2: Azure Trusted Signing via TrustedSigningClient / AzureSignTool when configured
$hasAzure = $env:AZURE_SIGNING_ENDPOINT -and $env:AZURE_SIGNING_ACCOUNT -and $env:AZURE_SIGNING_PROFILE
if ($hasAzure) {
    $azTool = Get-Command TrustedSigningClient, AzureSignTool -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($azTool) {
        foreach ($target in $validPaths) {
            Write-Host "[sign] Authenticode signing (Azure Trusted Signing): $target"
            & $azTool.Source sign -d $Description -tr $TimestampUrl -td sha256 `
                -e $env:AZURE_SIGNING_ENDPOINT -a $env:AZURE_SIGNING_ACCOUNT -c $env:AZURE_SIGNING_PROFILE $target
            if ($LASTEXITCODE -ne 0) { throw "Azure signing failed for $target" }
        }
        exit 0
    }
}

Write-Host "[sign] No signing secret configured (SIGNING_PFX_B64 or AZURE_SIGNING_*). Packaging unsigned hardened artifacts cleanly."
