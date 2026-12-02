package main

// Tổng kết cuối ngày có lời bình của AI: số liệu vẫn do app tính (chắc chắn đúng),
// AI chỉ viết thêm 2–3 dòng nhận xét theo giọng đã chọn. AI lỗi / chậm → gửi tổng kết như cũ.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

var summaryAIWait = 25 * time.Second

func summaryWithAI(cfg Config, d DayStats, now time.Time) string {
	base := summaryMsg(cfg, d, now)
	if !cfg.AIEnabled || cfg.NoAISummary {
		return base
	}
	ch := make(chan string, 1)
	safeGo("lời bình tổng kết", func() { ch <- summaryRemark(cfg, d, now) })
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

// summaryFacts: số liệu trong ngày dạng chữ cho AI đọc.
func summaryFacts(cfg Config, d DayStats, now time.Time) string {
	pkg, maxPkg := 0, 0
	for _, n := range d.Arrived {
		pkg += n
		if n > maxPkg {
			maxPkg = n
		}
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Ngày: %s %s\nXe vào kho: %d\nTổng kiện: %d\n", weekdayVi(now), now.Format("02/01/2006"), len(d.Arrived), pkg))
	if len(d.Arrived) > 1 {
		b.WriteString(fmt.Sprintf("Xe nhiều kiện nhất: %d kiện\n", maxPkg))
	}
	var mins []int
	for _, m := range d.Done {
		if m >= 0 {
			mins = append(mins, m)
		}
	}
	if len(d.Done) > 0 {
		b.WriteString(fmt.Sprintf("Bàn giao xong: %d/%d xe\n", len(d.Done), len(d.Arrived)))
	}
	if len(mins) > 0 {
		sort.Ints(mins)
		sum := 0
		for _, m := range mins {
			sum += m
		}
		b.WriteString(fmt.Sprintf("Bàn giao trung bình: %d phút/xe (nhanh nhất %d, lâu nhất %d)\n", sum/len(mins), mins[0], mins[len(mins)-1]))
	}
	if cfg.lateMin() > 0 {
		b.WriteString(fmt.Sprintf("Xe bị báo trễ: %d\n", d.Late))
	}
	if d.Stuck > 0 {
		b.WriteString(fmt.Sprintf("Xe kẹt bàn giao lâu: %d\n", d.Stuck))
	}
	b.WriteString(fmt.Sprintf("Xe còn ở danh sách sắp đến: %d\n", d.LastUp))
	return b.String()
}

func summaryRemark(cfg Config, d DayStats, now time.Time) string {
	sys := tonePrompt(cfg) + "\n\nBạn là trợ lý của nhóm kho GHN. Nhiệm vụ lúc này: viết LỜI BÌNH cuối ngày cho bản tổng kết."
	prompt := "[SỐ LIỆU HÔM NAY — do hệ thống tính, đã hiện đầy đủ ngay phía trên lời bình]\n" + summaryFacts(cfg, d, now) +
		"\nViết lời bình 2–3 câu ngắn (tối đa 45 chữ) cho anh em trong nhóm: nhận xét ngày làm việc dựa trên số liệu " +
		"(đông hay vắng, bàn giao nhanh hay chậm, có trễ không), kèm lời cảm ơn / động viên / chúc nghỉ ngơi hợp với giọng điệu. " +
		"QUY TẮC: không lặp lại nguyên bảng số; chỉ được nhắc con số có ở trên, không thêm số hay sự việc khác; không chê trách cá nhân; " +
		"không mở đầu bằng \"Dạ\"; không dùng ký hiệu ** hay gạch đầu dòng; viết liền một đoạn."
	u := &aiUsage{}
	ans, who, err := aiAnswer(cfg, aiRequest{System: sys, Prompt: prompt, MaxToken: 300, Usage: u}, "", "", now)
	if err != nil {
		logf("[ai] Lời bình tổng kết lỗi: %v", err)
		return ""
	}
	ans = strings.Join(strings.Fields(strings.ReplaceAll(ans, "**", "")), " ")
	logf("[ai] %s viết lời bình tổng kết (%d ký tự)", who, len(ans))
	return clip(ans, 400)
}
