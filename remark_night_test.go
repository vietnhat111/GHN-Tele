package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func nightCfg(cfg Config) Config {
	cfg.AIEnabled = true
	cfg.WatchFrom, cfg.WatchTo = "05:00", "21:00"
	cfg.GeminiKey, _ = sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.GeminiModel = "gemini-3.8-flash"
	return cfg
}

func TestNightDue(t *testing.T) {
	cfg := nightCfg(Config{TelegramPersonal: "42"})
	d := DayStats{Arrived: map[string]int{"A": 1}}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 24, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		h, m int
		want bool
	}{{20, 45, false}, {20, 55, true}, {21, 5, false}, {12, 0, false}, {4, 55, false}} {
		if nightDue(cfg, d, at(c.h, c.m)) != c.want {
			t.Errorf("%02d:%02d phải là %v", c.h, c.m, c.want)
		}
	}
	if nightDue(cfg, DayStats{}, at(20, 55)) {
		t.Error("ngày không xe thì khỏi duyệt")
	}
	for name, f := range map[string]func(*Config){
		"tắt duyệt": func(c *Config) { c.NoRemarkPreview = true }, "tắt lời bình": func(c *Config) { c.NoAISummary = true },
		"tắt AI": func(c *Config) { c.AIEnabled = false }, "chưa có chat riêng": func(c *Config) { c.TelegramPersonal = "" },
	} {
		c := cfg
		f(&c)
		if nightDue(c, d, at(20, 55)) {
			t.Error(name)
		}
	}
}

func TestNightPick(t *testing.T) {
	p := nightPlan{Key: "k", Text: "câu", Xe: 4, Kien: 500}
	for _, c := range []struct {
		name        string
		st          nightState
		key         string
		kien        int
		text        string
		write, skip bool
	}{
		{"không bấm gì", nightWait, "k", 500, "câu", false, false},
		{"không bấm, có thêm xe", nightWait, "k", 600, "", true, false},
		{"đã chọn, có thêm xe", nightOK, "k", 600, "câu", false, false},
		{"không kèm", nightSkip, "k", 500, "", false, true},
		{"đang viết câu khác", nightWriting, "k", 500, "", true, false},
		{"ngày khác", nightOK, "hôm sau", 500, "", true, false},
	} {
		p.State = c.st
		if tx, w, s := p.pick(c.key, 4, c.kien); tx != c.text || w != c.write || s != c.skip {
			t.Errorf("%s: %q %v %v", c.name, tx, w, s)
		}
	}
}

// trọn luồng: gửi duyệt 1 lần → bấm nút → tổng kết dùng đúng câu / bỏ lời bình / trễ thì báo
func TestNightFlow(t *testing.T) {
	f, base := setupAI(t)
	f.gemText = remarkGood
	oldWx := dayWxFetch
	dayWxFetch = func(Config, time.Time) []hourWx { return nil }
	defer func() { dayWxFetch = oldWx; night = nightPlan{} }()
	cfg := nightCfg(base)
	now := time.Date(2026, 12, 24, 20, 55, 0, 0, time.Local)
	d := DayStats{From: now.Add(-15 * time.Hour).UnixMilli(), Arrived: map[string]int{"A": 155, "B": 360}}
	sent := func() []string { f.mu.Lock(); defer f.mu.Unlock(); return append([]string{}, f.sent...) }
	lastID := func() string {
		remarkMu.Lock()
		defer remarkMu.Unlock()
		for k := range remarkWait {
			return k
		}
		return ""
	}
	press := func(act string) string {
		toast := ""
		remarkCallback(cfg, &tgCallback{From: &tgUser{ID: json.RawMessage("42")}, Data: remarkPrefix + act + ":" + lastID(),
			Message: &tgIncoming{MessageID: 7, Chat: tgChat{ID: json.RawMessage("42")}}}, func(s string) { toast = s }, now)
		return toast
	}
	start := func() {
		remarkMu.Lock()
		night, remarkWait = nightPlan{}, map[string]remarkDraft{}
		remarkMu.Unlock()
		nightCheck(cfg, d, now)
	}
	start()
	nightCheck(cfg, d, now.Add(time.Minute))
	if s := sent(); len(s) != 1 || !strings.Contains(s[0], "Lời bình tối nay") || !strings.Contains(s[0], "không bấm gì") || !strings.Contains(s[0], remarkGood) {
		t.Fatalf("gửi duyệt đúng 1 lần: %q", s)
	}
	end := now.Add(10 * time.Minute)
	n := f.gemini
	if m := summaryWithAI(cfg, d, end); !strings.Contains(m, remarkGood) || f.gemini != n {
		t.Errorf("không bấm gì → dùng câu đã gửi, không gọi AI lại:\n%s", m)
	}
	if s := press("use"); !strings.Contains(s, "gửi rồi") {
		t.Error("bấm sau tổng kết:", s)
	}

	start()
	if s := press("skip"); !strings.Contains(s, "không kèm") {
		t.Error(s)
	}
	if m := summaryWithAI(cfg, d, end); strings.Contains(m, "💬") {
		t.Errorf("đã bấm không kèm:\n%s", m)
	}

	start()
	press("use")
	d2 := d
	d2.Arrived = map[string]int{"A": 155, "B": 360, "C": 90}
	n = f.gemini
	if m := summaryWithAI(cfg, d2, end); !strings.Contains(m, remarkGood) || f.gemini != n {
		t.Error("đã chọn thì dùng dù có thêm xe")
	}

	start()
	n = f.gemini
	summaryWithAI(cfg, d2, end)
	if f.gemini != n+1 {
		t.Error("chưa chọn mà có thêm xe → viết lại theo số mới")
	}
}

func TestPreviewCommand(t *testing.T) {
	_, cfg := setupAI(t)
	_ = cfg
	if r, ok := previewCommand([]string{"duyet", "tat"}); !ok || !strings.Contains(r, "<b>tắt</b>") || !loadCfg().NoRemarkPreview {
		t.Error(r)
	}
	if r, _ := previewCommand([]string{"duyệt", "bật"}); !strings.Contains(r, "<b>bật</b>") || loadCfg().NoRemarkPreview {
		t.Error(r)
	}
	if _, ok := previewCommand(nil); ok {
		t.Error("/loibinh trơn")
	}
}
