package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

func TestParseProbe(t *testing.T) {
	var d inproto.DriverInfo
	parseProbe("port=USB001\r\nbidi=1\r\nmaker=Seagull\r\nver=2533274790395904\r\npages=1234\r\njobs=56\r\nrác\r\n", &d)
	if d.Port != "USB001" || !d.Bidi || d.Maker != "Seagull" || d.Ver != "9.0.0.0" || d.Pages != 1234 || d.Jobs != 56 || !d.Counted {
		t.Errorf("%+v", d)
	}
	for p, want := range map[string]int{"USB001": 1, "usb012": 12, "LPT1:": 0, "192.168.1.5": 0, "USB": 0} {
		if usbName(p) != want {
			t.Error(p, usbName(p))
		}
	}
	if p, ok := usbPath(`##?#USB#VID_20D1&PID_7008#A1#{28d78fad-5a12-11d1-ae5b-0000f803a8c2}`); !ok || p != `\\?\USB#VID_20D1&PID_7008#A1#{28d78fad-5a12-11d1-ae5b-0000f803a8c2}` {
		t.Error(p)
	}
	if cleanReply([]byte("1234\r\x00")) != "1234" || len(cleanReply([]byte(strings.Repeat("a", 99)))) != 60 {
		t.Error("cleanReply")
	}
	if !strings.Contains(psProbe("Máy 'A'"), "'Máy ''A'''") {
		t.Error("tên máy in phải được bọc lại")
	}
	s := newStation(&fakeMachine{}, settings{Printer: "XP", Paired: true, Sensed: true}, func(kind, string, string) {})
	if r := s.handle(inproto.Request{Op: inproto.OpDriver}); !r.OK || r.Probe == nil || !r.Probe.Sensed {
		t.Errorf("%+v", r)
	}
	s = newStation(&fakeMachine{}, settings{Paired: true}, func(kind, string, string) {})
	if r := s.handle(inproto.Request{Op: inproto.OpDriver}); r.OK || r.Msg == "" {
		t.Error("chưa chọn máy in")
	}
}
