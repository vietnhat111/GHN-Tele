package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Lệnh phụ của Windows phải đi qua quietCmd / noWindow, nếu không máy kho lại nháy cửa sổ đen.
func TestNoFlashingCommands(t *testing.T) {
	raw := regexp.MustCompile(`exec\.Command(Context)?\((ctx, )?"(cmd|schtasks|powershell|reg|tasklist|taskkill|netsh)(\.exe)?"`)
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		if m := raw.Find(b); m != nil {
			t.Errorf("%s: %s… — dùng quietCmd", f, m)
		}
	}
	b, _ := os.ReadFile("proc_windows.go")
	if strings.Contains(string(b), "0x00000008") {
		t.Error("detach không được dùng DETACHED_PROCESS")
	}
}
