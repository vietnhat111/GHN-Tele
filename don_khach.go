package main

// 📦👤 /don MÃ trong chat riêng chủ app (2.131.0): thông tin đơn kèm tên khách, bấm nút thì số điện thoại hiện ngay trong tin đó.
// Giữ đúng quy tắc của khach.go: chỉ chủ app, chỉ chat riêng, mỗi lần 1 mã, không lưu, tin tự xoá sau khachLife.
// Không lấy được tên thì vẫn hiện thông tin đơn, bỏ dòng khách, không báo lỗi.

import (
	"strings"
	"time"
)

const donKhachPrefix = "kd:" // nút «Hiện số điện thoại» dưới tin /don

// donKhachCode: thuần — tin này có được kèm thông tin khách không; được thì trả mã đơn.
func donKhachCode(cfg Config, t chatTarget, owner bool, args []string) string {
	if !owner || cfg.TelegramPersonal == "" || t.chat != cfg.TelegramPersonal {
		return ""
	}
	if codes, _, err := intemArgs(args); err == nil && len(codes) == 1 {
		return codes[0]
	}
	return ""
}

// donWithKhach: thuần — chèn dòng khách ngay dưới dòng đầu.
func donWithKhach(order, name, tel string) string {
	who := "👤 " + esc(name)
	if tel != "" {
		who += " · 📞 " + phoneLink(tel)
	}
	head, rest, more := strings.Cut(order, "\n")
	if more {
		rest = "\n" + rest
	}
	return head + "\n" + who + rest + "\n<i>Tin tự xoá sau 10 phút.</i>"
}

// sendDonCard: gửi thông tin đơn, kèm tên khách khi lấy được.
func sendDonCard(cfg Config, t chatTarget, code string) {
	aiWG.Add(1)
	safeGo("don", func() {
		defer aiWG.Done()
		cfg, now := freshCfg(cfg), time.Now()
		d, err := donGet(cfg, code, true, now)
		if err != nil {
			_ = sendTelegramAt(cfg, t, "⚠️ <b>"+esc(code)+"</b>: "+esc(err.Error()), true)
			return
		}
		html := donText(d, cfg.LocationID)
		name, _, err := khachGet(cfg, code, false, now)
		if err != nil {
			_ = sendTelegramAt(cfg, t, html, true)
			return
		}
		sendSecretMsg(cfg, t, donWithKhach(html, name, ""), kb([]btn{{"📞 Hiện số điện thoại", donKhachPrefix + code}, {"🏠 Hiện địa chỉ", khachAddrPre + code}}), false, now) // chủ app cần chụp màn hình /don (2.134.1)
	})
}

// donCardCallback: bấm nút → sửa chính tin đó, thêm số điện thoại.
func donCardCallback(cfg Config, cb *tgCallback, answer func(string)) {
	chat := rawIDString(cb.Message.Chat.ID)
	code := donKhachCode(cfg, chatTarget{chat: chat}, isOwner(cfg, cb.From), []string{strings.TrimPrefix(cb.Data, donKhachPrefix)})
	if code == "" {
		answer(khachPrivate)
		return
	}
	aiWG.Add(1)
	safeGo("don", func() {
		defer aiWG.Done()
		cfg, now := freshCfg(cfg), time.Now()
		d, err := donGet(cfg, code, true, now)
		if err != nil {
			answer("⚠️ " + err.Error())
			return
		}
		name, tel, err := khachGet(cfg, code, true, now)
		switch {
		case err != nil:
			answer("⚠️ " + err.Error())
			return
		case tel == "":
			answer("GHN không cho xem số của đơn này")
			return
		}
		answer("")
		if err := tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": chat, "message_id": cb.Message.MessageID,
			"text": donWithKhach(donText(d, cfg.LocationID), name, tel), "parse_mode": "HTML",
			"reply_markup": kb([]btn{{"🏠 Hiện địa chỉ", khachAddrPre + code}})}); err != nil {
			logf("[don] Hiện số điện thoại lỗi: %v", err)
		}
	})
}
