package main

// Tin báo chủ app khi có người đổi cài đặt ở máy này, và khoá PIN. Trạm in không tự gọi ra ngoài: bot giữ sẵn 1 lời
// hỏi (OpWait), có tin là trả lời ngay. Tin chưa giao được thì lưu lại, lần sau giao tiếp.

import (
	"crypto/subtle"
	"fmt"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	noticeMax    = 50
	noticeWait   = 50 * time.Second // bot hỏi, chưa có tin thì đợi tối đa bấy lâu
	deliverWait  = 3 * time.Second  // trước khi tắt: đợi bot lấy tin
	deliverFlush = 300 * time.Millisecond
	botLost      = 30 * time.Minute
	pinTries     = 5
	pinRest      = time.Minute
)

type inbox struct {
	save func([]inproto.Notice) error
	more func() bool // còn việc khác cần đưa bot ngay

	mu     sync.Mutex
	list   []inproto.Notice
	last   int64 // số của tin mới nhất
	handed int64 // đã đưa cho bot tới số này
	wake   chan struct{}
	heard  time.Time // lần cuối bot còn hỏi tin
}

func newInbox(list []inproto.Notice, save func([]inproto.Notice) error) *inbox {
	b := &inbox{save: save, list: list, wake: make(chan struct{}), heard: time.Now()}
	for _, n := range list {
		b.last = max(b.last, n.ID)
	}
	return b
}

func (b *inbox) add(text string, now time.Time) error { return b.put(inproto.Notice{Text: text}, now) }

func (b *inbox) put(n inproto.Notice, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if k := len(b.list) - 1; k >= 0 && n.Kind == inproto.NoticeList { // cùng 1 danh sách mà bot chưa lấy: gộp, khỏi tràn noticeMax
		if p := b.list[k]; p.Kind == n.Kind && p.Batch == n.Batch && p.ID > b.handed {
			n.Code, n.Miss = strings.TrimSpace(p.Code+" "+n.Code), n.Miss+p.Miss
			b.list = b.list[:k]
		}
	}
	b.last = max(b.last+1, now.UnixNano()) // luôn tăng, kể cả khi đồng hồ máy bị chỉnh lùi
	n.ID, n.At = b.last, now.Unix()
	b.list = append(b.list, n)
	if n := len(b.list); n > noticeMax {
		b.list = append([]inproto.Notice(nil), b.list[n-noticeMax:]...)
	}
	b.ring()
	return b.save(b.list)
}

// lost: lâu rồi không thấy bot nào hỏi tin.
func (b *inbox) lost(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return now.Sub(b.heard) > botLost
}

// ring: đánh thức bot đang đợi (giữ mu).
func (b *inbox) ring() {
	close(b.wake)
	b.wake = make(chan struct{})
}

func (b *inbox) nudge() { b.mu.Lock(); b.ring(); b.mu.Unlock() }

// take: bỏ các tin bot đã nhận (≤ ack), trả các tin còn lại; chưa có thì đợi.
func (b *inbox) take(ack int64, wait time.Duration) []inproto.Notice {
	b.mu.Lock()
	b.heard = time.Now().Add(wait)
	var keep []inproto.Notice
	for _, n := range b.list {
		if n.ID > ack {
			keep = append(keep, n)
		}
	}
	if len(keep) != len(b.list) {
		b.list = keep
		_ = b.save(keep) // không lưu được: cùng lắm bot nhận lại, nó tự bỏ tin trùng
	}
	wake := b.wake
	if len(keep) == 0 && (b.more == nil || !b.more()) {
		b.mu.Unlock()
		select {
		case <-wake:
		case <-time.After(wait):
		}
		b.mu.Lock()
	}
	defer b.mu.Unlock()
	b.handed, b.heard = b.last, time.Now()
	return append([]inproto.Notice(nil), b.list...)
}

// flush: đợi bot lấy hết tin, tối đa limit.
func (b *inbox) flush(limit time.Duration) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b.mu.Lock()
		done := b.handed >= b.last
		b.mu.Unlock()
		if done {
			time.Sleep(deliverFlush) // để câu trả lời đi hết khỏi máy
			return true
		}
	}
	return false
}

// report: báo chủ app 1 việc vừa / sắp làm ở máy này.
func (s *station) report(text string) {
	if who := s.m.Who(); who != "" {
		text += " (tài khoản Windows: " + who + ")"
	}
	if err := s.box.add(text, time.Now()); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
}

// ---- PIN

// canReset: được hiện mục gỡ trạm in, đổi mã ghép nối. Máy dùng chung mà chưa đặt PIN thì ẩn đi, trừ khi chưa ghép nối
// hoặc bot đã bỏ máy này (không còn ai đặt PIN được nữa).
func (s *station) canReset(now time.Time) bool {
	st := s.get()
	return st.PIN != "" || !st.Paired || s.box.lost(now)
}

// setPIN: bot đặt / bỏ PIN ("" = bỏ).
func (s *station) setPIN(pin string) string {
	if pin != "" && !inproto.ValidPIN(pin) {
		return "PIN phải từ 4 tới 8 chữ số"
	}
	if err := s.edit(func(c *settings) { c.PIN = pin }); err != nil {
		return "không lưu được PIN: " + err.Error()
	}
	if pin == "" {
		s.log(kInfo, "Chủ app đã bỏ PIN", "")
	} else {
		s.log(kInfo, "Chủ app đã đặt PIN", "Đổi cài đặt và Thoát phải nhập PIN")
	}
	return ""
}

// pinGate: đếm lần sai, sai nhiều thì nghỉ.
type pinGate struct {
	Fails int
	Until time.Time
}

// check: ok = đúng; msg = câu hiện ra khi chưa được; alarm = vừa sai tới ngưỡng, báo chủ app.
func (g *pinGate) check(pin, entry string, now time.Time) (ok bool, msg string, alarm bool) {
	if left := g.Until.Sub(now); left > 0 {
		return false, fmt.Sprintf("Sai nhiều lần, đợi %d giây", int(left.Seconds())+1), false
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(entry)) == 1 {
		*g = pinGate{}
		return true, "", false
	}
	if g.Fails++; g.Fails >= pinTries {
		*g = pinGate{Until: now.Add(pinRest)}
		return false, "Sai nhiều lần, đợi 1 phút", true
	}
	return false, fmt.Sprintf("Sai PIN, còn %d lần", pinTries-g.Fails), false
}

// pinPad: bảng nhập PIN đang hiện trên cửa sổ.
type pinPad struct {
	Title string // «đổi máy in», «thoát trạm in»…
	Entry string
	Err   string
}

// feed: bấm 1 phím. submit = nhập xong; cancel = thôi.
func (p *pinPad) feed(a action) (submit, cancel bool) {
	switch {
	case a >= actDigit && a <= actDigit+9:
		if len(p.Entry) < inproto.PINMax {
			p.Entry += string(rune('0' + a - actDigit))
		}
		p.Err = ""
	case a == actErase:
		if n := len(p.Entry); n > 0 {
			p.Entry = p.Entry[:n-1]
		}
	case a == actEnter:
		return p.Entry != "", false
	case a == actCancel:
		return false, true
	}
	return false, false
}

const (
	keyW, keyH, keyGap = 108, 56, 12
	padTop             = 206
)

func (p pinPad) compose() []shape {
	in := viewW - 2*pad
	out := []shape{
		{Type: shCard, R: box4{pad, pad, in, viewH - 2*pad}},
		{Type: shText, R: box4{pad + 16, 44, in - 32, 32}, Text: "Nhập PIN", Style: stCenterHead},
		{Type: shText, R: box4{pad + 16, 78, in - 32, 22}, Text: "để " + p.Title, Style: stCenter},
	}
	const dot, step = 14, 28
	n := max(inproto.PINMin, len(p.Entry))
	x := (viewW - (n-1)*step - dot) / 2
	for i := 0; i < n; i++ {
		k := kOff
		if i < len(p.Entry) {
			k = kInfo
		}
		out = append(out, shape{Type: shDot, R: box4{x + i*step, 124, dot, dot}, Kind: k})
	}
	msg, st := "Quên PIN thì hỏi chủ app", stCenter
	if p.Err != "" {
		msg, st = p.Err, stCenterBad
	}
	out = append(out, shape{Type: shText, R: box4{pad + 16, 156, in - 32, 22}, Text: msg, Style: st})
	x0 := (viewW - 3*keyW - 2*keyGap) / 2
	for i, key := range []struct {
		text string
		act  action
	}{{"1", actDigit + 1}, {"2", actDigit + 2}, {"3", actDigit + 3}, {"4", actDigit + 4}, {"5", actDigit + 5}, {"6", actDigit + 6},
		{"7", actDigit + 7}, {"8", actDigit + 8}, {"9", actDigit + 9}, {"Xoá", actErase}, {"0", actDigit}, {"OK", actEnter}} {
		style := stKey
		if key.act == actEnter {
			style = stPrimary
		} else if key.act == actErase {
			style = stPlain
		}
		out = append(out, shape{Type: shButton, R: box4{x0 + i%3*(keyW+keyGap), padTop + i/3*(keyH+keyGap), keyW, keyH}, Text: key.text, Style: style, Act: key.act})
	}
	return append(out, shape{Type: shButton, R: box4{(viewW - 120) / 2, 500, 120, 36}, Text: "Huỷ", Style: stLink, Act: actCancel})
}
