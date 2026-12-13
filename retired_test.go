package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanupRetired(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "ckphien"), 0755)
	_ = os.WriteFile(filepath.Join(dir, "ckphien", "session.bin"), []byte("x"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "ckstate.json"), []byte("{}"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "sotay.json"), []byte("{}"), 0600)
	gone := cleanupRetired(dir)
	if len(gone) != 2 {
		t.Fatalf("phải xoá 2 mục, được %v", gone)
	}
	if _, err := os.Stat(filepath.Join(dir, "ckphien")); err == nil {
		t.Error("thư mục phiên check-in còn đó")
	}
	if _, err := os.Stat(filepath.Join(dir, "sotay.json")); err != nil {
		t.Error("không được đụng tệp khác")
	}
	if len(cleanupRetired(dir)) != 0 {
		t.Error("chạy lần hai không còn gì để xoá")
	}
}

func TestCleanupRetiredConfigKeys(t *testing.T) {
	defer botTestDir(t)()
	_ = os.WriteFile(cfgPath, []byte(`{"locationId":"22127000","ckApiHash":"bí mật","ckKey":"k","ckBot":"zakadeep3_bot"}`), 0600)
	cleanupRetiredAll()
	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), "ck") && strings.Contains(string(raw), "zakadeep") {
		t.Fatalf("config còn khoá check-in: %s", raw)
	}
	if !strings.Contains(string(raw), "22127000") {
		t.Fatalf("mất cài đặt khác: %s", raw)
	}
}
