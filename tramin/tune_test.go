package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

// Trạm chỉnh tem: chưa nghe bot thì không cho chỉnh; bấm thì đổi ngay, giao cho bot đúng 1 lần; bot báo lại thì khớp.
func TestTuneFlow(t *testing.T) {
	m := &fakeMachine{}
	var logs []string
	s := newStation(m, settings{Printer: "XP", Paired: true, Opened: true}, func(k kind, title, note string) { logs = append(logs, title+": "+note) })
	fresh := 0
	s.fresh = func() { fresh++ }

	if _, known, _ := s.tuneNow(); known {
		t.Fatal("chưa nghe bot mà đã biết")
	}
	s.tunePress(inproto.TuneDark)
	if tn, _, unsent := s.tuneNow(); tn.Ink != 0 || unsent || s.waiting() {
		t.Fatal("chưa nghe bot thì không được chỉnh")
	}
	s.tuneHear(inproto.Tune{Ink: 1}, false) // bot cũ: không tin
	if _, known, _ := s.tuneNow(); known {
		t.Fatal("bot cũ không có Knob")
	}
	s.tuneHear(inproto.Tune{Ink: 1}, true)
	before, known, _ := s.tuneNow()
	if !known || before.Ink != 1 || before.Zoom != 100 || fresh != 1 {
		t.Fatalf("%+v %v %d", before, known, fresh)
	}
	if _, ok := s.tunePop(); ok {
		t.Fatal("chưa chỉnh gì mà đã giao việc")
	}

	s.tunePress(inproto.TuneDark)
	s.tunePress(inproto.TuneLeft)
	s.tuneHear(inproto.Tune{Ink: 1}, true) // câu hỏi cũ của bot tới sau: không được đè thay đổi vừa bấm
	tn, _, unsent := s.tuneNow()
	if tn.Ink != 2 || tn.DX != -10 || !unsent || !s.waiting() {
		t.Fatalf("%+v %v", tn, unsent)
	}
	c, ok := s.tunePop()
	got, ok2 := inproto.UnpackTune(c.ID)
	if !ok || !ok2 || c.Do != inproto.DoTune || got != tn {
		t.Fatalf("%+v %+v", c, got)
	}
	if _, again := s.tunePop(); again || s.waiting() {
		t.Fatal("chỉ giao 1 lần")
	}
	s.tuneDone(before)
	if len(logs) != 1 || !strings.Contains(logs[0], "Đã chỉnh tem") || !strings.Contains(logs[0], "đậm 2 nấc") {
		t.Error(logs)
	}
	s.tuneDone(tn)
	if len(logs) != 1 {
		t.Error("không đổi thì không ghi:", logs)
	}

	for i := 0; i < 20; i++ { // tới mức cuối thì thôi
		s.tunePress(inproto.TuneDark)
	}
	if tn, _, _ := s.tuneNow(); tn.Ink != inproto.TuneInk {
		t.Error(tn)
	}
	s.tunePop()
	s.tunePress(inproto.TuneDark)
	if s.waiting() {
		t.Error("tới mức cuối rồi, không có gì để gửi")
	}
	s.tuneHear(inproto.Tune{Rot: 2}, true) // chủ app chỉnh ở bot
	if tn, _, _ := s.tuneNow(); tn.Rot != 2 || tn.Ink != 0 {
		t.Errorf("phải theo bot: %+v", tn)
	}
}

// Qua đường dây thật: OpWait mang cài đặt của bot tới, câu trả lời mang thay đổi ở trạm về; in thử ở trạm dùng cài đặt đó.
func TestTuneOverWait(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true, Opened: true}, func(kind, string, string) {})
	r := s.handle(inproto.Request{Op: inproto.OpHello})
	if _, known, _ := s.tuneNow(); known || !r.OK {
		t.Fatal("chỉ OpWait mới cho biết cài đặt")
	}
	s.tunePress(inproto.TuneTurn) // chưa biết: bỏ
	s.tuneHear(inproto.Tune{DY: 20, Zoom: 95}, true)
	s.tunePress(inproto.TuneTurn)
	r = s.handle(inproto.Request{Op: inproto.OpWait, Tune: inproto.Tune{DY: 20, Zoom: 95}, Knob: true})
	if len(r.Cmds) != 1 || r.Cmds[0].Do != inproto.DoTune || r.Cmds[0].ID != "0,20,0,95,1" {
		t.Fatalf("%+v", r.Cmds)
	}
	s.handleLocalTest()
	if m.tune != (inproto.Tune{DY: 20, Zoom: 95, Rot: 1}) {
		t.Errorf("in thử phải theo cài đặt đang dùng: %+v", m.tune)
	}
}
