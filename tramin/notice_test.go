package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestInbox(t *testing.T) {
	var saved []inproto.Notice
	b := newInbox(nil, func(l []inproto.Notice) error { saved = l; return nil })
	got := make(chan []inproto.Notice, 1)
	go func() { got <- b.take(0, 5*time.Second) }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	_ = b.add("một", time.Now())
	l := <-got
	if len(l) != 1 || l[0].Text != "một" || time.Since(start) > time.Second {
		t.Fatal("có tin phải trả ngay", l)
	}
	if !b.flush(time.Second) {
		t.Error("bot đã lấy thì flush xong")
	}
	_ = b.add("hai", time.Now().Add(-time.Hour)) // đồng hồ bị lùi
	if b.flush(60 * time.Millisecond) {
		t.Error("chưa ai lấy")
	}
	if l = b.take(l[0].ID, 0); len(l) != 1 || l[0].Text != "hai" {
		t.Error("tin đã nhận thì bỏ, tin mới giữ:", l)
	}
	// tắt máy giữa chừng: tin chưa xác nhận còn trong tệp
	again := newInbox(saved, func([]inproto.Notice) error { return nil })
	if l2 := again.take(0, 0); len(l2) != 1 || l2[0].ID != l[0].ID {
		t.Error(l2)
	}
	if l = b.take(l[0].ID, 10*time.Millisecond); len(l) != 0 || len(saved) != 0 {
		t.Error("hết tin", l, saved)
	}
	for i := 0; i < noticeMax+9; i++ {
		_ = b.add("x", time.Now())
	}
	if len(saved) != noticeMax {
		t.Error(len(saved))
	}
}

func TestPinGate(t *testing.T) {
	now := noon
	var g pinGate
	for i := 1; i < pinTries; i++ {
		if ok, msg, alarm := g.check("4821", "0000", now); ok || alarm || !strings.Contains(msg, "còn") {
			t.Fatal(i, msg)
		}
	}
	if ok, _, alarm := g.check("4821", "1111", now); ok || !alarm {
		t.Error("lần thứ 5 phải báo")
	}
	if ok, msg, _ := g.check("4821", "4821", now.Add(30*time.Second)); ok || !strings.Contains(msg, "đợi") {
		t.Error("đang nghỉ thì đúng cũng chưa cho", msg)
	}
	if ok, _, _ := g.check("4821", "4821", now.Add(61*time.Second)); !ok || g.Fails != 0 {
		t.Error("hết nghỉ thì vào được")
	}
}

func TestPinPad(t *testing.T) {
	p := &pinPad{Title: "thoát trạm in"}
	if s, _ := p.feed(actEnter); s {
		t.Error("chưa nhập gì")
	}
	for _, d := range []int{4, 8, 2, 1, 9} {
		p.feed(actDigit + action(d))
	}
	p.feed(actErase)
	if s, c := p.feed(actEnter); !s || c || p.Entry != "4821" {
		t.Error(p.Entry)
	}
	if _, c := p.feed(actCancel); !c {
		t.Error("huỷ")
	}
	l := view{Pad: p}.compose()
	n := 0
	for _, s := range l {
		if s.R.X < 0 || s.R.X+s.R.W > viewW || s.R.Y+s.R.H > viewH {
			t.Error("ra ngoài", s)
		}
		if s.Type == shButton {
			n++
			if hit(l, s.R.X+s.R.W/2, s.R.Y+s.R.H/2) != s.Act {
				t.Error("nút đè nhau", s.Text)
			}
		}
	}
	if n != 13 || strings.Contains(texts(l), "4821") {
		t.Error("đủ phím và không hiện số PIN", n)
	}
}

func TestLockAndReportOverHTTP(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Code: "ABCD-EFGH-JKLM", Paired: true}, func(kind, string, string) {})
	srv := httptest.NewServer(&s.srv)
	defer srv.Close()
	addr, k := strings.TrimPrefix(srv.URL, "http://"), inproto.NewKey("ABCD-EFGH-JKLM")
	call := func(q inproto.Request) inproto.Reply {
		t.Helper()
		r, err := inproto.Call(addr, k, q, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := call(inproto.Request{Op: inproto.OpLock, PIN: "12a4"}); r.OK || r.Locked || m.saved.PIN != "" {
		t.Errorf("%+v", r)
	}
	if r := call(inproto.Request{Op: inproto.OpLock, PIN: "4821"}); !r.OK || !r.Locked || m.saved.PIN != "4821" {
		t.Errorf("%+v", r)
	}
	s.report("đổi máy in")
	r := call(inproto.Request{Op: inproto.OpWait})
	if len(r.Notices) != 1 || !strings.Contains(r.Notices[0].Text, "đổi máy in (tài khoản Windows: kho)") {
		t.Errorf("%+v", r)
	}
	if r = call(inproto.Request{Op: inproto.OpLock}); !r.OK || r.Locked {
		t.Errorf("bỏ PIN: %+v", r)
	}
}

func TestCanReset(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		st   settings
		at   time.Time
		want bool
	}{
		{settings{Paired: true}, now, false},
		{settings{Paired: true, PIN: "4821"}, now, true},
		{settings{}, now, true},
		{settings{Paired: true}, now.Add(botLost + time.Minute), true}, // bot đã bỏ máy này
	} {
		s := newStation(&fakeMachine{}, c.st, func(kind, string, string) {})
		if got := s.canReset(c.at); got != c.want {
			t.Errorf("%+v: %v", c.st, got)
		}
	}
	s := newStation(&fakeMachine{}, settings{Paired: true}, func(kind, string, string) {})
	s.box.take(0, 0)
	if s.canReset(time.Now().Add(botLost / 2)) {
		t.Error("bot vừa hỏi tin thì vẫn ẩn")
	}
}
