package main

import (
	"errors"
	"os"
	"testing"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

// Chạy tay với máy in có thật: TRAMIN_PRINTER="tên máy in" (Windows hoặc Wine + CUPS).
func TestRealPrinter(t *testing.T) {
	name := os.Getenv("TRAMIN_PRINTER")
	if name == "" {
		t.Skip("chưa đặt TRAMIN_PRINTER")
	}
	if tr := (win{}).Trouble(name); tr != "" {
		t.Fatal(tr)
	}
	if err := (win{}).Print(name, "Trang thu", testLabel(), inproto.Tune{DX: 20, Zoom: 90}); err != nil && !errors.Is(err, errQueued) {
		t.Fatal(err)
	}
	if (win{}).Trouble("khong-co-may-nay") == "" {
		t.Error("máy in không tồn tại phải báo lỗi")
	}
}

func TestConfRoundTrip(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if err := os.MkdirAll(homeDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	in := settings{Printer: "XP-365B", Code: "ABCDEFGHJKLM", PIN: "4821", Paired: true, Opened: true}
	if err := (win{}).Save(in); err != nil {
		t.Fatal(err)
	}
	if got := loadConf(); got != in {
		t.Errorf("%+v", got)
	}
	if p, err := winkit.Protect([]byte("x"), entropy); err != nil || len(p) < 10 {
		t.Error("DPAPI", err)
	}
}
