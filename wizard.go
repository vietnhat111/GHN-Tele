package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Cài đặt lần đầu trên máy kho (cửa sổ dòng lệnh): tìm chat, nhập SESSION, token, chọn nơi nhận tin.

type chatChoice struct {
	chat   tgChat
	id     string
	thread int
	last   string
}

// scanChats: các chat gần đây đã nhắn cho bot (nhóm/kênh trước, mới nhất trước).
func scanChats(token string) ([]chatChoice, error) {
	ups, err := fetchTgUpdates(token)
	saved := loadBotState().Chats // app đang chạy thì bot đã "nhận" tin trước → lấy từ bản ghi
	if err != nil && len(saved) == 0 {
		return nil, err
	}
	var list []chatChoice
	idx := map[string]int{}
	for i := len(ups) - 1; i >= 0; i-- { // mới nhất trước
		inc := ups[i].Message
		if inc == nil {
			inc = ups[i].ChannelPost
		}
		if inc == nil {
			continue
		}
		id := rawIDString(inc.Chat.ID)
		if id == "" {
			continue
		}
		txt := strings.TrimSpace(inc.Text)
		if txt == "" {
			txt = strings.TrimSpace(inc.Caption)
		}
		if _, ok := idx[id]; ok {
			continue // đã có bản mới hơn (đang duyệt từ mới → cũ)
		}
		idx[id] = len(list)
		list = append(list, chatChoice{chat: inc.Chat, id: id, thread: inc.MessageThreadID, last: txt})
	}
	for _, c := range saved {
		if _, ok := idx[c.ID]; ok {
			continue
		}
		idx[c.ID] = len(list)
		list = append(list, chatChoice{chat: tgChat{ID: json.RawMessage(strconv.Quote(c.ID)), Type: c.Type, Title: c.Name},
			id: c.ID, thread: c.Thread, last: c.Last})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].chat.isGroup() && !list[j].chat.isGroup() })
	return list, nil
}

func findChatID() {
	cfg := loadCfg()
	if cfg.TelegramToken == "" {
		fmt.Println("Cần Bot Token trước. Vào mục sửa cấu hình (1).")
		waitEnter()
		return
	}
	if u := tgBotUsername(cfg.TelegramToken); u != "" {
		fmt.Println("Bot đang dùng: @" + u)
	} else {
		fmt.Println("⚠️ Không gọi được getMe — kiểm tra lại Bot Token.")
	}
	fmt.Println()
	fmt.Println("Để bot gửi được vào NHÓM:")
	fmt.Println("  1. Mở nhóm cần nhận tin → Add member → thêm bot ở trên")
	fmt.Println("  2. Gõ /start trong nhóm (bot luôn nhận được lệnh này)")
	fmt.Println("     Nếu bot bật Privacy mà vẫn không thấy nhóm: @BotFather → /setprivacy → Disable")
	fmt.Println("  3. Quay lại đây, Enter để quét")
	fmt.Print("\nEnter để quét tin nhắn gần đây... ")
	_, _ = stdin.ReadString('\n')

	list, err := scanChats(cfg.TelegramToken)
	if err != nil {
		fmt.Println("❌", err)
		waitEnter()
		return
	}

	if len(list) == 0 {
		fmt.Println()
		fmt.Println("Chưa thấy chat nào. Kiểm tra:")
		fmt.Println("  • Bot đã được thêm vào nhóm chưa?")
		fmt.Println("  • Đã gửi /start hoặc 1 tin trong nhóm chưa?")
		fmt.Println("  • Bot có bị bật Privacy không? (BotFather → /setprivacy → Disable)")
		waitEnter()
		return
	}

	hasGroup := false
	fmt.Println()
	for i, c := range list {
		icon := "👤"
		if c.chat.isGroup() {
			icon = "👥"
			hasGroup = true
		}
		fmt.Printf("  %2d) %s [%s] %s — %s\n", i+1, icon, c.chat.kindVi(), c.chat.name(), c.id)
		if c.last != "" {
			fmt.Printf("      tin cuối: %s\n", truncate(strings.ReplaceAll(c.last, "\n", " "), 60))
		}
	}
	if !hasGroup {
		fmt.Println()
		fmt.Println("⚠️ Chưa thấy nhóm nào. Thêm bot vào nhóm rồi gõ /start trong nhóm, sau đó quét lại.")
	}

	fmt.Println()
	sel := ask(fmt.Sprintf("Chọn số để nhận tin (1-%d)", len(list)), "1")
	n, err := strconv.Atoi(strings.TrimSpace(sel))
	if err != nil || n < 1 || n > len(list) {
		fmt.Println("❌ Số không hợp lệ.")
		waitEnter()
		return
	}
	ch := list[n-1]
	if ch.chat.isGroup() {
		cfg.TelegramChat = ch.id
		cfg.TelegramThread = ch.thread
		fmt.Printf("✅ Nhóm nhận tin: «%s» (%s)\n", ch.chat.name(), ch.id)
	} else {
		cfg.TelegramPersonal = ch.id
		fmt.Printf("✅ Chat riêng nhận tin: «%s» (%s)\n", ch.chat.name(), ch.id)
	}

	// chọn nơi nhận
	hasG := cfg.TelegramChat != ""
	hasP := cfg.TelegramPersonal != ""
	switch {
	case hasG && hasP:
		fmt.Println("Báo vào: 1 nhóm · 2 chat riêng · 3 cả hai")
		choice := ask("Chọn", "3")
		switch choice {
		case "1":
			cfg.NotifyMode = "group"
		case "2":
			cfg.NotifyMode = "personal"
		default:
			cfg.NotifyMode = "both"
		}
	case hasG:
		cfg.NotifyMode = "group"
	default:
		cfg.NotifyMode = "personal"
	}
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Không lưu được config:", err)
		waitEnter()
		return
	}
	fmt.Println("→ Sẽ báo vào:", cfg.groupLabel())
	fmt.Println("   (chọn thêm nơi còn lại ở mục 4 lần nữa, rồi chọn 'cả hai')")
	if askYes("Gửi tin thử vào đây luôn? (Y/n)", "Y") {
		if err := sendTelegram(cfg, "🧪 <b>Tin thử</b> — đã nối được tới "+esc(ch.chat.name())+" ("+time.Now().Format("15:04:05")+")"); err != nil {
			fmt.Println("❌", err)
			fmt.Println("   'chat not found' = bot đã bị mời khỏi nhóm, hoặc chọn nhầm chat.")
		} else {
			fmt.Println("✅ Đã gửi. Kiểm tra nhóm trên Telegram.")
		}
	}
	waitEnter()
}

// setArriveSoon: đổi số phút báo trước khi xe đến (0 = tắt báo trước).

// menuSession: bật/tắt tự lấy SESSION từ trình duyệt + lấy ngay.
func menuSession() {
	cfg := loadCfg()
	state := "tắt"
	def := "N"
	if cfg.autoSessionOn() {
		state, def = "bật", "Y"
	}
	fmt.Println("Tự lấy SESSION GHN từ Chrome/Edge/Cốc Cốc khi hết hạn: " + state)
	fmt.Println("(app đọc file Local Storage của trình duyệt, không sửa gì; cần đã đăng nhập nhanh.ghn.vn)")
	cfg.AutoSession = boolPtr(askYes("Bật tự lấy SESSION? (Y/n)", def))
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Lỗi lưu:", err)
	}
	fmt.Printf("→ Tự lấy SESSION: %v\n", cfg.autoSessionOn())
	if askYes("Lấy SESSION từ trình duyệt ngay bây giờ? (Y/n)", "Y") {
		if err := tryBrowserSession(&cfg, true); err != nil {
			fmt.Println("❌", err)
			fmt.Println("   Xem chi tiết bằng: ghn-tele.exe --debug-session")
		} else {
			fmt.Println("✅ Đã lấy và lưu SESSION mới.")
		}
	}
	waitEnter()
}

// menuBot: bật/tắt bot 2 chiều.

func onOff(b bool) string {
	if b {
		return "bật"
	}
	return "tắt"
}

func boolStr(b bool) string {
	if b {
		return "Y"
	}
	return "N"
}

func printHelp() {
	fmt.Println(appTitle + " v" + version)
	fmt.Println()
	fmt.Println("Cách dùng:")
	fmt.Println("  ghn-tele.exe                  mở bảng điều khiển")
	fmt.Println("  ghn-tele.exe --watch, -w      chạy theo dõi (app tự bật khi cần)")
	fmt.Println("  ghn-tele.exe --setup          cài đặt nhanh (tự lấy SESSION, mã kho, nhóm)")
	fmt.Println("  ghn-tele.exe --stop           dừng theo dõi đang chạy (cần PIN, báo vào nhóm)")
	fmt.Println("  ghn-tele.exe --ensure         không chạy thì bật lại (Task Scheduler gọi mỗi 5 phút)")
	fmt.Println("  ghn-tele.exe --update         kiểm tra + cài bản mới từ GitHub ngay")
	fmt.Println("  ghn-tele.exe --run-once, -r   gửi báo cáo ngay 1 lần")
	fmt.Println("  ghn-tele.exe --session, -s    lấy SESSION GHN từ Chrome")
	fmt.Println("  ghn-tele.exe --doctor         kiểm tra toàn bộ")
	fmt.Println("  ghn-tele.exe --demo, -d       xem trước tin nhắn")
	fmt.Println("  ghn-tele.exe --install-watch  cài tự chạy khi đăng nhập")
	fmt.Println("  ghn-tele.exe --remove-watch   bỏ tự chạy")
	fmt.Println("  ghn-tele.exe --version, -v")
	fmt.Println()
	fmt.Println("Dữ liệu cạnh exe: config.json · seen.json · ghn-tele.log")
}

// pickChats: tự chọn nơi nhận từ danh sách chat bot thấy được.
// Nhóm: lấy nhóm mới nhắn gần nhất (cần hỏi nếu có nhiều nhóm).
// Riêng: lấy chat riêng mới nhất (thường là anh đã nhắn /start cho bot).
func pickChats(list []chatChoice) (group, personal *chatChoice, nGroups, nPriv int) {
	for i := range list {
		c := &list[i]
		if c.chat.isGroup() {
			nGroups++
			if group == nil {
				group = c
			}
		} else {
			nPriv++
			if personal == nil {
				personal = c
			}
		}
	}
	return
}

// wizardSession: lấy SESSION + mã kho từ trình duyệt; thất bại thì cho thử lại / dán tay.
func wizardSession(cfg *Config) {
	fmt.Println("── Bước 1/3: SESSION GHN + mã kho (tự lấy từ Chrome/Edge/Cốc Cốc)")
	for {
		err := tryBrowserSession(cfg, true)
		if err == nil {
			fmt.Printf("✅ Đã lấy SESSION • kho %s\n", cfg.LocationID)
			if exp, ok := jwtExpiredAt(cfg.Session); ok {
				fmt.Printf("   SESSION còn %.0f giờ — app tự gia hạn / lấy lại khi gần hết.\n", time.Until(exp).Hours())
			}
			return
		}
		fmt.Println("⚠️ Chưa lấy được:", err)
		fmt.Println("   → Mở Chrome trên máy này, đăng nhập nhanh.ghn.vn, vào trang KTC – Vận tải, rồi quay lại.")
		switch strings.ToLower(ask("Enter = thử lại • d = dán tay • b = bỏ qua", "")) {
		case "d":
			cfg.Session = ask("SESSION", cfg.Session)
			if cfg.LocationID == "" {
				fmt.Println("Mã kho: F12 → Console → copy(localStorage.getItem('CURRENT_HUB_SORTING'))")
				cfg.LocationID = ask("Mã kho", "")
			}
			return
		case "b":
			return
		}
	}
}

// wizardToken: hỏi Bot Token tới khi Telegram xác nhận đúng.
func wizardToken(cfg *Config) string {
	fmt.Println()
	fmt.Println("── Bước 2/3: Bot Telegram (tạo ở @BotFather → /newbot → copy token)")
	for {
		tok := strings.TrimSpace(ask("Bot Token", cfg.TelegramToken))
		if tok == "" {
			return ""
		}
		if u := tgBotUsername(tok); u != "" {
			cfg.TelegramToken = tok
			fmt.Println("✅ Bot: @" + u)
			return u
		}
		fmt.Println("❌ Token sai hoặc không có mạng — dán lại (Enter trống = bỏ qua).")
	}
}

// wizardChats: quét chat bot nhận được, tự chọn nhóm / chat riêng.
func wizardChats(cfg *Config, bot string) {
	fmt.Println()
	fmt.Println("── Bước 3/3: Nơi nhận tin")
	fmt.Println("   • Nhóm: thêm @" + bot + " vào nhóm, gõ /start trong nhóm")
	fmt.Println("   • Chat riêng (tuỳ chọn): mở @" + bot + ", bấm Start")
	for {
		ask("Làm xong thì Enter để quét", "")
		list, err := scanChats(cfg.TelegramToken)
		if err != nil {
			fmt.Println("❌", err)
		}
		group, personal, nG, nP := pickChats(list)
		if nG > 1 {
			fmt.Println("Thấy nhiều nhóm:")
			var groups []chatChoice
			for _, c := range list {
				if c.chat.isGroup() {
					groups = append(groups, c)
					fmt.Printf("  %d) %s — %s\n", len(groups), c.chat.name(), c.id)
				}
			}
			if n, e := strconv.Atoi(ask("Chọn nhóm", "1")); e == nil && n >= 1 && n <= len(groups) {
				group = &groups[n-1]
			}
		}
		if nP > 1 {
			fmt.Printf("Chat riêng mới nhất: %s — %s\n", personal.chat.name(), personal.id)
		}
		if group != nil {
			cfg.TelegramChat, cfg.TelegramThread = group.id, group.thread
			fmt.Printf("✅ Nhóm: «%s»\n", group.chat.name())
		}
		if personal != nil && askYes(fmt.Sprintf("Báo cả vào chat riêng «%s»? (Y/n)", personal.chat.name()), "Y") {
			cfg.TelegramPersonal = personal.id
			fmt.Printf("✅ Chat riêng: «%s»\n", personal.chat.name())
		}
		if cfg.TelegramChat != "" || cfg.TelegramPersonal != "" {
			switch {
			case cfg.TelegramChat != "" && cfg.TelegramPersonal != "":
				cfg.NotifyMode = "both"
			case cfg.TelegramChat != "":
				cfg.NotifyMode = "group"
			default:
				cfg.NotifyMode = "personal"
			}
			return
		}
		fmt.Println("⚠️ Chưa thấy chat nào. Bot đã ở trong nhóm và đã gõ /start chưa?")
		fmt.Println("   Nhóm vẫn không hiện: @BotFather → /setprivacy → chọn bot → Disable.")
		if strings.ToLower(ask("Enter = quét lại • b = bỏ qua (chọn sau ở mục 4)", "")) == "b" {
			return
		}
	}
}

// wizard: cài đặt gần như tự động — chỉ cần dán Bot Token và bấm Enter.
func wizard() {
	fmt.Println("===== CÀI ĐẶT NHANH =====")
	fmt.Println("Chỉ cần: Chrome đã đăng nhập nhanh.ghn.vn + Bot Token. Còn lại app tự làm.")
	fmt.Println()
	cfg := loadCfg()
	if cfg.Limit <= 0 {
		cfg.Limit = 50
	}
	wizardSession(&cfg)
	_ = saveCfg(cfg)

	bot := wizardToken(&cfg)
	_ = saveCfg(cfg)
	if bot != "" {
		wizardChats(&cfg, bot)
	}
	if cfg.LiveMin == nil {
		cfg.LiveMin = intPtr(5)
	}
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Không lưu được:", err)
		waitEnter()
		return
	}

	fmt.Println()
	fmt.Println("── Thiết lập mặc định (đổi ở mục 1 / mục 8):")
	fmt.Printf("   Quét %d phút (nhanh %s khi có xe sắp tới) • khung %s–%s\n", cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo())
	fmt.Printf("   Ca: %s • báo xe trễ: %s\n", cfg.shiftsRaw(), minOrOff(cfg.lateMin()))

	if !cfgReady(cfg) {
		fmt.Println()
		fmt.Println("⚠️ Còn thiếu:", strings.Join(cfgMissing(cfg), ", "), "— chạy lại mục 1 khi sẵn sàng.")
		waitEnter()
		return
	}
	if err := sendTelegram(cfg, "🧪 <b>Kết nối thành công</b> — kho <code>"+esc(cfg.LocationID)+"</code> sẽ báo vào đây."); err != nil {
		fmt.Println("❌ Gửi tin thử lỗi:", err)
	} else {
		fmt.Println("✅ Đã gửi tin thử — xem Telegram.")
	}
	fmt.Println()
	if askYes("Bật theo dõi ngay + tự chạy mỗi khi đăng nhập Windows? (Y/n)", "Y") {
		autoStart()
	}
	waitEnter()
}
