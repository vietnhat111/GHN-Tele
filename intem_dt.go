package main

// 📱 Danh sách từ app GHN trên điện thoại (2.109.0): app in sang trạm in qua Bluetooth, trạm in đọc mã vạch rồi gửi mã về đây.
// Hiện danh sách kèm nút, bấm là vào hàng đợi, in tem gốc từ GHN. Chỉ có mã đơn, không có thông tin khách.

import (
	"strings"
	"time"

	"ghn-tele/inproto"
)

// phoneText: thuần — tin của trạm in → danh sách, chia khúc listMax. Số tem không đọc được ghi ở khúc cuối.
func phoneText(n inproto.Notice) (out []listText) {
	l := listText{Via: n.Text}
	for _, raw := range strings.Fields(n.Code) {
		c := orderCode(raw, true)
		if c == "" {
			l.Bad = append(l.Bad, raw)
			continue
		}
		if len(l.Codes) == listMax {
			out, l = append(out, l), listText{Via: n.Text}
		}
		l.Codes = append(l.Codes, c)
	}
	l.Miss = n.Miss
	return append(out, l)
}

func phoneListOpen(cfg Config, n inproto.Notice, now time.Time) {
	who := intemWho{chat: chatTarget{chat: cfg.TelegramPersonal}, name: n.Text}
	if cfg.PrintGroup && cfg.TelegramChat != "" { // anh em trong nhóm bấm được luôn
		who.chat, who.inTeam = chatTarget{chat: cfg.TelegramChat, thread: cfg.TelegramThread}, true
	}
	for _, l := range phoneText(n) {
		logf("[in] Điện thoại gửi %d mã, %d tem không đọc được", len(l.Codes), l.Miss)
		text := "📱 Điện thoại <b>" + esc(n.Text) + "</b> gửi sang nhưng không có mã đơn nào."
		if len(l.Codes) > 0 {
			text = listOpen(cfg, who, l, false, false, now)
		}
		if text != "" {
			if err := sendTelegramAt(cfg, who.chat, text, true); err != nil {
				logf("[in] Báo danh sách từ điện thoại: %v", err)
			}
		}
	}
}
