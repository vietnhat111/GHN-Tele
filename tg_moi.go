package main

// 🧪 Tính năng mới của Telegram (2.140.0), cả ba đều có đường lui về cách cũ:
//   - nút có màu (Bot API 9.4): nút in màu xanh, nút bỏ / huỷ màu đỏ. Ứng dụng cũ bỏ qua, nút vẫn như trước.
//   - bảng (rich message, 10.1): sendRich. Telegram không nhận thì nơi gọi gửi chữ thường.
//   - tin riêng trong nhóm (ephemeral, 10.2): ephPhoto. Ảnh tem có thông tin khách nên Telegram phải xác nhận
//     «đây là tin riêng của đúng người đó»; không xác nhận thì xoá ngay, tắt tính năng, quay về gửi chat riêng.
// Lõi thuần: btnStyle, ephParams, ephResult, probePNG.

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"time"
)

const (
	styleMain = "primary" // xanh
	styleDrop = "danger"  // đỏ
)

// btnStyle: thuần — màu của nút theo chữ trên nút. "" = để mặc định.
func btnStyle(text string) string {
	switch {
	case strings.HasPrefix(text, "🗑"), strings.HasPrefix(text, "❌"):
		return styleDrop
	case strings.HasPrefix(text, "🖨 In thử"), strings.HasPrefix(text, "🖨 In tem"): // mục trong menu, không phải lệnh in tem này
		return ""
	case strings.HasPrefix(text, "🖨 In"):
		return styleMain
	}
	return ""
}

// sendRich: gửi 1 tin dạng rich message viết bằng HTML.
func sendRich(cfg Config, t chatTarget, html string, keys map[string]interface{}) error {
	p := map[string]interface{}{"chat_id": t.chat, "rich_message": map[string]interface{}{"html": html}, "disable_notification": true}
	if t.thread > 0 {
		p["message_thread_id"] = t.thread
	}
	if keys != nil {
		p["reply_markup"] = keys
	}
	return tgCall(cfg.TelegramToken, "sendRichMessage", p)
}

// ephParams: thuần — tham số «chỉ người này thấy».
func ephParams(user string) string {
	id, _ := strconv.ParseInt(user, 10, 64)
	b, _ := json.Marshal(map[string]int64{"receiver_user_id": id})
	return string(b)
}

// ephResult: thuần — Telegram có xác nhận đây là tin riêng của đúng người không. pub = số tin nếu nó lỡ thành tin thường.
func ephResult(raw json.RawMessage, user string) (eph, pub int64, ok bool) {
	var m struct {
		ID  int64 `json:"message_id"`
		Eph int64 `json:"ephemeral_message_id"`
		To  *struct {
			ID int64 `json:"id"`
		} `json:"receiver_user"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return 0, 0, false
	}
	ok = m.Eph > 0 && m.To != nil && user != "" && strconv.FormatInt(m.To.ID, 10) == user
	if !ok {
		return 0, m.ID, false
	}
	return m.Eph, 0, true
}

var errNotPrivate = errors.New("Telegram không gửi được dạng tin riêng")

var ephSend = tgPhotosRaw // test thay được

// ephPhoto: gửi 1 ảnh vào nhóm cho riêng 1 người, hẹn xoá sau life. Telegram không xác nhận là tin riêng → xoá ngay, báo errNotPrivate.
func ephPhoto(cfg Config, group chatTarget, user string, shot temShot, caption string, life time.Duration) error {
	if _, err := strconv.ParseInt(user, 10, 64); err != nil || user == "" {
		return errNotPrivate
	}
	to := chatTarget{chat: group.chat, thread: group.thread, secret: true, only: user}
	raw, err := ephSend(cfg.TelegramToken, to, []temShot{shot}, caption, nil)
	if err != nil {
		return err
	}
	eph, pub, ok := ephResult(raw, user)
	if !ok {
		if pub > 0 { // lỡ thành tin cả nhóm thấy: gỡ ngay
			if err := tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": group.chat, "message_id": pub}); err != nil {
				logf("[in] KHÔNG gỡ được ảnh vừa gửi nhầm vào nhóm: %v", err)
				rememberDelAfter(group.chat, pub, time.Minute, time.Now())
			}
		}
		return errNotPrivate
	}
	id, _ := strconv.ParseInt(user, 10, 64)
	delMu.Lock()
	saveDelLocked(append(loadDelLocked(), delItem{Chat: group.chat, ID: eph, At: time.Now().UnixMilli(), Mins: int(life / time.Minute), User: id}))
	delMu.Unlock()
	return nil
}

func ephDelete(c Config, x delItem) error {
	return tgCall(c.TelegramToken, "deleteEphemeralMessage", map[string]interface{}{"chat_id": x.Chat, "receiver_user_id": x.User, "ephemeral_message_id": x.ID})
}

// peekInGroup: 👀 Tem hiện ngay trong nhóm, chỉ người bấm thấy. false = không làm được, để cách cũ (chat riêng) lo.
func peekInGroup(cfg Config, p peek, answer func(string)) bool {
	shot, err := temGet(cfg, p.code)
	if err != nil {
		photoFree(p.key())
		answer("⚠️ Chưa xem được ảnh tem: " + err.Error())
		return true
	}
	caption := "👀 Tem <b>" + esc(p.code) + "</b>" + shot.tag() + "\n🔒 Chỉ mình thấy · 🧹 tự xoá sau 10 phút"
	switch err := ephPhoto(cfg, p.group, p.user, shot, caption, photoLife); {
	case err == nil:
		logf("[in] %s xem tem %s ngay trong nhóm", p.name, p.code)
		answer("👀 Ảnh tem ở ngay dưới, chỉ mình thấy.")
		return true
	case errors.Is(err, errNotPrivate):
		peekGroupOff(cfg, "Telegram không xác nhận ảnh tem là tin riêng")
	default:
		logf("[in] Ảnh tem riêng trong nhóm lỗi, gửi vào chat riêng: %v", err)
	}
	return false
}

// peekGroupOff: tin riêng không còn chắc → tắt, báo chủ app.
func peekGroupOff(cfg Config, why string) {
	if err := updateCfg(func(c *Config) { c.PeekGroup = false }); err != nil {
		logf("[in] Không tắt được ảnh tem trong nhóm: %v", err)
	}
	logf("[in] Tắt ảnh tem trong nhóm: %s", why)
	if cfg.TelegramPersonal != "" {
		_ = sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramPersonal}, "⚠️ "+esc(why)+" nên em đã gỡ ảnh, tắt «Ảnh tem hiện trong nhóm» và quay về gửi ảnh vào chat riêng. Bật lại: /caidat → 🧪 Tính năng mới.", true)
	}
}

// probePNG: thuần — ảnh thử vô hại (khung và 2 đường chéo), không có chữ hay thông tin gì.
func probePNG() []byte {
	const w, h, edge = 320, 200, 6
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.Gray{Y: 255}
			d := x * h / w
			if x < edge || y < edge || x >= w-edge || y >= h-edge || abs64(int64(y-d)) < 3 || abs64(int64(y-(h-1-d))) < 3 {
				c.Y = 0
			}
			img.SetGray(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func abs64(n int64) int64 { return max(n, -n) }
