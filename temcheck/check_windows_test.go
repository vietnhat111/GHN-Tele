package temcheck

import (
	"os"
	"testing"

	"ghn-tele/winkit"
)

// Chạy thật với driver của Windows: đặt TEM_TEST = tên máy in (dùng máy in ảo để khỏi tốn giấy).
func TestPrinterReal(t *testing.T) {
	name := os.Getenv("TEM_TEST")
	if name == "" {
		t.Skip("chưa đặt TEM_TEST")
	}
	m, err := winkit.ReadMode(name)
	if err != nil {
		t.Fatal(err)
	}
	w, h := winkit.PageSize(name)
	t.Logf("%d byte, khổ «%s», %d x %d", len(m), winkit.ModeForm(m), w, h)
	if w == 0 || h == 0 {
		t.Error("không đo được khổ giấy")
	}
	if err := winkit.UseMode(name, m); err != nil {
		t.Log("lưu cài đặt:", err)
	}
	if winkit.UseMode(name, m[:len(m)-1]) == nil {
		t.Error("cài đặt cụt phải bị từ chối")
	}
	if err := testPage(name); err != nil {
		t.Error(err)
	}
}
