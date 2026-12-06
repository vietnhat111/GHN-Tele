package main

// 🚚 Sticker xe tải động gửi kèm tin "XE ĐÃ ĐẾN KHO" (không chuông).
// Mặc định: sticker xe tải động có sẵn trong app (truck.webm); chủ app gửi sticker khác vào chat riêng để đổi,
// gõ /stickergoc để quay về sticker có sẵn.
// Bật / tắt: /caidat → 📣 Tin vào nhóm → 🚚 Sticker xe tải động.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"strconv"
	"sync"
	"time"
)

//go:embed truck.webm
var truckWebm []byte // sticker xe tải động tự vẽ (512x512, 2,5 giây, VP9 có nền trong)

var stickerMu sync.Mutex

func stickerMsg() outMsg { return outMsg{Sticker: true, Quiet: true, Kind: "xetai"} }

// uploadSticker: gửi sticker xe tải có sẵn trong app (tải lên lần đầu), nhớ mã Telegram trả về để lần sau khỏi tải lại.
func uploadSticker(c Config, t chatTarget) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", t.chat)
	_ = w.WriteField("disable_notification", "true")
	if t.thread > 0 {
		_ = w.WriteField("message_thread_id", strconv.Itoa(t.thread))
	}
	fw, _ := w.CreateFormFile("sticker", "xe-tai.webm")
	_, _ = fw.Write(truckWebm)
	_ = w.Close()
	req, _ := http.NewRequest("POST", tgBase+"/bot"+c.TelegramToken+"/sendSticker", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			Sticker tgSticker `json:"sticker"`
		} `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	if id := r.Result.Sticker.FileID; id != "" {
		cur := loadCfg()
		cur.BuiltinSticker = id
		_ = saveCfg(cur)
	}
	return nil
}

func sendArrivalSticker(c Config, m outMsg) {
	targets := m.To
	if targets == nil {
		targets = c.targetsFor(m.Kind)
	}
	if len(targets) == 0 {
		return
	}
	stickerMu.Lock()
	defer stickerMu.Unlock()
	for _, t := range targets {
		id := c.ArrivalSticker
		if id == "" {
			id = loadCfg().BuiltinSticker
		}
		if id == "" {
			if err := uploadSticker(c, t); err != nil {
				logf("[sticker] Tải sticker xe tải lên %s lỗi: %v", t.chat, err)
			}
			continue
		}
		p := map[string]interface{}{"chat_id": t.chat, "sticker": id, "disable_notification": true}
		if t.thread > 0 {
			p["message_thread_id"] = t.thread
		}
		res, err := tgCallResult(c.TelegramToken, "sendSticker", p)
		if err == nil {
			var r struct {
				ID int64 `json:"message_id"`
			}
			if json.Unmarshal(res, &r) == nil {
				rememberDel(c, "xetai", t.chat, r.ID, time.Now())
			}
		}
		if err != nil {
			logf("[sticker] Gửi tới %s lỗi: %v", t.chat, err)
			if c.ArrivalSticker == "" && isPermanent(err) {
				cur := loadCfg() // mã sticker hỏng → lần sau tải lại sticker có sẵn
				cur.BuiltinSticker = ""
				_ = saveCfg(cur)
			}
		}
	}
}

// setArrivalSticker: chủ app gửi sticker trong chat riêng.
func setArrivalSticker(s *tgSticker) string {
	c := loadCfg()
	c.ArrivalSticker = s.FileID
	if err := saveCfg(c); err != nil {
		return "❌ Không lưu được: " + esc(err.Error())
	}
	kind := "tĩnh"
	if s.IsAnimated || s.IsVideo {
		kind = "động"
	}
	msg := "✅ Đã chọn sticker " + esc(s.Emoji) + " (" + kind + ") gửi kèm tin 🟠 XE ĐÃ ĐẾN KHO (không chuông)."
	if !c.groupAllows("xetai") {
		msg += "\n⚠️ Sticker đang tắt — bật ở /caidat → 📣 Tin vào nhóm → 🚚 Sticker xe tải động."
	}
	return msg
}
