package main

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Menu dòng lệnh trên máy kho: xem trạng thái, sửa cấu hình, thử GHN / Telegram, gửi báo cáo ngay.

// cfgMissing: những gì còn thiếu để chạy được (để báo rõ).
func cfgMissing(c Config) []string {
	var m []string
	if c.LocationID == "" {
		m = append(m, "mã kho")
	}
	if c.Session == "" && !c.autoSessionOn() {
		m = append(m, "SESSION")
	}
	if c.TelegramToken == "" {
		m = append(m, "Bot Token")
	}
	if c.TelegramChat == "" && c.TelegramPersonal == "" {
		m = append(m, "nơi nhận tin")
	}
	return m
}

// autoStart: cài tự chạy (Windows) + bật chạy nền ngay, không hỏi thêm.
func autoStart() {
	cfg := loadCfg()
	cfg.AutoStart = boolPtr(true)
	_ = saveCfg(cfg)
	if runtime.GOOS == "windows" {
		if out, err := createTasks(exePath(), cfg.autoSessionOn()); err != nil {
			fmt.Printf("⚠️ Chưa cài được tự chạy: %v %s\n   Thử lại ở mục 6.\n", err, strings.TrimSpace(out))
		} else {
			fmt.Println("✅ Đã cài tự chạy khi đăng nhập Windows + tự bật lại mỗi 5 phút nếu bị tắt.")
		}
	}
	if running, pid, _ := watchRunning(); running {
		fmt.Printf("✅ Đang chạy sẵn (PID %d).\n", pid)
		return
	}
	if err := startHiddenWatch(); err != nil {
		fmt.Println("❌ Không chạy nền được:", err)
		return
	}
	time.Sleep(2 * time.Second)
	if ok, pid, _ := watchRunning(); ok {
		fmt.Printf("▶️ Đang theo dõi (chạy nền, PID %d). Đóng cửa sổ này vẫn chạy.\n", pid)
	} else {
		fmt.Println("⚠️ Chưa thấy tiến trình — chạy --doctor để xem.")
	}
}

func editCfg() {
	cfg := loadCfg()
	fmt.Println("Enter để giữ nguyên giá trị trong [ ]")
	if askYes("Đổi mã PIN dừng/sửa app? (y/N)", "N") {
		changePIN(&cfg)
	}
	cfg.ManagerName = ask("Tên người quản lý (hiện trong /gioithieu, bấm vào mở Telegram của chủ app)", cfg.ManagerName)
	cfg.Session = ask("SESSION", cfg.Session)
	cfg.LocationID = ask("Mã kho", cfg.LocationID)
	cfg.TelegramToken = ask("Bot Token", cfg.TelegramToken)
	oldChat := cfg.TelegramChat
	cfg.TelegramChat = ask("Chat ID nhóm / @kenh", cfg.TelegramChat)
	if cleanChatID(cfg.TelegramChat) != oldChat {
		cfg.TelegramThread = 0
	}
	cfg.TelegramPersonal = ask("Chat ID riêng (Enter = không dùng)", cfg.TelegramPersonal)
	fmt.Println("Báo vào: 1 nhóm · 2 chat riêng · 3 cả hai")
	cur := "1"
	switch cfg.notifyMode() {
	case "personal":
		cur = "2"
	case "both":
		cur = "3"
	}
	switch ask("Chọn", cur) {
	case "2":
		cfg.NotifyMode = "personal"
	case "3":
		cfg.NotifyMode = "both"
	default:
		cfg.NotifyMode = "group"
	}
	cfg.WatchFrom = ask("Theo dõi từ giờ", cfg.watchFrom())
	cfg.WatchTo = ask("Theo dõi đến giờ", cfg.watchTo())
	cfg.WatchSet = true
	if n, err := strconv.Atoi(ask("Quét mỗi (phút)", strconv.Itoa(cfg.liveMin()))); err == nil && n >= 1 && n <= 60 {
		cfg.LiveMin = intPtr(n)
	}
	cfg.Shifts = ask("Danh sách ca ('tắt' = không báo đầu ca)", cfg.shiftsRaw())
	if n, err := strconv.Atoi(ask("Báo xe trễ quá bao nhiêu phút (0 = tắt)", strconv.Itoa(cfg.lateMin()))); err == nil && n >= 0 {
		cfg.LateMin = intPtr(n)
	}
	if n, err := strconv.Atoi(ask("Quét nhanh mỗi (phút) khi có xe sắp tới trong 30' (0 = tắt)", strconv.Itoa(cfg.fastMin()))); err == nil && n >= 0 {
		cfg.FastMin = intPtr(n)
	}
	if n, err := strconv.Atoi(ask("Báo xe trong kho quá bao nhiêu phút chưa bàn giao xong (0 = tắt)", strconv.Itoa(cfg.handoverMin()))); err == nil && n >= 0 {
		cfg.HandoverMin = intPtr(n)
	}
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Lỗi lưu:", err)
	} else {
		fmt.Println("✅ Đã lưu.")
	}
	waitEnter()
}

func menuWindow() {
	cfg := loadCfg()
	fmt.Println("Ngoài khung này app nghỉ, không gọi API. Cả ngày: 00:00 và 23:59.")
	from := ask("Theo dõi TỪ giờ", cfg.watchFrom())
	to := ask("Theo dõi ĐẾN giờ", cfg.watchTo())
	if hhmmToMin(from) < 0 || hhmmToMin(to) < 0 {
		fmt.Println("❌ Giờ không hợp lệ (dạng HH:MM).")
		waitEnter()
		return
	}
	fmt.Println("Ca: mỗi ca bắt đầu sẽ gửi tóm tắt xe sắp đến (cách nhau dấu phẩy). Gõ 'tắt' để bỏ tin đầu ca.")
	shifts := ask("Danh sách ca", cfg.shiftsRaw())
	if !(Config{Shifts: shifts}).shiftsOff() && len(parseShifts(shifts)) == 0 {
		fmt.Println("❌ Danh sách ca không hợp lệ, giữ ca cũ.")
		waitEnter()
		return
	}
	cfg.WatchFrom = from
	cfg.WatchTo = to
	cfg.WatchSet = true
	cfg.Shifts = shifts
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Lỗi lưu:", err)
	} else {
		fmt.Printf("✅ Khung %s–%s • ca %s\n", cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw())
		fmt.Println("Đang chạy nền thì tự áp dụng ở vòng quét sau, không cần bật lại.")
	}
	waitEnter()
}

func showStatus() {
	cfg := loadCfg()
	fmt.Println("Config:", cfgPath)
	fmt.Println("Log   :", logPath)
	running, pid, since := watchRunning()
	if running {
		fmt.Printf("Theo dõi: 🟢 ĐANG CHẠY (PID %d, từ %s)\n", pid, since)
	} else {
		fmt.Println("Theo dõi: 🔴 CHƯA CHẠY (vào mục 5)")
	}
	if t := lastScanTime(); !t.IsZero() {
		fmt.Printf("Lần quét cuối: %s\n", t.Format("02/01 15:04:05"))
	}
	if exp, ok := jwtExpiredAt(cfg.Session); ok {
		fmt.Printf("SESSION: còn %.1f giờ (hết hạn %s)\n", time.Until(exp).Hours(), exp.Local().Format("02/01 15:04"))
	} else {
		fmt.Println("SESSION: không đọc được hạn")
	}
	fmt.Printf("Kho: %s • Nhận tin: %s\n", cfg.LocationID, cfg.groupLabel())
	fmt.Printf("  nhóm: %s • riêng: %s\n", orDash(cfg.TelegramChat), orDash(cfg.TelegramPersonal))
	fmt.Printf("Quét %d phút (nhanh %s) • khung %s–%s\n", cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo())
	fmt.Printf("Báo xe trễ: %s\n", minOrOff(cfg.lateMin()))
	fmt.Printf("Ca: %s\n", cfg.shiftsRaw())
	if lastErr != "" {
		fmt.Println("Lỗi gần nhất:", lastErr)
	}
	fmt.Println("Chi tiết đầy đủ: ghn-tele.exe --doctor")
	waitEnter()
}

func testGHN(c Config) {
	if err := ensureSession(&c); err != nil {
		fmt.Println("❌ SESSION:", err)
		waitEnter()
		return
	}
	arr, err := fetchArrived(c)
	if err != nil {
		fmt.Println("❌ Đã đến kho:", err)
		waitEnter()
		return
	}
	fmt.Printf("✅ Đã đến kho: %d chuyến\n", len(arr.list()))
	for i, it := range arr.list() {
		if i >= 3 {
			break
		}
		fmt.Printf("  %s | %s | %s | %s | %d kiện\n",
			it.PartnerTransportationCode, it.RouteScheduleName, it.VehiclePlate,
			it.DriverName, totalPkg(it.WillDropOff))
	}
	if c.upcomingOn() {
		up, err := fetchUpcoming(c)
		if err != nil {
			fmt.Println("❌ Sắp đến kho:", err)
		} else {
			fmt.Printf("✅ Sắp đến kho: %d chuyến\n", len(up.list()))
			for i, it := range up.list() {
				if i >= 3 {
					break
				}
				fmt.Printf("  %s | %s | %s | %s | %d kiện\n",
					it.PartnerTransportationCode, it.RouteScheduleName, it.VehiclePlate,
					it.DriverName, totalPkg(it.WillDropOff))
			}
		}
	}
	waitEnter()
}

func reportUpcoming(up *ArrivedResp) string {
	var b strings.Builder
	b.WriteString("🔵 <b>SẮP ĐẾN KHO</b>\n")
	list := up.list()
	if len(list) == 0 {
		b.WriteString("Không có chuyến nào.\n")
		return b.String()
	}
	b.WriteString(fmt.Sprintf("Số chuyến: <b>%d</b>\n\n", len(list)))
	for i, it := range list {
		if i >= maxRows {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		b.WriteString("• " + fmtTimeShort(it.ExpectedArrivalTime) + " <b>" + esc(it.PartnerTransportationCode) + "</b>")
		if it.VehiclePlate != "" {
			b.WriteString(" • " + esc(it.VehiclePlate))
		}
		b.WriteString(fmt.Sprintf(" • %d kiện\n", totalPkg(it.WillDropOff)))
	}
	return b.String()
}

func reportArrived(arr *ArrivedResp) string {
	var b strings.Builder
	b.WriteString("🟠 <b>ĐÃ ĐẾN KHO</b>\n")
	list := arr.list()
	if len(list) == 0 {
		b.WriteString("Không có chuyến nào.\n")
		return b.String()
	}
	b.WriteString(fmt.Sprintf("Số chuyến: <b>%d</b>\n\n", len(list)))
	for i, it := range list {
		if i >= maxRows {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		b.WriteString("• " + fmtTimeShort(it.ArrivalTime) + " <b>" + esc(it.PartnerTransportationCode) + "</b>")
		if it.VehiclePlate != "" {
			b.WriteString(" • " + esc(it.VehiclePlate))
		}
		b.WriteString(fmt.Sprintf(" • %d kiện", totalPkg(it.WillDropOff)))
		if st := statusVi(it.StopSessionStatus); st != "-" {
			b.WriteString(" • " + esc(st))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func sendReportNow(cfg Config) error {
	nUp := 0
	if cfg.upcomingOn() {
		up, err := fetchUpcoming(cfg)
		if err != nil {
			lastErr = err.Error()
			logf("[report] Lỗi sắp đến: %v", err)
			return err
		}
		nUp = len(up.list())
		if err := sendTelegram(cfg, reportUpcoming(up)); err != nil {
			return err
		}
		time.Sleep(tgGap)
	}
	arr, err := fetchArrived(cfg)
	if err != nil {
		lastErr = err.Error()
		logf("[report] Lỗi đã đến: %v", err)
		return err
	}
	if err := sendTelegram(cfg, reportArrived(arr)); err != nil {
		return err
	}
	lastErr = ""
	logf("[report] Đã gửi báo cáo: %d sắp đến, %d đã đến", nUp, len(arr.list()))
	return nil
}

func menu() {
	for {
		cfg := loadCfg()
		fmt.Println()
		fmt.Println("==============================================")
		fmt.Println("  " + appTitle + "  v" + version)
		fmt.Println("==============================================")
		if cfgReady(cfg) {
			runTxt := "CHƯA CHẠY"
			if running, pid, _ := watchRunning(); running {
				runTxt = fmt.Sprintf("ĐANG CHẠY (PID %d)", pid)
				if cfg.Paused {
					runTxt += " — ⏸ TẠM DỪNG BÁO (/bat để bật)"
				}
			}
			scan := "chưa quét"
			if t := lastScanTime(); !t.IsZero() {
				scan = t.Format("15:04:05")
			}
			fmt.Printf("  Kho %s → %s\n", cfg.LocationID, cfg.groupLabel())
			fmt.Printf("  Theo dõi: %s • quét %d phút • lần cuối %s\n", runTxt, cfg.liveMin(), scan)
			fmt.Printf("  Khung %s–%s • ca %s\n", cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw())
		} else {
			fmt.Println("  Chưa đủ cấu hình — chọn 1 để cài")
		}
		fmt.Println("----------------------------------------------")
		fmt.Println("  1. Cài đặt nhanh / sửa cấu hình")
		fmt.Println("  2. Gửi tin thử Telegram")
		fmt.Println("  3. Test lấy dữ liệu GHN")
		fmt.Println("  4. Chọn nhóm / chat nhận tin")
		fmt.Println("  5. Chạy / dừng theo dõi")
		fmt.Println("  6. Tự chạy + tự bật lại khi bị tắt")
		fmt.Println("  7. Lấy SESSION từ Chrome")
		fmt.Println("  8. Khung giờ theo dõi + danh sách ca")
		fmt.Println("  9. Xem trạng thái")
		fmt.Println(" 10. Demo tin nhắn Telegram")
		fmt.Println(" 11. Tạo phím tắt dừng Ctrl+Alt+S")
		fmt.Println("  0. Thoát")
		fmt.Print("Chọn: ")
		line, rerr := stdin.ReadString('\n')
		if rerr != nil && strings.TrimSpace(line) == "" {
			return
		}
		switch strings.TrimSpace(line) {
		case "1":
			switch {
			case !cfgReady(loadCfg()):
				wizard() // lần cài đầu: chưa cần PIN
			case !requirePIN("sửa cấu hình"):
			case ask("1 = sửa từng mục • 2 = cài nhanh lại (tự lấy lại SESSION, kho, nhóm)", "1") != "2":
				editCfg()
			default:
				wizard()
			}
		case "2":
			testTelegram(loadCfg())
		case "3":
			testGHN(loadCfg())
		case "4":
			if requirePIN("đổi nơi nhận tin") {
				findChatID()
			}
		case "5":
			menuLive()
		case "6":
			if requirePIN("đổi tự chạy") {
				menuAutoStart()
			}
		case "7":
			menuSession()
		case "8":
			if requirePIN("đổi khung giờ") {
				menuWindow()
			}
		case "9":
			showStatus()
		case "10":
			runDemo()
		case "11":
			makeStopShortcut()
		case "0", "q", "Q":
			return
		default:
			fmt.Println("Chọn số trong menu.")
		}
	}
}

func minOrOff(n int) string {
	if n <= 0 {
		return "tắt"
	}
	return fmt.Sprintf("%d phút", n)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
