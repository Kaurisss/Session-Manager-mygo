[CmdletBinding()]
param(
    [string]$Arch = "amd64",
    [switch]$SkipGoBuild
)

$ErrorActionPreference = "Stop"

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $config = Get-Content (Join-Path $root "mygo.json") -Raw | ConvertFrom-Json
    $version = if ($config.version) { [string]$config.version } else { "0.1.0" }

    if (-not $SkipGoBuild) {
        Write-Host "==> Building Session Manager $version (windows/$Arch) via MyGo..." -ForegroundColor Cyan
        $env:CGO_ENABLED = "0"
        go tool mygo build -skip-installer -platform "windows/$Arch"
        if ($LASTEXITCODE -ne 0) {
            throw "mygo build failed with exit code $LASTEXITCODE"
        }
    }

    $exePath = Join-Path $root "build\windows-$Arch\Session Manager.exe"
    if (-not (Test-Path $exePath)) {
        throw "Expected built executable not found: $exePath"
    }

    $iscc = $null
    $cmd = Get-Command iscc, ISCC -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($cmd) {
        $iscc = $cmd.Source
    } else {
        foreach ($candidate in @(
            "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
            "C:\Program Files\Inno Setup 6\ISCC.exe"
        )) {
            if (Test-Path $candidate) {
                $iscc = $candidate
                break
            }
        }
    }
    if (-not $iscc) {
        throw "Inno Setup 6 (ISCC.exe) not found. Please install Inno Setup 6 or add ISCC.exe to PATH."
    }

    $issPath = Join-Path $root "installer\setup.iss"
    Write-Host "==> Packaging Windows installer via Inno Setup ($iscc)..." -ForegroundColor Cyan
    & $iscc "/DAppVersion=$version" "/DAppArch=$Arch" $issPath
    if ($LASTEXITCODE -ne 0) {
        throw "ISCC failed with exit code $LASTEXITCODE"
    }

    $outFile = Join-Path $root "build\installer\session-manager-setup-$version-windows-$Arch.exe"
    if (Test-Path $outFile) {
        $sizeMB = [Math]::Round((Get-Item $outFile).Length / 1MB, 2)
        Write-Host "==> Done: $outFile ($sizeMB MB)" -ForegroundColor Green
    }
} finally {
    Pop-Location
}
