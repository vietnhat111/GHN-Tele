package main

import "strconv"

// 😀 Thả cảm xúc vào tin của bot theo tình hình xe (nhỏ, có hiệu ứng động lúc hiện, không tin mới, không chuông):
//   xe đến nhiều kiện 🔥 · vừa ⚡ · ít 😎 (xả stress) · không kiện 🥱
//   tăng mạnh số kiện 🤯 · xe trễ 😴 · kẹt bàn giao 🙈 · chuyến bị huỷ / biến mất 👏
// Bật/tắt + mốc "nhiều kiện": /caidat → 📣 Tin vào nhóm → 😀 Thả cảm xúc.

const defReactHot = 150

func (c Config) reactHot() int {
	if c.ReactHot > 0 {
		return c.ReactHot
	}
	return defReactHot
}

// moodEmoji: cảm xúc cho 1 tin ("" = không thả). Chỉ dùng biểu tượng cảm xúc chuẩn của Telegram.
func (c Config) moodEmoji(mood string, kien int) string {
	if c.NoReact {
		return ""
	}
	switch mood {
	case "den":
		hot := c.reactHot()
		switch {
		case kien >= hot:
			return "🔥"
		case kien >= hot/3:
			return "⚡"
		case kien > 0:
			return "😎"
		default:
			return "🥱"
		}
	case "tangmanh":
		return "🤯"
	case "tre":
		return "😴"
	case "ket":
		return "🙈"
	case "huy":
		return "👏"
	}
	return ""
}

// reactTo: thả 1 cảm xúc vào tin (hiệu ứng lớn). Lỗi (nhóm tắt cảm xúc đó…) thì bỏ qua.
func reactTo(c Config, chat string, msgID int64, emoji string) {
	p := map[string]interface{}{"chat_id": chat, "message_id": msgID, "is_big": true,
		"reaction": []map[string]string{{"type": "emoji", "emoji": emoji}}}
	if err := tgCall(c.TelegramToken, "setMessageReaction", p); err != nil {
		logf("[telegram] Không thả được %s vào tin %d (%s): %v", emoji, msgID, chat, err)
	}
}

func reactSummary(c Config) string {
	if c.NoReact {
		return "⬜ tắt"
	}
	h := c.reactHot()
	return "🔥 ≥" + strconv.Itoa(h) + " kiện · ⚡ ≥" + strconv.Itoa(h/3) + " · 😎 ít · 🥱 0 kiện · 🤯 tăng mạnh · 😴 trễ · 🙈 kẹt · 👏 huỷ"
}
