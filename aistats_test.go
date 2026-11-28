package main

import (
	"strings"
	"testing"
	"time"
)

func TestAIStatsReportAndQuota(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	cfg := Config{GeminiKey: "x", GeminiDaily: 10, ClaudeDaily: 5}
	y := time.Date(2026, 11, 28, 21, 0, 0, 0, time.Local)
	for i := 0; i < 7; i++ {
		aiRecordCall("gemini", aiUsage{In: 3000, Out: 200}, i != 0, y)
		aiRecordUser([]string{"Hiếu", "Duy", "Hiếu"}[i%3], y)
	}
	aiRecordCall("claude", aiUsage{In: 5000, Out: 800}, true, y)

	today := y.Add(3 * time.Hour) // 00:00 ngày 29
	txt, ok := aiReportYesterday(cfg, today)
	if !ok {
		t.Fatal("qua nửa đêm phải có báo cáo hôm qua")
	}
	for _, w := range []string{"28/11", "Gemini: <b>7</b>/10", "lỗi 1", "Claude: <b>1</b>/5", "7 câu hỏi từ 2 người", "Hiếu 5"} {
		if !strings.Contains(txt, w) {
			t.Errorf("thiếu %q:\n%s", w, txt)
		}
	}
	if _, again := aiReportYesterday(cfg, today); again {
		t.Error("báo cáo mỗi ngày 1 lần")
	}
	week := aiWeekText(cfg, today)
	if !strings.Contains(week, "Gemini 7 lượt · Claude 1 lượt") || !strings.Contains(week, "29/11 (hôm nay)") {
		t.Errorf("thống kê 7 ngày:\n%s", week)
	}
	if fmtTokens(1_500_000) != "1.5 triệu" || fmtTokens(27_000) != "27 nghìn" {
		t.Error("fmtTokens")
	}
}

func TestAIQuotaWarnOnce(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	now := time.Now()
	n0 := len(liveQueue)
	aiQuotaWatch("gemini", 7, 10, now) // < 80%
	aiQuotaWatch("gemini", 8, 10, now) // 80%
	aiQuotaWatch("gemini", 9, 10, now) // đã báo 80%
	aiQuotaWatch("gemini", 10, 10, now)
	aiQuotaWatch("gemini", 10, 10, now)
	deadline := time.Now().Add(2 * time.Second)
	for len(liveQueue)-n0 < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if got := len(liveQueue) - n0; got != 2 {
		t.Fatalf("báo 80%% 1 lần + hết lượt 1 lần, được %d", got)
	}
	var texts []string
	for i := 0; i < 2; i++ {
		m := <-liveQueue
		texts = append(texts, m.Text)
		if m.Kind != "aibaocao" {
			t.Error("chỉ gửi chủ app")
		}
	}
	all := strings.Join(texts, "\n")
	if !strings.Contains(all, "8/10") || !strings.Contains(all, "hết lượt") {
		t.Errorf("%s", all)
	}
}
