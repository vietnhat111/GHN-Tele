package temcheck

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

const sampleLook = "drv=HPRT LPQ80\r\nport=GHN_TEM_47881\r\njobs=0\r\nstate=Normal\r\nto=127.0.0.1:47881\r\nspooler=Running\r\n"

func said(l []Step) string {
	var b strings.Builder
	for _, s := range l {
		if s.Fix == "" {
			b.WriteString("[Tốt]")
		}
		b.WriteString(s.Fix + "\n")
	}
	return b.String()
}

func TestWalk(t *testing.T) {
	ok := inproto.RawInfo{OK: true, Stat: true, PC: "MAY2", Driver: "HPRT LPQ80"}
	if s := Walk(parse(sampleLook), 800, 800, true, ok); !Good(s) || strings.Count(said(s), "[Tốt]") != 5 {
		t.Error(said(s))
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
		if s := Walk(parse(c.out), c.w, c.h, c.bot, c.info); Good(s) || !strings.Contains(said(s), c.say) {
			t.Errorf("%s: %s", name, said(s))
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
		if done != c.done || (c.say == "") != (s.Fix == "") || !strings.Contains(s.Fix, c.say) {
			t.Errorf("%s: %v %v", name, s, done)
		}
	}
}

func TestFollow(t *testing.T) {
	var n int
	state := func() (inproto.RawState, bool) {
		n++
		s := inproto.RawState{Waiting: 1}
		if n > 3 {
			s = inproto.RawState{Done: 1, Tem: 1}
		}
		return s, n != 2 // hỏi hụt 1 lần thì hỏi tiếp
	}
	if s, tem := follow(state, func() error { return nil }, time.Second, time.Millisecond); s.Fix != "" || tem != 1 {
		t.Error(s, tem)
	}
	if s, _ := follow(state, func() error { return errors.New("đứt dây") }, time.Second, time.Millisecond); s.Fix != "Đứt dây" {
		t.Error(s)
	}
	idle := func() (inproto.RawState, bool) { return inproto.RawState{}, true }
	if s, _ := follow(idle, func() error { return nil }, 5*time.Millisecond, time.Millisecond); !strings.Contains(s.Fix, "Windows chưa gửi") {
		t.Error(s)
	}
	off := func() (inproto.RawState, bool) { return inproto.RawState{}, false }
	if s, _ := follow(off, nil, 0, 0); s.Fix == "" {
		t.Error("bot tắt")
	}
}
