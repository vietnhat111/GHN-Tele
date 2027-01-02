package main

// 🎚 /in chinh (2.84.0): chỉnh lề, độ đậm, cỡ tem bằng nút, in thử tại chỗ. Lõi thuần nằm ở inproto/tune.go (trạm in dùng chung).
// 2.149.0: người ở trạm in cũng chỉnh được ở cửa sổ trạm; trạm gửi cài đặt mới về (DoTune), bot lưu (tuneFromStation).

import (
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	tunePrefix = "chinh:"
	tuneMinVer = "1.7.0" // bản trạm in biết chỉnh tem
)

func tuneText(t inproto.Tune) string {
	var b strings.Builder
	b.WriteString("🎚 <b>Chỉnh tem</b>\n")
	for _, l := range inproto.TuneLines(t) {
		b.WriteString(l[0] + ": <b>" + l[1] + "</b>\n")
	}
	if cut := inproto.TuneCut(t); cut != "" {
		b.WriteString("⚠️ Đang bị cắt " + cut + ". Bấm ➖ Nhỏ lại cho đủ tem.\n")
	}
	return b.String() + "Bấm rồi in thử, thấy vừa là xong, em đã lưu sẵn. Dịch tem thì em tự thu nhỏ vừa đủ để không mất mép. Chỉ áp dụng cho tem in qua em, không cho lệnh in từ phần mềm máy kho. Đầu in bị sọc mà mã vạch khó quét thì xoay 90°. Chỉnh được cả ở cửa sổ trạm in: Thêm… → Chỉnh tem."
}

func tuneKeys() map[string]interface{} {
	b := func(text, act string) btn { return btn{text, tunePrefix + act} }
	return kb(
		[]btn{b("⬅️ Trái", "trai"), b("➡️ Phải", "phai")},
		[]btn{b("⬆️ Lên", "len"), b("⬇️ Xuống", "xuong")},
		[]btn{b("🌕 Nhạt", "nhat"), b("🌑 Đậm", "dam")},
		[]btn{b("➖ Nhỏ lại", "nho"), b("➕ To ra", "to")},
		[]btn{b("🔄 Xoay 90°", "xoay")},
		[]btn{b("🖨 In thử", "thu"), b("↩️ Về gốc", "goc")})
}

func tuneSend(cfg Config) string {
	p := tgSendParams(cfg.TelegramPersonal, 0, tuneText(cfg.StationTune), true)
	p["reply_markup"] = tuneKeys()
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		return "⚠️ Chưa gửi được bảng chỉnh tem: " + esc(err.Error())
	}
	return ""
}

func tuneCallback(cfg Config, cb *tgCallback, answer func(string)) {
	chat := rawIDString(cb.Message.Chat.ID)
	if !isOwner(cfg, cb.From) || chat != cfg.TelegramPersonal {
		answer("🔒 Chỉ chủ app dùng được.")
		return
	}
	act := strings.TrimPrefix(cb.Data, tunePrefix)
	if act == "thu" {
		answer("🖨 Đang in thử…")
		safeGo("in thử tem", func() {
			_ = sendTelegramAt(cfg, chatTarget{chat: chat}, tuneTry(freshCfg(cfg)), true)
		})
		return
	}
	var before, after inproto.Tune
	known := false
	err := updateCfg(func(c *Config) { // đọc – sửa – ghi 1 lần khoá: bấm nhanh không mất nấc
		before = c.StationTune.Clamp()
		if after, known = inproto.TuneApply(c.StationTune, act); known {
			c.StationTune = after
		}
	})
	switch {
	case err != nil:
		answer("⚠️ Không lưu được")
		return
	case !known:
		answer("Nút cũ, anh gõ /in chinh lại nha.")
		return
	case before == after:
		answer("Tới mức cuối rồi anh.")
		return
	}
	answer("Đã lưu")
	if err := tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": chat, "message_id": cb.Message.MessageID,
		"text": tuneText(after), "parse_mode": "HTML", "reply_markup": tuneKeys()}); err != nil {
		logf("[in] Đổi bảng chỉnh tem lỗi: %v", err)
	}
}

// tuneTry: in trang thử với cài đặt đang lưu.
func tuneTry(cfg Config) string {
	if cfg.StationKey == "" {
		return "🖨 Chưa có trạm in. " + stationHelp
	}
	_, _, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if stationpkg.Newer(tuneMinVer, r.Ver) || r.Ver == "" {
		return "⬆️ Trạm in là bản cũ, chưa biết chỉnh tem.\n" + stationCommand(cfg, nil, true)
	}
	return stationCommand(cfg, []string{"thu"}, true)
}

// tuneFromStation: người ở trạm in vừa chỉnh tem → lưu. Chữ lạ thì bỏ qua.
func tuneFromStation(packed string) {
	t, ok := inproto.UnpackTune(packed)
	if !ok {
		logf("[in] Trạm in gửi cài đặt chỉnh tem lạ, bỏ qua")
		return
	}
	if err := updateCfg(func(c *Config) { c.StationTune = t }); err != nil {
		logf("[in] Không lưu được chỉnh tem từ trạm in: %v", err)
	}
}
