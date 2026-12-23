package main

// 🌙 Duyệt lời bình trước tổng kết (2.80.0): 10 phút trước giờ nghỉ, bot gửi chủ app câu sẽ dùng.
// Bấm ✅ = dùng câu này · 🔄 = câu khác · ❌ = tối nay không kèm. Không bấm gì → bot tự dùng câu đang hiện.
// Xe / kiện đổi sau lúc gửi duyệt mà anh chưa chọn → viết lại theo số mới. Tắt: /loibinh duyet tat.
// Lõi thuần: nightDue, nightPlan.pick.

import (
	"strings"
	"time"
)

const (
	nightLead = 10 * time.Minute
	nightTick = time.Minute
)

type nightState int

const (
	nightWait    nightState = iota // chưa bấm gì → tự dùng
	nightOK                        // đã chọn câu này
	nightSkip                      // tối nay không kèm lời bình
	nightWriting                   // đang viết (câu cũ đã bị bỏ)
)

// nightPlan: câu dự định cho tổng kết của 1 ngày. Dùng chung remarkMu.
type nightPlan struct {
	Key       string // ngày
	State     nightState
	Text      string
	Avoid     []string
	Xe, Kien  int  // số liệu lúc viết
	SummaryOK bool // tổng kết đã lấy câu → nút không còn tác dụng
}

var night nightPlan

// nightDue: thuần — đang trong khung và còn không quá nightLead tới giờ nghỉ.
func nightDue(cfg Config, d DayStats, now time.Time) bool {
	return cfg.AIEnabled && !cfg.NoAISummary && !cfg.NoRemarkPreview && !cfg.Paused && cfg.TelegramPersonal != "" &&
		len(d.Arrived) > 0 && inWatchWindow(now, cfg) && !inWatchWindow(now.Add(nightLead), cfg)
}

// pick: thuần — câu dùng cho tổng kết. write = phải viết câu mới; skip = không kèm lời bình.
func (p nightPlan) pick(key string, xe, kien int) (text string, write, skip bool) {
	switch {
	case p.Key != key:
		return "", true, false
	case p.State == nightSkip:
		return "", false, true
	case p.State == nightOK && p.Text != "":
		return p.Text, false, false
	case p.State == nightWait && p.Text != "" && p.Xe == xe && p.Kien == kien:
		return p.Text, false, false
	}
	return "", true, false
}

// nightClose: tổng kết lấy câu rồi khoá lại.
func nightClose(key string) nightPlan {
	remarkMu.Lock()
	defer remarkMu.Unlock()
	if night.Key == key {
		night.SummaryOK = true
	}
	return night
}

// nightSet: đổi câu / trạng thái khi tổng kết chưa gửi. false = trễ rồi.
func nightSet(key string, st nightState, text string, avoid []string) bool {
	remarkMu.Lock()
	defer remarkMu.Unlock()
	if night.Key != key || night.SummaryOK {
		return false
	}
	night.State, night.Text, night.Avoid = st, text, avoid
	return true
}

// nightLoop: mỗi phút xem đã tới giờ gửi duyệt chưa (vòng quét có lúc ngủ lâu hơn 10 phút nên không dựa vào nó).
func nightLoop(stop <-chan struct{}) {
	t := time.NewTicker(nightTick)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			safeRun("duyệt lời bình", func() { nightCheck(loadCfg(), loadSeen().Day, now) })
		}
	}
}

// nightCheck: tới giờ và hôm nay chưa gửi duyệt → viết câu, gửi chủ app.
func nightCheck(cfg Config, d DayStats, now time.Time) {
	if !nightDue(cfg, d, now) {
		return
	}
	key, sum := dayKey(dayOf(d, now)), daySums(d)
	remarkMu.Lock()
	if night.Key == key {
		remarkMu.Unlock()
		return
	}
	night = nightPlan{Key: key, State: nightWriting, Xe: sum.Xe, Kien: sum.Kien}
	remarkMu.Unlock()

	rd := remarkSample(cfg, d, now)
	rd.Facts = withDayWx(cfg, rd.Facts, rd.Day, now)
	r, who, why := writeRemark(cfg, rd.Facts, rd.Avoid, now)
	if r == "" || !nightSet(key, nightWait, r, rd.Avoid) { // không viết được → tổng kết tự viết lại lúc gửi
		return
	}
	dr := remarkDraft{remarkDay: rd, Text: r, Who: who, Why: why, Night: cfg.watchTo()}
	text, markup := remarkCard(dr, remarkPut(dr, now), "")
	p := tgSendParams(cfg.TelegramPersonal, 0, text) // có chuông: anh chỉ có ít phút để chọn
	p["reply_markup"] = markup
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[ai] Gửi duyệt lời bình lỗi: %v", err)
	}
}

// previewCommand: /loibinh duyet [bat|tat].
func previewCommand(args []string) (string, bool) {
	if len(args) == 0 || foldVi(args[0]) != "duyet" {
		return "", false
	}
	if len(args) > 1 {
		if v := foldVi(args[1]); v == "bat" || v == "tat" {
			if err := updateCfg(func(c *Config) { c.NoRemarkPreview = v == "tat" }); err != nil {
				return "❌ Chưa lưu được cài đặt: " + esc(err.Error()), true
			}
		}
	}
	if loadCfg().NoRemarkPreview {
		return "🌙 Duyệt lời bình trước tổng kết: <b>tắt</b> — bot tự viết và gửi luôn.\nBật: <code>/loibinh duyet bat</code>", true
	}
	return "🌙 Duyệt lời bình trước tổng kết: <b>bật</b> — 10 phút trước giờ nghỉ em gửi anh xem, không bấm gì thì em tự gửi.\nTắt: <code>/loibinh duyet tat</code>", true
}

func nightNote(d remarkDraft) string {
	return strings.TrimSpace("Anh không bấm gì thì em tự gửi câu này kèm tổng kết, sau " + d.Night + ".")
}
