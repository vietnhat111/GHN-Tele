package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

func TestDriverText(t *testing.T) {
	d := inproto.DriverInfo{Name: "HPRT LPQ80", Ver: "9.0.0.0", Port: "USB001", Bidi: true, Form: "80 x 80",
		Set: inproto.Area{W: 800, H: 805, InW: 795, InH: 800, DPI: 203}, Got: inproto.Area{W: 800, H: 800, DPI: 203},
		Counted: true, Pages: 12, Jobs: 3, HasTSPL: true, TSPL: 5, HasLPT: true, LPT: 0x38, Miles: "7"}
	s := driverText("MAY2", "LPQ80", d)
	for _, w := range []string{"✅ Đang đặt 80 × 80,5 mm", "mở nắp, hết giấy (05)", "Cờ USB: hết giấy (38)", "12 trang, 3 lệnh", "quãng giấy: 7", "hai chiều"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q:\n%s", w, s)
		}
	}
	s = driverText("MAY2", "LPQ80", inproto.DriverInfo{Set: inproto.Area{W: 1000, H: 1500, DPI: 203}, Got: inproto.Area{W: 1000, H: 1500, DPI: 203}, Blind: true, USBErr: "x"})
	for _, w := range []string{"⚠️ Đang đặt 100 × 150 mm", "driver đưa 100 × 150", "không đếm được", "chưa báo lần nào", "Windows không cho số đếm"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q:\n%s", w, s)
		}
	}
	if tsplStatus(0) != "sẵn sàng" || tsplStatus(0x40) != "không rõ" {
		t.Error("tsplStatus")
	}
}
