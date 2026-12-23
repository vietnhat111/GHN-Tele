package main

// Tổng kết cuối ngày có lời bình của AI: số liệu vẫn do app tính (chắc chắn đúng),
// AI chỉ viết thêm 2–3 dòng nhận xét theo giọng đã chọn. AI lỗi / chậm → gửi tổng kết như cũ.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// tổng kết không gấp: chờ Gemini nghĩ kỹ + thử lại; quá giờ thì gửi không lời bình
var summaryAIWait = 170 * time.Second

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
	tot.Facts = summaryFacts(cfg, d, now, past) + remarkMood(day, tot.Bl, prevBl, loadRoster())
	recordDay(day, tot) // lưu để các ngày sau so sánh (kiện, backlog) + tổng kết tuần
	if !cfg.AIEnabled || cfg.NoAISummary {
		return base
	}
	tot.Facts = withDayWx(cfg, tot.Facts, day, now)
	recordDay(day, tot)
	plan := nightClose(dayKey(day)) // câu chủ app đã duyệt / đang chờ duyệt
	text, write, skip := plan.pick(dayKey(day), tot.Xe, tot.Kien)
	if skip {
		return base
	}
	if !write {
		tot.Remark = text
		recordDay(day, tot)
		return withRemark(base, text)
	}
	avoid := recentRemarks(past)
	if plan.Key == dayKey(day) && len(plan.Avoid) > 0 {
		avoid = plan.Avoid // gồm cả câu anh vừa bỏ
	}
	ch := make(chan string, 1)
	safeGo("lời bình tổng kết", func() { ch <- summaryRemark(cfg, tot.Facts, avoid, now) })
	select {
	case r := <-ch:
		if r != "" {
			tot.Remark = r
			recordDay(day, tot)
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
	remarkMinWord = 12 // ngắn hơn là kiểu điện tín («Sáng dồn, tối ập. Ăn cơm nhé.»)
)

// cleanRemark: gỡ ngoặc kép, ** và "!!" thay vì loại cả câu (AI hay bọc chữ trong ngoặc kép).
func cleanRemark(r string) string {
	r = strings.NewReplacer("**", "", "“", "", "”", "", "\"", "", "«", "", "»", "", "!!!", "!", "!!", "!").Replace(r)
	r = strings.Join(strings.Fields(r), " ")
	if m := remarkDa.FindString(r); m != "" { // lời bình không trả lời ai → bỏ "Dạ" mở đầu
		r = fixReplyStart(r[len(m):])
	}
	return r
}

var remarkDa = regexp.MustCompile(`^(?:Dạ|dạ)(?:\s*[,.!…]+\s*|\s+)(?:thưa\s+)?`)

func remarkOK(r string) bool {
	low := strings.ToLower(r)
	for _, bad := range []string{"avg", "kpi", "total", "pcs", "\n-", "•", "!!", "đã vất vả", "ngủ ngon", "tuyệt vời", "không gian", "tắt đèn", "hít thở", "chịu tải", "mai nghỉ", "mai được nghỉ", "rồi chừ"} { // + câu sáo rỗng → bắt viết lại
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
	return nums <= remarkMaxNums && len(strings.Fields(r)) >= remarkMinWord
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
