#!/usr/bin/env bash
# Build trạm in, nén + ký rồi đặt vào stationfiles/ để nhúng vào bot. Chạy TRƯỚC build.sh.
# Dùng: bash build-station.sh <khoá.secret>
set -euo pipefail
cd "$(dirname "$0")"
KEY="${1:?thiếu đường dẫn khoá ký}"
VER=$(sed -n 's/^const version = "\([0-9.]*\)".*/\1/p' tramin/station.go)
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/tram-in.exe ./tramin
go run . --sign-station "$KEY" dist/tram-in.exe "$VER" stationfiles
echo "OK  trạm in $VER"
