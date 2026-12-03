[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$OutputDir = "release",
    [string[]]$Architectures = @("amd64", "arm64"),
    [switch]$SkipTests,
    [switch]$SkipPackaging
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot

try {
    $extraPaths = @("C:\Program Files\Go\bin", (Join-Path $env:USERPROFILE "go\bin"))
    foreach ($p in $extraPaths) {
        if ((Test-Path $p) -and ($env:PATH -notlike "*$p*")) {
            $env:PATH = "$p;$env:PATH"
        }
    }

    if ([string]::IsNullOrWhiteSpace($Version)) {
        $wailsConfig = Get-Content -Raw "wails.json" | ConvertFrom-Json
        $Version = $wailsConfig.info.productVersion
        if ([string]::IsNullOrWhiteSpace($Version)) {
            throw "Could not resolve productVersion from wails.json; pass -Version explicitly."
        }
    }

    if (-not $SkipTests) {
        Write-Host "[1/4] Running Frontend tests, typecheck & build..." -ForegroundColor Cyan
        Push-Location "frontend"
        try {
            npm test
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

            npm run build
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        finally {
            Pop-Location
        }

        Write-Host "[2/4] Running Go vet ($($Architectures -join ', ')) & tests..." -ForegroundColor Cyan
        $prevGoArch = $env:GOARCH
        try {
            foreach ($arch in $Architectures) {
                $env:GOARCH = $arch
                go vet ./...
                if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            }
        }
        finally {
            if ($null -eq $prevGoArch) {
                Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
            } else {
                $env:GOARCH = $prevGoArch
            }
        }

        go test -count=1 ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }

    Write-Host "[3/4] Building Saken Uninstaller v$Version ($($Architectures -join ', ')) with -trimpath -ldflags '-s -w'..." -ForegroundColor Cyan
    $outPath = Join-Path $repoRoot $OutputDir
    New-Item -ItemType Directory -Force -Path $outPath | Out-Null

    $sumsPath = Join-Path $outPath "SHA256SUMS.txt"
    $sumLines = @()
    $summaryRows = @()
    $readmePath = Join-Path $repoRoot "README.md"
    $changelogPath = Join-Path $repoRoot "CHANGELOG.md"
    $licensePath = Join-Path $repoRoot "LICENSE"

    for ($archIndex = 0; $archIndex -lt $Architectures.Count; $archIndex++) {
        $arch = $Architectures[$archIndex]
        $binName = if ($arch -eq "amd64") { "saken.exe" } else { "saken-$arch.exe" }
        Write-Host "  -> Building windows/$arch ($binName)..." -ForegroundColor Cyan

        $wailsArgs = @("build", "-platform", "windows/$arch", "-trimpath", "-ldflags", "-s -w", "-o", $binName)
        if ($archIndex -gt 0) {
            # Reuse the frontend bundle compiled on the first pass.
            $wailsArgs += "-s"
        }

        & wails @wailsArgs
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

        $exePath = Join-Path $repoRoot "build\bin\$binName"
        if (-not (Test-Path $exePath)) {
            throw "Expected binary not found at $exePath"
        }

        $exeHash = (Get-FileHash -Path $exePath -Algorithm SHA256).Hash.ToLowerInvariant()
        $exeSizeMB = [Math]::Round((Get-Item $exePath).Length / 1MB, 2)
        $zipSizeText = "—"
        $primaryHash = $exeHash

        if (-not $SkipPackaging) {
            Write-Host "  -> Packaging windows/$arch..." -ForegroundColor Cyan
            $stageDir = Join-Path $outPath "stage-$arch"
            if (Test-Path $stageDir) {
                Remove-Item -Recurse -Force $stageDir
            }
            New-Item -ItemType Directory -Force -Path $stageDir | Out-Null
            Copy-Item -Path $exePath -Destination (Join-Path $stageDir "saken.exe") -Force
            if (Test-Path $readmePath) {
                Copy-Item -Path $readmePath -Destination (Join-Path $stageDir "README.md") -Force
            }
            if (Test-Path $changelogPath) {
                Copy-Item -Path $changelogPath -Destination (Join-Path $stageDir "CHANGELOG.md") -Force
            }
            if (Test-Path $licensePath) {
                Copy-Item -Path $licensePath -Destination (Join-Path $stageDir "LICENSE") -Force
            }

            $zipName = "SakenUninstaller-v$Version-windows-$arch.zip"
            $zipPath = Join-Path $outPath $zipName
            if (Test-Path $zipPath) {
                Remove-Item -Force $zipPath
            }
            Compress-Archive -Path "$stageDir\*" -DestinationPath $zipPath -CompressionLevel Optimal -Force
            Remove-Item -Recurse -Force $stageDir

            $zipHash = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
            $zipSizeMB = [Math]::Round((Get-Item $zipPath).Length / 1MB, 2)
            $zipSizeText = "$zipSizeMB MB"
            $primaryHash = $zipHash
            $sumLines += "$zipHash  $zipName"
        }

        $sumLines += "$exeHash  $binName"
        $summaryRows += [PSCustomObject]@{
            Arch      = "windows/$arch"
            ExeSizeMB = "$exeSizeMB MB"
            ZipSizeMB = $zipSizeText
            SHA256    = $primaryHash
        }
    }

    Write-Host "[4/4] Writing checksums & build summary..." -ForegroundColor Cyan
    $sumLines | Set-Content -Path $sumsPath -Encoding UTF8
    $summaryRows | Format-Table -AutoSize | Out-String | Write-Host
    Write-Host "Checksums: $sumsPath" -ForegroundColor Green
}
finally {
    Pop-Location
}
