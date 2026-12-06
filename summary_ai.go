package main

// Tổng kết cuối ngày có lời bình của AI: số liệu vẫn do app tính (chắc chắn đúng),
// AI chỉ viết thêm 2–3 dòng nhận xét theo giọng đã chọn. AI lỗi / chậm → gửi tổng kết như cũ.

import (
	"fmt"
	"strings"
	"time"
)

var summaryAIWait = 25 * time.Second

func summaryWithAI(cfg Config, d DayStats, now time.Time) string {
	day := dayOf(d, now)
	past := pastTotals(day)
	base := summaryMsgWith(cfg, d, now, past)
	recordDay(day, totalsOf(d)) // lưu để các ngày sau so sánh + tổng kết tuần
	if !cfg.AIEnabled || cfg.NoAISummary {
		return base
	}
	ch := make(chan string, 1)
	safeGo("lời bình tổng kết", func() { ch <- summaryRemark(cfg, d, now, past) })
	select {
	case r := <-ch:
		if r != "" {
			return base + "\n\n💬 <i>" + esc(r) + "</i>"
		}
	case <-time.After(summaryAIWait):
		logf("[ai] Lời bình tổng kết quá %v → gửi tổng kết không lời bình", summaryAIWait)
	}
	return base
}

// summaryFacts: tình hình trong ngày dạng chữ cho AI đọc (nhận định, không bắt AI đọc lại số).
func summaryFacts(cfg Config, d DayStats, now time.Time, past []dayTotals) string {
	s := daySums(d)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Ngày: %s %s\nXe vào kho: %d · Tổng kiện: %d · Cồng kềnh: %d\n", weekdayVi(now), now.Format("02/01/2006"), s.Xe, s.Kien, s.Bulky))
	if s.Xe > 0 {
		b.WriteString(fmt.Sprintf("Bàn giao xong: %d/%d xe", s.Done, s.Xe))
		if s.TimedDone > 0 {
			b.WriteString(fmt.Sprintf(", trung bình %d phút (nhanh nhất %d, lâu nhất %d)", s.AvgMin, s.MinMin, s.MaxMin))
		}
		b.WriteString("\n")
	}
	if cfg.lateMin() > 0 {
		b.WriteString(fmt.Sprintf("Xe trễ: %d\n", d.Late))
	}
	if d.Stuck > 0 {
		b.WriteString(fmt.Sprintf("Xe kẹt bàn giao lâu: %d\n", d.Stuck))
	}
	if c := compareLine(dayTotals{Xe: s.Xe, Kien: s.Kien}, past); c != "" {
		b.WriteString(strings.TrimPrefix(c, "📈 ") + "\n")
	}
	return b.String()
}

// remarkOK: lời bình phải là câu nói chuyện tiếng Việt, không liệt kê lại số liệu / viết tắt tiếng Anh.
func remarkOK(r string) bool {
	low := strings.ToLower(r)
	for _, bad := range []string{"avg", "kpi", "total", "pcs", "\n-", "•"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	nums := 0
	for _, f := range strings.FieldsFunc(r, func(c rune) bool { return c < '0' || c > '9' }) {
		if f != "" {
			nums++
		}
	}
	return nums <= 2 && len([]rune(r)) >= 15
}

func summaryRemark(cfg Config, d DayStats, now time.Time, past []dayTotals) string {
	sys := tonePrompt(cfg) + "\n\nBạn là trợ lý của nhóm kho GHN. Nhiệm vụ lúc này: viết LỜI BÌNH cuối ngày, nói với anh em như người trong nhóm."
	prompt := "[TÌNH HÌNH HÔM NAY — bảng số đã hiện đầy đủ ngay phía trên lời bình]\n" + summaryFacts(cfg, d, now, past) +
		"\nViết lời bình 1–2 câu (tối đa 40 chữ) bằng tiếng Việt tự nhiên: NHẬN XÉT ngày hôm nay (đông hay vắng, " +
		"so với mọi ngày thế nào, bàn giao nhanh hay chậm, có trễ không) rồi cảm ơn / động viên / chúc nghỉ ngơi hợp giọng điệu. " +
		"QUY TẮC: KHÔNG đọc lại bảng số (nhiều nhất nhắc 1 con số nổi bật); không viết tắt tiếng Anh (avg, KPI…); " +
		"không thêm số hay sự việc không có ở trên; không chê trách cá nhân; không mở đầu bằng \"Dạ\"; " +
		"không dùng ** hay gạch đầu dòng; viết liền một đoạn. Kể cả giọng nghiêm túc cũng phải là câu nói chuyện đủ ý, không cộc lốc."
	for try := 0; try < 2; try++ {
		u := &aiUsage{}
		ans, who, err := aiAnswer(cfg, aiRequest{System: sys, Prompt: prompt, MaxToken: 300, Usage: u}, "", "", now)
		if err != nil {
			logf("[ai] Lời bình tổng kết lỗi: %v", err)
			return ""
		}
		ans = strings.Join(strings.Fields(strings.ReplaceAll(ans, "**", "")), " ")
		if remarkOK(ans) {
			logf("[ai] %s viết lời bình tổng kết (%d ký tự)", who, len(ans))
			return clip(ans, 400)
		}
		logf("[ai] Lời bình tổng kết chưa đạt (%q) → viết lại", clip(ans, 80))
		prompt += "\nLần trước bạn viết chưa đạt (liệt kê số / viết tắt). Viết lại thành câu nói chuyện bình thường."
	}
	return ""
}

// dayOf: ngày của phiên tổng kết (ngày bắt đầu quét).
func dayOf(d DayStats, now time.Time) time.Time {
	if d.From > 0 {
		return time.UnixMilli(d.From)
	}
	return now
}
