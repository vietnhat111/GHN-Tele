#!/bin/bash
# Đóng gói mã nguồn bản đang commit thành 1 tệp zip dự phòng (không có khoá ký, cấu hình hay tệp cài).
# Chạy sau mỗi lần build: bash dong-goi-ma-nguon.sh [tệp-ra.zip]
set -euo pipefail
out="${1:-dist/ghn-tele-ma-nguon.zip}"
if [ -n "$(git status --porcelain)" ]; then
  echo "Còn thay đổi chưa commit: commit trước rồi hãy đóng gói." >&2
  exit 1
fi
mkdir -p "$(dirname "$out")"
git archive --format=zip --prefix=ghn-tele/ -o "$out" HEAD
if unzip -Z1 "$out" | grep -E -i '\.(secret|exe|ghnupd|gz)$|config\.json|\.env'; then
  echo "Trong gói có tệp không được phép, đã xoá gói." >&2
  /bin/rm "$out"
  exit 1
fi
echo "✅ $out ($(unzip -p "$out" ghn-tele/main.go | grep -o 'version = "[^"]*"'))"
