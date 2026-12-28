package main

// Dừng cả máy (1.20.0): cả lệnh in thẳng từ phần mềm ở máy này lẫn danh sách từ máy kho đã nằm trong hàng đợi Windows.
// Trạm chỉ tạm dừng, chạy tiếp, xoá từng lệnh đúng như cửa sổ hàng đợi của Windows; không đọc nội dung, không giữ tên
// tài liệu (có thể có thông tin khách). Lõi thuần: planHold, merge.

import (
	"strconv"
	"strings"
	"time"

	"ghn-tele/inproto"
)

const (
	holdGrace  = 3 * time.Second // vừa bấm dừng: tem đang tới vẫn cho ra, bot kịp tự dừng
	msgHeld    = "đang tạm dừng ở máy in, bấm Tiếp tục mới in"
	holdHere   = "trạm in" // cùng chữ với bot khi người ở trạm bấm
	winPrefix  = "win:"
	directName = "In thẳng ở máy này"
	rawName    = "Máy kho"
	rawMark    = "raw:" // số lượt của lệnh máy kho ở bảng của bot
)

// Lệnh điều khiển 1 lệnh in của Windows (SetJob).
const (
	jobCtlPause  = 1
	jobCtlResume = 2
	jobCtlDelete = 5
)

// jobPrinting: đang ra giấy.
const jobPrinting = 0x10

// gone: đã in xong hoặc đang bị xoá, không điều khiển nữa.
func (j spoolJob) gone() bool {
	return j.Status&(jobPrinted|jobComplete|jobDeleting|jobDeleted) != 0
}

// ours: lệnh nhỏ bot đang đợi kết quả (tem, trang thử): để nó ra nốt. Danh sách máy kho thì phải dừng được.
func ours(j spoolJob, own bool) bool { return own && !strings.HasPrefix(j.Doc, rawTitle) }

// planHold: lệnh nào cần dừng, lệnh nào cần cho chạy lại. mine = các lệnh trạm đã dừng.
func planHold(jobs []spoolJob, held bool, mine map[uint32]bool) (pause, resume []uint32) {
	for _, j := range jobs {
		paused := j.Status&jobPaused != 0
		switch {
		case held && !paused && !j.gone():
			pause = append(pause, j.ID)
		case !held && mine[j.ID]:
			resume = append(resume, j.ID)
		}
	}
	return pause, resume
}

func (j spoolJob) board() inproto.BoardJob {
	b := inproto.BoardJob{ID: winPrefix + strconv.FormatUint(uint64(j.ID), 10), Name: directName}
	if rest, ok := strings.CutPrefix(j.Doc, rawTitle); ok {
		b.Name = rawName
		b.Total, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rest, " "), " tem"))
	} else if j.Pages > 0 {
		b.Total = j.Pages * min(max(j.Copies, 1), maxCopies)
	}
	if b.Total > 0 { // máy kho gửi dữ liệu thô: Windows không biết đã ra mấy tem, Printed = 0
		b.Done = min(j.Printed, b.Total)
	}
	return b
}

// merge: hàng đợi của bot và của Windows thành 1 bảng để hiện. Không sửa bảng của bot.
func merge(b *inproto.Board, spool []spoolJob, held bool, by string) *inproto.Board {
	if b == nil && len(spool) == 0 {
		return nil
	}
	var out inproto.Board
	var bot []inproto.BoardJob
	if b != nil {
		out = *b
		if b.Now != nil {
			bot = append(bot, *b.Now)
		}
		bot = append(bot, b.Wait...)
	}
	var win []inproto.BoardJob
	printing, raw := false, false
	for i, j := range spool {
		win = append(win, j.board())
		raw = raw || strings.HasPrefix(j.Doc, rawTitle)
		printing = printing || i == 0 && j.Status&jobPrinting != 0
	}
	if raw { // lệnh máy kho bot vừa chuyển sang đã thấy ở hàng đợi Windows: đừng kể 2 lần
		keep := bot[:0:0]
		for _, j := range bot {
			if !j.Busy {
				keep = append(keep, j)
			}
		}
		bot = keep
	}
	if held {
		out.Paused, out.By = true, by
	}
	botFirst := b != nil && b.Now != nil && len(bot) > 0 && bot[0].ID == b.Now.ID && !out.Paused && !printing
	var l []inproto.BoardJob
	if botFirst {
		l = append(append(append(l, bot[0]), win...), bot[1:]...)
	} else {
		l = append(append(l, win...), bot...)
		out.Eta = 0
	}
	out.Now, out.Wait = nil, nil
	if len(l) > 0 && (out.Paused || len(win) > 0 || botFirst) {
		out.Now, l = &l[0], l[1:]
	}
	out.Wait = l
	return &out
}

// ---- trạng thái dừng, giữ trong desk

// holding: máy có đang bị dừng ở đây không.
func (d *desk) holding() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.held }

// refuse: bot gửi tem tới lúc máy đang dừng.
func (d *desk) refuse(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.held && now.Sub(d.heldAt) > holdGrace
}

// went: bot cho biết lần cuối có người bấm In tiếp trong Telegram. Mới hơn lần đã biết thì thôi dừng.
// Lần đầu nghe thì chỉ ghi nhớ: có thể là lần bấm từ trước khi dừng.
func (d *desk) went(at int64) (release bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	release = d.goSeen && at > d.goAt && d.held
	if release {
		d.botBy = "" // bảng kế mà vẫn dừng thì là lần bấm mới
	}
	if !d.goSeen || at > d.goAt {
		d.goSeen, d.goAt = true, at
	}
	return release
}

// hold: dừng / thôi dừng cả máy. Ghi lại để mở lại trạm vẫn dừng; luồng theo dõi hàng đợi làm việc với Windows.
func (s *station) hold(on bool, by string) {
	s.desk.mu.Lock()
	same := s.desk.held == on
	if !same {
		s.desk.held, s.desk.heldBy, s.desk.heldAt = on, by, time.Now()
	}
	s.desk.mu.Unlock()
	if same {
		return
	}
	if err := s.edit(func(c *settings) { c.Held = on }); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
	}
	if on {
		s.log(kInfo, "Tạm dừng cả máy", "")
	} else {
		s.log(kInfo, "Chạy tiếp", "")
	}
	s.fresh()
}

// setSpool: hàng đợi Windows lúc này (bỏ lệnh nhỏ của trạm). Hết sạch việc thì thôi dừng, khỏi kẹt người in sau.
func (s *station) setSpool(jobs []spoolJob, now time.Time) {
	d := &s.desk
	d.mu.Lock()
	changed := len(jobs) != len(d.spool)
	for i := 0; !changed && i < len(jobs); i++ {
		changed = jobs[i] != d.spool[i]
	}
	d.spool = jobs
	b := d.live(now)
	empty := len(jobs) == 0 && (b == nil || b.Now == nil && len(b.Wait) == 0)
	release := d.held && empty && now.Sub(d.heldAt) > holdGrace
	d.mu.Unlock()
	if release {
		s.hold(false, "")
	} else if changed {
		s.fresh()
	}
}

// blind: tạm không đọc được hàng đợi Windows.
func (d *desk) blind() { d.mu.Lock(); d.spool = nil; d.mu.Unlock() }

// press: 1 nút của trình quản lý in. Lệnh trong hàng đợi Windows thì làm ở đây, còn lại nhờ bot.
func (s *station) press(c inproto.Cmd) {
	do, id := c.Do, c.ID
	now := time.Now()
	if s.desk.busy() { // bot chưa làm xong việc trước
		return
	}
	if win, ok := strings.CutPrefix(id, winPrefix); ok {
		if n, err := strconv.ParseUint(win, 10, 32); err == nil && do == inproto.DoDrop {
			s.dropSpool(uint32(n))
		}
		return
	}
	switch do {
	case inproto.DoPause:
		s.hold(true, holdHere)
	case inproto.DoResume:
		s.hold(false, "")
	}
	if b, _ := s.desk.get(now); b != nil {
		s.order(c)
	}
}

func (s *station) dropSpool(id uint32) {
	if err := s.m.Control(s.get().Printer, id, jobCtlDelete); err != nil {
		s.log(kWarn, "Chưa xóa được lệnh in", err.Error())
		return
	}
	s.log(kInfo, "Đã xóa lệnh in", "Máy in có thể ra thêm vài tem đã nhận")
}

// spoolHold: 1 nhịp của luồng theo dõi: làm cho hàng đợi Windows đúng với trạng thái dừng.
type spoolHold struct {
	mine   map[uint32]bool // trạm đã dừng
	denied map[uint32]bool // Windows không cho, đã báo
}

// free: đổi sang máy in khác: trả các lệnh đã dừng ở máy in cũ.
func (h *spoolHold) free(s *station, name string) {
	for id := range h.mine {
		_ = s.m.Control(name, id, jobCtlResume)
	}
	h.mine, h.denied = nil, nil
	s.desk.blind()
}

func (h *spoolHold) step(s *station, name string, all []spoolJob, isOwn func(spoolJob) bool, now time.Time) {
	if h.mine == nil {
		h.mine, h.denied = map[uint32]bool{}, map[uint32]bool{}
	}
	var jobs []spoolJob
	here := map[uint32]bool{}
	held := s.desk.holding()
	for _, j := range all {
		if here[j.ID] = true; j.gone() || ours(j, isOwn(j)) {
			continue
		}
		jobs = append(jobs, j)
		if held && j.Status&jobPaused != 0 { // trạm vừa mở lại: lệnh dừng từ lần chạy trước
			h.mine[j.ID] = true
		}
	}
	for id := range h.mine {
		if !here[id] {
			delete(h.mine, id)
		}
	}
	pause, resume := planHold(jobs, held, h.mine)
	for _, id := range pause {
		if h.denied[id] {
			continue
		}
		if err := s.m.Control(name, id, jobCtlPause); err != nil {
			h.denied[id] = true
			s.log(kWarn, "Không dừng được 1 lệnh in thẳng", err.Error())
			continue
		}
		h.mine[id] = true
	}
	for _, id := range resume {
		if err := s.m.Control(name, id, jobCtlResume); err != nil {
			s.log(kWarn, "Không cho chạy tiếp được 1 lệnh in", err.Error())
		}
		delete(h.mine, id)
	}
	s.setSpool(jobs, now)
}
