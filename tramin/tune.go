package main

// Chỉnh tem ngay ở trạm (1.26.0): lề, độ đậm, cỡ, hướng của tem in qua bot. Bot giữ bản chính: mỗi lần hỏi việc
// (OpWait) bot cho biết cài đặt đang lưu; người ở trạm bấm thì trạm đổi ngay trên cửa sổ rồi gửi cài đặt mới về bot
// (DoTune) ở câu trả lời kế. Chưa nghe bot lần nào thì chưa cho chỉnh. Lõi thuần: tunePad.compose, inproto.TuneApply.

import (
	"strings"

	"ghn-tele/inproto"
)

// tuneState: giữ bằng station.tuneMu.
type tuneState struct {
	t     inproto.Tune
	known bool // bot đã cho biết cài đặt, và bot hiểu DoTune
	dirty bool // vừa chỉnh ở đây, bot chưa lấy
}

// tuneNow: cài đặt đang dùng; known=false = chưa nghe bot lần nào.
func (s *station) tuneNow() (t inproto.Tune, known, unsent bool) {
	s.tuneMu.Lock()
	defer s.tuneMu.Unlock()
	return s.tn.t.Clamp(), s.tn.known, s.tn.dirty
}

// tuneHear: bot cho biết cài đặt đang lưu. Đang có thay đổi chưa gửi thì của trạm mới hơn, giữ nguyên.
func (s *station) tuneHear(t inproto.Tune, knob bool) {
	if !knob {
		return
	}
	t = t.Clamp()
	s.tuneMu.Lock()
	changed := !s.tn.known || !s.tn.dirty && s.tn.t != t
	if s.tn.known = true; !s.tn.dirty {
		s.tn.t = t
	}
	s.tuneMu.Unlock()
	if changed {
		s.fresh()
	}
}

// tunePop: bot tới lấy việc: giao cài đặt vừa chỉnh, mỗi thay đổi 1 lần.
func (s *station) tunePop() (inproto.Cmd, bool) {
	s.tuneMu.Lock()
	t, dirty := s.tn.t, s.tn.dirty
	s.tn.dirty = false
	s.tuneMu.Unlock()
	if !dirty {
		return inproto.Cmd{}, false
	}
	s.fresh() // «Đang gửi cho bot» → «Đã lưu»
	return inproto.Cmd{Do: inproto.DoTune, ID: inproto.PackTune(t)}, true
}

func (s *station) tuneWaiting() bool { s.tuneMu.Lock(); defer s.tuneMu.Unlock(); return s.tn.dirty }

// waiting: còn việc cho bot lấy ngay (nút vừa bấm, cài đặt vừa chỉnh).
func (s *station) waiting() bool { return s.desk.waiting() || s.tuneWaiting() }

// tunePress: bấm 1 nút chỉnh. Tới mức cuối hoặc chưa nghe bot thì không đổi gì.
func (s *station) tunePress(act string) {
	s.tuneMu.Lock()
	next, ok := inproto.TuneApply(s.tn.t, act)
	changed := ok && s.tn.known && next != s.tn.t.Clamp()
	if changed {
		s.tn.t, s.tn.dirty = next, true
	}
	s.tuneMu.Unlock()
	if changed {
		s.box.nudge() // bot đang đợi tin thì lấy luôn
		s.fresh()
	}
}

// tuneDone: đóng bảng chỉnh. Có đổi so với lúc mở thì ghi 1 dòng vào «Gần đây».
func (s *station) tuneDone(before inproto.Tune) {
	if t, _, _ := s.tuneNow(); t != before.Clamp() {
		var l []string
		for _, x := range inproto.TuneLines(t) {
			l = append(l, strings.ToLower(x[0])+" "+x[1])
		}
		s.log(kInfo, "Đã chỉnh tem", upperFirst(strings.Join(l, ", ")))
	}
}

// ---- bảng chỉnh trên cửa sổ

const (
	actTune      action = 600 // 600…: các nút chỉnh, theo thứ tự tuneActs
	actTuneTest  action = 650
	actTuneClose action = 651
)

// tuneActs: nút của từng dòng, trái rồi phải. Rỗng = dòng đó chỉ có 1 nút.
var tuneActs = [5][2]struct{ text, act string }{
	{{"Trái", inproto.TuneLeft}, {"Phải", inproto.TuneRight}},
	{{"Lên", inproto.TuneUp}, {"Xuống", inproto.TuneDown}},
	{{"Nhạt", inproto.TuneLight}, {"Đậm", inproto.TuneDark}},
	{{"Nhỏ lại", inproto.TuneSmall}, {"To ra", inproto.TuneBig}},
	{{}, {"Xoay 90°", inproto.TuneTurn}},
}

const tuneResetAct = actTune + 10

// tuneActOf: nút trên bảng → tên việc chỉnh. "" = không phải nút chỉnh.
func tuneActOf(a action) string {
	if a == tuneResetAct {
		return inproto.TuneReset
	}
	if i := int(a - actTune); a >= actTune && i < 10 {
		return tuneActs[i/2][i%2].act
	}
	return ""
}

// tunePad: bảng chỉnh tem đang hiện trên cửa sổ.
type tunePad struct {
	T      inproto.Tune
	Unsent bool // vừa chỉnh, bot chưa lấy
	Busy   bool // đang in thử
}

const (
	tuneTop, tuneRowH = 112, 58
	tuneBtnW          = 96
)

func (p tunePad) compose() []shape {
	in := viewW - 2*pad
	sub := "Đã lưu. Chỉ áp dụng cho tem in qua bot"
	if p.Unsent {
		sub = "Đang gửi cho bot…"
	}
	out := []shape{
		{Type: shCard, R: box4{pad, pad, in, viewH - 2*pad}},
		{Type: shText, R: box4{pad + 16, 36, in - 32, 32}, Text: "Chỉnh tem", Style: stCenterHead},
		{Type: shText, R: box4{pad + 16, 72, in - 32, 22}, Text: sub, Style: stCenter},
	}
	right := pad + in - 16 - tuneBtnW
	for i, l := range inproto.TuneLines(p.T) {
		y := tuneTop + i*tuneRowH
		if i > 0 {
			out = append(out, shape{Type: shLine, R: box4{pad + 16, y - 6, in - 32, 1}})
		}
		out = append(out, shape{Type: shText, R: box4{pad + 16, y + 2, 150, 18}, Text: l[0], Style: stMuted},
			shape{Type: shText, R: box4{pad + 16, y + 22, 150, 24}, Text: upperFirst(l[1]), Style: stTitle})
		for k, b := range tuneActs[i] {
			if b.act == "" {
				continue
			}
			out = append(out, shape{Type: shButton, R: box4{right - (1-k)*(tuneBtnW+8), y + 4, tuneBtnW, 40}, Text: b.text, Style: stPlain, Act: actTune + action(i*2+k)})
		}
	}
	y := tuneTop + len(tuneActs)*tuneRowH
	if cut := inproto.TuneCut(p.T); cut != "" {
		out = append(out, shape{Type: shText, R: box4{pad + 16, y, in - 32, 22}, Text: "Đang bị cắt " + cut + ", bấm Nhỏ lại", Style: stCenterBad})
	}
	half := (in - 32 - 12) / 2
	test := "In thử"
	if p.Busy {
		test = "Chờ chút…"
	}
	return append(out,
		shape{Type: shButton, R: box4{pad + 16, y + 30, half, btnH}, Text: test, Style: stPlain, Act: actTuneTest},
		shape{Type: shButton, R: box4{pad + 16 + half + 12, y + 30, half, btnH}, Text: "Về mặc định", Style: stPlain, Act: tuneResetAct},
		shape{Type: shButton, R: box4{(viewW - 160) / 2, y + 30 + btnH + 14, 160, btnH}, Text: "Xong", Style: stPrimary, Act: actTuneClose})
}
