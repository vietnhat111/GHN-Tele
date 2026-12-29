package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Đúng thao tác của chủ app lúc 11:27 ngày 29/12: trả lời vào câu giỡn rồi gõ /day kèm ý.
func TestTeachByReply(t *testing.T) {
	f, cfg := setupAI(t)
	chat := tgChat{ID: json.RawMessage("-100"), Type: "supergroup"}
	send := func(who, text string, to *tgIncoming) string {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user(who), Chat: chat, ReplyTo: to}, time.Now())
		aiWG.Wait() // lời dạy đọc ở luồng nền; AI trả lời lạ thì nhớ nguyên văn
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sent[len(f.sent)-1]
	}
	joke := &tgIncoming{MessageID: 8, Text: "Hết nước chấm luôn 🤣", From: user("7")}
	if s := send("42", "/day đây là câu giỡn, không phải hỏi mã đơn", joke); !strings.Contains(s, "Đã học (mục 1): Hết nước chấm luôn 🤣 → <b>đây là câu giỡn, không phải hỏi mã đơn</b>") {
		t.Error(s)
	}
	if s := send("7", "/day x y", joke); strings.Contains(s, "Đã học") || len(loadDict()) != 1 {
		t.Error("người khác dạy thì phải chờ duyệt:", s)
	}
	mine := &tgIncoming{MessageID: 7, Text: "Dạ em đây", From: &tgUser{ID: json.RawMessage("999"), IsBot: true}}
	if s := send("42", "/day câu giỡn", mine); !strings.Contains(s, "câu của anh em") {
		t.Error("trả lời vào câu của bot thì chỉ lại:", s)
	}
	if s := send("42", "/day Quảng Bình = QB", joke); !strings.Contains(s, "Quảng Bình → <b>QB</b>") {
		t.Error("có dấu = thì vẫn dạy như cũ:", s)
	}
	d := loadDict()
	if len(d) != 2 || !d[0].Say || d[1].Say {
		t.Fatalf("%+v", d)
	}
	for said, want := range map[string]bool{"het nuoc cham luon": true, "bot ơi hết nước chấm luôn á!": true, "hết nước rồi": false} {
		if sayJoke(said, d) != want || strings.Contains(hueNote(said, said, d), "Ý CẢ CÂU") != want {
			t.Error(said)
		}
	}
	if q := applyDict(applyTaught("hết nước chấm luôn", d), d); q != "hết nước chấm luôn" {
		t.Error("chỉ để hiểu, không được thay chữ trong câu:", q)
	}
	if s := dictList(); !strings.Contains(s, "💬") || !strings.Contains(dictAIText(), "câu «Hết nước chấm luôn 🤣»: đây là câu giỡn") {
		t.Error(s)
	}
}

func TestSayMatchShort(t *testing.T) {
	a := alias{From: "căng cực", To: "câu giỡn", Say: true}
	if !a.sayMatch("Căng cực!") || a.sayMatch("xe hôm nay căng cực kỳ") || a.sayMatch("căng cực luôn") {
		t.Error("câu ngắn phải trùng cả câu")
	}
}
