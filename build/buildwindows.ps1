$ErrorActionPreference = 'Stop'
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    if (!$env:GOARCH) {
        $env:GOARCH = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
    }
    go build -trimpath -o build/aniloom.exe ./cmd/aniloom
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
