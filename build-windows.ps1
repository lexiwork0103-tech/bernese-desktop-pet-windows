param(
    [ValidateSet('amd64', 'arm64')]
    [string]$Architecture = 'amd64'
)
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $go = Get-Command go -CommandType Application
    $env:GOOS = 'windows'
    $env:GOARCH = $Architecture
    $env:CGO_ENABLED = '0'
    $label = if ($Architecture -eq 'amd64') { 'x64' } else { 'ARM64' }
    New-Item -Force -ItemType Directory dist | Out-Null
    & $go.Source build -buildvcs=false -trimpath -ldflags '-s -w -H windowsgui' -o "dist/BerneseDesktopPet-Windows-$label.exe" .
    if ($LASTEXITCODE -ne 0) { throw "Go build failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}
