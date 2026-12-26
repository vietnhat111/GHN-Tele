package main

// Danh sách dài in từ máy kho: báo trước khi giấy không đủ, báo khi in xong. Lõi thuần: batch.

import (
	"fmt"
	"time"

	"ghn-tele/inproto"
)

const (
	listMin   = 10               // ít tem hơn thì khỏi báo xong
	listQuiet = 20 * time.Second // hàng đợi trống chừng này mà không có lệnh mới → coi là hết danh sách
)

// batch: các lệnh từ máy kho nối tiếp nhau.
type batch struct {
	jobs, tem int
	guess     bool // có lệnh không rõ mấy tem
	from, to  time.Time
}

func (b *batch) add(n int, sure bool, now time.Time) {
	if b.jobs == 0 {
		b.from = now
	}
	b.jobs, b.tem, b.guess, b.to = b.jobs+1, b.tem+n, b.guess || !sure, now
}

// finish: danh sách đã xong → câu báo ("" = ngắn quá, khỏi báo) và bắt đầu lại từ đầu.
func (b *batch) finish(busy bool, now time.Time) (text string) {
	if b.jobs == 0 || busy || now.Sub(b.to) < listQuiet {
		return ""
	}
	if b.tem >= listMin {
		what := fmt.Sprintf("%d tem", b.tem)
		if b.guess {
			what = fmt.Sprintf("%d lệnh in", b.jobs)
		}
		text = "đã in xong " + what + " từ máy kho"
		if from, to := b.from.Format("15:04"), now.Format("15:04"); from != to {
			text += " (" + from + "–" + to + ")"
		}
	}
	*b = batch{}
	return text
}

// listDone: luồng theo dõi hàng đợi gọi đều. busy = hàng đợi Windows còn lệnh.
func (s *station) listDone(busy bool, now time.Time) {
	if !s.printMu.TryLock() {
		return // đang nhận lệnh in
	}
	text := s.batch.finish(busy, now)
	s.printMu.Unlock()
	if text == "" {
		return
	}
	s.log(kGood, "In xong danh sách", upperFirst(text))
	if err := s.box.put(inproto.Notice{Kind: inproto.NoticeDone, Text: text}, now); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
}

// warnShort: sắp in n tem mà cuộn còn ít hơn → báo trước khi in, để kịp lấy cuộn mới.
func (s *station) warnShort(n int, sure bool) {
	left := s.get().Roll.left()
	if !sure || s.get().Roll.Size == 0 || left <= 0 || n <= left {
		return
	}
	if err := s.edit(func(c *settings) { c.Roll.Low, c.Roll.Out = true, true }); err != nil { // khỏi báo sắp hết lần nữa
		s.log(kBad, "Không lưu được số đếm", err.Error())
	}
	s.tellRoll(rollLowTitle, fmt.Sprintf("sắp in %d tem mà cuộn giấy còn khoảng %d. Chuẩn bị cuộn mới, thay xong máy in tiếp phần còn lại", n, left))
}
