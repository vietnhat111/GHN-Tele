package main

// Đếm tem đã ra giấy và cuộn giấy. Lệnh in của bot thì biết chắc số tem; người ngồi máy này in thẳng từ phần mềm thì
// nhìn hàng đợi in của Windows (spool_windows.go). Lõi thuần: spoolWatch, rollUse, rollView.

import (
	"fmt"
	"strings"
	"sync"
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

	Auto bool `json:"auto,omitempty"` // khai theo mét, Size do trạm tự học
	Est  bool `json:"est,omitempty"`  // chưa học được, Size còn là ước tính
	Full bool `json:"full,omitempty"` // đếm từ lúc cuộn còn nguyên: hết cuộn thì biết 1 cuộn mấy tem
	Ran  bool `json:"ran,omitempty"`  // máy in đã báo hết giấy ở cuộn này
	Ask  bool `json:"ask,omitempty"`  // in lại được rồi, đang hỏi có phải cuộn mới
}

func (r roll) left() int { return r.Size - r.Used }

func newRoll(size int, now time.Time) roll { return roll{Size: size, At: now.Unix()} }

const (
	learnMin   = 50 // cuộn ra ít hơn thế là thay nhầm, không học
	learnSwing = 30 // %: lệch hơn mà máy in không báo hết giấy thì có lần quên bấm, không học
	learnGuess = 5  // %: quá nhiều lệnh không rõ mấy tem thì số đếm không tin được
)

// swap: thuần — lắp cuộn mới như cuộn trước. learned > 0: vừa biết cuộn cũ ra được bấy nhiêu tem.
func (r roll) swap(now time.Time) (next roll, learned int) {
	next = newRoll(r.Size, now)
	next.Auto, next.Est, next.Full = r.Auto, r.Est, true
	near := r.Est || r.Ran || abs(r.Used-r.Size)*100 <= learnSwing*r.Size
	if r.Auto && r.Full && near && r.Used >= learnMin && r.Used <= inproto.RollMax && r.Guess*100 <= learnGuess*r.Used {
		next.Size, next.Est, learned = r.Used, false, r.Used
	}
	return next, learned
}

func abs(n int) int { return max(n, -n) }

// paperSign: máy in vừa cho biết gì về giấy.
type paperSign int

const (
	paperUnknown paperSign = iota // không rõ: đang mở nắp, đang tắt…
	paperOut
	paperFine
)

// paperMet: thuần — tình trạng giấy đổi. ask = vừa hết giấy xong nay in lại được, cần hỏi (mỗi cuộn 1 lần).
func (r roll) paperMet(was, now paperSign) (next roll, ask bool) {
	switch {
	case r.Size <= 0 || r.Ask:
	case now == paperOut && was != paperOut:
		r.Ran = true
	case now == paperFine && r.Ran:
		r.Ask, ask = true, true
	}
	return r, ask
}

// paperEye: máy in báo hết giấy qua 2 đường, tình trạng máy in và từng lệnh trong hàng đợi. Chỉ nhìn những gì trạm
// vốn đã hỏi Windows, không hỏi thêm máy in.
type paperEye struct {
	mu           sync.Mutex
	printer, job paperSign
	last         paperSign
}

func signOf(trouble string) paperSign {
	switch trouble {
	case "":
		return paperFine
	case msgNoPaper:
		return paperOut
	}
	return paperUnknown
}

// see: 1 đường vừa có tin. was, now: tình trạng chung trước và sau.
func (e *paperEye) see(set func(e *paperEye)) (was, now paperSign) {
	e.mu.Lock()
	defer e.mu.Unlock()
	set(e)
	was, now = e.last, e.printer
	if e.job == paperOut {
		now = paperOut
	}
	if now != paperUnknown { // mở nắp thay giấy giữa chừng: vẫn nhớ là đang hết giấy
		e.last = now
	}
	return was, now
}

// paper: có tin về giấy → ghi nhớ, cần thì hỏi ở cửa sổ và hỏi chủ app.
func (s *station) paper(set func(e *paperEye)) {
	was, now := s.eye.see(set)
	if now == paperUnknown || now == was && now == paperOut {
		return
	}
	if r, _ := s.get().Roll.paperMet(was, now); r == s.get().Roll {
		return
	}
	ask := false
	if err := s.edit(func(c *settings) { c.Roll, ask = c.Roll.paperMet(was, now) }); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
	}
	if !ask {
		return
	}
	s.log(kWarn, "Máy in vừa hết giấy", "Lắp cuộn mới thì bấm Cuộn mới")
	if err := s.box.put(inproto.Notice{Kind: inproto.NoticeRoll, Text: "vừa hết giấy, giờ in lại được rồi"}, time.Now()); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
	s.fresh()
}

// jobsSign: hàng đợi nói gì về giấy. Hàng trống thì không rõ: lệnh kẹt vì hết giấy có khi vừa bị xoá chứ chưa in.
func jobsSign(jobs []spoolJob) paperSign {
	sign := paperUnknown
	for _, j := range jobs {
		switch {
		case j.Status&jobPaperOut != 0 && !j.gone():
			return paperOut
		case j.Status&(jobPrinting|jobPrinted|jobComplete) != 0 && j.Status&(jobError|jobOffline|jobBlocked) == 0:
			sign = paperFine
		}
	}
	return sign
}

func (s *station) paperJobs(jobs []spoolJob) {
	if sign := jobsSign(jobs); sign != paperUnknown {
		s.paper(func(e *paperEye) { e.job = sign })
	}
}

// paperOK: vừa in xong 1 tem, chắc chắn có giấy.
func (s *station) paperOK() {
	s.paper(func(e *paperEye) { e.job, e.printer = paperFine, paperFine })
}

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
		tell = "cuộn giấy đã hết theo số đếm"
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
	size, learned := 0, 0
	if err := s.edit(func(c *settings) {
		if c.Roll.Size > 0 {
			c.Roll, learned = c.Roll.swap(time.Now())
			size = c.Roll.Size
		}
	}); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
		return
	}
	if size > 0 {
		s.log(kInfo, "Đã thay cuộn giấy", fmt.Sprintf("Đếm lại từ %d tem", size))
		s.report(fmt.Sprintf("đã thay cuộn giấy mới, đếm lại từ %d tem", size) + learnText(learned))
	}
}

func learnText(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(". Cuộn vừa rồi ra được %d tem, từ giờ tính 1 cuộn là bấy nhiêu", n)
}

// rollAnswer: trả lời câu hỏi cuộn mới. false = câu này đã có người trả lời.
func (s *station) rollAnswer(isNew bool) bool {
	if !s.get().Roll.Ask {
		return false
	}
	if isNew {
		s.swapRoll()
		return true
	}
	if err := s.edit(func(c *settings) { c.Roll.Ran, c.Roll.Ask = false, false }); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
	}
	s.log(kInfo, "Vẫn cuộn giấy cũ", "Đếm tiếp")
	return true
}

// setRoll: bot hỏi hoặc khai cuộn giấy.
func (s *station) setRoll(r *inproto.Reply, q inproto.Request) {
	if q.Size < 0 || q.Size > inproto.RollMax {
		r.Msg = fmt.Sprintf("số tem phải từ 1 tới %d", inproto.RollMax)
		return
	}
	switch {
	case q.Roll == inproto.RollYes || q.Roll == inproto.RollKeep:
		if !s.rollAnswer(q.Roll == inproto.RollYes) {
			r.Msg = "câu hỏi cuộn giấy này đã có người trả lời"
			return
		}
	case q.Roll == inproto.RollNew && q.Size == 0 && s.get().Roll.Size > 0:
		s.swapRoll()
	case q.Roll != inproto.RollAsk:
		bad := ""
		if err := s.edit(func(c *settings) {
			now := time.Now()
			switch q.Roll {
			case inproto.RollNew:
				size := q.Size
				if size == 0 {
					bad = "chưa khai cuộn giấy mấy tem"
					return
				}
				c.Roll = newRoll(size, now)
				c.Roll.Auto, c.Roll.Est = q.Est, q.Est
			case inproto.RollLeft: // đếm lại tay: chỉnh số còn lại
				if c.Roll.Size == 0 {
					c.Roll = newRoll(q.Size, now)
				}
				size := max(c.Roll.Size, q.Size)
				c.Roll = roll{Size: size, Used: size - q.Size, At: c.Roll.At, Low: q.Size <= rollLow, Out: q.Size == 0, Auto: c.Roll.Auto, Est: c.Roll.Est}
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
	r.Roll = &inproto.RollInfo{Size: st.Roll.Size, Left: st.Roll.left(), At: st.Roll.At, Guess: st.Roll.Guess, Auto: st.Roll.Auto, Est: st.Roll.Est, Blind: s.spoolFails.Load() >= spoolGiveUp}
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
