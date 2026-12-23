package main

import (
	"strings"
	"testing"
	"time"
)

func TestRemarkMood(t *testing.T) {
	day := time.Date(2026, 12, 23, 21, 0, 0, 0, time.Local)
	m := remarkMood(day, &blTotals{Deliver: 923}, &blTotals{Deliver: 914}, roster{})
	for _, w := range []string{"Ngày mai: ", "đêm Noel", "so với hôm qua: gần như nhau"} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	if strings.Contains(m, "Nhóm trực") || strings.Contains(m, "923") {
		t.Errorf("chưa khai lịch trực thì không nhắc; không đưa số tồn:\n%s", m)
	}
	if moreLess(100, 500) != "nhiều hơn" || moreLess(-100, 500) != "vơi bớt" || moreLess(5, 0) != "gần như nhau" {
		t.Error("moreLess")
	}
	if specialDay(day) != "" || specialDay(day.AddDate(0, 0, 8)) != "ngày cuối cùng của năm" {
		t.Error("specialDay")
	}
}

func TestRecentRemarksInPrompt(t *testing.T) {
	past := []dayTotals{{Remark: "cũ nhất"}, {}, {Remark: "b"}, {Remark: "c"}, {Remark: "d"}, {Remark: "e"}, {Remark: "mới nhất"}}
	r := recentRemarks(past)
	if len(r) != remarkAvoid || r[0] != "mới nhất" {
		t.Fatal(r)
	}
	if p := remarkPrompt("X", r); !strings.Contains(p, "- mới nhất") || strings.Contains(p, "cũ nhất") {
		t.Error("nhắc đúng mấy câu gần nhất")
	}
	if strings.Contains(remarkPrompt("X", nil), "MẤY BỮA TRƯỚC") {
		t.Error("chưa có câu cũ thì không nhắc")
	}
	// câu mẫu phải tự qua được bộ lọc
	for _, l := range strings.Split(remarkPrompt("X", nil), "\n") {
		if strings.HasPrefix(l, "- ") && !remarkOK(cleanRemark(l[2:])) {
			t.Errorf("câu mẫu không đạt: %s", l)
		}
	}
}

func TestRemarkUsesGeminiEvenWhenMarkedBad(t *testing.T) {
	f, cfg := setupAI(t)
	cfg.GeminiKey, _ = sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.ClaudeKey, _ = sealSecret("sk-ant-CLAUDE-test-key-1234567890")
	cfg.GeminiModel = "gemini-3.8-flash"
	aiMarkBad("gemini", time.Now()) // vừa lỗi tạm lúc chat
	r, who := writeRemark(cfg, "Xe vào kho: 4", nil, time.Now())
	if who != "Gemini" || r == "" || f.gemini != 1 || f.claude != 0 {
		t.Fatalf("lời bình phải do Gemini viết: who=%q r=%q gemini=%d claude=%d", who, r, f.gemini, f.claude)
	}
	if !strings.Contains(f.lastGem, `"thinkingLevel":"medium"`) {
		t.Error("lời bình được nghĩ kỹ hơn:", clip(f.lastGem, 200))
	}
	// Gemini hỏng hẳn → AI khác thay
	cfg.GeminiKey, _ = sealSecret("AIzaSAI-KEY-000000000000000000")
	if _, who := writeRemark(cfg, "Xe vào kho: 4", nil, time.Now()); who == "Gemini" || f.claude == 0 {
		t.Errorf("Gemini hỏng thì hỏi AI khác: %q claude=%d", who, f.claude)
	}
}

func TestRemarkSample(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 23, 21, 40, 0, 0, time.Local)
	if _, f, _ := remarkSample(Config{}, DayStats{}, now); f != "" {
		t.Error("chưa có ngày nào")
	}
	recordDay(now.AddDate(0, 0, -1), dayTotals{Xe: 3, Kien: 389, Remark: "câu hôm qua"})
	recordDay(now, dayTotals{Xe: 4, Kien: 571, Bulky: 500}) // lưu bởi bản cũ: không có Facts
	label, f, avoid := remarkSample(Config{}, DayStats{}, now)
	if label != "ngày 23/12" || !strings.Contains(f, "Tổng kiện: 571") || !strings.Contains(f, "đêm Noel") || len(avoid) != 1 {
		t.Errorf("sau tổng kết: %q %q %v", label, f, avoid)
	}
	recordDay(now, dayTotals{Xe: 4, Kien: 571, Facts: "DỮ KIỆN LƯU"})
	if _, f, _ := remarkSample(Config{}, DayStats{}, now); f != "DỮ KIỆN LƯU" {
		t.Error("dùng lại dữ kiện đã lưu:", f)
	}
	d := DayStats{From: now.UnixMilli(), Arrived: map[string]int{"E1": 50}}
	if label, _, _ := remarkSample(Config{}, d, now); !strings.Contains(label, "hôm nay") {
		t.Error("đang trong ngày thì bình ngày đang chạy:", label)
	}
}
