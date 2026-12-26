param(
    [ValidateSet('All','Windows','Android')][string]$Target = 'All',
    [switch]$Offline
)
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    New-Item -ItemType Directory -Force -Path dist | Out-Null
    if ($Target -ne 'Android') {
        go test ./...
        if ($LASTEXITCODE) { throw 'Go tests failed' }
        go vet ./...
        if ($LASTEXITCODE) { throw 'Go vet failed' }
        go build -trimpath -ldflags="-s -w -H=windowsgui" -o dist/LanClip.exe .
        if ($LASTEXITCODE) { throw 'Windows build failed' }
    }
    if ($Target -ne 'Windows') {
        $gradleArgs = @('-p', 'android', 'assembleRelease')
        if ($Offline) { $gradleArgs += '--offline' }
        & .\android\gradlew.bat @gradleArgs
        if ($LASTEXITCODE) { throw 'Android build failed' }
        Copy-Item -LiteralPath 'android/build/outputs/apk/release/LanClip-release.apk' -Destination 'dist/LanClip.apk'
    }
    Get-ChildItem dist -File | Where-Object Extension -In '.exe','.apk' | Get-FileHash -Algorithm SHA256
} finally { Pop-Location }
