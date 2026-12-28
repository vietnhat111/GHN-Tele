package main

// Đếm tem đã ra giấy và cuộn giấy. Lệnh in của bot thì biết chắc số tem; người ngồi máy này in thẳng từ phần mềm thì
// nhìn hàng đợi in của Windows (spool_windows.go). Lõi thuần: spoolWatch, rollUse, rollView.

import (
	"fmt"
	"strings"
	"time"

	"ghn-tele/inproto"
)

const (
	rollLow      = 30 // còn chừng này tem thì báo
	rollLowTitle = "Sắp hết cuộn giấy"
	rollOutTitle = "Hết cuộn giấy"
	directTitle  = "In trực tiếp ở máy này"
)

// roll: cuộn giấy đang lắp.
type roll struct {
	Size  int   `json:"size,omitempty"` // số tem lúc mới lắp; 0 = không theo dõi
	Used  int   `json:"used,omitempty"`
	At    int64 `json:"at,omitempty"`    // giây Unix, lúc lắp
	Guess int   `json:"guess,omitempty"` // số lệnh không biết có mấy tem, tính tạm là 1
	Low   bool  `json:"low,omitempty"`   // đã báo sắp hết
	Out   bool  `json:"out,omitempty"`   // đã báo hết
}

func (r roll) left() int { return r.Size - r.Used }

func newRoll(size int, now time.Time) roll { return roll{Size: size, At: now.Unix()} }

// use: thuần — trừ n tem; tell khác rỗng là câu cần báo chủ app (mỗi mức 1 lần cho 1 cuộn).
func (r roll) use(n int, guess bool) (next roll, tell string) {
	if r.Size <= 0 {
		return r, ""
	}
	if r.Used += n; guess {
		r.Guess++
	}
	switch left := r.left(); {
	case left <= 0 && !r.Out:
		r.Low, r.Out = true, true
		tell = "cuộn giấy đã hết theo số anh khai"
		if left < 0 {
			tell += fmt.Sprintf(", thiếu khoảng %d tem cho lệnh vừa rồi", -left)
		}
		tell += ". Lắp cuộn mới thì bấm «Đã thay cuộn giấy» ở trạm in, hoặc nhắn /in cuon moi"
	case left > 0 && left <= rollLow && !r.Low:
		r.Low = true
		tell = fmt.Sprintf("cuộn giấy còn khoảng %d tem, chuẩn bị cuộn mới", left)
	}
	return r, tell
}

// used: vừa ra n tem. day = tính vào số tem hôm nay; direct = in thẳng từ máy này.
func (s *station) used(n int, guess, day, direct bool) {
	if n <= 0 {
		return
	}
	tell, today, warned := "", dayOf(time.Now()), false
	if err := s.edit(func(c *settings) {
		if c.Day != today {
			c.Day, c.Count, c.Direct = today, 0, 0
		}
		if day {
			c.Count += n
		}
		if direct {
			c.Direct += n
		}
		warned = c.Roll.Low
		c.Roll, tell = c.Roll.use(n, guess)
	}); err != nil {
		s.log(kBad, "Không lưu được số đếm", err.Error())
	}
	if tell != "" {
		title := rollLowTitle
		if warned { // cuộn này đã báo ở máy này rồi, giờ chỉ nhắn chủ app
			title = rollOutTitle
		}
		s.tellRoll(title, tell)
	}
}

// bubble: việc nào hiện bong bóng cạnh đồng hồ. Máy dùng chung nên chỉ báo việc chuẩn bị giấy (sắp hết, lệnh in nhiều
// hơn giấy còn lại); mọi việc khác xem trong cửa sổ, chủ app vẫn nhận tin riêng.
func bubble(title string) bool { return title == rollLowTitle }

// tellRoll: tin về cuộn giấy — hiện ở máy này (câu đầu) và báo chủ app.
func (s *station) tellRoll(title, tell string) {
	s.log(kWarn, title, upperFirst(strings.SplitN(tell, ". ", 2)[0]))
	if err := s.box.add(tell, time.Now()); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
}

// swapRoll: bấm «Đã thay cuộn giấy» ở máy này.
func (s *station) swapRoll() {
	size := 0
	if err := s.edit(func(c *settings) {
		if size = c.Roll.Size; size > 0 {
			c.Roll = newRoll(size, time.Now())
		}
	}); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
		return
	}
	if size > 0 {
		s.log(kInfo, "Đã thay cuộn giấy", fmt.Sprintf("Đếm lại từ %d tem", size))
		s.report(fmt.Sprintf("đã thay cuộn giấy mới, đếm lại từ %d tem", size))
	}
}

// setRoll: bot hỏi hoặc khai cuộn giấy.
func (s *station) setRoll(r *inproto.Reply, q inproto.Request) {
	if q.Size < 0 || q.Size > inproto.RollMax {
		r.Msg = fmt.Sprintf("số tem phải từ 1 tới %d", inproto.RollMax)
		return
	}
	if q.Roll != inproto.RollAsk {
		bad := ""
		if err := s.edit(func(c *settings) {
			now := time.Now()
			switch q.Roll {
			case inproto.RollNew:
				size := q.Size
				if size == 0 {
					size = c.Roll.Size
				}
				if size == 0 {
					bad = "chưa khai cuộn giấy mấy tem"
					return
				}
				c.Roll = newRoll(size, now)
			case inproto.RollLeft: // đếm lại tay: chỉnh số còn lại
				if c.Roll.Size == 0 {
					c.Roll = newRoll(q.Size, now)
				}
				size := max(c.Roll.Size, q.Size)
				c.Roll = roll{Size: size, Used: size - q.Size, At: c.Roll.At, Low: q.Size <= rollLow, Out: q.Size == 0}
			case inproto.RollOff:
				c.Roll = roll{}
			default:
				bad = "trạm in bản cũ, chưa hiểu lệnh này"
			}
		}); err != nil {
			bad = "không lưu được: " + err.Error()
		}
		if bad != "" {
			r.Msg = bad
			return
		}
	}
	st := s.get()
	r.OK = true
	r.Roll = &inproto.RollInfo{Size: st.Roll.Size, Left: st.Roll.left(), At: st.Roll.At, Guess: st.Roll.Guess, Blind: s.spoolFails.Load() >= spoolGiveUp}
	if st.Day == dayOf(time.Now()) {
		r.Roll.Today, r.Roll.Direct = st.Count, st.Direct
	}
}

// ---- lệnh in của phần mềm khác trong hàng đợi Windows

const spoolGiveUp = 3 // hỏng liên tiếp chừng này lần thì coi như không đếm được tem in thẳng

// spoolLost: không đọc được hàng đợi in. Nói ra 1 lần, đừng để tưởng là đang đếm.
func (s *station) spoolLost() {
	if s.spoolFails.Add(1) == spoolGiveUp {
		s.log(kWarn, "Không đếm được tem in thẳng", "Windows không cho đọc hàng đợi in")
	}
}

// spoolJob: 1 lệnh trong hàng đợi.
type spoolJob struct {
	ID      uint32
	Doc     string // chỉ để nhận ra lệnh của trạm in; không ghi lại, không gửi đi
	Pages   int    // tổng số trang đã biết
	Printed int
	Copies  int
	Status  uint32
}

const (
	jobDeleting = 0x4
	jobDeleted  = 0x100

	maxCopies = 999
	ownSlack  = 2 * time.Second
)

type spoolSeen struct {
	job     spoolJob
	first   time.Time
	own     bool // lệnh của trạm in có từ trước khi mở trạm
	counted bool
}

// spoolWatch: theo dõi các lệnh từ lúc vào tới lúc rời hàng đợi.
type spoolWatch struct {
	seen    map[uint32]*spoolSeen
	started bool
}

// ownDoc: tên lệnh do trạm in đặt.
func ownDoc(doc string) bool {
	return doc == testTitle || strings.HasPrefix(doc, rawTitle) || strings.HasPrefix(doc, temPrefix)
}

// update: danh sách hiện có trong hàng đợi → các lệnh vừa xong. isOwn: trạm in đã tạo lệnh id sau lúc since chưa.
func (w *spoolWatch) update(jobs []spoolJob, now time.Time, isOwn func(id uint32, since time.Time) bool) (done []spoolJob) {
	if w.seen == nil {
		w.seen = map[uint32]*spoolSeen{}
	}
	here := map[uint32]bool{}
	finish := func(e *spoolSeen) {
		if !e.counted && !e.own && !isOwn(e.job.ID, e.first.Add(-ownSlack)) {
			done = append(done, e.job)
		}
		e.counted = true
	}
	for _, j := range jobs {
		here[j.ID] = true
		e := w.seen[j.ID]
		if e == nil {
			e = &spoolSeen{first: now, own: !w.started && ownDoc(j.Doc)}
			w.seen[j.ID] = e
		}
		j.Pages, j.Printed, j.Status = max(j.Pages, e.job.Pages), max(j.Printed, e.job.Printed), j.Status|e.job.Status
		e.job = j
		if j.Status&(jobPrinted|jobComplete) != 0 { // Windows đặt «giữ lại lệnh đã in» thì lệnh không rời hàng đợi
			finish(e)
		}
	}
	for id, e := range w.seen {
		if !here[id] {
			finish(e)
			delete(w.seen, id)
		}
	}
	w.started = true
	return done
}

// own: lệnh đang trong hàng đợi có phải của trạm in không.
func (w *spoolWatch) own(isOwn func(id uint32, since time.Time) bool, now time.Time) func(spoolJob) bool {
	return func(j spoolJob) bool {
		e := w.seen[j.ID]
		return e != nil && (e.own || isOwn(j.ID, e.first.Add(-ownSlack))) ||
			ownDoc(j.Doc) && (e == nil || now.Sub(e.first) < ownSlack) // vừa vào hàng đợi, trạm chưa kịp ghi số
	}
}

func (w *spoolWatch) busy() bool { return len(w.seen) > 0 }

// labels: số tem của 1 lệnh in trực tiếp. guess = Windows không biết (phần mềm gửi dữ liệu thô), tính tạm 1.
func (j spoolJob) labels() (n int, guess bool) {
	copies := min(max(j.Copies, 1), maxCopies)
	if j.Status&(jobDeleting|jobDeleted) != 0 && j.Status&(jobPrinted|jobComplete) == 0 {
		return j.Printed, false // bị huỷ giữa chừng: chỉ tính phần đã ra
	}
	if p := max(j.Pages, j.Printed); p > 0 {
		return p * copies, false
	}
	return 1, true
}

// direct: các lệnh in trực tiếp vừa xong.
func (s *station) direct(jobs []spoolJob) {
	for _, j := range jobs {
		n, guess := j.labels()
		if n == 0 {
			continue
		}
		s.used(n, guess, true, true)
		note := fmt.Sprintf("%d tem", n)
		if guess {
			note = "Không rõ mấy tem, tính tạm 1"
		}
		s.log(kInfo, directTitle, note)
	}
}
