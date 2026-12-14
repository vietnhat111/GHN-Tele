package main

import (
	"testing"
	"time"
)

func TestChatMood(t *testing.T) {
	for text, want := range map[string]string{
		"Xong 5đ 😁😁":            "👏",
		"hahaha":                "🤣",
		"kkkk chết cười":        "🤣",
		"Cảm ơn anh nha":        "🙏",
		"tks bro":               "🙏",
		"Mệt quá trời":          "🫡",
		"Trúng rồi anh em ơi!":  "🎉",
		"hết hàng rồi, về thôi": "👏",
		"😂":                     "🤣",
		"Xe MT tới chưa":        "",
		"Mai 50 đ thui":         "",
		"/backlog":              "",
		"":                      "",
		"Nó mệt mỏi lắm nhưng ráng làm":                    "🫡",
		"dọn mới xong khu A":                               "👏",
		"Mình muốn bàn chuyện chia ca tuần sau nghiêm túc": "",
		"xe mới tới":                                       "",
		"cuối ngày rồi":                                    "",
		"dài 3 mét":                                        "",
		"xong chưa anh?":                                   "",
		"chưa xong đâu":                                    "",
		"Mệt mỏi quá":                                      "🫡",
		"buồn cười ghê":                                    "🤣",
	} {
		if got := chatMood(text); got != want {
			t.Errorf("%q → %q, muốn %q", text, got, want)
		}
	}
	long := ""
	for i := 0; i < 60; i++ {
		long += "haha "
	}
	if chatMood(long) != "" {
		t.Error("tin quá dài thì không thả")
	}
}

func TestChatReactGate(t *testing.T) {
	roll := 0
	g := &chatReactGate{roll: func() int { return roll }}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	if !g.allow("A", now) {
		t.Fatal("lần đầu phải được")
	}
	if g.allow("A", now.Add(10*time.Minute)) {
		t.Error("cùng người trong 30 phút không được")
	}
	if !g.allow("A", now.Add(31*time.Minute)) {
		t.Error("sau 30 phút phải được")
	}
	roll = 99
	if g.allow("B", now) {
		t.Error("xác suất không trúng thì không thả")
	}
	roll = 0
	for i := 0; i < 20; i++ {
		g.allow(string(rune('C'+i)), now)
	}
	if g.count != chatReactPerDay {
		t.Errorf("cả nhóm tối đa %d/ngày, đếm %d", chatReactPerDay, g.count)
	}
	if !g.allow("Z", now.Add(24*time.Hour)) {
		t.Error("qua ngày mới phải đếm lại")
	}
}

func TestMaybeChatReactSkips(t *testing.T) {
	cfg := Config{TelegramChat: "-100", TelegramToken: "t"}
	msg := func(chat string, text string, bot bool) *tgIncoming {
		m := &tgIncoming{Text: text, From: &tgUser{ID: []byte("7"), IsBot: bot}}
		m.Chat.ID = []byte(chat)
		return m
	}
	chatGate = &chatReactGate{roll: func() int { return 0 }}
	defer func() { chatGate = &chatReactGate{roll: func() int { return 0 }} }()
	now := time.Now()
	for name, c := range map[string]struct {
		cfg Config
		m   *tgIncoming
	}{
		"chat riêng":           {cfg, msg("123", "haha", false)},
		"tin của bot":          {cfg, msg("-100", "haha", true)},
		"đang tắt":             {Config{TelegramChat: "-100", NoChatReact: true}, msg("-100", "haha", false)},
		"nhóm hỏi mới trả lời": {Config{TelegramChat: "-100", AskOnly: true}, msg("-100", "haha", false)},
		"không khớp kiểu câu":  {cfg, msg("-100", "xe tới chưa", false)},
	} {
		maybeChatReact(c.cfg, c.m, now)
		if chatGate.count != 0 {
			t.Errorf("%s: không được thả", name)
			chatGate.count = 0
		}
	}
}
