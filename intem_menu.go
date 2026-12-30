package main

// 🖨 Bảng nút của /in (2.104.0): gõ /in trơn là hiện nút, khỏi nhớ lệnh. Trong nhóm chỉ có nút in;
// chat riêng chủ app thêm Cài đặt và Sửa lỗi. Mỗi nút = 1 lệnh /in có sẵn, nên quyền và câu trả lời y như gõ tay.
// Lõi thuần: menuScreen, menuActs, menuFollow.

import (
	"strings"
	"sync"
	"time"
)

const (
	menuPrefix = "inm:"
	menuMore   = "them"          // in thêm 1 tem của mã đi kèm
	menuGap    = 3 * time.Second // cùng 1 nút: bấm dồn trong khoảng này chỉ tính 1 lần

	scrTeam, scrOwner, scrPrint, scrSet, scrFix = "@nhom", "@chinh", "@in", "@dat", "@loi"
)

// menuAct: nút → lệnh /in tương ứng. Owner = chỉ chủ app, trong chat riêng.
type menuAct struct {
	Text  string
	Args  string
	Owner bool
}

var menuActs = map[string]menuAct{
	"tiep":    {"🔁 In tiếp tem thiếu", "tiep", false},
	"lai":     {"↩️ In lại tem cuối", "lai", false},
	"cho":     {"⏳ Hàng chờ", "cho", false},
	"so":      {"📒 Sổ in hôm nay", "so", false},
	"chu":     {"🏷 Nhãn chữ to", "chu", false},
	"ai":      {"👤 Ai đã in", "ai", true},
	"dt":      {"📱 Điện thoại gửi là in", "dt", true},
	"dtbat":   {"⚡ Bật tự in", "dt bat", true},
	"dttat":   {"👆 Tắt tự in", "dt tat", true},
	"chup":    {"📷 Đọc mã từ ảnh", "chup", true},
	"chupbat": {"📷 Bật đọc mã từ ảnh", "chup bat", true},
	"chuptat": {"📷 Tắt đọc mã từ ảnh", "chup tat", true},
	"ngan":    {"🔖 Tem ngăn xấp", "ngan", true},
	"nganbat": {"🔖 Bật tem ngăn", "ngan bat", true},
	"ngantat": {"🔖 Tắt tem ngăn", "ngan tat", true},
	"chinh":   {"🎚 Chỉnh tem", "chinh", true},
	"khoa":    {"🔐 Khoá PIN", "khoa", true},
	"cuon":    {"🧻 Cuộn giấy", "cuon", true},
	"cuonmoi": {"🧻 Vừa lắp cuộn mới", "cuon moi", true},
	"cuonco":  {"🧻 Cuộn mới", "cuon co", true},
	"cuoncu":  {"Vẫn cuộn cũ", "cuon cu", true},
	"nhac":    {"🔔 Nhắc mất kết nối", "nhac", true},
	"nhacbat": {"🔔 Bật nhắc", "nhac bat", true},
	"nhactat": {"🔕 Tắt nhắc", "nhac tat", true},
	"nhom":    {"👥 Quyền của nhóm", "nhom", true},
	"nhombat": {"👥 Cho nhóm in", "nhom bat", true},
	"nhomtat": {"🔒 Không cho nhóm in", "nhom tat", true},
	"may":     {"👀 Xem ảnh trước khi in", "may", true},
	"maybat":  {"⚡ In thẳng, khỏi bấm nút", "may bat", true},
	"maytat":  {"👀 Xem ảnh rồi mới in", "may tat", true},
	"ktra":    {"🩺 Kiểm tra đường in", "kiemtra", true},
	"thu":     {"🖨 In thử từ máy kho", "kiemtra thu", true},
	"tram":    {"🖨 Xem trạm in", "tram", true},
	"tramthu": {"📄 In trang thử", "tram thu", true},
	"driver":  {"🔧 Khám driver", "driver", true},
}

// menuGrid: các mục /in xếp 2 nút 1 hàng.
func menuGrid(ids ...string) (out [][]btn) {
	for i, id := range ids {
		b := btn{menuActs[id].Text, menuPrefix + id}
		if i%2 == 0 {
			out = append(out, []btn{b})
		} else {
			out[len(out)-1] = append(out[len(out)-1], b)
		}
	}
	return out
}

// menuScreen: thuần — chữ và các nút của 1 màn.
func menuScreen(scr string) (text string, rows [][]btn, ok bool) {
	print := menuGrid("tiep", "lai", "cho", "so", "chu")
	back := []btn{{"⬅️ Quay lại", menuPrefix + scrOwner}}
	const how = "Gửi <code>/in MÃ</code>. Nhiều mã thì mỗi dòng 1 mã."
	switch scr {
	case scrTeam:
		return "🖨 <b>In tem</b>\nGửi mã đơn lên đây là có nút in, nhiều mã thì mỗi dòng 1 mã. Muốn in ngay: <code>/in MÃ</code>.\nNhiều người gửi thì em in lần lượt.", print, true
	case scrOwner:
		return "🖨 <b>In tem</b>\n" + how, [][]btn{{{"🖨 In và sổ in", menuPrefix + scrPrint}},
			{{"⚙️ Cài đặt", menuPrefix + scrSet}, {"🩺 Sửa lỗi", menuPrefix + scrFix}}}, true
	case scrPrint:
		return "🖨 <b>In và sổ in</b>\nIn lại một đoạn danh sách của máy kho: <code>/in doan 57 80</code>", append(append(print, menuGrid("ai")...), back), true
	case scrFix:
		return "🩺 <b>Sửa lỗi in</b>\nHuỷ lệnh đang chờ: bấm ⏳ Hàng chờ rồi chọn lệnh.", append(menuGrid("ktra", "thu", "tram", "tramthu", "driver", "cho"), back), true
	}
	return "", nil, false
}

// menuFollow: thuần — nút đi kèm câu trả lời của 1 nút (bật / tắt, bước kế tiếp).
func menuFollow(cfg Config, id string) map[string]interface{} {
	one := func(id string) map[string]interface{} { return kb([]btn{{menuActs[id].Text, menuPrefix + id}}) }
	pick := func(on bool, off, yes string) map[string]interface{} {
		if on {
			return one(off)
		}
		return one(yes)
	}
	switch {
	case id == "cuon":
		return one("cuonmoi")
	case id == "tram":
		return one("tramthu")
	case strings.HasPrefix(id, "dt"):
		return pick(cfg.PhoneAuto, "dttat", "dtbat")
	case strings.HasPrefix(id, "chup"):
		return pick(!cfg.NoPhotoCode, "chuptat", "chupbat")
	case strings.HasPrefix(id, "ngan"):
		return pick(!cfg.NoSplitTag, "ngantat", "nganbat")
	case strings.HasPrefix(id, "nhac"):
		return pick(!cfg.NoStationWatch, "nhactat", "nhacbat")
	case strings.HasPrefix(id, "nhom"):
		return pick(cfg.PrintGroup, "nhomtat", "nhombat")
	case strings.HasPrefix(id, "may"):
		return pick(cfg.StationAuto, "maytat", "maybat")
	}
	return nil
}

func menuSend(cfg Config, to chatTarget, text string, keys map[string]interface{}) {
	p := tgSendParams(to.chat, to.thread, text, true)
	if keys != nil {
		p["reply_markup"] = keys
	}
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[in] Gửi tin in tem: %v", err)
	}
}

// menuOpen: gõ /in trơn.
func menuOpen(cfg Config, who intemWho) {
	scr := scrTeam
	if who.owner && who.chat.chat == cfg.TelegramPersonal {
		scr = scrOwner
	}
	text, rows, _ := menuScreen(scr)
	menuSend(cfg, who.chat, text, kb(rows...))
}

var (
	menuMu   sync.Mutex
	menuBusy = map[string]time.Time{} // nút đang chạy (giờ rỗng) hoặc vừa chạy xong lúc nào
)

// menuTake: nhận lượt bấm; false = nút này đang chạy hoặc vừa bấm.
func menuTake(key string, now time.Time) bool {
	menuMu.Lock()
	defer menuMu.Unlock()
	for k, at := range menuBusy {
		if !at.IsZero() && now.Sub(at) >= menuGap {
			delete(menuBusy, k)
		}
	}
	if _, busy := menuBusy[key]; busy {
		return false
	}
	menuBusy[key] = time.Time{}
	return true
}

func menuDone(key string) {
	menuMu.Lock()
	defer menuMu.Unlock()
	menuBusy[key] = time.Now()
}

var menuWG sync.WaitGroup // test chờ

// menuCallback: bấm nút trên bảng /in.
func menuCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	chat := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	if !canPrint(cfg, cb.From, chat.chat) {
		answer("🔒 Chưa được mở quyền in.")
		return
	}
	owner := isOwner(cfg, cb.From)
	mine := owner && chat.chat == cfg.TelegramPersonal
	id, code, _ := strings.Cut(strings.TrimPrefix(cb.Data, menuPrefix), ":")
	if id == scrSet && mine { // cùng trang với /caidat → 🖨 In tem
		answer("")
		text, keys := inSettingsView(freshCfg(cfg))
		listEdit(cfg, chat, int64(cb.Message.MessageID), text, keys)
		return
	}
	if text, rows, ok := menuScreen(id); ok || id == scrSet { // chuyển màn: sửa ngay tin đang bấm
		if id != scrTeam && !mine {
			answer("🔒 Mục này chỉ chủ app dùng, trong chat riêng.")
			return
		}
		answer("")
		listEdit(cfg, chat, int64(cb.Message.MessageID), text, kb(rows...))
		return
	}
	code, from, _ := strings.Cut(code, ":")
	act, ok := menuActs[id]
	args := strings.Fields(act.Args)
	if id == menuMore || id == photoAct {
		args, ok = []string{code}, intemCodeRe.MatchString(code)
	}
	switch {
	case !ok:
		answer("Nút này cũ rồi, gõ /in giúp em nha.")
		return
	case act.Owner && !mine:
		answer("🔒 Mục này chỉ chủ app dùng, trong chat riêng.")
		return
	}
	if notSender(from, rawIDString(cb.From.ID), owner) {
		answer(notYours)
		return
	}
	key := strings.TrimSuffix(chat.chat+"|"+id+":"+code, ":")
	if !menuTake(key, now) {
		answer("Em đang làm rồi, chờ chút nha.")
		return
	}
	team := chat.chat != cfg.TelegramPersonal
	who := intemWho{chat: chat, owner: owner, inTeam: cfg.PrintGroup && chat.chat == cfg.TelegramChat, name: friendlyName(cb.From.display()), from: rawIDString(cb.From.ID)}
	if id == photoAct && team {
		p := peek{user: who.from, code: code, from: from, name: who.name, group: chat, card: int64(cb.Message.MessageID), at: now}
		if msg := photoTake(p.key(), now); msg != "" {
			menuDone(key)
			answer(msg)
			return
		}
		menuWG.Add(1)
		safeGo("xem tem", func() {
			defer menuWG.Done()
			defer menuDone(key)
			groupPeek(freshCfg(cfg), cb, p, answer)
		})
		return
	}
	answer("⏳ Đợi em chút…")
	menuWG.Add(1)
	safeGo("nút /in", func() {
		defer menuWG.Done()
		defer menuDone(key)
		text, cfg := "", freshCfg(cfg)
		switch {
		case id == menuMore:
			text = teamPrint(cfg, who, args, true, time.Now())
		default:
			text = intemReply(cfg, who, args, time.Now())
		}
		if text != "" {
			menuSend(cfg, chat, text, menuFollow(freshCfg(cfg), id))
		}
	})
}
