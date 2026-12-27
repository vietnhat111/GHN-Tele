package main

// 🎚 /in chinh (2.84.0): chỉnh lề, độ đậm, cỡ tem bằng nút, in thử tại chỗ. Lõi thuần: tuneApply, tuneText.

import (
	"fmt"
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	tunePrefix   = "chinh:"
	tuneStep     = 10 // 1 mm
	tuneZoomStep = 2
	tuneMinVer   = "1.7.0" // bản trạm in biết chỉnh tem
)

// tuneApply: thuần — bấm nút act thì cài đặt thành gì. ok=false: nút lạ.
// Dịch tem thì tự thu nhỏ vừa đủ để không mất mép; dịch về giữa thì to lại. Đã thu nhỏ hơn nữa bằng tay thì giữ nguyên.
func tuneApply(t inproto.Tune, act string) (inproto.Tune, bool) {
	t = t.Clamp()
	before := t
	switch act {
	case "trai":
		t.DX -= tuneStep
	case "phai":
		t.DX += tuneStep
	case "len":
		t.DY -= tuneStep
	case "xuong":
		t.DY += tuneStep
	case "nhat":
		t.Ink--
	case "dam":
		t.Ink++
	case "nho":
		t.Zoom -= tuneZoomStep
	case "to":
		t.Zoom += tuneZoomStep
	case "xoay":
		t.Rot++
	case "goc":
		t = inproto.Tune{}
	default:
		return t, false
	}
	if t = t.Clamp(); t.DX != before.DX || t.DY != before.DY {
		if room := tuneRoom(t); before.Zoom == tuneRoom(before) || t.Zoom > room {
			t.Zoom = room
		}
	}
	return t.Clamp(), true
}

const tunePaper = 800 // bề ngang tem, 0,1 mm

// tuneRoom: thuần — cỡ lớn nhất (%) mà dịch như t vẫn không mất mép.
func tuneRoom(t inproto.Tune) int {
	return (tunePaper - 2*max(t.DX, -t.DX, t.DY, -t.DY)) * 100 / tunePaper
}

// tuneCut: thuần — đang mất bao nhiêu mm ở mép nào. "" = không mất.
func tuneCut(t inproto.Tune) string {
	free := (100 - t.Zoom) * tunePaper / 200 // khoảng trống mỗi bên, 0,1 mm
	var l []string
	for _, e := range []struct {
		by   int
		side string
	}{{-t.DX, "trái"}, {t.DX, "phải"}, {-t.DY, "trên"}, {t.DY, "dưới"}} {
		if cut := e.by - free; cut >= tuneStep/2 {
			l = append(l, fmt.Sprintf("%d mm mép %s", (cut+tuneStep/2)/tuneStep, e.side))
		}
	}
	if len(l) == 0 {
		return ""
	}
	return "⚠️ Đang bị cắt " + strings.Join(l, ", ") + ". Bấm ➖ Nhỏ lại cho đủ tem.\n"
}

var tuneTurns = [4]string{"thẳng", "xoay 90°", "xoay 180°", "xoay 270°"}

func tuneText(t inproto.Tune) string {
	t = t.Clamp()
	side := func(v int, neg, pos string) string {
		switch {
		case v < 0:
			return fmt.Sprintf("%s %d mm", neg, -v/10)
		case v > 0:
			return fmt.Sprintf("%s %d mm", pos, v/10)
		}
		return "giữa"
	}
	ink := "vừa"
	if t.Ink < 0 {
		ink = fmt.Sprintf("nhạt %d nấc", -t.Ink)
	} else if t.Ink > 0 {
		ink = fmt.Sprintf("đậm %d nấc", t.Ink)
	}
	return "🎚 <b>Chỉnh tem</b>\n" +
		"Ngang: <b>" + side(t.DX, "sang trái", "sang phải") + "</b>\n" +
		"Dọc: <b>" + side(t.DY, "lên", "xuống") + "</b>\n" +
		"Độ đậm: <b>" + ink + "</b>\n" +
		fmt.Sprintf("Cỡ: <b>%d%%</b>\n", t.Zoom) +
		"Hướng: <b>" + tuneTurns[t.Rot] + "</b>\n" +
		tuneCut(t) +
		"Bấm rồi in thử, thấy vừa là xong, em đã lưu sẵn. Dịch tem thì em tự thu nhỏ vừa đủ để không mất mép. Chỉ áp dụng cho tem in qua em, không cho lệnh in từ phần mềm máy kho. Đầu in bị sọc mà mã vạch khó quét thì xoay 90°."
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
		if after, known = tuneApply(c.StationTune, act); known {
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
