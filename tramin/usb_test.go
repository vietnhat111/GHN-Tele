package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Cổng USB của máy in chỉ được mở khi chủ app gõ /in driver (probe_windows.go). Việc chạy ngầm mà mở nó thì chen vào
// lúc phần mềm khác đang in.
func TestBackgroundLeavesUSBAlone(t *testing.T) {
	files, _ := filepath.Glob("*_windows.go")
	if len(files) == 0 {
		t.Fatal("không thấy mã nguồn")
	}
	for _, f := range files {
		if f == "probe_windows.go" {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, w := range []string{"openUSB(", "askUSB(", "usbDevice(", "lptStatus("} {
			if strings.Contains(string(b), w) {
				t.Errorf("%s gọi %s", f, w)
			}
		}
	}
}
