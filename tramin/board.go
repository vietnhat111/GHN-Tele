package main

// Trình quản lý in (1.19.0): bot gửi tình hình hàng đợi sang, cửa sổ hiện ra và gửi lại việc người dùng bấm.
// Trạm in không tự gọi bot: việc bấm được trả kèm lời hỏi tin (OpWait) bot đang giữ sẵn. Chỉ nằm trong bộ nhớ.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	boardLife = 3 * time.Minute // bot im lâu hơn thì coi như mất liên lạc, thôi hiện hàng đợi
	orderLife = 8 * time.Second // bot không lấy kịp thì bỏ: việc bấm từ lâu không được tự chạy
	orderMax  = 8
	temPrefix = "Tem " // dòng «Gần đây» của tem bot in
)

type order struct {
	inproto.Cmd
	at time.Time
}

type desk struct {
	mu     sync.Mutex
	board  *inproto.Board
	at     time.Time
	asked  time.Time // vừa bấm, đang đợi bot; zero = không
	said   int64     // câu báo đã hiện
	orders []order

	spool  []spoolJob // hàng đợi của Windows
	held   bool       // cả máy đang dừng
	heldBy string
	heldAt time.Time
	botBy  string // bot đang dừng theo lệnh của ai (bảng trước)
	goAt   int64
	goSeen bool
}

// set: bot vừa gửi bảng mới. say = câu cần hiện.
func (d *desk) set(b *inproto.Board, now time.Time) (say string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.board, d.at, d.asked = b, now, time.Time{}
	if b.SayID > d.said {
		d.said, say = b.SayID, b.Say
	}
	return say
}

// get: bảng hiện tại, nil = chưa có hay đã cũ. asking = đang đợi bot làm việc vừa bấm.
func (d *desk) get(now time.Time) (b *inproto.Board, asking bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.live(now), !d.asked.IsZero()
}

// live: bảng của bot nếu còn mới (giữ mu).
func (d *desk) live(now time.Time) *inproto.Board {
	if d.board == nil || now.Sub(d.at) > boardLife {
		return nil
	}
	return d.board
}

func (d *desk) busy() bool { d.mu.Lock(); defer d.mu.Unlock(); return !d.asked.IsZero() }

// shown: bảng để hiện: của bot gộp với hàng đợi Windows. linked = có bot, in lại được.
func (d *desk) shown(now time.Time) (b *inproto.Board, linked, asking bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b = d.live(now)
	return merge(b, d.spool, d.held, d.heldBy), b != nil, !d.asked.IsZero()
}

// push: thêm 1 việc. false = việc trước chưa xong (bấm 2 lần liền).
func (d *desk) push(c inproto.Cmd, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.asked.IsZero() || len(d.orders) >= orderMax {
		return false
	}
	d.asked = now
	d.orders = append(d.orders, order{c, now})
	return true
}

// pop: bot lấy việc, mỗi việc 1 lần.
func (d *desk) pop(now time.Time) (out []inproto.Cmd) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, o := range d.orders {
		if now.Sub(o.at) <= orderLife {
			out = append(out, o.Cmd)
		}
	}
	d.orders = nil
	return out
}

func (d *desk) waiting() bool { d.mu.Lock(); defer d.mu.Unlock(); return len(d.orders) > 0 }

// lost: đợi quá lâu mà bot không làm. Mỗi lần bấm báo 1 lần.
func (d *desk) lost(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asked.IsZero() || now.Sub(d.asked) <= orderLife {
		return false
	}
	d.asked, d.orders = time.Time{}, nil
	return true
}

// order: người dùng bấm 1 việc ở cửa sổ.
func (s *station) order(c inproto.Cmd) {
	if s.desk.push(c, time.Now()) {
		s.box.nudge()
	}
}

// orderCheck: cửa sổ gọi đều.
func (s *station) orderCheck() {
	if s.desk.lost(time.Now()) {
		s.log(kWarn, "Bot chưa trả lời", "Đợi chút rồi bấm lại")
	}
}

func (s *station) setBoard(r *inproto.Reply, b *inproto.Board, goAt int64) {
	if b == nil {
		r.Msg = "thiếu bảng hàng đợi"
		return
	}
	r.OK = true
	s.desk.mu.Lock()
	by, was := "", s.desk.botBy
	if b.Paused {
		by = b.By
	}
	old := goAt < s.desk.goAt // chụp trước khi có người bấm In tiếp
	if !old {
		s.desk.botBy = by
	}
	s.desk.mu.Unlock()
	if !old && by != "" && was == "" { // bấm Tạm dừng trong Telegram: lệnh in thẳng cũng dừng
		s.hold(true, by)
	}
	if say := s.desk.set(b, time.Now()); say != "" {
		s.log(kWarn, upperFirst(say), "")
	}
	s.fresh()
}

// ---- phần hiện trên cửa sổ

// row: 1 dòng trong khung danh sách: tên mục, lượt đang chờ hoặc việc đã qua.
type row struct {
	head string
	job  *inproto.BoardJob
	ev   *event
}

const (
	secWait   = "Đang chờ"
	secRecent = "Gần đây"
)

// busyNow: có lượt đang in hay đang dừng → cửa sổ hiện thẻ tiến độ.
func (v view) busyNow() bool { return v.St.Paired && v.Board != nil && v.Board.Now != nil }

func (v view) items() (l []row) {
	if v.Board != nil && len(v.Board.Wait) > 0 {
		l = append(l, row{head: secWait})
		for i := range v.Board.Wait {
			l = append(l, row{job: &v.Board.Wait[i]})
		}
		if v.Board.More > 0 {
			l = append(l, row{head: fmt.Sprintf("… và %d lượt nữa", v.Board.More)})
		}
	}
	l = append(l, row{head: secRecent})
	for i := range v.Events {
		l = append(l, row{ev: &v.Events[i]})
	}
	return l
}

// again: mã in lại được ở dòng này, "" = không. Chỉ tem in qua bot: bot lấy tem mới từ GHN, trạm không giữ hình.
func (v view) again(e *event) string {
	if !v.Linked || e.Kind != kGood {
		return ""
	}
	code, ok := strings.CutPrefix(e.Title, temPrefix)
	if !ok || strings.ContainsAny(code, " ") {
		return ""
	}
	return code
}

func temText(j inproto.BoardJob) string {
	switch {
	case j.Total == 0:
		return "Không rõ mấy tem"
	case j.Done > 0:
		return fmt.Sprintf("Còn %d/%d tem", j.Left(), j.Total)
	}
	return fmt.Sprintf("%d tem", j.Total)
}

func etaText(min int) string {
	switch {
	case min <= 0:
		return ""
	case min < 60:
		return fmt.Sprintf("khoảng %d phút", min)
	}
	return fmt.Sprintf("khoảng %d giờ %02d", min/60, min%60)
}

const jobH = 168 // thẻ lượt đang in

// jobCard: thẻ tiến độ và 2 nút.
func (v view) jobCard(in int) []shape {
	j, b := *v.Board.Now, v.Board
	k, head, sub := v.headline()
	x, w, y := pad+16, in-32, headY
	out := []shape{
		{Type: shTint, R: box4{pad, y, in, v.cardH()}, Kind: k},
		{Type: shText, R: box4{x, y + 10, w, 20}, Text: joinDot(head, sub), Style: stMuted},
		{Type: shText, R: box4{x, y + 32, w, 26}, Text: j.Name, Style: stTitle},
	}
	const barH = 8
	if j.Total > 0 {
		out = append(out, shape{Type: shBar, R: box4{x, y + 66, w, barH}})
		if n := w * min(j.Done, j.Total) / j.Total; n > 0 {
			out = append(out, shape{Type: shFill, R: box4{x, y + 66, max(n, barH), barH}, Kind: k})
		}
	}
	left, right := temText(inproto.BoardJob{Total: j.Total}), etaText(b.Eta)
	if j.Total > 0 {
		left = fmt.Sprintf("%d/%d tem", j.Done, j.Total)
		right = strings.TrimSuffix(fmt.Sprintf("Còn %d tem, %s", j.Left(), right), ", ")
	}
	out = append(out, shape{Type: shText, R: box4{x, y + 82, 130, 22}, Text: left},
		shape{Type: shText, R: box4{x + 130, y + 82, w - 130, 22}, Text: right, Style: stMutedRight})
	half := (w - 12) / 2
	first := shape{Type: shButton, R: box4{x, y + 114, half, btnH}, Text: "Tạm dừng", Style: stPrimary, Act: actPause}
	if b.Paused {
		first.Text, first.Act = "Tiếp tục", actGo
	}
	if v.Asking {
		first.Text = "Chờ chút…"
	}
	out = append(out, first, shape{Type: shButton, R: box4{x + half + 12, y + 114, half, btnH}, Text: "Xóa", Style: stPlain, Act: actDrop, Arg: j.ID, Name: dropText(j)})
	if !v.canBack() {
		return out
	}
	return append(out, backRow(x, y+166, w, b.Back, nil)...)
}

// backRow: dòng «In lại tem cuối: 1 · 3 · 5». have = có mấy tem để in lại. codes khác rỗng (máy rảnh): hỏi lại kèm mã.
func backRow(x, y, w, have int, codes []string) []shape {
	const textW, bw, gap = 136, 72, 8
	out := []shape{{Type: shText, R: box4{x, y, textW, backH}, Text: "In lại tem cuối:"}}
	for i, n := range backSteps {
		if n > have {
			continue
		}
		s := shape{Type: shButton, R: box4{x + w - (len(backSteps)-i)*(bw+gap) + gap, y, bw, backH}, Text: fmt.Sprintf("%d tem", n), Style: stPlain, Act: actBack + action(n)}
		if len(codes) >= n {
			l := codes[len(codes)-n:]
			s.Arg, s.Name = strings.Join(l, inproto.BackSep), fmt.Sprintf("In lại %d tem cuối?\n\n%s", n, strings.Join(l, "\n"))
		}
		out = append(out, s)
	}
	return out
}

// lastCodes: máy rảnh thì các mã vừa in qua bot, in lại được. Tem in thẳng từ máy này không có mã nên không tính.
func (v view) lastCodes() []string {
	if !v.St.Paired || !v.Linked || v.Board == nil || v.Board.Now != nil || v.Board.Paused || !v.St.Opened || v.St.Printer == "" {
		return nil
	}
	return v.Board.Last
}

func (v view) lastRow(y, in int) []shape {
	if l := v.lastCodes(); len(l) > 0 {
		return backRow(pad, y, in, len(l), l)
	}
	return nil
}

var backSteps = []int{1, 3, inproto.BackMax}

const backH = 34

// canBack: đang dừng và bot còn nhớ tem vừa ra. Lượt đầu là lệnh in thẳng thì tem cuối không phải của bot.
func (v view) canBack() bool {
	return v.Board.Paused && v.Board.Back > 0 && !strings.HasPrefix(v.Board.Now.ID, winPrefix)
}

func (v view) cardH() int {
	if v.canBack() {
		return jobH + backH + 10
	}
	return jobH
}

func joinDot(l ...string) string {
	var s []string
	for _, x := range l {
		if x != "" {
			s = append(s, x)
		}
	}
	return strings.Join(s, " · ")
}

// dropText: câu trên bảng PIN và hộp hỏi.
func dropText(j inproto.BoardJob) string {
	if j.Total == 0 {
		return "xóa lượt của " + j.Name
	}
	return fmt.Sprintf("xóa %d tem chưa in của %s", j.Left(), j.Name)
}
