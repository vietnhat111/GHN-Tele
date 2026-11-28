package main

// Phân loại tin & chọn nơi nhận.
//   • Tin công việc (xe đến, trễ, kẹt…) → nhóm (bật/tắt từng loại trong /caidat) + chat riêng nếu chế độ "cả hai".
//   • Tin kỹ thuật (cập nhật, lỗi, khởi động lại…) → chat riêng chủ app (hoặc nhóm kỹ thuật /kythuat);
//     vào nhóm kho chỉ khi bật trong /caidat.

import (
	"time"
)

type msgKind struct {
	Key, Label string
	Group      bool // mặc định có đăng vào nhóm
	Tech       bool // tin kỹ thuật → luôn tới chủ app
}

var msgKinds = []msgKind{
	{"moi", "🔵 Xe mới sắp đến", true, false},
	{"doikien", "🔄 Đổi số kiện", true, false},
	{"tre", "⏰ Xe trễ", true, false},
	{"den", "🟠 Xe đã đến kho", true, false},
	{"bangiao", "⏳ Kẹt bàn giao", true, false},
	{"mat", "❔ Chuyến biến mất", true, false},
	{"ca", "🕐 Tin đầu ca", true, false},
	{"tongket", "📊 Tổng kết ngày", true, false},
	{"batapp", "👀 Tin bật app / chạy tiếp", true, false},
	{"caidat", "⚙️ Đổi cài đặt, tạm dừng, app bị tắt", true, false},
	{"loidai", "⚠️ Mất kết nối ≥ 1 giờ", true, true},
	{"capnhat", "🆕 Lên bản mới", false, true},
	{"kythuat", "🔧 Kỹ thuật (lỗi ngắn, khởi động lại…)", false, true},
}

func kindInfo(key string) (msgKind, bool) {
	for _, k := range msgKinds {
		if k.Key == key {
			return k, true
		}
	}
	return msgKind{}, false
}

// groupAllows: loại tin này có được đăng vào nhóm kho không.
func (c Config) groupAllows(key string) bool {
	if v, ok := c.GroupMsg[key]; ok {
		return v
	}
	k, ok := kindInfo(key)
	return !ok || k.Group
}

// techTarget: nơi nhận tin kỹ thuật.
func (c Config) techTarget() (chatTarget, bool) {
	if c.TechChat != "" {
		return chatTarget{c.TechChat, c.TechThread}, true
	}
	if c.TelegramPersonal != "" {
		return chatTarget{c.TelegramPersonal, 0}, true
	}
	return chatTarget{}, false
}

// targetsFor: nơi nhận theo loại tin. kind rỗng = như cũ (mọi nơi theo chế độ báo).
func (c Config) targetsFor(kind string) []chatTarget {
	base := c.targets()
	if kind == "" {
		return base
	}
	k, _ := kindInfo(kind)
	groupOK := c.groupAllows(kind)
	var out []chatTarget
	add := func(t chatTarget) {
		for _, x := range out {
			if x.chat == t.chat {
				return
			}
		}
		out = append(out, t)
	}
	for _, t := range base {
		if t.chat == c.TelegramChat && !groupOK {
			continue
		}
		if k.Tech && t.chat == c.TelegramPersonal && c.TechChat != "" {
			continue // tin kỹ thuật đã chuyển sang nhóm kỹ thuật
		}
		add(t)
	}
	if k.Tech {
		if t, ok := c.techTarget(); ok {
			add(t)
		} else if c.TelegramChat != "" {
			add(chatTarget{c.TelegramChat, c.TelegramThread}) // không có nơi nào khác → vẫn vào nhóm, không mất tin
		}
	}
	return out
}

func (m outMsg) as(kind string) outMsg { m.Kind = kind; return m }

// sendKind: gửi ngay (không qua hàng đợi) tới nơi nhận của loại tin.
func sendKind(c Config, kind, text string) error {
	_, errs := sendTelegramTo(c, c.targetsFor(kind), text, false)
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// alertKind: lỗi kết nối / SESSION kéo dài ≥ 1 giờ thì nhóm cũng cần biết (bot đang "mù").
func alertKind(key string, since, now time.Time) string {
	switch key {
	case "auth", "ghn", "session":
		if !since.IsZero() && now.Sub(since) >= time.Hour {
			return "loidai"
		}
	}
	return "kythuat"
}
