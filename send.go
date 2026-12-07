package main

import (
	"sync"
	"time"
)

// ---------------------------------------------------------------- gửi tin

// outMsg: một tin cần gửi. Quiet = tin phụ (🔄 🕐 📊 ▶️ ✅): vẫn hiện trong nhóm
// nhưng không rung/chuông, để điện thoại chỉ kêu khi xe đến / xe trễ / có lỗi.
type outMsg struct {
	Text    string
	Quiet   bool
	Kind    string       // loại tin (notify.go) — quyết định nơi nhận
	To      []chatTarget // nil = theo loại tin (tin gửi bù thì chỉ nơi còn thiếu)
	At      int64        // ms lúc tạo tin gốc (tin gửi bù)
	Ref     string       `json:",omitempty"` // mã chuyến của tin "xe đã đến kho" → nhớ để sửa khi bàn giao xong
	Short   string       `json:",omitempty"` // bản 1 dòng cho nhóm khi bật 🤫 hỏi mới trả lời
	Mood    string       `json:",omitempty"` // thả cảm xúc theo tình hình: den / tangmanh / tre / huy / ket
	Kien    int          `json:",omitempty"` // số kiện (chọn cảm xúc cho tin xe đến)
	Sticker bool         `json:",omitempty"` // tin là sticker xe tải động (gửi kèm tin xe đến kho)
	Done    []doneHit    `json:",omitempty"` // không gửi tin mới: sửa các tin xe đến kho thành ✅ đã bàn giao xong
}

func loud(t string) outMsg  { return outMsg{Text: t} }
func quiet(t string) outMsg { return outMsg{Text: t, Quiet: true} }

var liveQueue = make(chan outMsg, 200)
var liveOnce sync.Once

// sendBackoff: thử lại nơi bị lỗi (mất mạng tạm) — tổng ~3 phút rồi mới bỏ.
var sendBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 40 * time.Second, 2 * time.Minute}

// deliver: gửi một tin tới mọi nơi nhận; nơi lỗi tạm thời thì thử lại riêng nơi đó.
// Thử hết mà vẫn lỗi (mất mạng / Telegram bị chặn lâu) → cất vào hộp thư chờ, gửi bù sau
// chứ không bỏ tin — app đã ghi nhớ "đã báo" nên bỏ tin là mất hẳn.
func deliver(c Config, m outMsg) {
	if len(m.Done) > 0 {
		editDone(c, m.Done)
		return
	}
	if m.Sticker {
		sendArrivalSticker(c, m)
		return
	}
	targets := m.To
	if targets == nil {
		targets = c.targetsFor(m.Kind)
	}
	if len(targets) == 0 {
		return // loại tin này đã tắt ở mọi nơi
	}
	for attempt := 0; ; attempt++ {
		failed, errs := sendTelegramToMsg(c, targets, m)
		if len(failed) == 0 {
			return
		}
		var retry []chatTarget
		for i, t := range failed {
			if isPermanent(errs[i]) {
				logf("[telegram] Bỏ %s: %v", t.chat, errs[i])
				continue
			}
			retry = append(retry, t)
		}
		if len(retry) == 0 {
			return
		}
		if attempt >= len(sendBackoff) {
			logf("[telegram] Chưa gửi được sau %d lần thử: %v → cất vào hộp thư chờ", attempt+1, errs[0])
			m.To = retry
			if m.At == 0 {
				m.At = time.Now().UnixMilli()
			}
			outboxAdd(m)
			return
		}
		logf("[telegram] Gửi lỗi (%v) — thử lại %d nơi sau %v", errs[0], len(retry), sendBackoff[attempt])
		time.Sleep(sendBackoff[attempt])
		targets = retry
	}
}

func sendLive(cfg Config, text string) { enqueue(loud(text)) }

// drainQueue: chờ hàng đợi gửi hết (trước khi thoát để cập nhật).
func drainQueue(max time.Duration) {
	end := time.Now().Add(max)
	for len(liveQueue) > 0 && time.Now().Before(end) {
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // tin đang gửi dở
}
func sendQuiet(cfg Config, text string) { enqueue(quiet(text)) }

// watchWake: đánh thức vòng theo dõi (vd. chủ app bấm "Cài ngay").
var watchWake = make(chan struct{}, 1)

func wakeWatch() {
	select {
	case watchWake <- struct{}{}:
	default:
	}
}

func enqueue(m outMsg) {
	liveOnce.Do(func() {
		go func() {
			for m := range liveQueue {
				deliver(loadCfg(), m)
				time.Sleep(tgGap)
			}
		}()
	})
	if k, ok := kindInfo(m.Kind); m.At == 0 && ok && !k.Tech {
		logBotEvent(loadCfg(), m) // để trợ lý AI biết hôm nay bot đã báo gì
	}
	select {
	case liveQueue <- m:
	default:
		// hàng đợi đầy (mất mạng lâu) → cất hộp thư chờ, không bỏ tin
		logf("[watch] Hàng đợi Telegram đầy → cất hộp thư chờ")
		if m.To == nil {
			m.To = loadCfg().targetsFor(m.Kind)
		}
		m.At = time.Now().UnixMilli()
		outboxAdd(m)
	}
}
