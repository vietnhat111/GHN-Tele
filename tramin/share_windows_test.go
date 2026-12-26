package main

import (
	"os"
	"path/filepath"
	"testing"

	"ghn-tele/drvpack"
)

// Cần máy in TEM_TEST và driver thật trong kho của Windows; không có thì bỏ qua.
func TestPackDriver(t *testing.T) {
	name := os.Getenv("TEM_TEST")
	if name == "" {
		t.Skip("chưa đặt TEM_TEST")
	}
	file, err := win{}.PackDriver(name)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file)
	dir := filepath.Join(t.TempDir(), "x")
	if err := drvpack.Unzip(file, dir); err != nil {
		t.Fatal(err)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "*.inf"))
	if len(l) == 0 {
		t.Error("thiếu tệp .inf")
	}
}
