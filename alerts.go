package main

import (
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- lỗi mạng kéo dài

// netAlertAfter: số lần quét lỗi mạng liên tiếp tối thiểu mới báo (lỗi chớp nhoáng 1 lần thì im).
// netGroupAfter: lỗi kéo dài bấy lâu → báo vào NHÓM (2.69.0, trước là 1 giờ): lúc đó bot không thấy xe.
// netRetryGap: đang lỗi thì quét lại sớm hơn bình thường (để biết sớm và báo đúng 5 phút).
const (
	netAlertAfter = 2
	netGroupAfter = 5 * time.Minute
	netRetryGap   = 2 * time.Minute
)

var (
	netMu    sync.Mutex
	netFails int
	netSince time.Time
)

// netFailed: ghi 1 lần lỗi mạng; trả về đã lỗi bao lâu và có tới lúc báo nhóm chưa (≥ 5 phút, ≥ 2 lần).
func netFailed(now time.Time) (time.Duration, bool) {
	netMu.Lock()
	defer netMu.Unlock()
	if netFails == 0 {
		netSince = now
	}
	netFails++
	d := now.Sub(netSince)
	return d, netFails >= netAlertAfter && d >= netGroupAfter
}

// netFailing: đang trong đợt lỗi mạng (vòng quét sau nên sớm hơn).
func netFailing() bool {
	netMu.Lock()
	defer netMu.Unlock()
	return netFails > 0
}

// netRetrySleep: thuần — đang lỗi mạng thì ngủ tối đa netRetryGap.
func netRetrySleep(normal time.Duration, failing bool) time.Duration {
	if failing && normal > netRetryGap {
		return netRetryGap
	}
	return normal
}

// netRecovered: quét thành công → xoá bộ đếm, trả về đã gián đoạn bao lâu (0 nếu không lỗi).
func netRecovered(now time.Time) time.Duration {
	netMu.Lock()
	defer netMu.Unlock()
	var d time.Duration
	if netFails > 0 {
		d = now.Sub(netSince)
	}
	netFails = 0
	return d
}

// netReason: lỗi kỹ thuật → câu dễ hiểu.
func netReason(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no such host"), strings.Contains(s, "network is unreachable"),
		strings.Contains(s, "connection refused"), strings.Contains(s, "connectex"), strings.Contains(s, "dial tcp"):
		return "máy kho mất mạng (không kết nối được Internet)"
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline"):
		return "mạng chậm hoặc máy chủ GHN không phản hồi"
	case strings.Contains(s, "http 5"), strings.Contains(s, "502"), strings.Contains(s, "503"), strings.Contains(s, "504"):
		return "máy chủ GHN đang lỗi"
	}
	return "lỗi kết nối tới GHN"
}

func netAlertMsg(err error, d time.Duration) string {
	return "📡 <b>Bot mất kết nối GHN " + durVi(d.Round(time.Minute)) + "</b> — tạm thời không thấy xe, anh em xem trên web giúp.\n" +
		"Nguyên nhân: " + netReason(err) + ".\n" +
		"Bot tự thử lại 2 phút/lần. Có kết nối lại sẽ báo ✅ và bù các thay đổi."
}

// ---------------------------------------------------------------- cảnh báo không spam

// Mỗi loại lỗi chỉ nhắn tối đa 1 lần / alertEvery. Trước đây SESSION hết hạn
// lúc đêm sẽ nhắn mỗi 5 phút cho tới sáng.
const alertEvery = time.Hour

var (
	alertMu   sync.Mutex
	alertLast = map[string]time.Time{}
)

// alertDue: true nếu loại cảnh báo này chưa gửi trong alertEvery.
func alertDue(key string, now time.Time) bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	if t, ok := alertLast[key]; ok && now.Sub(t) < alertEvery {
		return false
	}
	alertLast[key] = now
	return true
}

func alert(cfg Config, key, text string) {
	now := time.Now()
	if !alertDue(key, now) {
		logf("[watch] Bỏ qua cảnh báo trùng (%s)", key)
		return
	}
	_ = sendKind(cfg, alertKind(key, alertStart(key, now), now), text)
}

// alertSince: lần đầu mỗi loại lỗi xuất hiện (xoá khi quét lại được).
var alertSince = map[string]time.Time{}

func alertStart(key string, now time.Time) time.Time {
	alertMu.Lock()
	defer alertMu.Unlock()
	if t, ok := alertSince[key]; ok {
		return t
	}
	alertSince[key] = now
	return now
}

// alertsClear: quét thành công → xoá trạng thái lỗi; trả về true nếu trước đó có lỗi
// (để báo "đã kết nối lại").
func alertsClear() bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	had := false
	for k := range alertLast {
		if k != "panic" {
			had = true
		}
		delete(alertLast, k)
	}
	for k := range alertSince {
		delete(alertSince, k)
	}
	return had
}
