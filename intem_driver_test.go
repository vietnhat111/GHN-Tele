package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

func TestDriverText(t *testing.T) {
	d := inproto.DriverInfo{Name: "HPRT LPQ80", Ver: "9.0.0.0", Port: "USB001", Bidi: true, Form: "80 x 80",
		Set: inproto.Area{W: 800, H: 805, InW: 795, InH: 800, DPI: 203}, Got: inproto.Area{W: 800, H: 800, InW: 800, InH: 800, DPI: 203},
		Counted: true, Pages: 12, Jobs: 3, HasTSPL: true, TSPL: 5, HasLPT: true, LPT: 0x38, Miles: "7"}
	s := driverText("MAY2", "LPQ80", d)
	for _, w := range []string{"✅ Đang đặt 80 × 80,5 mm", "mở nắp, hết giấy (05)", "Cờ USB: hết giấy (38)", "12 trang, 3 lệnh", "quãng giấy: 7", "hai chiều"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q:\n%s", w, s)
		}
	}
	s = driverText("MAY2", "LPQ80", inproto.DriverInfo{Set: inproto.Area{W: 1000, H: 1500, DPI: 203}, Got: inproto.Area{W: 1000, H: 1500, InW: 1000, InH: 1500, DPI: 203}, Blind: true, USBErr: "x"})
	for _, w := range []string{"⚠️ Đang đặt 100 × 150 mm", "không đúng cỡ tem", "không đếm được", "Tình trạng máy in", "Windows không cho số đếm"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q:\n%s", w, s)
		}
	}
	// máy thật ở kho: khổ 82,5 gồm khe giữa hai tem, trả lời kiểu ESC/POS
	real := inproto.Area{W: 800, H: 825, InW: 800, InH: 800, DPI: 203}
	s = driverText("i3", "HPRT LPQ80", inproto.DriverInfo{Set: real, Got: real, HasTSPL: true, TSPL: 0x12, HasLPT: true, LPT: 0x18})
	if !strings.Contains(s, "✅ Đang đặt 80 × 82,5") || !strings.Contains(s, "bình thường (12)") || strings.Contains(s, "kẹt giấy") || strings.Contains(s, "chỉnh lại") {
		t.Error(s)
	}
	if tsplStatus(0) != "sẵn sàng" || tsplStatus(0x40) != "không rõ" {
		t.Error("tsplStatus")
	}
	// 0x16: cờ ngăn kéo tiền, máy vẫn bình thường nếu cờ USB cũng không báo lỗi
	for _, c := range []struct {
		tspl, lpt int
		fine      bool
	}{{0x16, 0x18, true}, {0x16, 0x38, false}, {0x16, 0x10, false}, {0x1a, 0x18, false}, {0x12, 0x18, true}} {
		s = driverText("i3", "HPRT LPQ80", inproto.DriverInfo{Set: real, Got: real, HasTSPL: true, TSPL: c.tspl, HasLPT: true, LPT: c.lpt})
		if strings.Contains(s, "bình thường (") != c.fine || !strings.Contains(s, "✅ Tem của em in trong vùng 80 × 80 mm") {
			t.Errorf("%02X %02X: %s", c.tspl, c.lpt, s)
		}
	}
}
