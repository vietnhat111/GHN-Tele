package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArrivalSticker(t *testing.T) {
	defer botTestDir(t)()
	stickerDef, stickerWarned = "", false
	stickerTried = stickerTried.AddDate(-1, 0, 0)
	var sent []map[string]interface{}
	setCalls := 0
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]interface{}
		_ = json.Unmarshal(b, &p)
		switch {
		case strings.HasSuffix(r.URL.Path, "/getStickerSet"):
			setCalls++
			_, _ = w.Write([]byte(`{"ok":true,"result":{"stickers":[{"file_id":"CAR","emoji":"🚗"},{"file_id":"TRUCK","emoji":"🚚","is_animated":true}]}}`))
		case strings.HasSuffix(r.URL.Path, "/sendSticker"):
			sent = append(sent, p)
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		}
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	cfg := Config{TelegramToken: "t", TelegramChat: "-100"}
	deliver(cfg, stickerMsg())
	deliver(cfg, stickerMsg())
	if len(sent) != 2 || sent[0]["sticker"] != "TRUCK" || sent[0]["chat_id"] != "-100" || sent[0]["disable_notification"] != true || setCalls != 1 {
		t.Fatalf("phải gửi sticker xe tải không chuông, tìm bộ sticker 1 lần: %v calls=%d", sent, setCalls)
	}
	// chủ app chọn sticker khác
	_ = saveCfg(cfg)
	if msg := setArrivalSticker(&tgSticker{FileID: "MINE", Emoji: "🚛", IsAnimated: true}); !strings.Contains(msg, "động") {
		t.Error(msg)
	}
	sent = nil
	deliver(loadCfg(), stickerMsg())
	if len(sent) != 1 || sent[0]["sticker"] != "MINE" {
		t.Fatalf("dùng sticker chủ app chọn: %v", sent)
	}
	// tắt trong /caidat
	c := loadCfg()
	c.GroupMsg = map[string]bool{"xetai": false}
	sent = nil
	deliver(c, stickerMsg())
	if len(sent) != 0 {
		t.Error("tắt thì không gửi")
	}
}
