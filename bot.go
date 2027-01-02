package main

// Lệnh Telegram — bot nghe tin nhắn trong lúc app theo dõi.
//
//   Mọi người (nhóm đã cài + chat riêng của chủ app): /xe  /app  /lenh
//   Chỉ chủ app (tài khoản của chat riêng đã cài):    /tat PIN  /bat  /gio  /ca  /tre  /quet
//
// Không gọi thêm GHN: /xe trả lời bằng số liệu lần quét gần nhất.
// Không cho đổi SESSION, token, mã kho, PIN qua bot.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- số liệu lần quét gần nhất

type snapshot struct {
	Arr, Up []Transport
	Gone    []Transport // xe đã thấy hôm nay nhưng không còn trong 2 danh sách (đã rời kho…)
	At      time.Time

	Gap         scanGap   // danh sách nào lần này GHN trả thiếu
	ArrAt, UpAt time.Time // lần cuối lấy đủ từng danh sách; zero = chưa lần nào từ lúc bật
}

var (
	snapMu   sync.Mutex
	lastSnap snapshot
)

func setSnapshot(arr, up []Transport, at time.Time) { setSnapshotGap(arr, up, scanGap{}, at) }

// setSnapshotGap: arr, up đã gồm các xe đang theo dõi mà lần này GHN trả thiếu.
func setSnapshotGap(arr, up []Transport, g scanGap, at time.Time) {
	gone := noteToday(arr, up, at)
	snapMu.Lock()
	defer snapMu.Unlock()
	s := snapshot{Arr: arr, Up: up, Gone: sureGone(gone, lastSnap.Gone, g), At: at, Gap: g, ArrAt: at, UpAt: at}
	if g.Arr {
		s.ArrAt = lastSnap.ArrAt
	}
	if g.Up {
		s.UpAt = lastSnap.UpAt
	}
	lastSnap = s
}

func getSnapshot() snapshot {
	snapMu.Lock()
	defer snapMu.Unlock()
	return lastSnap
}

// ---------------------------------------------------------------- trạng thái bot (file)

type savedChat struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Thread int    `json:"thread"`
	At     int64  `json:"at"`
}

type botState struct {
	Offset int64       `json:"offset"`
	Chats  []savedChat `json:"chats"` // chat đã nhắn cho bot — để mục 4 tìm được nhóm khi app đang chạy
}

func botStatePath() string { return filepath.Join(exeDir, "botstate.json") }

func loadBotState() botState {
	var st botState
	if b, err := os.ReadFile(botStatePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveBotState(st botState) {
	b, _ := json.Marshal(st)
	_ = os.WriteFile(botStatePath(), b, 0600)
}

func rememberChat(st *botState, inc *tgIncoming) {
	id := rawIDString(inc.Chat.ID)
	if id == "" {
		return
	}
	c := savedChat{ID: id, Type: inc.Chat.Type, Name: inc.Chat.name(), Thread: inc.MessageThreadID,
		At: time.Now().UnixMilli()} // không lưu nội dung: tin có thể là PIN, key, mã đăng nhập
	out := []savedChat{c}
	for _, x := range st.Chats {
		if x.ID != id && len(out) < 20 {
			out = append(out, x)
		}
	}
	st.Chats = out
}

// ---------------------------------------------------------------- vòng nghe lệnh

type tgUser struct {
	ID        json.RawMessage `json:"id"`
	IsBot     bool            `json:"is_bot"`
	FirstName string          `json:"first_name"`
	LastName  string          `json:"last_name"`
	Username  string          `json:"username"`
}

func (u *tgUser) name() string {
	if u == nil {
		return "?"
	}
	if n := strings.TrimSpace(u.FirstName + " " + u.LastName); n != "" {
		return n
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	return "?"
}

// Menu lệnh (nút "/" trong Telegram): mọi người chỉ thấy lệnh dùng được;
// chat riêng của chủ app thấy thêm lệnh quản lý. Lệnh gõ tay cũ (/gio, /tre…) vẫn chạy.
var botCommands = []struct{ cmd, desc string }{
	{"xe", "Hỏi tình hình xe · /xe MT ai lái, /xe 19h30, /xe ca 2"},
	{"kien", "Số kiện · /kien MT, /kien ca 2"},
	{"taixe", "Tài xế + SĐT · /taixe MT, /taixe 19h30"},
	{"caxe", "Xe theo ca · /caxe 2, /caxe tối"},
	{"truc", "Lịch trực · /truc mai, /truc thứ 7"},
	{"backlog", "Tồn đọng (backlog) lấy · giao · trả của kho"},
	{"nhip", "Giờ xe hay đến / đi bot đã học, nhịp quét"},
	{"nhatky", "Nhật ký máy kho (chủ app, chat riêng)"},
	{"hoi", "Hỏi trợ lý AI (hoặc gõ \"bot ơi …\")"},
	{"gioithieu", "Bot báo gì, ý nghĩa ký hiệu"},
	{"moi", "Bot vừa nâng cấp có gì mới"},
	{"app", "Bot có đang chạy không"},
	{"ten", "Đặt tên bot gọi mình — /ten Cửu"},
	{"lenh", "Danh sách lệnh"},
}

var ownerCommands = []struct{ cmd, desc string }{
	{"loibinh", "Viết thử lời bình cuối ngày, chọn câu gửi nhóm"},
	{"tl", "Dạy trợ lý: bài đã dạy, câu mẫu · /tl sai · /tl dung · /tl thu"},
	{"don", "Tra đơn: trạng thái, tiền, tên khách · /don MÃ"},
	{"khach", "Tên, số điện thoại khách · /khach MÃ"},
	{"in", "In tem · bảng nút, hoặc /in MÃ"},
	{"kho", "Tra tên kho · /kho 1119 hoặc /kho Phú Xuân"},
	{"viec", "Việc em tự làm: nhắc giờ, canh xe"},
	{"tuhoc", "Tự học: em dở chỗ nào, học được gì"},
	{"dudoan", "Thói quen xe em học được"},
	{"caidat", "Mọi cài đặt bằng nút bấm"},
	{"capnhat", "Xem / cài bản mới"},
	{"tat", "Tạm dừng báo — /tat PIN"},
	{"bat", "Báo lại"},
}

var botWG sync.WaitGroup // các luồng của startBot: dừng hẳn hết thì mới về 0

func bgGo(name string, fn func()) {
	botWG.Add(1)
	safeGo(name, func() { defer botWG.Done(); fn() })
}

// startBot: chạy trong tiến trình theo dõi. Trả về khi stop đóng.
func startBot(stop <-chan struct{}) {
	qLoad(loadCfg(), time.Now()) // 🔄 trước vòng nghe lệnh: chưa ai kịp gửi mã mới
	cardsLoad(loadCfg(), time.Now())
	bgGo("thẻ mã", func() { cardsLoop(stop) })
	bgGo("Chrome lấy tem", func() { tabLoop(stop) })
	bgGo("hàng đợi in cũ", func() { qAskLoop(stop) })
	bgGo("dọn tin cũ", func() { sweeper(stop) })
	bgGo("việc chủ app giao", func() { viecLoop(stop) })
	bgGo("in từ máy kho", func() { rawListen(stop) }) // 🖥 máy in «Tem GHN» trên máy kho → trạm in
	bgGo("bảng hàng đợi in", func() { boardLoop(stop) })
	bgGo("tin trạm in", func() { stationListen(stop) }) // 🔧 có người đổi cài đặt ở trạm in → báo chủ app
	bgGo("trạm in", func() { stationLoop(stop) })       // 🖨 trạm in cũ hơn bản trong bot → tự nâng cấp
	bgGo("duyệt lời bình", func() { nightLoop(stop) })  // 🌙 trước giờ nghỉ 10 phút
	botWG.Add(1)
	go func() {
		defer botWG.Done()
		// vòng nghe lệnh lỗi lạ → tự chạy lại sau 10 giây (không kéo cả app chết theo)
		for {
			if safeRun("bot", func() { botLoop(stop) }) {
				return // dừng bình thường
			}
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
}

func botLoop(stop <-chan struct{}) {
	cfg := loadCfg()
	registerCommands(cfg)
	loadBotSelf(cfg.TelegramToken)
	st := loadBotState()
	saveBotState(st) // bỏ nội dung tin mà bản trước 2.94.1 lỡ lưu
	if st.Offset == 0 {
		st.Offset = skipBacklog(cfg) // lần đầu: bỏ tin cũ, không thực hiện lệnh tồn đọng
		saveBotState(st)
	}
	conflicts := 0
	for {
		botAliveMark(time.Now())
		select {
		case <-stop:
			return
		default:
		}
		cfg = loadCfg()
		if cfg.TelegramToken == "" {
			time.Sleep(time.Minute)
			continue
		}
		ups, code, err := pollUpdates(cfg.TelegramToken, st.Offset, 50)
		botAliveMark(time.Now())
		if code == 409 {
			conflicts++
			if conflicts >= 6 {
				alert(cfg, "bot409", "⚠️ <b>Có chương trình khác đang dùng bot này</b>\nLệnh /xe, /app… sẽ không nhận được. "+
					"Tắt chương trình cũ trên máy kho (cái từng gửi tin \"✅ XE ĐÃ ĐẾN KHO\").")
				conflicts = 0
			}
			time.Sleep(10 * time.Second)
			continue
		}
		conflicts = 0
		if err != nil {
			time.Sleep(15 * time.Second)
			continue
		}
		for _, u := range ups {
			if u.UpdateID >= st.Offset {
				st.Offset = u.UpdateID + 1
			}
			// lưu vị trí TRƯỚC khi xử lý: tin gây lỗi lạ không bị xử lý lại mãi
			saveBotState(st)
			// đọc lại cấu hình NGAY trước khi xử lý: bản đọc trước lúc chờ tin (tới 50 giây) có thể đã cũ —
			// lệnh nào lưu cấu hình bằng bản cũ sẽ ghi đè mất SESSION vừa gia hạn, key vừa nhập, đăng nhập check-in…
			cfg = freshCfg(cfg)
			if u.Callback != nil {
				cb := u.Callback
				safeRun("nút bấm", func() { handleCallback(cfg, cb, time.Now()) })
				continue
			}
			if u.Message == nil {
				continue
			}
			msg := u.Message
			rememberChat(&st, msg)
			safeRun("lệnh bot", func() { handleMessage(cfg, msg, time.Now()) })
		}
		if len(ups) > 0 {
			saveBotState(st)
		}
	}
}

// managerLink: tên người quản lý, bấm vào mở Telegram của chủ app.
// Có @username → t.me/username (mở được với mọi người); không có → tg://user?id (mở được trong nhóm).
func managerLink(cfg Config) string {
	name := strings.TrimSpace(cfg.ManagerName)
	if name == "" {
		name = "người quản lý"
	}
	switch {
	case cfg.ManagerUser != "":
		return `<a href="https://t.me/` + esc(cfg.ManagerUser) + `">` + esc(name) + `</a>`
	case cfg.TelegramPersonal != "" && !strings.HasPrefix(cfg.TelegramPersonal, "-"):
		return `<a href="tg://user?id=` + esc(cfg.TelegramPersonal) + `">` + esc(name) + `</a>`
	}
	return esc(name)
}

var mgrCodeRe = regexp.MustCompile(`^[\d\s_.\-]+`)

// managerPlain: "anh Nhật Lê" — chữ thường, KHÔNG gắn link Telegram (dùng cho tin cả nhóm đọc).
// Bỏ mã nhân viên đầu tên Telegram (vd. "3000001_ Nhật Lê" → "Nhật Lê").
func managerPlain(cfg Config) string {
	name := strings.TrimSpace(mgrCodeRe.ReplaceAllString(strings.TrimSpace(cfg.ManagerName), ""))
	for _, sep := range []string{" _ ", " - ", " | "} { // bỏ đuôi kiểu " _ BC 352 Lê Mẫu"
		if i := strings.Index(name, sep); i > 0 {
			name = strings.TrimSpace(name[:i])
		}
	}
	if name == "" {
		return "người quản lý"
	}
	if l := strings.ToLower(name); strings.HasPrefix(l, "anh ") || strings.HasPrefix(l, "chị ") {
		return esc(name)
	}
	return "anh " + esc(name)
}

// fillManager: lấy tên + @username của chủ app từ Telegram (getChat) nếu chưa có.
func fillManager(cfg Config) {
	if cfg.TelegramPersonal == "" || (cfg.ManagerName != "" && cfg.ManagerUser != "") {
		return
	}
	code, data, err := httpJSON("POST", tgBase+"/bot"+cfg.TelegramToken+"/getChat", nil,
		map[string]interface{}{"chat_id": cfg.TelegramPersonal})
	if err != nil || code != 200 {
		return
	}
	var r struct {
		Ok     bool   `json:"ok"`
		Result tgChat `json:"result"`
	}
	if json.Unmarshal(data, &r) != nil || !r.Ok {
		return
	}
	c := loadCfg()
	cBase := cloneCfg(c)
	changed := false
	if c.ManagerName == "" {
		if n := strings.TrimSpace(r.Result.FirstName + " " + r.Result.LastName); n != "" {
			c.ManagerName, changed = n, true
		}
	}
	if c.ManagerUser == "" && r.Result.Username != "" {
		c.ManagerUser, changed = r.Result.Username, true
	}
	if changed {
		_ = saveCfgEdit(cBase, c)
	}
}

func registerCommands(cfg Config) {
	fillManager(cfg)
	var cmds []map[string]string
	for _, c := range botCommands {
		cmds = append(cmds, map[string]string{"command": c.cmd, "description": c.desc})
	}
	_ = tgCall(cfg.TelegramToken, "setMyCommands", map[string]interface{}{"commands": cmds})
	if cfg.TelegramPersonal != "" { // chat riêng chủ app: thêm lệnh quản lý
		all := append([]map[string]string{}, cmds...)
		for _, c := range ownerCommands {
			all = append(all, map[string]string{"command": c.cmd, "description": c.desc})
		}
		_ = tgCall(cfg.TelegramToken, "setMyCommands", map[string]interface{}{"commands": all,
			"scope": map[string]interface{}{"type": "chat", "chat_id": cfg.TelegramPersonal}})
	}
	syncGroupMenu(cfg)
	// hiện khi mở hồ sơ bot / chat với bot lần đầu
	_ = tgCall(cfg.TelegramToken, "setMyShortDescription", map[string]interface{}{
		"short_description": "Báo xe sắp đến / đã đến kho GHN vào nhóm Telegram. Gõ /gioithieu để xem chi tiết."})
	_ = tgCall(cfg.TelegramToken, "setMyDescription", map[string]interface{}{
		"description": "Bot tự canh xe sắp đến và xe đã đến kho GHN rồi nhắn vào nhóm: " +
			"xe sắp đến, số kiện thay đổi, xe trễ, xe đã đến kho, tổng kết cuối ngày.\n\n" +
			"Gõ /gioithieu để xem bot báo những gì, /xe để xem xe trong kho và sắp đến."})
}

// groupCommand: lệnh thêm vào menu "/" của nhóm kho khi chủ app đã mở /in cho nhóm.
var (
	groupInCommand  = struct{ cmd, desc string }{"in", "In tem · /in MÃ, hoặc mỗi dòng 1 mã"}
	groupDonCommand = struct{ cmd, desc string }{"don", "Tra đơn: trạng thái, kho · /don MÃ"}
)

// syncGroupMenu: menu "/" riêng cho nhóm kho = menu chung + /in (khi /in nhom bat); tắt thì trả về menu chung.
func syncGroupMenu(cfg Config) {
	if cfg.TelegramChat == "" {
		return
	}
	scope := map[string]interface{}{"type": "chat", "chat_id": cfg.TelegramChat}
	if !cfg.PrintGroup && !cfg.DonGroup {
		_ = tgCall(cfg.TelegramToken, "deleteMyCommands", map[string]interface{}{"scope": scope})
		return
	}
	var cmds []map[string]string
	for _, c := range botCommands {
		cmds = append(cmds, map[string]string{"command": c.cmd, "description": c.desc})
	}
	if cfg.DonGroup {
		cmds = append(cmds, map[string]string{"command": groupDonCommand.cmd, "description": groupDonCommand.desc})
	}
	if cfg.PrintGroup {
		cmds = append(cmds, map[string]string{"command": groupInCommand.cmd, "description": groupInCommand.desc})
	}
	_ = tgCall(cfg.TelegramToken, "setMyCommands", map[string]interface{}{"commands": cmds, "scope": scope})
}

// skipBacklog: lấy offset sau tin mới nhất mà không xử lý gì.
func skipBacklog(cfg Config) int64 {
	ups, _, _ := pollUpdates(cfg.TelegramToken, -1, 0)
	var off int64
	for _, u := range ups {
		if u.UpdateID >= off {
			off = u.UpdateID + 1
		}
	}
	return off
}

func pollUpdates(token string, offset int64, timeout int) ([]tgUpdate, int, error) {
	code, data, err := httpJSONTimeout("POST", tgBase+"/bot"+token+"/getUpdates", nil, map[string]interface{}{
		"offset":          offset,
		"timeout":         timeout,
		"allowed_updates": []string{"message", "callback_query"},
	}, time.Duration(timeout+15)*time.Second)
	if err != nil {
		return nil, 0, err
	}
	var r struct {
		Ok          bool       `json:"ok"`
		Description string     `json:"description"`
		Result      []tgUpdate `json:"result"`
	}
	if json.Unmarshal(data, &r) != nil || !r.Ok {
		return nil, code, fmt.Errorf("getUpdates: %s (http %d)", r.Description, code)
	}
	return r.Result, code, nil
}

// ---------------------------------------------------------------- xử lý lệnh

// cmdArgs: "/gio@kho_bot 05:00 21:00" → ("gio", ["05:00","21:00"]).
func cmdArgs(text string) (string, []string) {
	f := strings.Fields(strings.TrimSpace(text))
	if len(f) == 0 || !strings.HasPrefix(f[0], "/") {
		return "", nil
	}
	c := strings.ToLower(strings.TrimPrefix(f[0], "/"))
	if i := strings.IndexByte(c, '@'); i >= 0 {
		c = c[:i]
	}
	return foldVi(c), f[1:] // bàn phím tự thêm dấu: «/dạy» cũng là /day
}

// isOwner: người gửi là chủ app = tài khoản của chat riêng đã cài (mục 4 / cài nhanh).
func isOwner(cfg Config, from *tgUser) bool {
	return from != nil && cfg.TelegramPersonal != "" && rawIDString(from.ID) == cfg.TelegramPersonal
}

// allowedChat: chỉ trả lời trong nhóm đã cài và chat riêng của chủ app.
func allowedChat(cfg Config, chatID string) bool {
	return chatID != "" && (chatID == cfg.TelegramChat || chatID == cfg.TelegramPersonal || chatID == cfg.TechChat)
}

func handleMessage(cfg Config, m *tgIncoming, now time.Time) {
	if m.Date > 0 && now.Sub(time.Unix(m.Date, 0)) > 3*time.Minute {
		return // tin cũ (app vừa bật lại) — không thực hiện
	}
	if peekOpen(cfg, m, now) { // 👀 mở chat riêng từ nút Xem tem ở nhóm
		return
	}
	chatID := rawIDString(m.Chat.ID)
	owner := isOwner(cfg, m.From)
	if handlePending(cfg, m, now) { // đang chờ chủ app gõ key / PIN / tên
		return
	}
	if ckGuardSecret(cfg, m, now) { // lỡ gõ mật khẩu / mã quanh lúc đăng nhập nhận quà khi bot chưa hỏi → xoá, không đưa AI
		return
	}
	if owner && handleCheckinPack(cfg, m) { // gói chương trình phụ tự nhận quà (.ghnchk)
		return
	}
	if (allowedChat(cfg, chatID) || owner) && handleBackupFile(cfg, m, now) { // tệp sao lưu .ghnbak → khôi phục
		return
	}
	if allowedChat(cfg, chatID) && handleUpdateFile(cfg, m, now) { // gói cập nhật gửi qua Telegram
		return
	}
	if !allowedChat(cfg, chatID) && !owner {
		return
	}
	if longJoin(cfg, m) { // 🧩 danh sách mã dài bị Telegram cắt thành nhiều tin
		return
	}
	if (m.Voice != nil || m.VideoNote != nil) && handleVoice(cfg, m, now) { // 🎤 tin thoại / video tròn
		return
	}
	cmd, args := cmdArgs(m.Text)
	if cmd == "" || cmd == "hoi" || cmd == "gemini" || cmd == "claude" || cmd == "groq" {
		if cmd == "" {
			recordChat(cfg, m, now) // nhật ký trò chuyện trong ngày cho trợ lý AI
			if _, _, called := aiTrigger(cfg, m); !called {
				maybeChatReact(cfg, m, now) // 😁 thỉnh thoảng thả cảm xúc vào tin anh em cho vui
			}
		}
		if cmd == "" && listPlain(cfg, m, now) { // 📋 toàn mã đơn, xuống dòng hay cách nhau đều được
			return
		}
		if cmd == "" && hasFile(m) && handleDocLearn(cfg, m, now) { // 📄 «/nho» kèm ảnh, tệp → đọc vào sổ tay
			return
		}
		if cmd == "" && photoIn(cfg, m, now) { // 📷 ảnh chụp tem → đọc mã, hiện nút in
			return
		}
		if q, _, called := aiTrigger(cfg, m); called && cmd == "" { // "tên khách GRLTST01" → /khach, không qua AI
			if codes, phone := khachIntent(q); len(codes) > 0 {
				handleKhach(cfg, m, codes, phone)
				return
			}
		}
		if q, _, called := aiTrigger(cfg, m); called && tonAsk(q) { // "bot ơi tồn bao nhiêu" → số thật từ GHN, không để AI đoán
			handleTon(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, false)
			return
		}
		if cmd == "" && m.ReplyTo != nil && handleDocLearn(cfg, m, now) {
			return
		}
		if !maybeAI(cfg, m, now) && cmd != "" {
			_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID},
				"🤖 Trợ lý AI đang tắt — chủ app bật trong /caidat → 🤖 Trợ lý AI.", true)
		}
		return
	}
	if owner && cmd == "caidat" {
		openSettings(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID})
		return
	}
	if cmd == "moi" || cmd == "new" { // nhóm: tóm tắt · chat riêng chủ app: chi tiết
		txt := whatsNewTeam()
		if owner && chatID == cfg.TelegramPersonal {
			txt = whatsNew()
		}
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, txt, true)
		return
	}
	if cmd == "ten" {
		_, args := cmdArgs(m.Text)
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, cmdTen(cfg, m, args), true)
		return
	}
	if cmd == "traweb" {
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner || chatID != cfg.TelegramPersonal {
			_ = sendTelegramAt(cfg, t, "🔒 Lệnh này chỉ chủ app dùng trong chat riêng.", true)
			return
		}
		_, args := cmdArgs(m.Text)
		safeGo("traweb", func() {
			for _, s := range cmdWebTest(cfg, strings.Join(args, " "), time.Now()) {
				_ = sendTelegramAt(cfg, t, s, true)
			}
		})
		return
	}
	if cmd == "saoluu" {
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, cmdBackup(cfg, m, now), true)
		return
	}
	if cmd == "checkin" || cmd == "qua" { // 🎁 tự nhận quà mỗi ngày ở bot khác (chủ app, chat riêng)
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, checkinCommand(cfg, m, args, now), true)
		return
	}
	if cmd == "loibinh" { // 💬 viết thử lời bình tổng kết — chủ app, chat riêng
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner || chatID != cfg.TelegramPersonal {
			_ = sendTelegramAt(cfg, t, "🔒 /loibinh chỉ chủ app dùng được, trong chat riêng với bot.", true)
			return
		}
		if r, ok := previewCommand(args); ok { // /loibinh duyet bat|tat
			_ = sendTelegramAt(cfg, t, r, true)
			return
		}
		if r, ok := likedCommand(args); ok { // /loibinh mau · /loibinh boqua 2
			_ = sendTelegramAt(cfg, t, r, true)
			return
		}
		safeGo("viết thử lời bình", func() { // AI có thể mất cả phút → không chặn vòng nghe lệnh
			stop := aiTyping(cfg, t)
			defer close(stop)
			remarkTry(cfg, t, now)
		})
		return
	}
	if cmd == "nhatky" { // 📜 nhật ký máy kho — chỉ chủ app, chỉ chat riêng (đã che bí mật)
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner || chatID != cfg.TelegramPersonal {
			_ = sendTelegramAt(cfg, t, "🔒 Nhật ký chỉ chủ app xem được, trong chat riêng với bot.", true)
			return
		}
		nhatkyCommand(cfg, t, args)
		return
	}
	if owner && cmd == "kythuat" {
		r := techCommand(cfg, args, chatID, m.MessageThreadID, m.Chat.name())
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, r, true)
		return
	}
	if topic, isXe := xeCmdTopic[cmd]; isXe { // /xe /kien /taixe /caxe: có câu hỏi thì trả lời bằng lời thường, không thì hỏi lại cho rõ
		handleXeCmd(cfg, m, args, topic, now)
		return
	}
	if cmd == "backlog" || cmd == "ton" { // (/ton: tên cũ, vẫn nhận) 📦 tồn đọng lấy · giao · trả — chỉ gọi GHN khi có người hỏi
		handleTon(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, tonFull(args))
		return
	}
	if cmd == "tokentra" { // lệnh cũ, đã bỏ: vẫn xoá tin vì có thể chứa token
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, "🔑 Lệnh này bỏ rồi, bot không cần token đó nữa.", true)
		return
	}
	if cmd == "ma" { // 🔤 dạy bot dạng mã đơn mới — chủ app
		text, keys := "🔒 Chỉ chủ app dạy bot dạng mã mới.", map[string]interface{}(nil)
		if owner {
			text, keys = maCommand(args)
		}
		_, _, _ = sendParts(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, text, true, 0, keys)
		return
	}
	if cmd == "tl" || cmd == "troly" { // 🧠 dạy trợ lý — chủ app, chat riêng
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner || chatID != cfg.TelegramPersonal {
			_ = sendTelegramAt(cfg, t, "🔒 Lệnh này chỉ chủ app dùng trong chat riêng.", true)
			return
		}
		assistCommand(cfg, t, args, now)
		return
	}
	if cmd == "khach" { // 👤 tên người nhận — chủ app, chat riêng
		handleKhach(cfg, m, args, false)
		return
	}
	if cmd == "don" { // 📦 tra đơn — chủ app; anh em trong nhóm kho khi đã bật /don nhom bat
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner && !(cfg.DonGroup && chatID == cfg.TelegramChat) {
			_ = sendTelegramAt(cfg, t, "🔒 Chủ app chưa mở tra đơn cho nhóm.", true)
			return
		}
		handleDon(cfg, t, owner, args, m.MessageID)
		return
	}
	if cmd == "kho" { // 🏬 tên kho
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		aiWG.Add(1)
		safeGo("kho", func() { // lần đầu phải lấy danh sách, mất vài giây
			defer aiWG.Done()
			dsKhoRefresh(freshCfg(cfg), args, owner, now)
			_ = sendTelegramAt(cfg, t, tenKhoCommand(args, owner), true)
		})
		return
	}
	if cmd == "in" { // 🧾 in tem nhiệt 80×80 — chủ app; anh em trong nhóm kho khi đã bật /in nhom bat
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if stationArgHasCode(args) { // tin có mã ghép nối trạm in → xoá ngay
			_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
		}
		team := cfg.PrintGroup && chatID == cfg.TelegramChat
		if !owner && !team {
			_ = sendTelegramAt(cfg, t, "🔒 Chủ app chưa mở /in cho nhóm.", true)
			return
		}
		if len(args) == 0 && m.ReplyTo != nil && m.From != nil && cfg.StationKey != "" && codePhotoID(m.ReplyTo) != "" { // trả lời ảnh bằng /in
			p := *m.ReplyTo
			p.From, p.Chat, p.MessageThreadID, p.Caption = m.From, m.Chat, m.MessageThreadID, "/in"
			photoStart(cfg, []*tgIncoming{&p}, now)
			return
		}
		handleIntem(cfg, inWho(cfg, m, []int64{int64(m.MessageID)}), args)
		return
	}
	if cmd == "truc" { // lịch trực xoay vòng
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, trucCommand(args, owner, now), true)
		return
	}
	if cmd == "canday" { // cụm từ bot chưa hiểu, chờ chủ app dạy
		text, items := needCommandItems(args, owner)
		p := tgSendParams(chatID, m.MessageThreadID, text, true)
		if len(items) > 0 {
			p["reply_markup"] = needButtons(items, now)
		}
		_ = tgCall(cfg.TelegramToken, "sendMessage", p)
		return
	}
	if cmd == "day" || cmd == "tudien" || cmd == "boday" { // từ điển kho
		text, mean := "", strings.Join(args, " ")
		if cmd == "day" && m.From != nil && (teachMode(mean, m.ReplyTo != nil && repliedText(m) != "") || !owner && strings.Contains(mean, dictSeparator)) {
			startTeach(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, m, mean, now)
			return
		}
		if cmd == "day" && m.ReplyTo != nil && mean != "" && !strings.Contains(mean, dictSeparator) {
			text = sayTeach(repliedText(m), mean, m.ReplyTo.From != nil && m.ReplyTo.From.IsBot, owner)
		} else {
			text = dictCommand(cmd, args, owner)
		}
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, text, true)
		return
	}
	if cmd == "nho" && handleDocLearn(cfg, m, now) { // trả lời vào ảnh / tệp bằng /nho
		return
	}
	if cmd == "viec" { // 🗓 việc chủ app giao
		handleViec(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, m, args, now)
		return
	}
	if cmd == "dudoan" { // 🔮 thói quen xe đã học
		h := habits()
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, habitText(h.Log, h.Hs, surgeSegs(cfg)), true)
		return
	}
	if cmd == "tuhoc" { // 🧠 tự học: báo cáo, bật / tắt, học ngay
		t := chatTarget{chat: chatID, thread: m.MessageThreadID}
		if !owner {
			_ = sendTelegramAt(cfg, t, "🔒 Chỉ chủ app.", true)
			return
		}
		if len(args) > 0 && foldVi(args[0]) == "ngay" {
			safeGo("tự học", func() {
				stop := aiTyping(cfg, t)
				defer close(stop)
				_ = sendTelegramAt(cfg, t, nightLearn(cfg, now, now), true)
			})
			return
		}
		_ = sendTelegramAt(cfg, t, learnCommand(cfg, args, now), true)
		return
	}
	if cmd == "nho" || cmd == "quen" || cmd == "sotay" { // sổ tay kho
		_ = sendTelegramAt(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, noteCommand(cmd, args, owner), true)
		return
	}
	reply, notify := runCommand(cfg, cmd, args, m.From, owner, now)
	if reply == "" {
		return
	}
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	_ = sendTelegramAt(cfg, t, reply, true)
	if cmd == "tat" && len(args) > 0 {
		// xoá tin có PIN (được trong chat riêng; trong nhóm cần bot là admin)
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
	}
	if notify != "" {
		enqueue(quiet(notify).as("caidat"))
	}
}

// runCommand: hàm (gần) thuần — trả về câu trả lời + tin báo nhóm khi đổi cài đặt.
func runCommand(cfg Config, cmd string, args []string, from *tgUser, owner bool, now time.Time) (reply, notify string) {
	base := cloneCfg(cfg) // bản lúc đầu lệnh — chỉ lưu những mục đổi so với bản này
	ownerOnly := map[string]bool{"caidat": true, "kythuat": true, "tat": true, "bat": true, "gio": true, "ca": true, "tre": true, "quet": true, "quetnhanh": true, "quanly": true, "bangiao": true, "capnhat": true}
	if ownerOnly[cmd] && !owner {
		if cfg.TelegramPersonal == "" {
			return "🔒 Lệnh này chỉ chủ app dùng được — chưa cài chat riêng của chủ app (mục 4 trên máy kho).", ""
		}
		return "🔒 Lệnh này chỉ chủ app dùng được.", ""
	}
	by := " (bởi " + esc(from.name()) + ")"
	switch cmd {
	case "start", "gioithieu":
		return introText(cfg), ""
	case "moi", "new":
		return whatsNew(), ""
	case "lenh", "help":
		return helpText(), ""
	case "xe":
		if a := strings.TrimSpace(strings.Join(args, " ")); a != "" {
			return xeCard(cfg, a, getSnapshot(), now), ""
		}
		return statusXe(cfg, now), ""
	case "app":
		return statusApp(cfg, now), ""
	case "tat":
		if len(args) == 0 {
			return "Gõ kèm PIN: <code>/tat 1234</code>", ""
		}
		st := loadPinState()
		ok, locked, nst := pinAttempt(cfg, st, args[0], now)
		savePinState(nst)
		if !ok {
			if locked {
				return "", "🔒 <b>Sai PIN " + strconv.Itoa(pinMaxFails) + " lần qua lệnh /tat</b>" + by + " — khoá " +
					strconv.Itoa(int(pinLockFor.Minutes())) + " phút."
			}
			if nst.Until > now.UnixMilli() {
				return "🔒 Đang khoá do sai PIN nhiều lần — thử lại sau.", ""
			}
			return fmt.Sprintf("❌ Sai PIN (còn %d lần thử).", pinMaxFails-nst.Fails), ""
		}
		if cfg.Paused {
			return "⏸ App đang tạm dừng rồi. Gõ /bat để báo lại.", ""
		}
		cfg.Paused = true
		_ = saveCfgEdit(base, cfg)
		return "⏸ Đã tạm dừng báo. Gõ /bat để báo lại (sẽ bù các thay đổi trong lúc dừng).",
			"⏸ <b>Tạm dừng báo xe</b>" + by + " lúc " + now.Format("15:04") + "."
	case "bat":
		if !cfg.Paused {
			return "▶️ App đang báo bình thường.", ""
		}
		cfg.Paused = false
		_ = saveCfgEdit(base, cfg)
		return "▶️ Đã bật lại — lần quét tới sẽ bù các thay đổi trong lúc dừng.",
			"▶️ <b>Báo xe trở lại</b>" + by + " lúc " + now.Format("15:04") + "."
	case "gio":
		if len(args) != 2 || hhmmToMin(args[0]) < 0 || hhmmToMin(args[1]) < 0 {
			return "Cách dùng: <code>/gio 05:00 21:00</code> (cả ngày: <code>/gio 00:00 23:59</code>)\nHiện tại: " +
				cfg.watchFrom() + "–" + cfg.watchTo(), ""
		}
		cfg.WatchFrom, cfg.WatchTo, cfg.WatchSet = normHHMM(args[0]), normHHMM(args[1]), true
		_ = saveCfgEdit(base, cfg)
		return "✅ Khung giờ: " + cfg.watchFrom() + "–" + cfg.watchTo(),
			"⚙️ Đổi khung giờ theo dõi thành <b>" + cfg.watchFrom() + "–" + cfg.watchTo() + "</b>" + by + "."
	case "ca":
		if len(args) == 0 {
			return "Cách dùng: <code>/ca tat</code> hoặc <code>/ca 05:00-08:00,11:00-14:00</code>\nHiện tại: " + esc(cfg.shiftsRaw()), ""
		}
		v := strings.Join(args, "")
		if (Config{Shifts: v}).shiftsOff() {
			cfg.Shifts = "tắt"
		} else if len(parseShifts(v)) == 0 {
			return "❌ Không đọc được danh sách ca. Ví dụ: <code>/ca 05:00-08:00,11:00-14:00</code>", ""
		} else {
			cfg.Shifts = v
		}
		_ = saveCfgEdit(base, cfg)
		return "✅ Ca: " + esc(cfg.shiftsRaw()), "⚙️ Đổi tin đầu ca thành <b>" + esc(cfg.shiftsRaw()) + "</b>" + by + "."
	case "tre":
		n, err := firstInt(args)
		if err != nil || n < 0 || n > 600 {
			return "Cách dùng: <code>/tre 30</code> (0 = tắt báo trễ)\nHiện tại: " + minOrOff(cfg.lateMin()), ""
		}
		cfg.LateMin = intPtr(n)
		_ = saveCfgEdit(base, cfg)
		return "✅ Báo xe trễ: " + minOrOff(cfg.lateMin()), "⚙️ Đổi ngưỡng báo xe trễ thành <b>" + minOrOff(cfg.lateMin()) + "</b>" + by + "."
	case "capnhat":
		r, n := updateCommand(cfg, args, now)
		if n != "" {
			n += by
		}
		return r, n
	case "bangiao":
		n, err := firstInt(args)
		if err != nil || n < 0 || n > 600 {
			return "Cách dùng: <code>/bangiao 90</code> (0 = tắt)\nHiện tại: " + minOrOff(cfg.handoverMin()), ""
		}
		cfg.HandoverMin = intPtr(n)
		_ = saveCfgEdit(base, cfg)
		return "✅ Báo xe kẹt bàn giao: " + minOrOff(cfg.handoverMin()),
			"⚙️ Đổi ngưỡng báo xe kẹt bàn giao thành <b>" + minOrOff(cfg.handoverMin()) + "</b>" + by + "."
	case "quanly":
		if len(args) == 0 {
			return "👤 Người quản lý bot: " + managerLink(cfg) + "\nĐổi tên: <code>/quanly Lê Nhật</code>", ""
		}
		name := truncate(strings.Join(args, " "), 60)
		cfg.ManagerName = name
		if from != nil && from.Username != "" {
			cfg.ManagerUser = from.Username
		}
		_ = saveCfgEdit(base, cfg)
		return "✅ Người quản lý bot: " + managerLink(cfg),
			"⚙️ Đổi người quản lý bot thành " + managerLink(cfg) + by + "."
	case "quet":
		n, err := firstInt(args)
		if err != nil || n < 2 || n > 60 {
			return "Cách dùng: <code>/quet 5</code> (2–60 phút)\nHiện tại: " + strconv.Itoa(cfg.liveMin()) + " phút", ""
		}
		cfg.LiveMin = intPtr(n)
		_ = saveCfgEdit(base, cfg)
		return fmt.Sprintf("✅ Quét mỗi %d phút (áp dụng từ vòng sau).", n),
			fmt.Sprintf("⚙️ Đổi chu kỳ quét thành <b>%d phút</b>%s.", n, by)
	case "thoitietca": // 🌦 dòng thời tiết trong tin đầu ca
		if len(args) > 0 {
			if !owner {
				return "🔒 Chỉ chủ app bật / tắt được.", ""
			}
			var off bool
			switch strings.ToLower(args[0]) {
			case "tat", "tắt", "off":
				off = true
			case "bat", "bật", "on":
			default:
				return "Cách dùng: /thoitietca · /thoitietca tat · /thoitietca bat", ""
			}
			if err := updateCfg(func(c *Config) { c.NoShiftWeather = off }); err != nil {
				return "⚠️ Không lưu được cài đặt: " + esc(err.Error()), ""
			}
			cfg.NoShiftWeather = off
		}
		if cfg.NoShiftWeather {
			return "🌦 Thời tiết trong tin đầu ca: <b>đang tắt</b> · bật: /thoitietca bat", ""
		}
		return "🌦 Thời tiết trong tin đầu ca: <b>đang bật</b> — nhiệt độ và khả năng mưa trong khung giờ của ca; mưa từ 60% thì nhắc che hàng. Tắt: /thoitietca tat", ""
	case "hiendan": // ✍️ AI trả lời hiện dần từng chữ
		if len(args) > 0 {
			if !owner {
				return "🔒 Chỉ chủ app bật / tắt được.", ""
			}
			var off bool
			switch strings.ToLower(args[0]) {
			case "tat", "tắt", "off":
				off = true
			case "bat", "bật", "on":
			default:
				return "Cách dùng: /hiendan · /hiendan tat · /hiendan bat", ""
			}
			if err := updateCfg(func(c *Config) { c.NoAIStream = off }); err != nil {
				return "⚠️ Không lưu được cài đặt: " + esc(err.Error()), ""
			}
			cfg.NoAIStream = off
		}
		if cfg.NoAIStream {
			return "✍️ AI trả lời hiện dần: <b>đang tắt</b> · bật: /hiendan bat", ""
		}
		return "✍️ AI trả lời hiện dần: <b>đang bật</b> — chat riêng: chữ chạy dần như ChatGPT; nhóm: câu dài mới hiện dần (sửa tin tối đa 8 lần). Câu cần tra web vẫn trả lời một lần. Tắt: /hiendan tat", ""
	case "camxuc": // 😁 thả cảm xúc vào tin anh em trong nhóm
		if len(args) > 0 {
			if !owner {
				return "🔒 Chỉ chủ app bật / tắt được.", ""
			}
			var off bool
			switch strings.ToLower(args[0]) {
			case "tat", "tắt", "off":
				off = true
			case "bat", "bật", "on":
			default:
				return "Cách dùng: /camxuc · /camxuc tat · /camxuc bat", ""
			}
			if err := updateCfg(func(c *Config) { c.NoChatReact = off }); err != nil {
				return "⚠️ Không lưu được cài đặt: " + esc(err.Error()), ""
			}
			cfg.NoChatReact = off
		}
		state := "<b>đang bật</b> · tắt: /camxuc tat"
		if cfg.NoChatReact {
			state = "<b>đang tắt</b> · bật: /camxuc bat"
		}
		return "😁 Thả cảm xúc vào tin anh em: " + state + "\n" +
			"Bot thỉnh thoảng thả 🤣 khi cười · 👏 khi xong việc · 🙏 khi cảm ơn · 🫡 khi than mệt · 🎉 khi có chuyện vui. " +
			"Không nhắn chữ; mỗi người cách nhau ít nhất 30 phút, cả nhóm tối đa 8 lần/ngày; tự im khi nhóm đang 🤫 hỏi mới trả lời.", ""
	case "nhip": // 🧠 nhịp xe đã học + bật/tắt tự giãn nhịp quét
		if len(args) > 0 {
			if !owner {
				return "🔒 Chỉ chủ app bật / tắt được. Gõ /nhip để xem.", ""
			}
			var off bool
			switch strings.ToLower(args[0]) {
			case "tat", "tắt", "off":
				off = true
			case "bat", "bật", "on":
			default:
				return "Cách dùng: /nhip · /nhip tat · /nhip bat", ""
			}
			if err := updateCfg(func(c *Config) { c.NoAdapt = off }); err != nil {
				return "⚠️ Không lưu được cài đặt: " + esc(err.Error()), ""
			}
			cfg.NoAdapt = off
		}
		return nhipReport(cfg, nhipSnapshot(), pendingHandover(loadSeen()), getSnapshot().Up, now), ""
	case "quetnhanh":
		n, err := firstInt(args)
		if err != nil || n < 0 || n == 1 || n > 30 {
			return "Cách dùng: <code>/quetnhanh 5</code> (2–30 phút, 0 = tắt) — nhịp quét khi có xe sắp tới trong 30 phút\nHiện tại: " + minOrOff(cfg.fastMin()), ""
		}
		cfg.FastMin = intPtr(n)
		_ = saveCfgEdit(base, cfg)
		if cfg.fastMin() == 0 && n > 0 {
			return fmt.Sprintf("✅ Đã lưu %d phút, nhưng không nhanh hơn nhịp thường (%d phút) nên coi như tắt quét nhanh.", n, cfg.liveMin()), ""
		}
		return "✅ Quét nhanh: " + minOrOff(cfg.fastMin()) + " (áp dụng từ vòng sau).",
			"⚙️ Đổi nhịp quét nhanh thành <b>" + minOrOff(cfg.fastMin()) + "</b>" + by + "."
	}
	return "", "" // lệnh lạ: im lặng
}

func firstInt(args []string) (int, error) {
	if len(args) == 0 {
		return 0, fmt.Errorf("thiếu số")
	}
	return strconv.Atoi(strings.TrimSpace(args[0]))
}

func normHHMM(s string) string {
	m := hhmmToMin(s)
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// introText: /gioithieu — giải thích cho mọi người trong nhóm. Theo cài đặt hiện tại.
func introText(cfg Config) string {
	var b strings.Builder
	b.WriteString("🤖 <b>GIỚI THIỆU BOT BÁO XE ĐẾN KHO</b>\n")
	b.WriteString("🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n\n")

	b.WriteString("Bot tự canh <b>xe sắp đến</b> và <b>xe đã đến kho</b> trên GHN")
	if fullDay(cfg) {
		b.WriteString(" cả ngày")
	} else {
		b.WriteString(" từ " + cfg.watchFrom() + " đến " + cfg.watchTo())
	}
	b.WriteString(" rồi nhắn vào nhóm này. Mỗi chuyến chỉ báo khi có việc, không lặp lại.\n\n")

	on := cfg.groupAllows // chỉ giới thiệu loại tin nhóm thật sự nhận (/caidat → Tin vào nhóm)
	b.WriteString("🔔 <b>TIN CÓ CHUÔNG — cần chú ý</b>\n")
	if on("moi") {
		b.WriteString("🔵 <b>Xe sắp đến kho</b> — chuyến mới xuất hiện, kèm giờ dự kiến, tài xế, số kiện\n")
		b.WriteString("➕ <b>Xe tăng cường</b> — ca nào có nhiều xe hơn mọi ngày, tin 🔵 ghi rõ để chuẩn bị người\n")
	}
	if on("den") {
		b.WriteString("🟠 <b>Xe đã đến kho</b> — báo 1 lần khi xe vào kho, kèm số kiện cần nhận\n")
	}
	if l := cfg.lateMin(); l > 0 && on("tre") {
		b.WriteString(fmt.Sprintf("⏰ <b>Xe trễ</b> — quá giờ dự kiến %d phút chưa vào kho, kèm SĐT tài xế và vị trí xe\n", l))
	}
	if h := cfg.handoverMin(); h > 0 && on("bangiao") {
		b.WriteString(fmt.Sprintf("⏳ <b>Xe kẹt bàn giao</b> — vào kho quá %d phút chưa bàn giao xong\n", h))
	}
	if on("loidai") || on("caidat") {
		b.WriteString("📡 <b>Sự cố</b> — bot mất kết nối GHN quá 5 phút hoặc bị tắt ngang (lúc đó bot không báo được, xem trên web)\n")
	}
	b.WriteString("\n🔕 <b>TIN IM LẶNG — xem khi cần</b>\n")
	if on("tangmanh") {
		b.WriteString("🔥 Số kiện của chuyến sắp đến tăng mạnh (từ 50 kiện — tin này có chuông)\n")
	}
	if !cfg.shiftsOff() && on("ca") {
		b.WriteString("🕐 Tóm tắt đầu ca: xe trong kho + xe sắp đến\n")
	}
	if on("tongket") {
		if !fullDay(cfg) {
			b.WriteString("📊 Tổng kết cuối ngày lúc " + cfg.watchTo() + ": số xe, số kiện, xe trễ, bàn giao\n")
		} else {
			b.WriteString("📊 Tổng kết mỗi ngày lúc nửa đêm\n")
		}
	}
	if on("mat") {
		b.WriteString("❔ Chuyến không còn ở \"Sắp đến\" — có thể bị huỷ hoặc đổi kho\n")
	}
	if on("moinhom") {
		b.WriteString("🆕 Bot vừa được nâng cấp — tóm tắt điểm mới\n")
	}
	b.WriteString("\n")

	b.WriteString("💬 <b>LỆNH AI CŨNG DÙNG ĐƯỢC</b>\n")
	b.WriteString("/xe — xem xe đang trong kho và xe sắp đến\n")
	b.WriteString("/moi — bot vừa nâng cấp có gì mới\n")
	b.WriteString("/app — xem bot có đang chạy không\n")
	b.WriteString("/lenh — tất cả lệnh\n\n")

	if cfg.AIEnabled {
		b.WriteString("🤖 <b>TRỢ LÝ AI — HỎI GÌ CŨNG ĐƯỢC</b>\n")
		if _, u := botIdentity(); u != "" {
			b.WriteString("Nhắc @" + esc(u) + ", trả lời tin của bot, hoặc gõ <i>bot ơi …</i>\n")
		} else {
			b.WriteString("Nhắc tên bot, trả lời tin của bot, hoặc gõ <i>bot ơi …</i>\n")
		}
		b.WriteString("Ví dụ: <i>bot ơi sáng nay xe nào trễ nhất?</i> · gửi ảnh kèm <i>bot ơi cộng giúp các số trên ảnh</i>\n")
		if cfg.GroqKey != "" {
			b.WriteString("🎤 Đang bận tay? Gửi <b>tin thoại</b> bắt đầu bằng \"bot ơi…\" (tối đa 1 phút)\n")
		} else {
			b.WriteString("🎤 Đang bận tay? <b>Trả lời tin của bot bằng tin thoại</b> (tối đa 1 phút)\n")
		}
		b.WriteString("🔎 Để trả lời đúng ngữ cảnh, bot đọc tin trò chuyện trong nhóm của ngày hôm nay (sang ngày tự xoá) " +
			"và gửi câu hỏi tới dịch vụ AI (" + aiVendors(cfg) + "). Đừng gửi thông tin riêng tư khi gọi bot.\n\n")
	}

	b.WriteString("ℹ️ <b>Lưu ý</b>\n")
	b.WriteString("• Giờ dự kiến là theo lịch GHN, không phải GPS.\n")
	b.WriteString("• Bot chỉ đọc dữ liệu, không thao tác gì trên GHN.\n\n")
	b.WriteString("👤 Bot báo sai, im lặng lâu hoặc có tin ⚠️ → liên hệ " + managerPlain(cfg) + ".")
	return b.String()
}

func helpText() string {
	return "🤖 <b>LỆNH CỦA BOT</b>\n" +
		"/gioithieu — bot báo những gì, ý nghĩa ký hiệu\n" +
		"/xe — hỏi tình hình xe (bot hỏi lại anh cần gì) · /xe MT ai lái\n" +
		"/kien — số kiện · /kien MT, /kien ca 2\n" +
		"/taixe — tài xế + SĐT · /taixe MT\n" +
		"/caxe — xe theo ca · /caxe 2\n" +
		"/truc — lịch trực hôm nay + tuần tới · /truc mai\n" +
		"/moi — bot vừa nâng cấp có gì mới\n" +
		"/hoi … — hỏi trợ lý AI (hoặc nhắc tên bot, trả lời tin của bot, \"bot ơi …\")\n" +
		"/app — bot có đang chạy không\n" +
		"\n<b>Chủ app:</b>\n" +
		"/caidat — mọi cài đặt bằng nút bấm\n" +
		"/saoluu — gửi tệp sao lưu (khoá bằng PIN); khôi phục: chuyển tiếp tệp đó cho bot\n" +
		"/tat &lt;PIN&gt; — tạm dừng báo · /bat — báo lại\n" +
		"/viec — giao việc bằng lời: nhắc giờ, canh xe\n" +
		"/tuhoc — em dở chỗ nào, học được gì · /dudoan — thói quen xe\n" +
		"/nho — ghi sổ tay; gửi kèm ảnh, PDF, Word thì em tự đọc\n" +
		"/capnhat — xem / cài bản mới\n" +
		"<i>Lệnh gõ tay vẫn dùng được: /gio /ca /tre /quet /bangiao /quanly /kythuat</i>"
}

// statusXe: /xe — tình hình kho từ lần quét gần nhất.
func statusXe(cfg Config, now time.Time) string {
	s := getSnapshot()
	var b strings.Builder
	b.WriteString("📋 <b>TÌNH HÌNH KHO — " + now.Format("15:04") + "</b>\n")
	b.WriteString("🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n")
	if s.At.IsZero() {
		b.WriteString("Chưa có số liệu — app chưa quét lần nào từ lúc bật (ngoài khung giờ hoặc vừa khởi động).")
		return b.String()
	}
	if cfg.Paused {
		b.WriteString("⏸ <i>App đang tạm dừng — số liệu có thể đã cũ.</i>\n")
	}
	b.WriteString(classicBlocks(s.Arr, s.Up, 8, 10, now))
	if seen := loadSeen(); seen.Day.Pending {
		n := 0
		for _, k := range seen.Day.Arrived {
			n += k
		}
		b.WriteString(fmt.Sprintf("📊 Từ đầu ngày: %d xe đã đến · %d kiện · %d xe trễ\n", len(seen.Day.Arrived), n, seen.Day.Late))
	}
	b.WriteString("🕐 Số liệu lúc " + s.At.Format("15:04") + gapNote(s))
	return b.String()
}

// sessionLine: tình trạng SESSION cho /app — luôn có 1 dòng.
func sessionLine(cfg Config, now time.Time) string {
	if cfg.Session == "" {
		if cfg.autoSessionOn() {
			return "🔑 SESSION GHN: chưa có — sẽ tự lấy từ Chrome khi quét"
		}
		return "🔑 SESSION GHN: ❌ chưa có — cần dán ở mục 1"
	}
	exp, ok := jwtExpiredAt(cfg.Session)
	if !ok {
		s := "🔑 SESSION GHN: có, không đọc được hạn"
		if cfg.autoSessionOn() {
			s += " — hết hạn thì app tự lấy lại từ Chrome"
		}
		return s
	}
	left := exp.Sub(now)
	if left <= 0 {
		return "🔑 SESSION GHN: ❌ đã hết hạn lúc " + exp.Local().Format("02/01 15:04") + " — sẽ tự lấy lại từ Chrome"
	}
	return fmt.Sprintf("🔑 SESSION GHN còn: %s (hết lúc %s, tự gia hạn khi còn dưới 4 giờ)",
		durVi(left.Round(time.Minute)), exp.Local().Format("02/01 15:04"))
}

// statusApp: /app — app còn sống không + cài đặt.
func statusApp(cfg Config, now time.Time) string {
	var b strings.Builder
	b.WriteString("🤖 <b>TRẠNG THÁI APP</b> — v" + version + "\n")
	b.WriteString("🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n")
	switch {
	case cfg.Paused:
		b.WriteString("⏸ Đang <b>tạm dừng</b> — gõ /bat để báo lại\n")
	case inWatchWindow(now, cfg):
		b.WriteString("▶️ Đang theo dõi\n")
	default:
		b.WriteString("🌙 Ngoài khung giờ — quét lại lúc " + cfg.watchFrom() + "\n")
	}
	if t := lastScanTime(); !t.IsZero() {
		b.WriteString("🕐 Quét lần cuối: " + t.Format("02/01 15:04") + "\n")
	} else {
		b.WriteString("🕐 Quét lần cuối: chưa quét lần nào từ lúc cài\n")
	}
	b.WriteString(sessionLine(cfg, now) + "\n")
	b.WriteString("⏱ Khung giờ: " + cfg.watchFrom() + "–" + cfg.watchTo() +
		fmt.Sprintf(" · quét %d phút (nhanh %s%s)\n", cfg.liveMin(), minOrOff(cfg.fastMin()), adaptNote(cfg)))
	b.WriteString("🕐 Tin đầu ca: " + esc(cfg.shiftsRaw()) + "\n")
	b.WriteString("⏰ Báo xe trễ: " + minOrOff(cfg.lateMin()) + "\n")
	b.WriteString("⏳ Báo kẹt bàn giao: " + minOrOff(cfg.handoverMin()) + "\n")
	b.WriteString("📨 Gửi tới: " + esc(cfg.groupLabel()) + "\n")
	if latest, _, _, _, _ := upd.snapshot(); latest.Version != "" && isNewer(latest.Version, version) {
		b.WriteString("⬆️ Có bản mới v" + esc(latest.Version) + " — /capnhat\n")
	} else if cfg.autoUpdateOn() {
		b.WriteString("🔄 Tự cập nhật: bật (ngoài giờ theo dõi)\n")
	} else {
		b.WriteString("🔄 Tự cập nhật: tắt\n")
	}
	b.WriteString("👤 Liên hệ " + managerPlain(cfg))
	return b.String()
}

// aiVendors: tên các dịch vụ AI đang dùng (cho dòng minh bạch trong /gioithieu).
func aiVendors(cfg Config) string {
	var v []string
	if cfg.GeminiKey != "" {
		v = append(v, "Google Gemini")
	}
	if cfg.GroqKey != "" {
		v = append(v, "Groq")
	}
	if cfg.ClaudeKey != "" {
		v = append(v, "Anthropic Claude")
	}
	if len(v) == 0 {
		return "Google / Groq / Anthropic"
	}
	return strings.Join(v, ", ")
}
