# Gera dist\KX-Bridge-Setup.exe (instalador único) e dist\checksums.txt
# Uso: .\build.ps1 3.1.0      (precisa do Go instalado: https://go.dev/dl/)
param([string]$Version = "0.0.0-dev")
$ErrorActionPreference = "Stop"
$Version = $Version.TrimStart("v")
Set-Location $PSScriptRoot
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
$ldf = "-H windowsgui -s -w -X main.appVersion=$Version"
New-Item -ItemType Directory -Force dist, build | Out-Null

go build -trimpath -ldflags $ldf -o build\KX-Bridge-Tray.exe .\src\tray
Copy-Item build\KX-Bridge-Tray.exe src\setup\payload\KX-Bridge-Tray.exe -Force
Copy-Item third_party\kx-bridge\kx-bridge.exe src\setup\payload\kx-bridge.exe -Force
Copy-Item NOTICE.md src\setup\payload\NOTICE.md -Force
go build -trimpath -ldflags $ldf -o dist\KX-Bridge-Setup.exe .\src\setup

$lines = foreach ($f in "KX-Bridge-Setup.exe") {
  "{0}  {1}" -f (Get-FileHash "dist\$f" -Algorithm SHA256).Hash.ToLower(), $f
}
$lines | Set-Content -Encoding ascii dist\checksums.txt
Get-Content dist\checksums.txt
