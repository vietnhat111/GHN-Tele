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
	GroupOnly  bool // chỉ gửi vào nhóm (chủ app đã có bản chi tiết riêng)
}

var msgKinds = []msgKind{
	{"moi", "🔵 Xe mới sắp đến", true, false, false},
	{"tangmanh", "🔥 Tăng mạnh số kiện (từ 50 kiện)", true, false, false},
	{"tre", "⏰ Xe trễ", true, false, false},
	{"den", "🟠 Xe đã đến kho", true, false, false},
	{"bangiao", "⏳ Kẹt bàn giao", true, false, false},
	{"xong", "✅ Bàn giao xong (1 dòng, không chuông)", false, true, false},
	{"mat", "❔ Chuyến biến mất", true, false, false},
	{"ca", "🕐 Tin đầu ca", true, false, false},
	{"tongket", "📊 Tổng kết ngày", true, false, false},
	{"nhactruc", "🔔 Nhắc lịch trực", true, false, false},
	{"batapp", "👀 Tin bật app / chạy tiếp", true, false, false},
	{"caidat", "⚙️ Đổi cài đặt, tạm dừng, app bị tắt", true, false, false},
	{"loidai", "📡 Mất kết nối GHN ≥ 5 phút", true, true, false},
	{"moinhom", "🆕 Tóm tắt bản mới (ngắn)", true, false, true},
	{"capnhat", "🆕 Lên bản mới — chi tiết", false, true, false},
	{"aibaocao", "🤖 Báo cáo dùng AI (lượt, cảnh báo hết lượt)", false, true, false},
	{"kythuat", "🔧 Kỹ thuật (lỗi ngắn, khởi động lại…)", false, true, false},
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
	if c.AskOnly {
		if allow, ok := c.askAllows(key); ok {
			return allow
		}
	}
	if v, ok := c.GroupMsg[key]; ok {
		return v
	}
	if key == "tangmanh" { // chưa chỉnh riêng → theo mục "đổi số kiện" cũ (đã bỏ khỏi /caidat từ 2.58.1)
		if v, ok := c.GroupMsg["doikien"]; ok {
			return v
		}
	}
	k, ok := kindInfo(key)
	return !ok || k.Group
}

// techTarget: nơi nhận tin kỹ thuật.
func (c Config) techTarget() (chatTarget, bool) {
	if c.TechChat != "" {
		return chatTarget{chat: c.TechChat, thread: c.TechThread}, true
	}
	if c.TelegramPersonal != "" {
		return chatTarget{chat: c.TelegramPersonal, thread: 0}, true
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
	if k.GroupOnly {
		if groupOK && c.TelegramChat != "" && c.notifyMode() != "personal" {
			return []chatTarget{{chat: c.TelegramChat, thread: c.TelegramThread}}
		}
		return nil
	}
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
			add(chatTarget{chat: c.TelegramChat, thread: c.TelegramThread}) // không có nơi nào khác → vẫn vào nhóm, không mất tin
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
	case "ghn": // mất kết nối GHN: đã ≥ 5 phút mới tới đây → báo nhóm
		return "loidai"
	case "auth", "session":
		if !since.IsZero() && now.Sub(since) >= time.Hour {
			return "loidai"
		}
	}
	return "kythuat"
}
