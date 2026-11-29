package main

import (
	"strings"
	"testing"
)

func TestFixReplyStart(t *testing.T) {
	for in, want := range map[string]string{
		"ạ, em đã hiểu ý rồi ạ 😄": "Dạ, em đã hiểu ý rồi ạ 😄",
		"ạ ơi, ngủ thôi nè":        "Dạ ơi, ngủ thôi nè",
		"hey đỗ ạ, bot chỉ…":       "Hey đỗ ạ, bot chỉ…",
		"Dạ em đây!":               "Dạ em đây!",
		"😄 ok anh":                 "😄 ok anh",
	} {
		if got := fixReplyStart(in); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
}

func TestTonePromptAndSettings(t *testing.T) {
	defer botTestDir(t)()
	_ = saveCfg(Config{})
	cfg := loadCfg()
	if cfg.toneLabel() != "😄 Vui đùa · Vừa" {
		t.Fatalf("mặc định phải là Vui đùa mức 2: %s", cfg.toneLabel())
	}
	if !strings.Contains(aiSystemPrompt(cfg), "không mở đầu câu trả lời bằng \"ạ\"") {
		t.Error("prompt phải dặn không mở đầu bằng ạ")
	}
	applyAISetting(cfg, "tone", "nghiem")
	applyAISetting(loadCfg(), "tonelvl", "3")
	cfg = loadCfg()
	p := aiSystemPrompt(cfg)
	if cfg.toneLabel() != "🎩 Nghiêm túc · Rất gọn" || !strings.Contains(p, "như báo cáo") || strings.Contains(p, "hay đùa") {
		t.Errorf("đổi giọng không vào prompt: %s", cfg.toneLabel())
	}
	txt, _ := toneView(cfg)
	if !strings.Contains(txt, "Nghiêm túc · Rất gọn") {
		t.Error("trang giọng điệu thiếu giọng hiện tại")
	}
	applyAISetting(cfg, "tone", "cute")
	if !strings.Contains(aiSystemPrompt(loadCfg()), "Siêu dễ thương") {
		t.Error("giữ mức 3 khi đổi kiểu")
	}
}
