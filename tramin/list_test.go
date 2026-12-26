package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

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
}

func TestEscStatus(t *testing.T) {
	if !escStatus(0x12) || !escStatus(0x1a) || escStatus(0) || escStatus(4) || escStatus(0x20) {
		t.Error("escStatus")
	}
}
