package main

// 🚚 Sticker xe tải động gửi kèm tin "XE ĐÃ ĐẾN KHO" (không chuông).
// Mặc định lấy xe tải trong bộ emoji động của Telegram; chủ app gửi sticker khác vào chat riêng để đổi.
// Bật / tắt: /caidat → 📣 Tin vào nhóm → 🚚 Sticker xe tải động.

import (
	"encoding/json"
	"sync"
	"time"
)

var stickerSets = []string{"AnimatedEmojies"}
var stickerEmojis = []string{"🚚", "🚛", "🚐", "🛻"}

var (
	stickerMu     sync.Mutex
	stickerDef    string
	stickerTried  time.Time
	stickerWarned bool
)

func stickerMsg() outMsg { return outMsg{Sticker: true, Quiet: true, Kind: "xetai"} }

// defaultSticker: tìm sticker xe tải động trong bộ emoji động của Telegram (nhớ lại, 6 tiếng thử lại 1 lần nếu không thấy).
func defaultSticker(c Config) string {
	stickerMu.Lock()
	defer stickerMu.Unlock()
	if stickerDef != "" || time.Since(stickerTried) < 6*time.Hour {
		return stickerDef
	}
	stickerTried = time.Now()
	for _, set := range stickerSets {
		res, err := tgCallResult(c.TelegramToken, "getStickerSet", map[string]interface{}{"name": set})
		if err != nil {
			logf("[sticker] Không đọc được bộ %s: %v", set, err)
			continue
		}
		var r struct {
			Stickers []tgSticker `json:"stickers"`
		}
		if json.Unmarshal(res, &r) != nil {
			continue
		}
		for _, e := range stickerEmojis {
			for _, s := range r.Stickers {
				if s.Emoji == e || s.Emoji == e+"\ufe0f" {
					stickerDef = s.FileID
					logf("[sticker] Dùng %s trong bộ %s", e, set)
					return stickerDef
				}
			}
		}
	}
	return ""
}

func sendArrivalSticker(c Config, m outMsg) {
	targets := m.To
	if targets == nil {
		targets = c.targetsFor(m.Kind)
	}
	if len(targets) == 0 {
		return
	}
	id := c.ArrivalSticker
	if id == "" {
		id = defaultSticker(c)
	}
	if id == "" {
		stickerMu.Lock()
		warn := !stickerWarned
		stickerWarned = true
		stickerMu.Unlock()
		if warn {
			_ = sendKind(c, "kythuat", "🚚 Chưa tìm được sticker xe tải động mặc định.\nGửi 1 sticker xe tải (động) vào chat riêng với bot — bot sẽ dùng sticker đó kèm tin xe đến kho.")
		}
		return
	}
	for _, t := range targets {
		p := map[string]interface{}{"chat_id": t.chat, "sticker": id, "disable_notification": true}
		if t.thread > 0 {
			p["message_thread_id"] = t.thread
		}
		if err := tgCall(c.TelegramToken, "sendSticker", p); err != nil {
			logf("[sticker] Gửi tới %s lỗi: %v", t.chat, err)
			if c.ArrivalSticker == "" && isPermanent(err) {
				stickerMu.Lock()
				stickerDef, stickerTried = "", time.Time{} // mã sticker hỏng → tìm lại
				stickerMu.Unlock()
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
