package main

// Chống lỗi lan: lỗi lạ ở trợ lý AI / nút bấm / lệnh bot chỉ hỏng đúng việc đó,
// không làm tắt app (việc báo xe vẫn chạy).

import (
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// safeRun: chạy fn; lỗi lạ (panic) → ghi log kèm vị trí, trả về false.
func safeRun(name string, fn func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			stack := string(debug.Stack())
			if len(stack) > 3000 {
				stack = stack[:3000]
			}
			logf("[%s] LỖI LẠ (đã chặn, app vẫn chạy): %v\n%s", name, r, stack)
			ok = false
		}
	}()
	fn()
	return true
}

// safeGo: chạy nền có chặn lỗi lạ.
func safeGo(name string, fn func()) { go safeRun(name, fn) }

// ---------------------------------------------------------------- luồng nghe lệnh còn sống?

var botBeat atomic.Int64 // lần cuối vòng nghe lệnh chạy (unix giây)

func botAliveMark(now time.Time) { botBeat.Store(now.Unix()) }

// botStale: vòng nghe lệnh im quá 5 phút (vòng bình thường ≤ ~1 phút).
func botStale(now time.Time) bool {
	t := botBeat.Load()
	return t > 0 && now.Unix()-t > 5*60
}

// ---------------------------------------------------------------- ưu tiên tin báo xe
// Telegram giới hạn ~20 tin/phút vào một nhóm. Trả lời AI nhường tin xe đi trước
// và giãn cách ≥ 3 giây/nhóm để không chiếm hạn mức lúc xe đến.

var aiGroupGap = 3 * time.Second

var (
	aiSendMu   sync.Mutex
	aiSendNext = map[string]time.Time{}
	aiYieldMax = 20 * time.Second
)

// xePending: còn tin báo xe đang chờ gửi.
var xePending = func() bool { return len(liveQueue) > 0 }

func aiSendSlot(chat string) {
	if !strings.HasPrefix(chat, "-") {
		return // chat riêng: không cần giãn
	}
	deadline := time.Now().Add(aiYieldMax)
	for xePending() && time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond) // còn tin xe chờ gửi → nhường
	}
	aiSendMu.Lock()
	now := time.Now()
	at := aiSendNext[chat]
	if at.Before(now) {
		at = now
	}
	aiSendNext[chat] = at.Add(aiGroupGap)
	aiSendMu.Unlock()
	if d := time.Until(at); d > 0 {
		time.Sleep(d)
	}
}
