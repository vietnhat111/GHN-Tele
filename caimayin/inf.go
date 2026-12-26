package main

// Tự tìm driver đã tải về máy (tệp .inf) khi bộ cài của hãng không chạy tới cùng. Chỉ đọc tệp; việc cài do Windows làm
// (pnputil kiểm tra chữ ký driver), ở phần cần quyền quản trị.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"ghn-tele/winkit"
)

const (
	infMax   = 32 << 20
	infDepth = 5
	infFiles = 20000 // Downloads bừa bộn thì cũng dừng
)

var infName = regexp.MustCompile(`"([^"\r\n]{2,80})"`)

// infText: tệp .inf có thể là UTF-16 hoặc chữ thường.
func infText(b []byte) string {
	if len(b) < 2 || !(b[0] == 0xFF && b[1] == 0xFE) {
		return strings.TrimPrefix(string(b), "\ufeff")
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 2; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(u))
}

// infDriver: tên driver đúng loại máy in trong 1 tệp .inf; "" = không có.
func infDriver(text, want string) string {
	if !strings.Contains(strings.ToLower(text), "printer") {
		return ""
	}
	var names []string
	for _, m := range infName.FindAllStringSubmatch(text, -1) {
		if model(m[1]) != "" {
			names = append(names, m[1])
		}
	}
	return pickDriver(names, want)
}

type infFound struct {
	path, driver string
	at           time.Time
}

// findInf: tìm trong các thư mục, lấy bản mới nhất.
func findInf(roots []string, want string) (best infFound) {
	seen := 0
	for _, root := range roots {
		root = filepath.Clean(root)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if seen++; seen > infFiles {
				return fs.SkipAll
			}
			if d.IsDir() {
				if rel, _ := filepath.Rel(root, p); strings.Count(rel, string(filepath.Separator)) >= infDepth {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.EqualFold(filepath.Ext(p), ".inf") {
				return nil
			}
			i, err := d.Info()
			if err != nil || i.Size() > infMax || !i.ModTime().After(best.at) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			if n := infDriver(infText(b), want); n != "" {
				best = infFound{p, n, i.ModTime()}
			}
			return nil
		})
		if best.path != "" {
			return best // thư mục của hãng đứng trước
		}
	}
	return best
}

// scriptDriver: (cần quyền quản trị) đưa driver vào Windows, không qua bộ cài của hãng.
func scriptDriver(f infFound) string {
	return "$inf = " + winkit.Quote(f.path) + "; $drv = " + winkit.Quote(f.driver) + `
if (-not (Get-PrinterDriver -Name $drv -ErrorAction SilentlyContinue)) {
  $log = (& pnputil.exe /add-driver $inf | Out-String).Trim()
  $why = ''
  try { Add-PrinterDriver -Name $drv } catch { $why = [string]$_.Exception.Message }
  if (-not (Get-PrinterDriver -Name $drv -ErrorAction SilentlyContinue)) {
    Start-Process rundll32.exe -Wait -ArgumentList ('printui.dll,PrintUIEntry /ia /q /m "' + $drv + '" /f "' + $inf + '"')
  }
  if (-not (Get-PrinterDriver -Name $drv -ErrorAction SilentlyContinue)) { throw ('Windows chưa nhận driver. ' + $why + ' ' + $log) }
}
`
}
