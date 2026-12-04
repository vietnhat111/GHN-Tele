package main

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArrivalSticker(t *testing.T) {
	defer botTestDir(t)()
	var sentIDs []string
	uploads := 0
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/sendSticker") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
			return
		}
		ct, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if ct == "multipart/form-data" {
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				p, err := mr.NextPart()
				if err != nil {
					break
				}
				if p.FormName() == "sticker" {
					b, _ := io.ReadAll(p)
					if len(b) != len(truckWebm) || p.FileName() != "xe-tai.webm" {
						t.Errorf("tải sticker sai: %d byte", len(b))
					}
				}
				if p.FormName() == "disable_notification" {
					b, _ := io.ReadAll(p)
					if string(b) != "true" {
						t.Error("sticker phải không chuông")
					}
				}
			}
			uploads++
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"sticker":{"file_id":"BUILTIN","emoji":"🚚","is_video":true}}}`))
			return
		}
		var p map[string]interface{}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &p)
		sentIDs = append(sentIDs, p["sticker"].(string))
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":2}}`))
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	cfg := Config{TelegramToken: "t", TelegramChat: "-100", GroupMsg: map[string]bool{"xetai": true}}
	_ = saveCfg(cfg)
	if len(truckWebm) < 10000 || len(truckWebm) > 256*1024 {
		t.Fatalf("sticker có sẵn phải 10KB–256KB (giới hạn Telegram): %d", len(truckWebm))
	}
	deliver(cfg, stickerMsg())
	deliver(loadCfg(), stickerMsg())
	if uploads != 1 || len(sentIDs) != 1 || sentIDs[0] != "BUILTIN" || loadCfg().BuiltinSticker != "BUILTIN" {
		t.Fatalf("lần đầu tải lên, lần sau dùng mã đã nhớ: uploads=%d ids=%v", uploads, sentIDs)
	}
	if msg := setArrivalSticker(&tgSticker{FileID: "MINE", Emoji: "🚛", IsAnimated: true}); !strings.Contains(msg, "động") {
		t.Error(msg)
	}
	sentIDs = nil
	deliver(loadCfg(), stickerMsg())
	if len(sentIDs) != 1 || sentIDs[0] != "MINE" {
		t.Fatalf("dùng sticker chủ app chọn: %v", sentIDs)
	}
	c := loadCfg()
	c.GroupMsg = map[string]bool{"xetai": false}
	sentIDs = nil
	deliver(c, stickerMsg())
	if len(sentIDs) != 0 {
		t.Error("tắt thì không gửi")
	}
}
