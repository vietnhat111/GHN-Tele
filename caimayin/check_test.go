package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

const sampleLook = "drv=HPRT LPQ80\r\nport=GHN_TEM_47881\r\njobs=0\r\nstate=Normal\r\nto=127.0.0.1:47881\r\nspooler=Running\r\n"

func TestWalk(t *testing.T) {
	ok := inproto.RawInfo{OK: true, Stat: true, PC: "MAY2", Driver: "HPRT LPQ80"}
	if s := walk(parseLook(sampleLook), 800, 800, true, ok); !good(s) || strings.Count(walkText(s), "[Tốt]") != 5 {
		t.Error(walkText(s))
	}
	old, off, low := ok, ok, ok
	old.Stat, off.OK, off.Msg, low.Msg = false, false, "Không thấy trạm in", "đang hết giấy"
	for name, c := range map[string]struct {
		out  string
		w, h int
		bot  bool
		info inproto.RawInfo
		say  string
	}{
		"chưa cài":      {"spooler=Running", 0, 0, true, ok, "Không có. Chạy lại"},
		"dịch vụ tắt":   {strings.Replace(sampleLook, "Running", "Stopped", 1), 800, 800, true, ok, "Khởi động lại máy"},
		"sai cổng":      {strings.Replace(sampleLook, "47881\r\nsp", "9100\r\nsp", 1), 800, 800, true, ok, "Trỏ sai cổng"},
		"khác driver":   {strings.Replace(sampleLook, "HPRT LPQ80", "LPQ80(ESC)", 1), 800, 800, true, ok, "bên trạm in là HPRT LPQ80"},
		"ngoại tuyến":   {strings.Replace(sampleLook, "Normal", "Offline", 1), 800, 800, true, ok, "ngoại tuyến"},
		"sai khổ":       {sampleLook, 1016, 1524, true, ok, "102 x 152"},
		"bot tắt":       {sampleLook, 800, 800, false, inproto.RawInfo{}, "Mở bot lên"},
		"bot cũ":        {sampleLook, 800, 800, true, old, "2.100.0"},
		"trạm tắt":      {sampleLook, 800, 800, true, off, "Không thấy trạm in"},
		"máy in có vấn": {sampleLook, 800, 800, true, low, "Đang hết giấy"},
	} {
		if s := walk(parseLook(c.out), c.w, c.h, c.bot, c.info); good(s) || !strings.Contains(walkText(s), c.say) {
			t.Errorf("%s: %s", name, walkText(s))
		}
	}
}

func TestVerdict(t *testing.T) {
	from := inproto.RawState{Done: 3, Unsure: 1}
	for name, c := range map[string]struct {
		now  inproto.RawState
		done bool
		say  string
	}{
		"xong":     {inproto.RawState{Done: 4, Unsure: 1}, true, ""},
		"đứt":      {inproto.RawState{Done: 3, Unsure: 2}, true, "Mất liên lạc"},
		"kẹt":      {inproto.RawState{Done: 3, Unsure: 1, Waiting: 1, Why: "hết giấy"}, true, "hết giấy"},
		"đang gửi": {inproto.RawState{Done: 3, Unsure: 1, Waiting: 1}, false, "chưa trả lời"},
		"chưa tới": {from, false, "Windows chưa gửi"},
	} {
		s, done := verdict(from, c.now)
		if done != c.done || (c.say == "") != (s.fix == "") || !strings.Contains(s.fix, c.say) {
			t.Errorf("%s: %v %v", name, s, done)
		}
	}
}

func TestScriptForm(t *testing.T) {
	if scriptForm("", 800, 825) != "" || !strings.Contains(scriptForm("New Stock1", 800, 825), "$f = 'New Stock1'; $fw = 80000; $fh = 82500") {
		t.Error(scriptForm("New Stock1", 800, 825))
	}
}
