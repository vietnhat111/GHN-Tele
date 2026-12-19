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
	groups := tonSummaryGroups(cfg, now)
	var prevBl *blTotals
	if n := len(past); n > 0 && past[n-1].Day == day.AddDate(0, 0, -1).Format("2006-01-02") {
		prevBl = past[n-1].Bl
	}
	base := summaryMsgFull(cfg, d, now, past, loadRoster(), tonDaily(groups, prevBl))
	tot := totalsOf(d)
	tot.Bl = blOf(groups)
	recordDay(day, tot) // lưu để các ngày sau so sánh (kiện, backlog) + tổng kết tuần
	if !cfg.AIEnabled || cfg.NoAISummary {
		return base
	}
	ch := make(chan string, 1)
	safeGo("lời bình tổng kết", func() { ch <- summaryRemark(cfg, d, now, past) })
	select {
	case r := <-ch:
		if r != "" {
			return withRemark(base, r)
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
	if s.Kien > 0 && s.Bulky > 0 {
		b.WriteString(fmt.Sprintf("Cồng kềnh chiếm %d%% số kiện\n", s.Bulky*100/s.Kien))
	}
	if cfg.lateMin() > 0 && d.Late > 0 {
		b.WriteString(fmt.Sprintf("Xe đến trễ: %d\n", d.Late))
	}
	if s.Xe > 0 && s.Pend > 0 {
		b.WriteString(fmt.Sprintf("Còn %d xe chưa bàn giao xong\n", s.Pend))
	}
	if y := yesterdayLine(dayTotals{Xe: s.Xe, Kien: s.Kien}, dayOf(d, now), past); y != "" {
		b.WriteString(strings.NewReplacer("↕️ ", "", "<b>", "", "</b>", "").Replace(y) + "\n")
	}
	if c := compareLine(dayTotals{Xe: s.Xe, Kien: s.Kien}, past); c != "" {
		b.WriteString(strings.TrimPrefix(c, "📈 ") + "\n")
	}
	if sp := shiftSplitLines(cfg, d); sp != "" { // ca nào dồn xe, ca nào thưa — chất liệu cho lời bình
		b.WriteString("Chia theo ca:\n" + strings.NewReplacer("<b>", "", "</b>", "").Replace(sp))
	}
	if s.Xe > 1 && s.TopKien > 0 {
		top := d.Routes[s.TopCode]
		if blank(top) {
			top = s.TopCode
		}
		b.WriteString(fmt.Sprintf("Xe nặng nhất: tuyến %s, %d kiện\n", top, s.TopKien))
	}
	return b.String()
}

// remarkOK: lời bình phải là câu nói chuyện tiếng Việt, không liệt kê lại số liệu / viết tắt tiếng Anh.
const (
	remarkMaxNums = 3 // lời bình được nhắc tối đa bấy nhiêu con số (trước 2.62.3 là 2 — chặn quá chặt, nhiều tối không có lời bình)
	remarkTries   = 3
)

// cleanRemark: gỡ ngoặc kép, ** và "!!" thay vì loại cả câu (AI hay bọc chữ trong ngoặc kép).
func cleanRemark(r string) string {
	r = strings.NewReplacer("**", "", "“", "", "”", "", "\"", "", "«", "", "»", "", "!!!", "!", "!!", "!").Replace(r)
	return strings.Join(strings.Fields(r), " ")
}

func remarkOK(r string) bool {
	low := strings.ToLower(r)
	for _, bad := range []string{"avg", "kpi", "total", "pcs", "\n-", "•", "!!", "đã vất vả", "ngủ ngon", "tuyệt vời", "không gian", "tắt đèn", "hít thở"} { // + câu sáo rỗng → bắt viết lại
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
	return nums <= remarkMaxNums && len([]rune(r)) >= 15
}

func summaryRemark(cfg Config, d DayStats, now time.Time, past []dayTotals) string {
	sys := tonePrompt(cfg) + "\n\nBạn là một người trong nhóm kho GHN, đứng cùng anh em cả ngày. Nhiệm vụ lúc này: viết LỜI BÌNH cuối ngày — " +
		"một nhận xét ngắn của người tinh ý, đọc lên thấy đúng là ngày hôm nay chứ không phải ngày nào cũng dùng được."
	prompt := "[TÌNH HÌNH HÔM NAY — bảng số đã hiện đầy đủ ngay phía trên lời bình]\n" + summaryFacts(cfg, d, now, past) +
		"\nViết lời bình 1–2 câu NGẮN (tối đa 30 chữ) bằng tiếng Việt đời thường, như anh em trong kho nhắn nhau.\n" +
		"CÁCH VIẾT: chọn MỘT chi tiết đáng nói nhất của riêng hôm nay (ca nào dồn xe, ca nào thưa, một tuyến nặng hẳn, hàng cồng kềnh nhiều, " +
		"đông hay vắng hơn mọi ngày, ngày cuối tuần…) rồi nói về nó như người chứng kiến: cụ thể, nhẹ nhàng, có chút quan sát riêng. " +
		"Câu kết khép lại ngày làm việc một cách tự nhiên, ấm vừa đủ — ghi nhận công sức mà không tâng bốc, không hô khẩu hiệu.\n" +
		"NÓI THẬT, KHÔNG VẼ CẢNH: chỉ nói điều suy ra được từ số liệu ở trên. Không tả không gian, ánh đèn, hơi thở, cảm xúc của ai; " +
		"không ẩn dụ, không văn thơ, không chữ trong ngoặc kép kiểu «đè», «gánh». Ví dụ ĐẠT: «Hôm nay gần hết là hàng cồng kềnh, riêng tuyến Quảng Bình đã hơn hai trăm kiện. Anh em bốc nặng rồi, nghỉ cho lại sức.» " +
		"Ví dụ KHÔNG ĐẠT: «không gian bỗng chật hơn», «hít thở nhẹ trước khi tắt đèn».\n" +
		"TRÁNH: câu sáo rỗng dùng ngày nào cũng được («cảm ơn anh em đã vất vả», «chúc anh em ngủ ngon», «cố gắng lên», «một ngày tuyệt vời»); " +
		"dấu chấm than liên tiếp; quá một biểu tượng cảm xúc; giọng quảng cáo hay giọng sếp huấn thị.\n" +
		"QUY TẮC: KHÔNG đọc lại bảng số (nhiều nhất nhắc 1 con số nổi bật); không viết tắt tiếng Anh (avg, KPI…); " +
		"không thêm số hay sự việc không có ở trên; KHÔNG nhắc chuyện bàn giao nhanh hay chậm; không chê trách cá nhân; không mở đầu bằng \"Dạ\"; " +
		"không dùng ** hay gạch đầu dòng; viết liền một đoạn. Kể cả giọng nghiêm túc cũng phải là câu nói chuyện đủ ý, không cộc lốc."
	for try := 0; try < remarkTries; try++ {
		u := &aiUsage{}
		ans, who, err := aiAnswer(cfg, aiRequest{System: sys, Prompt: prompt, MaxToken: 300, Usage: u}, "", "", now)
		if err != nil {
			logf("[ai] Lời bình tổng kết lỗi: %v", err)
			return ""
		}
		ans = cleanRemark(ans)
		if remarkOK(ans) {
			logf("[ai] %s viết lời bình tổng kết (%d ký tự)", who, len(ans))
			return clip(ans, 400)
		}
		logf("[ai] Lời bình tổng kết chưa đạt (%q) → viết lại", clip(ans, 80))
		prompt += "\nLần trước bạn viết chưa đạt (liệt kê số, viết tắt hoặc dùng câu sáo rỗng). Viết lại: một quan sát cụ thể về hôm nay, lời lẽ bình thường."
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

// sleepMark: đầu dòng "bot nghỉ" ở cuối tổng kết (summaryMsgFull thêm khi không theo dõi cả ngày).
const sleepMark = "\n\n😴 "

// withRemark: chèn lời bình vào TRƯỚC dòng "😴 Bot nghỉ…", dòng đó nằm ngay dưới lời bình (không dòng trống).
func withRemark(base, remark string) string {
	line := "\n\n💬 <i>" + esc(remark) + "</i>"
	if i := strings.LastIndex(base, sleepMark); i >= 0 {
		return base[:i] + line + "\n" + strings.TrimPrefix(base[i:], "\n\n")
	}
	return base + line
}
