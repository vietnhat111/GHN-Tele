package main

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

// Chạy tay: đặt TRAM_RAW = tên máy in thật để thử đẩy dữ liệu thô.
func TestRawReal(t *testing.T) {
	name := os.Getenv("TRAM_RAW")
	if name == "" {
		t.Skip("không có TRAM_RAW")
	}
	t.Logf("driver=%q tình trạng=%q", win{}.Driver(name), win{}.Trouble(name))
	data := append([]byte("SIZE 80 mm,80 mm\r\n\x00\xff"), bytes.Repeat([]byte("BITMAP\x01"), 200000)...)
	if err := (win{}).Raw(name, rawTitle, data); err != nil && !errors.Is(err, errQueued) {
		t.Error(err)
	}
}
