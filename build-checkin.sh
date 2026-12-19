#!/usr/bin/env bash
# Build chương trình phụ tự check-in (Go 1.26 + gotd) cho Windows, rồi ký gói .ghnchk:
#   bash build-checkin.sh <khoá.secret>
set -euo pipefail
cd "$(dirname "$0")"
VER=$(grep -oP 'version\s*=\s*"\K[^"]+' checkin/main.go | head -1)
mkdir -p dist
(cd checkin && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o ../dist/ghn-checkin.exe .)
go build -o /tmp/ghntool .
/tmp/ghntool --sign-checkin "$1" dist/ghn-checkin.exe "$VER" "ghn-checkin $VER"
