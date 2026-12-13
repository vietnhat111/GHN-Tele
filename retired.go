package main

// Dọn dấu vết của tính năng đã gỡ (tự check-in, gỡ ở 2.57.0): tệp phiên đăng nhập Telegram của chủ app,
// chương trình phụ, trạng thái — và các khoá ck* trong config. Chạy 1 lần lúc khởi động, ở luồng nền.

import (
	"bytes"
	"os"
	"path/filepath"
)

// retiredPaths: tên tệp / thư mục (trong thư mục app) không còn dùng.
var retiredPaths = []string{"ckstate.json", "ckphien", "ghn-checkin.exe", "ghn-checkin.exe.old"}

// retiredCfgMark: config còn khoá của tính năng cũ nếu chứa chuỗi này.
var retiredCfgMark = []byte(`"ck`)

// cleanupRetired: xoá những gì còn sót trong dir. Trả về tên đã xoá. Thuần theo dir → test được.
func cleanupRetired(dir string) []string {
	var gone []string
	for _, name := range retiredPaths {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if os.RemoveAll(p) == nil {
			gone = append(gone, name)
		}
	}
	return gone
}

// cleanupRetiredAll: dọn tệp + ghi lại config để bỏ các khoá cũ (api_hash, khoá phiên check-in).
func cleanupRetiredAll() {
	if gone := cleanupRetired(exeDir); len(gone) > 0 {
		logf("[dọn] Đã xoá phần của tính năng check-in đã gỡ: %v", gone)
	}
	if raw, err := os.ReadFile(cfgPath); err == nil && bytes.Contains(raw, retiredCfgMark) {
		if updateCfg(func(*Config) {}) == nil {
			logf("[dọn] Đã bỏ các khoá check-in cũ khỏi config")
		}
	}
}
