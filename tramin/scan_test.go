package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func typed(l *scanLine, s string, at time.Time) (submit bool) {
	for _, c := range s {
		vk := uintptr(c)
		switch c {
		case '\n':
			vk = keyReturn
		case '-':
			vk = keyMinus
		case '~':
			vk = keyPacket
		case '<':
			vk = keyBack
		}
		if _, sub := l.key(vk, at); sub {
			submit = true
		}
	}
	return
}

func TestScanLine(t *testing.T) {
	now := time.Now()
	for in, want := range map[string]string{"GRLTST01": "GRLTST01", "GRLTST01-PR1": "GRLTST01", "GRLX<TST01": "GRLTST01"} {
		var l scanLine
		if !typed(&l, in+"\n", now) {
			t.Fatal(in)
		}
		if c, bad := l.take(); c != want || bad != "" || l.Text != "" {
			t.Error(in, c, bad)
		}
	}
	for in, want := range map[string]string{"123456789": "không giống", "AB1": "không giống", "GR~LTST01": "Unikey", "": "Bấm vào", strings.Repeat("A", 60): "không giống"} {
		var l scanLine
		typed(&l, in, now)
		if c, bad := l.take(); c != "" || !strings.Contains(bad, want) {
			t.Error(in, c, bad)
		}
	}
	// gõ dở rồi bỏ đi: lần quét sau không dính vào
	var l scanLine
	typed(&l, "GRL", now)
	typed(&l, "GRLTST02", now.Add(time.Minute))
	if l.Text != "GRLTST02" {
		t.Error(l.Text)
	}
	if used, _ := l.key(keyEscape, now.Add(time.Minute)); !used || l.Text != "" {
		t.Error("Esc xoá ô")
	}
	if used, _ := l.key(keyEscape, now); used {
		t.Error("ô trống thì Esc để ẩn cửa sổ")
	}
	if used, sub := l.key(keyReturn, now); used || sub {
		t.Error("ô trống thì Enter bấm nút đang chọn")
	}
}

func TestWant(t *testing.T) {
	m := &fakeMachine{}
	var ev []string
	s := newStation(m, settings{Printer: "XP", Paired: true}, func(_ kind, title, note string) { ev = append(ev, title+"|"+note) })
	now := time.Now()
	s.want("GRLTST01", now)
	if len(m.notices) != 0 || !strings.Contains(ev[0], "Bot trên máy kho đang tắt") {
		t.Errorf("%v %v", ev, m.notices)
	}
	s.box.take(0, 0) // bot vừa hỏi tin
	now = time.Now().Add(5 * time.Second)
	s.want("GRLTST02", now)
	s.want("GRLTST02", now.Add(time.Second)) // quét trùng
	if len(m.notices) != 1 || m.notices[0].Kind != inproto.NoticeWant || m.notices[0].Code != "GRLTST02" {
		t.Errorf("%+v", m.notices)
	}
	if r := s.handle(inproto.Request{Op: inproto.OpSay, Label: "GRLTST02", Text: "không có đơn"}); !r.OK || !strings.Contains(ev[len(ev)-1], "GRLTST02|Không có đơn") {
		t.Error(ev)
	}
}

func TestListDone(t *testing.T) {
	now := time.Now()
	var b batch
	for i := 0; i < 120; i++ {
		b.add(1, true, now.Add(time.Duration(i)*time.Second))
	}
	end := now.Add(119 * time.Second)
	if b.finish(false, end.Add(5*time.Second)) != "" || b.finish(true, end.Add(time.Hour)) != "" {
		t.Error("còn lệnh hoặc vừa in thì chưa xong")
	}
	if s := b.finish(false, end.Add(time.Minute)); !strings.Contains(s, "120 tem") {
		t.Error(s)
	}
	if b.finish(false, end.Add(time.Hour)) != "" {
		t.Error("báo 1 lần")
	}
	if b.add(1, true, now); b.finish(false, now.Add(time.Hour)) != "" || b.jobs != 0 {
		t.Error("vài tem lẻ thì khỏi báo")
	}
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true, Roll: roll{Size: 500, Used: 420}}, func(kind, string, string) {})
	parts, _ := inproto.RawSplit([]byte("SIZE 80 mm,80 mm\r\n" + strings.Repeat("CLS\r\nPRINT 1,1\r\n", 120)))
	if r := s.handle(inproto.Request{Op: inproto.OpRaw, Job: "j", Last: true, Gz: parts[0]}); !r.OK {
		t.Fatal(r.Msg)
	}
	s.listDone(false, time.Now().Add(time.Minute))
	if len(m.notices) != 2 || !strings.Contains(m.notices[0].Text, "sắp in 120 tem mà cuộn giấy còn khoảng 80") || m.notices[1].Kind != inproto.NoticeDone {
		t.Errorf("%+v", m.notices)
	}
	// hết giấy giữa chừng rồi thay: phần còn lại trừ vào cuộn mới
	var w paperWatch
	at := time.Now()
	for _, p := range []paperState{{Known: true}, {Known: true, Out: true}, {Known: true, Out: true}, {Known: true}} {
		s.paper(&w, p, at)
		at = at.Add(4 * time.Second)
	}
	if left := s.get().Roll.left(); left != 460 {
		t.Error("cuộn mới còn:", left)
	}
}

func TestEscStatus(t *testing.T) {
	if !escStatus(0x12) || !escStatus(0x1a) || escStatus(0) || escStatus(4) || escStatus(0x20) {
		t.Error("escStatus")
	}
}
