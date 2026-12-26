package main

// Tự nhận ra lúc thay cuộn giấy, nhờ driver báo «hết giấy» / «mở nắp» cho Windows. Hết giấy rồi có lại lúc cuộn sắp
// hết theo số đếm → chắc là cuộn mới, đếm lại luôn. Không chắc (kẹt giấy, mở nắp lau đầu in) → hỏi chủ app.

import (
	"fmt"
	"time"
)

const (
	paperMin   = 5 * time.Second // hết giấy ngắn hơn thế này là cảm biến chớp nháy, không ai thay kịp
	rollNewLog = "Nhận ra cuộn giấy mới"
	rollAskLog = "Có thay cuộn giấy không?"
)

// paperState: tình trạng giấy driver đang báo.
type paperState struct {
	Known bool // hỏi được máy in, máy in đang bật
	Out   bool
	Door  bool
}

func paperOf(status, attrs uint32) paperState {
	return paperState{Known: attrs&attrWorkOffline == 0 && status&(prnOffline|prnNotAvail) == 0,
		Out: status&prnPaperOut != 0, Door: status&prnDoorOpen != 0}
}

type paperWatch struct {
	out, door bool
	since     time.Time // hết giấy từ lúc nào
	fine      bool      // từng thấy bình thường: cờ «hết giấy» bật suốt đời thì không tin
}

type paperEvent int

const (
	paperNone   paperEvent = iota
	paperLoaded            // hết giấy rồi có lại
	paperOpened            // nắp mở rồi đóng, không báo hết giấy
)

// update: thuần. Máy in tắt hoặc không hỏi được thì giữ nguyên — thay giấy hay tắt máy rồi bật lại.
func (w *paperWatch) update(p paperState, now time.Time) paperEvent {
	if !p.Known {
		return paperNone
	}
	if p.Out && !w.out {
		w.out, w.since = true, now
	}
	w.door = w.door || p.Door
	if p.Out || p.Door {
		return paperNone
	}
	out, door, long := w.out, w.door, now.Sub(w.since) >= paperMin
	w.out, w.door = false, false
	switch {
	case out && long:
		return paperLoaded
	case door:
		return paperOpened
	}
	return paperNone
}

// nearEnd: theo số đếm thì cuộn sắp hết — thay lúc này là hợp lý.
func (r roll) nearEnd() bool { return r.left() <= max(2*rollLow, r.Size/5) }

// reload: thuần — xử lý 1 dấu hiệu thay giấy. auto = đã tự đếm lại.
func (r roll) reload(e paperEvent, now time.Time) (next roll, tell string, auto bool) {
	if r.Size <= 0 || r.Used == 0 || e == paperNone { // chưa ra tem nào từ lần thay trước: vẫn là lần thay đó
		return r, "", false
	}
	left := r.left()
	if e == paperLoaded && r.nearEnd() {
		next = newRoll(r.Size, now)
		tell = fmt.Sprintf("tự nhận ra vừa thay cuộn giấy, đếm lại từ %d tem", r.Size)
		if left < 0 { // lệnh dài in dở qua cuộn mới: phần thiếu nằm ở cuộn mới
			next.Used = min(-left, r.Size)
			tell = fmt.Sprintf("tự nhận ra vừa thay cuộn giấy, còn khoảng %d tem sau khi trừ lệnh đang in dở", next.left())
		} else if left > 0 {
			tell += fmt.Sprintf(" (cuộn cũ ra khoảng %d tem)", r.Used)
		}
		return next, tell + ". Không phải thì chỉnh lại: /in cuon con SỐ-TEM", true
	}
	if r.Asked || e == paperOpened && !r.nearEnd() { // mở nắp giữa cuộn: thường là lau đầu in, gỡ kẹt
		return r, "", false
	}
	r.Asked = true
	what := "vừa mở nắp máy in"
	if e == paperLoaded {
		what = "máy in báo hết giấy rồi chạy lại"
	}
	return r, fmt.Sprintf("%s, trong khi theo số đếm cuộn còn khoảng %d tem. Nếu đã thay cuộn thì nhắn /in cuon moi", what, max(left, 0)), false
}

// paper: 1 lần xem tình trạng giấy.
func (s *station) paper(w *paperWatch, p paperState, now time.Time) {
	if p.Known && !p.Out && !p.Door {
		w.fine = true
	}
	if w.fine && p.Known && (p.Out || p.Door) && !s.get().Sensed {
		if err := s.edit(func(c *settings) { c.Sensed = true }); err != nil {
			s.log(kBad, "Không lưu được cài đặt", err.Error())
		}
	}
	e := w.update(p, now)
	if e == paperNone {
		return
	}
	tell, auto := "", false
	if err := s.edit(func(c *settings) { c.Roll, tell, auto = c.Roll.reload(e, now) }); err != nil {
		s.log(kBad, "Không lưu được số đếm", err.Error())
	}
	if tell == "" {
		return
	}
	title := rollAskLog
	if auto {
		title = rollNewLog
	}
	s.tellRoll(title, tell)
}
