package main

// /caidat — mọi cài đặt của chủ app bằng nút bấm (inline keyboard).
// Chỉ chủ app bấm được; người khác bấm sẽ được báo "chỉ chủ app".

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type btn struct{ Text, Data string }

func kb(rows ...[]btn) map[string]interface{} {
	var out [][]map[string]string
	for _, r := range rows {
		var row []map[string]string
		for _, b := range r {
			k := map[string]string{"text": b.Text, "callback_data": b.Data}
			if s := btnStyle(b.Text); s != "" {
				k["style"] = s
			}
			row = append(row, k)
		}
		out = append(out, row)
	}
	return map[string]interface{}{"inline_keyboard": out}
}

func tick(b bool) string {
	if b {
		return "✅"
	}
	return "⬜"
}

// pick: nút chọn giá trị, đánh dấu giá trị đang dùng.
func pick(label, data string, cur bool) btn {
	if cur {
		label = "● " + label
	}
	return btn{label, data}
}

func backRow() []btn { return []btn{{"⬅️ Quay lại", "cd:main"}} }

// settingsView: nội dung + bàn phím của từng trang cài đặt.
func settingsView(cfg Config, page string) (string, map[string]interface{}) {
	switch page {
	case "nhom":
		var b strings.Builder
		b.WriteString("📣 <b>TIN NÀO ĐƯỢC ĐĂNG VÀO NHÓM</b>\n")
		b.WriteString("Bấm để bật ✅ / tắt ⬜.\n")
		tt, _ := cfg.techTarget()
		where := "chat riêng của anh"
		if cfg.TechChat != "" {
			where = "nhóm kỹ thuật"
		}
		if tt.chat == "" {
			where = "(chưa có chat riêng — tin kỹ thuật vẫn vào nhóm)"
		}
		b.WriteString("Tin công việc tắt ở đây thì nhóm không nhận" + chatRiengNote(cfg) + ".\n")
		b.WriteString("Tin kỹ thuật (⚠️ 🆕 🔧) luôn gửi tới " + where + ".")
		b.WriteString("\n\n🤫 <b>Hỏi mới trả lời</b>: " + askLabel(cfg))
		if cfg.AskOnly {
			b.WriteString("\n<i>Bot vẫn ghi nhận xe nhưng IM LẶNG trong nhóm — chỉ đăng các loại anh bật ✅ bên dưới (mặc định không loại nào). " +
				"Tin 🟠 xe đến kho nếu bật chỉ còn 1 dòng không chuông. Chat riêng của anh vẫn nhận đầy đủ. " +
				"Anh em cần gì thì hỏi: “bot ơi xe ca 2 kiện ít hay nhiều”, “tài xế xe QB là ai”, “xe 19h30 mấy kiện”, hoặc /xe.</i>")
		}
		b.WriteString("\n\n💬 <b>AI nói lại câu trả lời về xe</b>: " + map[bool]string{true: "tắt — bot trả lời tức thì bằng câu tự ghép", false: "bật — đúng giọng đã cài, số liệu vẫn được kiểm; AI chậm thì dùng câu tự ghép"}[cfg.XePlain])
		var rows [][]btn
		rows = append(rows, []btn{pick("🤫 Hỏi mới trả lời", "cd:set:askonly:"+map[bool]string{true: "0", false: "1"}[cfg.AskOnly], cfg.AskOnly)})
		rows = append(rows, []btn{pick("💬 AI nói lại câu trả lời về xe", "cd:set:xeai:"+map[bool]string{true: "1", false: "0"}[cfg.XePlain], !cfg.XePlain)})
		for _, k := range msgKinds { // mỗi loại 1 dòng — điện thoại không bị cắt chữ
			rows = append(rows, []btn{{tick(cfg.groupAllows(k.Key)) + " " + k.Label, "cd:g:" + k.Key}})
		}
		b.WriteString("\n\n😀 <b>Thả cảm xúc theo tình hình xe</b> (nhỏ, có hiệu ứng, không chuông): " + reactSummary(cfg))
		rows = append(rows, []btn{pick("😀 Thả cảm xúc", "cd:set:react:"+map[bool]string{true: "1", false: "0"}[cfg.NoReact], !cfg.NoReact)})
		if !cfg.NoReact {
			var hr []btn
			for _, v := range []int{100, 150, 200, 300} {
				hr = append(hr, pick("🔥≥"+strconv.Itoa(v), "cd:set:reacthot:"+strconv.Itoa(v), cfg.reactHot() == v))
			}
			rows = append(rows, hr)
		}
		b.WriteString("\n\n🧹 <b>Tự dọn tin cũ</b>: " + autoDelLabel(cfg) + "\n<i>Xoá tin xe sắp đến, đổi kiện, trễ, kẹt, huỷ, đầu ca, nâng cấp, sticker, câu trả lời AI. " +
			"GIỮ tin 🟠 xe đã đến kho và 📊 tổng kết.</i>")
		dr := []btn{pick("Tắt", "cd:set:autodel:0", cfg.AutoDelHours <= 0)}
		for _, h := range delHourChoices {
			dr = append(dr, pick("🧹 "+strconv.Itoa(h)+"h", "cd:set:autodel:"+strconv.Itoa(h), cfg.AutoDelHours == h))
		}
		rows = append(rows, dr)
		rows = append(rows, []btn{{"↺ Về mặc định", "cd:g:reset"}}, backRow())
		return b.String(), kb(rows...)
	case "gio":
		cur := cfg.watchFrom() + "-" + cfg.watchTo()
		opts := []struct{ l, v string }{{"05:00–21:00", "05:00-21:00"}, {"04:00–22:00", "04:00-22:00"},
			{"05:00–23:00", "05:00-23:00"}, {"Cả ngày", "00:00-23:59"}}
		var row1, row2 []btn
		for i, o := range opts {
			b := pick(o.l, "cd:set:gio:"+o.v, cur == o.v)
			if i < 2 {
				row1 = append(row1, b)
			} else {
				row2 = append(row2, b)
			}
		}
		return "🕐 <b>KHUNG GIỜ THEO DÕI</b>\nHiện tại: <b>" + cfg.watchFrom() + "–" + cfg.watchTo() + "</b>\n" +
			"Ngoài khung app không quét; xe vào kho ngoài giờ được báo gộp đầu khung.\n" +
			"Giờ khác: gõ <code>/gio 05:30 22:00</code>", kb(row1, row2, backRow())
	case "ca":
		def := "05:00-08:00,11:00-14:00,18:00-21:00"
		cur := cfg.shiftsRaw()
		return "👥 <b>TIN ĐẦU CA</b>\nHiện tại: <b>" + esc(cur) + "</b>\n" +
				"Ca khác: gõ <code>/ca 06:00-14:00,14:00-22:00</code>",
			kb([]btn{pick("3 ca (mặc định)", "cd:set:ca:"+def, cur == def), pick("Tắt tin đầu ca", "cd:set:ca:tat", cfg.shiftsOff())}, backRow())
	case "tre":
		return numPage("⏰ <b>BÁO XE TRỄ</b>\nBáo khi xe quá giờ dự kiến bao nhiêu phút mà chưa vào kho.",
			"tre", cfg.lateMin(), []int{0, 15, 20, 30, 45, 60})
	case "bangiao":
		return numPage("⏳ <b>BÁO KẸT BÀN GIAO</b>\nBáo khi xe trong kho quá bao nhiêu phút chưa bàn giao xong.",
			"bangiao", cfg.handoverMin(), []int{0, 60, 90, 120, 180})
	case "quet":
		return numPage("🔁 <b>CHU KỲ QUÉT</b>\nQuét GHN mỗi bao nhiêu phút (có xe sắp tới thì tự quét nhanh hơn).",
			"quet", cfg.liveMin(), []int{2, 3, 5, 10, 15})
	case "capnhat":
		latest, checked, _, prepVer, _ := upd.snapshot()
		txt := "⬆️ <b>CẬP NHẬT APP</b>\nĐang chạy: <b>v" + version + "</b>\n"
		if latest.Version != "" && verLess(version, latest.Version) {
			txt += "Bản mới nhất: <b>v" + esc(latest.Version) + "</b>"
			if prepVer != "" {
				if cfg.approveOn() && !upd.isApproved() {
					txt += " (đã tải, <b>chờ anh duyệt</b>)"
				} else {
					txt += " (đã tải, chờ giờ cài)"
				}
			}
			txt += "\n"
		} else if !checked.IsZero() {
			txt += "Đã là bản mới nhất (kiểm tra lúc " + checked.Format("15:04") + ").\n"
		}
		txt += "Tự cập nhật: <b>" + map[bool]string{true: "BẬT", false: "TẮT"}[cfg.autoUpdateOn()] + "</b> (cài ngoài giờ theo dõi)\n" +
			"Duyệt trước khi cài: <b>" + map[bool]string{true: "BẬT", false: "TẮT"}[cfg.approveOn()] + "</b> (bot gửi nội dung bản mới, anh bấm mới cài)\n" +
			"📦 Hoặc gửi tệp <code>ghn-tele-x.y.z.ghnupd</code> vào chat riêng với bot để cài (chỉ nhận gói có chữ ký đúng)"
		return txt, kb(
			[]btn{pick("Tự cập nhật: bật", "cd:set:capnhat:bat", cfg.autoUpdateOn()), pick("tắt", "cd:set:capnhat:tat", !cfg.autoUpdateOn())},
			[]btn{pick("Duyệt trước: bật", "cd:set:duyet:1", cfg.approveOn()), pick("tắt", "cd:set:duyet:0", !cfg.approveOn())},
			[]btn{{"🔎 Kiểm tra & cài ngay", "cd:set:capnhat:ngay"}},
			[]btn{{"🆕 Bản này có gì mới", "cd:moi"}},
			backRow())
	case "kythuat":
		where := "chat riêng của anh"
		if cfg.TechChat != "" {
			where = "nhóm kỹ thuật (" + esc(cfg.TechChat) + ")"
		}
		return "🔧 <b>NƠI NHẬN TIN KỸ THUẬT</b>\nHiện tại: <b>" + where + "</b>\n" +
				"Muốn chuyển sang một nhóm khác: thêm bot vào nhóm đó rồi gõ <code>/kythuat</code> trong nhóm.",
			kb([]btn{pick("Về chat riêng", "cd:set:kythuat:tat", cfg.TechChat == "")}, backRow())
	case "ai":
		return aiSettingsView(cfg, time.Now())
	case "giong":
		return toneView(cfg)
	case "noinhan":
		m := cfg.notifyMode()
		return "📍 <b>NƠI NHẬN TIN CÔNG VIỆC</b>\nHiện tại: <b>" + cfg.groupLabel() + "</b>\n" +
				"Tin xe đến, trễ, kẹt… gửi tới đâu. (Tin kỹ thuật luôn tới chủ app.)",
			kb([]btn{pick("Nhóm", "cd:set:noinhan:group", m == "group"), pick("Chat riêng", "cd:set:noinhan:personal", m == "personal"),
				pick("Cả hai", "cd:set:noinhan:both", m == "both")}, backRow())
	case inPage:
		return inSettingsView(cfg)
	case donPage:
		return donSettingsView(cfg)
	case moiPage:
		return moiView(cfg)
	case donPageLog:
		return donLogView()
	case "hb":
		st := "⬜ Chưa bật"
		if cfg.HeartbeatURL != "" {
			st = "✅ Đang bật"
		}
		return heartbeatHelp + "\n\nTrạng thái: <b>" + st + "</b>",
			kb([]btn{{"💓 Nhập link", "cd:key:hb"}, {"🗑 Tắt", "cd:set:hb:off"}}, backRow())
	case "dung":
		return "⏸ <b>TẠM DỪNG BÁO XE?</b>\nApp vẫn chạy, chỉ không gửi tin. Bật lại sẽ bù các thay đổi trong lúc dừng.",
			kb([]btn{{"⏸ Có, tạm dừng", "cd:set:dung:1"}, {"Không", "cd:main"}})
	}
	// trang chính
	var b strings.Builder
	b.WriteString("⚙️ <b>CÀI ĐẶT — kho " + esc(cfg.LocationID) + "</b> · v" + version + "\n")
	state := "▶️ Đang báo"
	if cfg.Paused {
		state = "⏸ Đang TẠM DỪNG"
	}
	b.WriteString(state + "\n")
	b.WriteString("🕐 Khung giờ: " + cfg.watchFrom() + "–" + cfg.watchTo() + " · 👥 Ca: " + esc(cfg.shiftsRaw()) + "\n")
	b.WriteString("⏰ Báo trễ: " + minOrOff(cfg.lateMin()) + " · ⏳ Bàn giao: " + minOrOff(cfg.handoverMin()) + "\n")
	b.WriteString(fmt.Sprintf("🔁 Quét mỗi %d phút · ⬆️ Tự cập nhật: %s\n", cfg.liveMin(),
		map[bool]string{true: "bật", false: "tắt"}[cfg.autoUpdateOn()]))
	on := 0
	for _, k := range msgKinds {
		if cfg.groupAllows(k.Key) {
			on++
		}
	}
	b.WriteString(fmt.Sprintf("📣 Tin vào nhóm: %d/%d loại · 📍 Gửi tới: %s\n", on, len(msgKinds), cfg.groupLabel()))
	ai := "tắt"
	if cfg.AIEnabled {
		ai = "bật"
		if cfg.GeminiKey != "" {
			ai += " · Gemini"
		}
		if cfg.GroqKey != "" {
			ai += " · Groq"
		}
		if cfg.ClaudeKey != "" {
			ai += " · Claude"
		}
	}
	b.WriteString("🔎 Tra đơn: nhóm " + onOffVi(cfg.DonGroup) + " · số khách " + onOffVi(cfg.DonPhone) + "\n")
	b.WriteString("🧪 Tính năng mới: bảng " + onOffVi(cfg.RichTable) + " · ảnh tem trong nhóm " + onOffVi(cfg.PeekGroup) + "\n")
	b.WriteString("🤖 Trợ lý AI: " + ai)
	pause := btn{"⏸ Tạm dừng báo", "cd:dung"}
	if cfg.Paused {
		pause = btn{"▶️ Báo lại", "cd:set:dung:0"}
	}
	return b.String(), kb(
		[]btn{{"📣 Tin vào nhóm", "cd:nhom"}, {"📍 Nơi nhận tin", "cd:noinhan"}},
		[]btn{{"🖨 In tem", "cd:" + inPage}, {"🔎 Tra đơn", "cd:" + donPage}},
		[]btn{{"🤖 Trợ lý AI", "cd:ai"}, {"🧪 Tính năng mới", "cd:" + moiPage}},
		[]btn{{"🕐 Khung giờ", "cd:gio"}, {"👥 Tin đầu ca", "cd:ca"}},
		[]btn{{"⏰ Báo trễ", "cd:tre"}, {"⏳ Bàn giao", "cd:bangiao"}},
		[]btn{{"🔁 Chu kỳ quét", "cd:quet"}, {"⬆️ Cập nhật", "cd:capnhat"}},
		[]btn{{"🔧 Tin kỹ thuật", "cd:kythuat"}, {"🔒 Đổi PIN", "cd:key:pin1"}},
		[]btn{{"👤 Người quản lý", "cd:key:quanly"}, {"💓 Báo máy kho tắt", "cd:hb"}},
		[]btn{pause, {"✖️ Đóng", "cd:close"}},
	)
}

func chatRiengNote(cfg Config) string {
	if cfg.notifyMode() == "both" {
		return " (chat riêng của anh vẫn nhận đủ)"
	}
	return ""
}

func numPage(title, key string, cur int, opts []int) (string, map[string]interface{}) {
	var rows [][]btn
	var row []btn
	for _, n := range opts {
		l := strconv.Itoa(n) + " phút"
		if n == 0 {
			l = "Tắt"
		}
		row = append(row, pick(l, "cd:set:"+key+":"+strconv.Itoa(n), cur == n))
		if len(row) == 3 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, backRow())
	curS := strconv.Itoa(cur) + " phút"
	if cur <= 0 {
		curS = "tắt"
	}
	return title + "\nHiện tại: <b>" + curS + "</b>\nSố khác: gõ <code>/" + key + " N</code>", kb(rows...)
}

func openSettings(cfg Config, t chatTarget) {
	text, markup := settingsView(cfg, "main")
	p := tgSendParams(t.chat, t.thread, text, true)
	p["reply_markup"] = markup
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[bot] Gửi /caidat lỗi: %v", err)
	}
}

// applySetting: bấm nút đổi giá trị → (câu báo ngắn, tin báo nhóm).
func applySetting(cfg Config, key, val string, from *tgUser, now time.Time) (string, string) {
	base := cloneCfg(cfg) // bản lúc đầu lệnh — chỉ lưu những mục đổi so với bản này
	by := " (bởi " + esc(from.name()) + ")"
	switch key {
	case "gio":
		p := strings.SplitN(val, "-", 2)
		if len(p) == 2 {
			return runCommand(cfg, "gio", p, from, true, now)
		}
	case "ca", "tre", "bangiao", "quet", "capnhat":
		return runCommand(cfg, key, []string{val}, from, true, now)
	case "kythuat":
		cfg.TechChat, cfg.TechThread = "", 0
		_ = saveCfgEdit(base, cfg)
		return "✅ Tin kỹ thuật gửi về chat riêng", ""
	case "duyet":
		v := val == "1"
		cfg.UpdateApprove = &v
		_ = saveCfgEdit(base, cfg)
		if v {
			return "✅ Bản mới phải chờ anh duyệt mới cài", ""
		}
		return "⚡ Bản mới tự cài ngoài giờ, không cần duyệt", ""
	case "hb":
		cfg.HeartbeatURL = ""
		_ = saveCfgEdit(base, cfg)
		return "🗑 Đã tắt báo máy kho tắt — nhớ tắt check trên healthchecks.io để khỏi bị báo nhầm", ""
	case "dung":
		if val == "1" && !cfg.Paused {
			cfg.Paused = true
			_ = saveCfgEdit(base, cfg)
			return "⏸ Đã tạm dừng báo", "⏸ <b>Tạm dừng báo xe</b>" + by + " lúc " + now.Format("15:04") + "."
		}
		if val == "0" && cfg.Paused {
			cfg.Paused = false
			_ = saveCfgEdit(base, cfg)
			return "▶️ Đã báo lại", "▶️ <b>Báo xe trở lại</b>" + by + " lúc " + now.Format("15:04") + "."
		}
	}
	return "", ""
}

// handleCallback: xử lý bấm nút trong /caidat.
func handleCallback(cfg Config, cb *tgCallback, now time.Time) {
	base := cloneCfg(cfg) // bản lúc đầu lệnh — chỉ lưu những mục đổi so với bản này
	answer := func(text string) {
		p := map[string]interface{}{"callback_query_id": cb.ID}
		if text != "" {
			p["text"] = truncate(htmlToPlain(text), 190)
		}
		_ = tgCall(cfg.TelegramToken, "answerCallbackQuery", p)
	}
	if strings.HasPrefix(cb.Data, xeAskPrefix) && cb.Message != nil { // nút hỏi nhanh dưới câu "anh muốn hỏi xe nào?"
		chat := rawIDString(cb.Message.Chat.ID)
		if !allowedChat(cfg, chat) {
			answer("")
			return
		}
		if strings.HasPrefix(cb.Data, xeAskPrefix+topicBrief+":") { // nút dưới bảng gọn: sửa tin đang có
			answer("")
			xeBriefPress(cfg, cb, now)
			return
		}
		html := xeQuickAnswer(cfg, cb.Data, true, now)
		answer("")
		if html != "" {
			if cb.From != nil {
				_, _ = xeExpectTake(chat, rawIDString(cb.From.ID), now) // đã chọn bằng nút → hết chờ nhắn
			}
			p := tgSendParams(chat, cb.Message.MessageThreadID, html, true)
			p["reply_parameters"] = map[string]interface{}{"message_id": cb.Message.MessageID, "allow_sending_without_reply": true}
			_ = tgCall(cfg.TelegramToken, "sendMessage", p)
		}
		return
	}
	if strings.HasPrefix(cb.Data, needPrefix) && cb.Message != nil { // 🎓 dạy cụm từ bot chưa hiểu
		chat := rawIDString(cb.Message.Chat.ID)
		toast, send, markup, edit := needCallback(cb.Data, isOwner(cfg, cb.From), getSnapshot(), now)
		answer(toast)
		if send != "" {
			p := tgSendParams(chat, cb.Message.MessageThreadID, send, true)
			if markup != nil {
				p["reply_markup"] = markup
			}
			_ = tgCall(cfg.TelegramToken, "sendMessage", p)
		}
		if edit != "" {
			_ = tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": chat,
				"message_id": cb.Message.MessageID, "text": edit, "parse_mode": "HTML"})
		}
		return
	}
	if strings.HasPrefix(cb.Data, tunePrefix) && cb.Message != nil { // 🎚 chỉnh tem
		tuneCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, rawPrefix) && cb.Message != nil { // 🖥 bỏ lệnh in máy kho đang chờ
		rawCallback(cfg, cb, answer)
		return
	}
	if cb.Data == checkBtn && cb.Message != nil { // 🩺 in thử từ máy kho
		checkCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, nhanPrefix) && cb.Message != nil { // 🏷 nhãn chữ to
		nhanCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, menuPrefix) && cb.Message != nil { // 🖨 bảng nút /in
		menuCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, peekPrefix) && cb.Message != nil && cb.From != nil { // 👀 in tem đang xem trong chat riêng
		peekCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, listPrefix) && cb.Message != nil { // 📋 in theo danh sách
		listCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, temPrefix) && cb.Message != nil { // 🖨 in giấy tem đang xem
		temCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, remarkPrefix) && cb.Message != nil { // 💬 chọn lời bình thử
		remarkCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, assistPrefix) && cb.Message != nil { // 🤝 duyệt việc trợ lý sắp làm
		assistCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, maPrefix) && cb.Message != nil { // 🔤 dạy dạng mã mới
		maCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, carPrefix) && cb.Message != nil { // 📍 xe đang ở đâu
		carCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, donCardPrefix) && cb.Message != nil { // 🔎 tra đơn, 📞 số khách trên thẻ 1 mã
		donTeamCallback(cfg, cb, answer, now)
		return
	}
	if strings.HasPrefix(cb.Data, donKhachPrefix) && cb.Message != nil { // 📞 số điện thoại khách ngay trong tin /don
		donCardCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, khachAddrPre) && cb.Message != nil { // 🏠 địa chỉ khách — chủ app, chat riêng
		khachAddrCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, khachPrefix) && cb.Message != nil { // 📞 số điện thoại khách
		khachCallback(cfg, cb, answer)
		return
	}
	if strings.HasPrefix(cb.Data, teachPrefix) && cb.Message != nil { // 🎓 duyệt bài dạy bằng lời
		toast, text, back := teachCallback(cb.Data, isOwner(cfg, cb.From), now)
		answer(toast)
		if text != "" {
			_ = tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": rawIDString(cb.Message.Chat.ID),
				"message_id": cb.Message.MessageID, "text": text, "parse_mode": "HTML"})
		}
		if back != nil {
			aiReply(cfg, back.Ask.target(), back.Ask.Msg, back.Text)
		}
		return
	}
	if strings.HasPrefix(cb.Data, fixPrefix) && cb.Message != nil { // ✅ / ❌ dưới lời đề nghị ghi sổ tay
		toast, text := fixCallback(cb.Data, isOwner(cfg, cb.From), now)
		answer(toast)
		if text != "" {
			_ = tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": rawIDString(cb.Message.Chat.ID),
				"message_id": cb.Message.MessageID, "text": text, "parse_mode": "HTML"})
		}
		return
	}
	if !strings.HasPrefix(cb.Data, "cd:") || cb.Message == nil {
		answer("")
		return
	}
	if !isOwner(cfg, cb.From) {
		answer("🔒 Chỉ chủ app đổi được cài đặt.")
		return
	}
	chatID := rawIDString(cb.Message.Chat.ID)
	parts := strings.Split(strings.TrimPrefix(cb.Data, "cd:"), ":")
	page, toast := parts[0], ""
	switch parts[0] {
	case "close":
		answer("")
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": cb.Message.MessageID})
		return
	case "key":
		if len(parts) > 1 {
			if msg := startPending(cfg, cb, parts[1], now); msg != "" {
				answer(msg)
			} else {
				answer("⌨️ Gõ vào ô chat bên dưới")
			}
		}
		return
	case "upd":
		if len(parts) > 1 {
			r := updateButton(parts[1])
			answer(r)
			_ = tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{ // bỏ nút, tránh bấm 2 lần
				"chat_id": chatID, "message_id": cb.Message.MessageID, "reply_markup": map[string]interface{}{"inline_keyboard": [][]interface{}{}}})
			_ = sendTelegramAt(cfg, chatTarget{chat: chatID}, r, true)
			if parts[1] == "noteam" {
				sendApprove(cfg) // vẫn chờ duyệt → gửi lại tin có nút cài
			}
		}
		return
	case "aistat":
		answer("")
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: cb.Message.MessageThreadID}, aiWeekText(cfg, now), true)
		return
	case "aitest":
		answer("🧪 Đang hỏi thử…")
		safeGo("hỏi thử AI", func() { aiTest(cfg, chatID, now) })
		return
	case "moi":
		answer("")
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: cb.Message.MessageThreadID}, whatsNew(), true)
		return
	case "g":
		page = "nhom"
		if len(parts) > 1 {
			if parts[1] == "reset" {
				cfg.GroupMsg, cfg.AskKeep = nil, nil
				toast = "↺ Đã về mặc định"
			} else if k, ok := kindInfo(parts[1]); ok {
				v := !cfg.groupAllows(k.Key)
				if _, ask := askKinds[k.Key]; ask && cfg.AskOnly { // đang 🤫 → chỉnh danh sách "vẫn đăng nhóm"
					if cfg.AskKeep == nil {
						cfg.AskKeep = map[string]bool{}
					}
					cfg.AskKeep[k.Key] = v
				} else {
					if cfg.GroupMsg == nil {
						cfg.GroupMsg = map[string]bool{}
					}
					cfg.GroupMsg[k.Key] = v
				}
				toast = map[bool]string{true: "✅ Nhóm sẽ nhận: ", false: "⬜ Nhóm không nhận: "}[v] + k.Label
			}
			_ = saveCfgEdit(base, cfg)
		}
	case inPage:
		if len(parts) == 3 {
			toast = inSettingsSet(cfg, parts[1], parts[2])
		}
	case moiPage:
		toast, page = moiSet(cfg, chatTarget{chat: chatID, thread: cb.Message.MessageThreadID}, int64(cb.Message.MessageID), parts, now)
		if page == "" {
			answer(toast)
			return
		}
	case donPage:
		toast, page = donSettingsSet(cfg, chatTarget{chat: chatID, thread: cb.Message.MessageThreadID}, int64(cb.Message.MessageID), parts, now)
		if page == "" {
			answer(toast)
			return
		}
	case "set":
		if len(parts) >= 3 {
			val := strings.Join(parts[2:], ":") // giờ có dấu ':'
			var notify string
			if t := applyAISetting(cfg, parts[1], val); t != "" {
				toast = t
			} else {
				toast, notify = applySetting(cfg, parts[1], val, cb.From, now)
			}
			if notify != "" {
				enqueue(quiet(notify).as("caidat"))
			}
			page = map[string]string{"dung": "main", "kythuat": "kythuat", "ai": "ai", "delkey": "ai",
				"cldaily": "ai", "gmdaily": "ai", "gqdaily": "ai", "aitk": "ai", "react": "nhom", "reacthot": "nhom", "autodel": "nhom", "askonly": "nhom", "xeai": "nhom", "tone": "giong", "tonelvl": "giong", "noinhan": "noinhan", "hb": "hb", "duyet": "capnhat"}[parts[1]]
			if page == "" {
				page = parts[1]
			}
			if parts[1] == "capnhat" {
				page = "capnhat"
			}
		}
	}
	answer(toast)
	cfg = loadCfg()
	text, markup := settingsView(cfg, page)
	err := tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{
		"chat_id": chatID, "message_id": cb.Message.MessageID, "text": text,
		"parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": markup})
	if err != nil && !strings.Contains(err.Error(), "not modified") {
		logf("[bot] Sửa tin /caidat lỗi: %v", err)
	}
}

// techCommand: /kythuat gõ trong một nhóm → tin kỹ thuật chuyển vào nhóm đó.
func techCommand(cfg Config, args []string, chatID string, thread int, name string) string {
	base := cloneCfg(cfg) // bản lúc đầu lệnh — chỉ lưu những mục đổi so với bản này
	if len(args) > 0 && strings.EqualFold(args[0], "tat") || chatID == cfg.TelegramPersonal {
		cfg.TechChat, cfg.TechThread = "", 0
		_ = saveCfgEdit(base, cfg)
		return "✅ Tin kỹ thuật (🆕 cập nhật, ⚠️ lỗi, 🔧…) gửi về <b>chat riêng</b> của anh."
	}
	if chatID == cfg.TelegramChat {
		return "ℹ️ Đây là nhóm kho. Muốn tin kỹ thuật vào nhóm kho thì bật trong /caidat → 📣 Tin vào nhóm.\n" +
			"Gõ <code>/kythuat</code> trong một nhóm KHÁC để chuyển tin kỹ thuật sang đó."
	}
	cfg.TechChat, cfg.TechThread = chatID, thread
	_ = saveCfgEdit(base, cfg)
	return "✅ Từ giờ tin kỹ thuật (🆕 cập nhật, ⚠️ lỗi, 🔧…) gửi vào <b>" + esc(name) + "</b>.\n" +
		"Về chat riêng: <code>/kythuat tat</code>"
}
