package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func rollRig(r roll) (*station, *fakeMachine) {
	m := &fakeMachine{}
	return newStation(m, settings{Printer: "XP", Paired: true, Opened: true, Roll: r}, func(kind, string, string) {}), m
}

func TestRollLearn(t *testing.T) {
	now := time.Now()
	est := roll{Size: 3614, Auto: true, Est: true}
	first := est
	first.Used = 300 // khai lúc cuộn đang dùng dở: chưa học
	r, n := first.swap(now)
	if n != 0 || r.Size != 3614 || !r.Full || !r.Est {
		t.Errorf("%+v %d", r, n)
	}
	r.Used = 611 // cuộn này đếm trọn
	if r, n = r.swap(now); n != 611 || r.Size != 611 || r.Est || r.Used != 0 {
		t.Errorf("%+v %d", r, n)
	}
	for used, want := range map[int]int{20: 611, 590: 590, 1220: 611, 300: 611} { // bấm nhầm, đúng, quên bấm 1 lần, thay sớm
		x := r
		x.Used = used
		if x, _ = x.swap(now); x.Size != want {
			t.Error(used, "→", x.Size)
		}
	}
	x := r
	x.Used, x.Ran = 300, true // máy in báo hết giấy thật: tin
	if x, _ = x.swap(now); x.Size != 300 {
		t.Error(x.Size)
	}
	x = r
	x.Used, x.Guess = 600, 200
	if _, n = x.swap(now); n != 0 {
		t.Error("quá nhiều lệnh không rõ mấy tem")
	}
	x = roll{Size: 500, Used: 480, Full: true}
	if x, n = x.swap(now); n != 0 || x.Size != 500 {
		t.Error("khai số tem trên hộp thì giữ nguyên")
	}
}

func TestPaperAsk(t *testing.T) {
	s, m := rollRig(roll{Size: 600, Used: 590, Auto: true, Full: true})
	ask := func(act string) inproto.Reply {
		return s.handle(inproto.Request{Op: inproto.OpRoll, Roll: act})
	}
	asked := func() (n int) {
		for _, x := range m.notices {
			if x.Kind == inproto.NoticeRoll {
				n++
			}
		}
		return n
	}
	if s.trouble("XP"); asked() != 0 || s.get().Roll.Ask {
		t.Fatal("đang tốt thì không hỏi")
	}
	if ask(inproto.RollYes).OK {
		t.Error("chưa hỏi mà đã trả lời")
	}
	m.trouble = msgNoPaper
	s.trouble("XP")
	m.trouble = "nắp máy in đang mở"
	s.trouble("XP")
	if asked() != 0 {
		t.Fatal("chưa in lại được thì chưa hỏi")
	}
	m.trouble = ""
	s.trouble("XP")
	s.trouble("XP")
	if asked() != 1 || !s.get().Roll.Ask {
		t.Fatal("hỏi đúng 1 lần", asked())
	}
	v := view{St: s.get()}
	if hit(v.compose(), pad+viewW-2*pad-40, midY+30) != actRollNew || !strings.Contains(texts(v.compose()), "Lắp cuộn mới?") {
		t.Error("thiếu nút trên cửa sổ")
	}
	if r := ask(inproto.RollYes); !r.OK || r.Roll.Left != 590 || r.Roll.Size != 590 || s.get().Roll.Ask {
		t.Errorf("%+v", r.Roll)
	}
	if ask(inproto.RollYes).OK || ask(inproto.RollKeep).OK {
		t.Error("trả lời rồi thì nút cũ không được đếm lại")
	}
	// bấm «Đã thay» khi nắp còn mở: không hỏi nữa
	m.trouble = msgNoPaper
	s.trouble("XP")
	s.swapRoll()
	s.trouble("XP")
	m.trouble = ""
	if s.trouble("XP"); s.get().Roll.Ask {
		t.Error("đã bấm rồi còn hỏi")
	}
	// lệnh trong hàng đợi báo hết giấy rồi bị xoá: chưa hỏi; in được tem kế mới hỏi; vẫn cuộn cũ thì đếm tiếp
	s.paperJobs([]spoolJob{{ID: 1, Status: jobPaperOut}})
	s.paperJobs(nil)
	if s.trouble("XP"); s.get().Roll.Ask {
		t.Error("lệnh bị xoá không có nghĩa là đã có giấy")
	}
	s.handleLocalTest()
	left := s.get().Roll.left()
	if !s.get().Roll.Ask || !ask(inproto.RollKeep).OK || s.get().Roll.left() != left || s.get().Roll.Ask {
		t.Errorf("%+v", s.get().Roll)
	}
	s2, m2 := rollRig(roll{})
	m2.trouble = msgNoPaper
	s2.trouble("XP")
	m2.trouble = ""
	if s2.trouble("XP"); len(m2.notices) != 0 {
		t.Error("chưa khai cuộn thì không hỏi")
	}
}

func TestRollByLength(t *testing.T) {
	s, _ := rollRig(roll{})
	r := s.handle(inproto.Request{Op: inproto.OpRoll, Roll: inproto.RollNew, Size: 3614, Est: true})
	if !r.OK || !r.Roll.Auto || !r.Roll.Est || r.Roll.Left != 3614 {
		t.Errorf("%+v", r.Roll)
	}
	if r = s.handle(inproto.Request{Op: inproto.OpRoll, Roll: inproto.RollLeft, Size: 1000}); !r.Roll.Auto || r.Roll.Left != 1000 {
		t.Errorf("%+v", r.Roll)
	}
}
