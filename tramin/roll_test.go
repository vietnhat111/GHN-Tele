package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestRollUse(t *testing.T) {
	r := newRoll(100, time.Now())
	said := []string{}
	use := func(n int) {
		var tell string
		if r, tell = r.use(n, false); tell != "" {
			said = append(said, tell)
		}
	}
	use(69)
	if len(said) != 0 {
		t.Error("còn 31 tem chưa báo")
	}
	use(1)
	use(10)
	if len(said) != 1 || !strings.Contains(said[0], "30 tem") {
		t.Errorf("báo đúng 1 lần: %q", said)
	}
	use(25) // còn 20 mà in 25
	use(5)
	if len(said) != 2 || !strings.Contains(said[1], "thiếu khoảng 5 tem") {
		t.Errorf("%q", said)
	}
	if n, tell := (roll{}).use(50, true); n != (roll{}) || tell != "" {
		t.Error("chưa khai cuộn thì không theo dõi")
	}
	// 1 lệnh lớn vượt thẳng qua mức sắp hết: chỉ 1 tin
	r, said = newRoll(100, time.Now()), nil
	use(130)
	use(1)
	if len(said) != 1 {
		t.Errorf("%q", said)
	}
}

func TestSpoolWatch(t *testing.T) {
	var w spoolWatch
	at := time.Now()
	own := map[uint32]time.Time{}
	isOwn := func(id uint32, since time.Time) bool { v, ok := own[id]; return ok && v.After(since) }
	step := func(jobs ...spoolJob) (n int) {
		at = at.Add(time.Second)
		for _, j := range w.update(jobs, at, isOwn) {
			k, _ := j.labels()
			n += k
		}
		return
	}
	// lúc mở trạm đang có lệnh cũ của chính trạm in (vừa tự nâng cấp) và 1 lệnh in thẳng
	step(spoolJob{ID: 1, Doc: rawTitle, Pages: 0}, spoolJob{ID: 2, Doc: "Đơn", Pages: 3})
	if n := step(); n != 3 {
		t.Error("chỉ đếm lệnh in thẳng:", n)
	}
	// số trang lớn dần rồi biến mất
	step(spoolJob{ID: 3, Doc: "x", Pages: 1})
	step(spoolJob{ID: 3, Doc: "x", Pages: 120, Printed: 5})
	if n := step(); n != 120 {
		t.Error(n)
	}
	// lệnh trạm in tạo: đã đếm riêng; ID đánh dấu SAU khi vào hàng đợi vẫn nhận ra
	step(spoolJob{ID: 4, Doc: "Tem A", Pages: 1})
	own[4] = at
	if n := step(); n != 0 {
		t.Error("đếm trùng:", n)
	}
	// dịch vụ in khởi động lại, số lệnh dùng lại từ đầu: dấu cũ không được che lệnh mới
	at = at.Add(10 * time.Minute)
	step(spoolJob{ID: 4, Doc: "Đơn", Pages: 2})
	if n := step(); n != 2 {
		t.Error("lệnh mới trùng số cũ:", n)
	}
	// người dùng đặt tên «Tem …» vẫn phải đếm
	step(spoolJob{ID: 5, Doc: "Tem ship", Pages: 1, Copies: 4})
	if n := step(); n != 4 {
		t.Error("số bản:", n)
	}
	// huỷ giữa chừng: chỉ phần đã ra
	step(spoolJob{ID: 6, Pages: 50, Printed: 7})
	step(spoolJob{ID: 6, Pages: 50, Printed: 8, Status: jobDeleting})
	if n := step(); n != 8 {
		t.Error("huỷ:", n)
	}
	// Windows giữ lại lệnh đã in: đếm 1 lần
	n := step(spoolJob{ID: 7, Pages: 2, Printed: 2, Status: jobPrinted})
	n += step(spoolJob{ID: 7, Pages: 2, Printed: 2, Status: jobPrinted})
	if n += step(); n != 2 {
		t.Error("giữ lại:", n)
	}
	if w.busy() {
		t.Error("busy")
	}
	if k, guess := (spoolJob{}).labels(); k != 1 || !guess {
		t.Error("không rõ số trang")
	}
}

func TestStationRoll(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true}, func(kind, string, string) {})
	ask := func(act string, size int) inproto.Reply {
		return s.handle(inproto.Request{Op: inproto.OpRoll, Roll: act, Size: size})
	}
	if r := ask(inproto.RollAsk, 0); !r.OK || r.Roll.Size != 0 {
		t.Errorf("%+v", r)
	}
	if r := ask(inproto.RollNew, 0); r.OK || r.Msg == "" {
		t.Error("chưa biết cuộn mấy tem")
	}
	if r := ask(inproto.RollNew, 200); !r.OK || r.Roll.Left != 200 {
		t.Errorf("%+v", r.Roll)
	}
	// bot in 1, máy kho in 120 tem trong 1 lệnh, in thẳng 40, trang thử 1
	s.count("Tem A")
	parts, _ := inproto.RawSplit([]byte("SIZE 80 mm,80 mm\r\n" + strings.Repeat("CLS\r\nPRINT 1,1\r\n", 120)))
	if r := s.handle(inproto.Request{Op: inproto.OpRaw, Job: "j", Last: true, Gz: parts[0]}); !r.OK {
		t.Fatal(r.Msg)
	}
	s.direct([]spoolJob{{Pages: 40}, {Status: jobDeleting}})
	s.count(testTitle)
	r := ask(inproto.RollAsk, 0)
	if r.Roll.Left != 38 || r.Roll.Today != 161 || r.Roll.Direct != 40 || r.Roll.Guess != 0 || len(m.notices) != 0 {
		t.Errorf("%+v %v", r.Roll, m.notices)
	}
	s.direct([]spoolJob{{Pages: 0}, {Pages: 9}})
	if r = ask(inproto.RollAsk, 0); r.Roll.Left != 28 || r.Roll.Guess != 1 || len(m.notices) != 1 || !strings.Contains(m.notices[0].Text, "28 tem") {
		t.Errorf("%+v %v", r.Roll, m.notices)
	}
	if v := (view{St: s.get()}); v.rollText() != "Còn khoảng 28 tem" {
		t.Error(v.rollText())
	}
	s.swapRoll()
	if r = ask(inproto.RollAsk, 0); r.Roll.Left != 200 || r.Roll.Guess != 0 || len(m.notices) != 2 {
		t.Errorf("%+v", r.Roll)
	}
	if r = ask(inproto.RollLeft, 120); r.Roll.Left != 120 || r.Roll.Size != 200 {
		t.Errorf("%+v", r.Roll)
	}
	if r = ask(inproto.RollOff, 0); r.Roll.Size != 0 {
		t.Errorf("%+v", r.Roll)
	}
	for i := 0; i < spoolGiveUp; i++ {
		s.spoolLost()
	}
	if r = ask(inproto.RollAsk, 0); !r.Roll.Blind {
		t.Error("không đọc được hàng đợi thì phải nói")
	}
	n := len(m.notices)
	if s.swapRoll(); len(m.notices) != n {
		t.Error("không theo dõi thì nút không làm gì")
	}
	if r = ask(inproto.RollNew, -1); r.OK {
		t.Error("số âm")
	}
}

// Máy dùng chung: mỗi cuộn giấy chỉ 1 bong bóng; in hỏng, hỏi thay cuộn, in xong thì không.
func TestBubbles(t *testing.T) {
	m := &fakeMachine{}
	n := 0
	s := newStation(m, settings{Printer: "XP", Paired: true, Roll: newRoll(100, time.Now())}, func(_ kind, title, _ string) {
		if bubble(title) {
			n++
		}
	})
	for i := 0; i < 105; i++ {
		s.count("Tem A")
	}
	if n != 1 || len(m.notices) != 2 {
		t.Errorf("sắp hết rồi hết: %d bong bóng, %d tin cho chủ app", n, len(m.notices))
	}
	s.swapRoll()
	parts, _ := inproto.RawSplit([]byte("SIZE 80 mm,80 mm\r\n" + strings.Repeat("CLS\r\nPRINT 1,1\r\n", 120)))
	s.handle(inproto.Request{Op: inproto.OpRaw, Job: "j", Last: true, Gz: parts[0]})
	if n != 2 {
		t.Errorf("lệnh in nhiều hơn giấy: %d", n)
	}
	m.trouble = "máy in hết giấy"
	s.handleLocalTest()
	s.want("GRLTST01", time.Now())
	if n != 2 || bubble(rollAskLog) {
		t.Errorf("in hỏng không hiện bong bóng: %d", n)
	}
}
