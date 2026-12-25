#!/usr/bin/env bash
# Build ghn-tele. Mặc định: EXE Windows (amd64). "local" = bản chạy trên máy này.
set -euo pipefail
cd "$(dirname "$0")"

VER=$(sed -n 's/^\(var \)\{0,1\}[[:space:]]*version[[:space:]]*=[[:space:]]*"\([0-9.]*\)".*/\2/p' main.go | head -1)
mkdir -p dist

if [ "${1:-windows}" = "local" ]; then
  OUT="dist/ghn-tele-$VER-$(go env GOOS)-$(go env GOARCH)"
  CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT" .
else
  OUT="dist/ghn-tele-$VER.exe"
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$OUT" .
fi

echo "OK  $OUT  ($(du -h "$OUT" | cut -f1))"

# Tiện ích cài máy in «Tem GHN» (chạy 1 lần trên máy kho)
if [ "${1:-windows}" != "local" ]; then
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/cai-may-in-tem.exe ./caimayin
fi
