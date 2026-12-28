package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func holdRig(st settings) (*fakeMachine, *station) {
	st.Printer, st.Paired = "XP", true
	m := &fakeMachine{}
	return m, newStation(m, st, func(kind, string, string) {})
}

func bnames(b *inproto.Board) string {
	if b == nil {
		return "-"
	}
	s := "|"
	if b.Now != nil {
		s = b.Now.Name + "|"
	}
	for _, j := range b.Wait {
		s += j.Name + ","
	}
	return s
}

var (
	webJob = spoolJob{ID: 7, Doc: "Đơn khách", Pages: 30, Printed: 4, Copies: 1, Status: jobPrinting}
	khoJob = spoolJob{ID: 8, Doc: rawTitle + " 120 tem", Pages: 1, Copies: 1}
	temJob = spoolJob{ID: 9, Doc: "Tem GRLTST01", Pages: 1, Copies: 1}
)

func isTem(j spoolJob) bool { return j.ID == temJob.ID || j.ID == khoJob.ID }

// Bấm Tạm dừng ở trạm khi chỉ có lệnh in thẳng: dừng, lệnh mới tới cũng dừng, tem bot bị từ chối; Tiếp tục thì chạy hết.
func TestHoldSpool(t *testing.T) {
	m, s := holdRig(settings{})
	var h spoolHold
	now := time.Now()
	step := func(at time.Time, l ...spoolJob) string {
		m.ctl = nil
		h.step(s, "XP", l, isTem, at)
		return strings.Join(m.ctl, " ")
	}
	paused := func(j spoolJob) spoolJob { j.Status |= jobPaused; return j }
	if g := step(now, webJob); g != "" {
		t.Error(g)
	}
	b, linked, _ := s.desk.shown(now)
	if bnames(b) != directName+"|" || linked || b.Now.Done != 4 || b.Now.Total != 30 || b.Now.ID != "win:7" {
		t.Fatalf("%+v", b)
	}
	s.press(inproto.Cmd{Do: inproto.DoPause, ID: ""})
	if !m.saved.Held {
		t.Error("phải ghi lại để mở lại trạm vẫn dừng")
	}
	if g := step(now, webJob, khoJob, temJob); g != "7:1 8:1" {
		t.Error("dừng lệnh in thẳng và máy kho, để tem lẻ của bot ra nốt:", g)
	}
	if g := step(now, paused(webJob), paused(khoJob)); g != "" {
		t.Error("dừng rồi thì thôi:", g)
	}
	print := inproto.Request{Op: inproto.OpPrint, Label: "GRLTST01", PNG: []byte("x")}
	if r := s.handle(print); r.Msg == msgHeld || !r.Held {
		t.Error("vừa bấm thì tem đang tới vẫn cho ra", r)
	}
	s.desk.heldAt = now.Add(-time.Minute)
	if r := s.handle(print); r.OK || r.Msg != msgHeld {
		t.Error("đang dừng thì không nhận tem mới", r)
	}
	b, _, _ = s.desk.shown(now)
	if !b.Paused || b.By != holdHere || bnames(b) != directName+"|"+rawName+"," || b.Wait[0].Total != 120 {
		t.Errorf("%s %+v", bnames(b), b)
	}
	s.press(inproto.Cmd{Do: inproto.DoResume, ID: ""})
	if g := step(now, paused(webJob), paused(khoJob)); g != "7:2 8:2" || m.saved.Held {
		t.Error(g)
	}
	if g := step(now, webJob); g != "" {
		t.Error(g)
	}
	m.ctl = nil
	if s.press(inproto.Cmd{Do: inproto.DoDrop, ID: "win:7"}); strings.Join(m.ctl, " ") != "7:5" {
		t.Error(m.ctl)
	}
	if s.press(inproto.Cmd{Do: inproto.DoDrop, ID: "win:x"}); len(m.ctl) != 1 {
		t.Error("số lạ", m.ctl)
	}
}

// Trạm tắt mở giữa lúc dừng: nhận lại lệnh đã dừng. Không giữ trạng thái dừng thì không đụng lệnh người khác tự dừng.
func TestHoldRestart(t *testing.T) {
	p := webJob
	p.Status = jobPaused
	m, s := holdRig(settings{Held: true})
	var h spoolHold
	h.step(s, "XP", []spoolJob{p}, isTem, time.Now())
	if !s.desk.holding() || len(m.ctl) != 0 {
		t.Fatal(m.ctl)
	}
	s.hold(false, "")
	if h.step(s, "XP", []spoolJob{p}, isTem, time.Now()); strings.Join(m.ctl, "") != "7:2" {
		t.Error(m.ctl)
	}
	m, s = holdRig(settings{})
	h = spoolHold{}
	if h.step(s, "XP", []spoolJob{p}, isTem, time.Now()); len(m.ctl) != 0 {
		t.Error("lệnh người dùng tự dừng trong Windows:", m.ctl)
	}
	// hết việc thì tự thôi dừng
	_, s = holdRig(settings{Held: true})
	if s.setSpool(nil, time.Now()); s.desk.holding() {
		t.Error("không còn gì mà vẫn dừng")
	}
	// Windows không cho: báo 1 lần, không thử dồn dập
	m, s = holdRig(settings{})
	m.ctlErr = errors.New("x")
	s.hold(true, holdHere)
	h = spoolHold{}
	h.step(s, "XP", []spoolJob{webJob}, isTem, time.Now())
	if h.step(s, "XP", []spoolJob{webJob}, isTem, time.Now()); len(m.ctl) != 1 {
		t.Error(m.ctl)
	}
}

// Bấm trong Telegram: lệnh in thẳng dừng / chạy theo; bảng chụp trước lúc bấm In tiếp không được dừng lại lần nữa.
func TestHoldFromBot(t *testing.T) {
	_, s := holdRig(settings{})
	board := func(goAt int64, by string) {
		if r := s.handle(inproto.Request{Op: inproto.OpBoard, Go: goAt, Board: &inproto.Board{Now: &inproto.BoardJob{ID: "a", Name: "Nhật"}, Paused: by != "", By: by}}); !r.OK {
			t.Fatal(r)
		}
	}
	board(1, "")
	board(1, "Nam")
	if !s.desk.holding() || s.desk.heldBy != "Nam" {
		t.Fatal("Telegram dừng thì trạm dừng theo")
	}
	s.handle(inproto.Request{Op: inproto.OpHello, Go: 50})
	if s.desk.holding() {
		t.Error("Telegram in tiếp")
	}
	if board(1, "Nam"); s.desk.holding() {
		t.Error("bảng cũ tới muộn")
	}
	if board(50, "Hùng"); !s.desk.holding() {
		t.Error("dừng lần 2")
	}
	// trạm tự dừng, bot vừa mở lại: số cũ lần đầu nghe không phải là lần bấm mới
	_, s = holdRig(settings{Held: true})
	if s.handle(inproto.Request{Op: inproto.OpHello, Go: 40}); !s.desk.holding() {
		t.Error("lần đầu nghe")
	}
}

func TestMerge(t *testing.T) {
	j := func(n string) inproto.BoardJob { return inproto.BoardJob{ID: n, Name: n, Total: 2} }
	now, busy := j("A"), inproto.BoardJob{ID: "raw:1", Name: "kho", Busy: true}
	bot := &inproto.Board{Now: &now, Wait: []inproto.BoardJob{j("B"), busy}, Eta: 9}
	idle := webJob
	idle.Status = 0
	for _, c := range []struct {
		name  string
		b     *inproto.Board
		spool []spoolJob
		held  bool
		want  string
		eta   int
	}{
		{"không có gì", nil, nil, false, "-", 0},
		{"chỉ bot", bot, nil, false, "A|B,kho,", 9},
		{"in thẳng chờ sau tem bot", bot, []spoolJob{idle}, false, "A|" + directName + ",B,kho,", 9},
		{"in thẳng đang ra giấy", bot, []spoolJob{webJob}, false, directName + "|A,B,kho,", 0},
		{"máy kho không kể 2 lần", bot, []spoolJob{khoJob}, false, "A|" + rawName + ",B,", 9},
		{"dừng", bot, []spoolJob{idle}, true, directName + "|A,B,kho,", 0},
		{"bot rảnh", &inproto.Board{}, []spoolJob{idle}, false, directName + "|", 0},
	} {
		g := merge(c.b, c.spool, c.held, holdHere)
		if bnames(g) != c.want || g != nil && (g.Eta != c.eta || g.Paused != c.held) {
			t.Errorf("%s: %s %+v", c.name, bnames(g), g)
		}
	}
	if bnames(bot) != "A|B,kho," {
		t.Error("không được sửa bảng của bot")
	}
}
