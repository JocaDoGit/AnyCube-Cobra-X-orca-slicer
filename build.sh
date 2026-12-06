#!/usr/bin/env bash
# Gera dist/KX-Bridge-Setup.exe (instalador único, já com o KX-Bridge-Tray e a ponte dentro)
# e dist/checksums.txt (usado pelo atualizador para conferir o download)
# Uso: ./build.sh 3.1.0
set -euo pipefail
VERSION="${1:-${VERSION:-0.0.0-dev}}"
VERSION="${VERSION#v}"
cd "$(dirname "$0")"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
LDF="-H windowsgui -s -w -X main.appVersion=${VERSION}"
mkdir -p dist build

echo ">> KX-Bridge-Tray.exe v${VERSION}"
go build -trimpath -ldflags "$LDF" -o build/KX-Bridge-Tray.exe ./src/tray

echo ">> payload do instalador"
cp build/KX-Bridge-Tray.exe src/setup/payload/KX-Bridge-Tray.exe
cp third_party/kx-bridge/kx-bridge.exe src/setup/payload/kx-bridge.exe
cp NOTICE.md src/setup/payload/NOTICE.md

echo ">> KX-Bridge-Setup.exe v${VERSION}"
go build -trimpath -ldflags "$LDF" -o dist/KX-Bridge-Setup.exe ./src/setup

(cd dist && sha256sum KX-Bridge-Setup.exe > checksums.txt)
cat dist/checksums.txt
