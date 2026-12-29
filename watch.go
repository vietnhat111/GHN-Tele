package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// App chỉ làm 3 việc: báo xe sắp đến, báo xe đã đến, và không báo trùng.

var (
	lastScanUnix atomic.Int64
)

// ---------------------------------------------------------------- vòng quét

// resumeWithin: bật lại trong khoảng này kể từ lần quét cuối thì "tiếp tục" —
// báo bù mọi thay đổi trong lúc tắt (tin đã gộp nên không bị dội).
// Quá lâu (hoặc chưa từng chạy) thì lần đầu chỉ ghi nhớ, không báo.
const resumeWithin = 24 * time.Hour

// canResume: seen.json còn mới và có dữ liệu.
func canResume(seen *SeenStore, last, now time.Time) bool {
	if last.IsZero() || now.Sub(last) > resumeWithin || now.Before(last) {
		return false
	}
	return len(seen.Arrived)+len(seen.Sig) > 0
}

func watch() {
	if c := loadCfg(); cfgReady(c) && !c.Handover90 { // chủ app chốt báo kẹt bàn giao 90 phút (máy đang để 60)
		if c.HandoverMin != nil && *c.HandoverMin == 60 {
			c.HandoverMin = intPtr(90)
			logf("[watch] Báo kẹt bàn giao: 60 → 90 phút")
		}
		c.Handover90 = true
		_ = saveCfg(c)
	}
	cfg := loadCfg()
	if !cfgReady(cfg) {
		fmt.Println("Chưa đủ cấu hình. Mở exe (không tham số) để cài trước.")
		waitEnter()
		return
	}
	release, err := acquireWatchLock()
	if err != nil {
		fmt.Println("⚠️ " + err.Error())
		fmt.Println("   Đang có tiến trình khác theo dõi. Xem mục 5 để dừng nó.")
		waitEnter()
		return
	}
	defer release()
	reason := restartReason(fileExists(runningFlagPath()) && !stopIntended(), lastScanTime(), bootTime())
	clearStopIntent()
	markRunning()
	defer clearRunning() // thoát đúng cách → không tính là bị tắt ngang
	ensureTasks(cfg)
	refreshStopShortcut()
	updMsgs, rolledBack := updateOnStart(cfg, reason)
	if rolledBack {
		return // bản cũ đã được đặt lại và sẽ nhận vòng theo dõi
	}
	botStop := make(chan struct{})
	startBot(botStop) // nghe lệnh /xe, /app, /tat… trong lúc theo dõi
	startUpdater(botStop)
	defer close(botStop)
	for _, m := range updMsgs {
		enqueue(m)
	}
	if txt, team, ok := versionNotices(); ok { // chép exe bằng tay cũng báo: chi tiết cho chủ app, tóm tắt cho nhóm
		enqueue(quiet(txt).as("capnhat"))
		if team != "" {
			enqueue(quiet(team).as("moinhom"))
		}
	}
	if m, ok := restartNotice(cfg, reason, lastScanTime(), time.Now()); ok {
		logf("[guard] Lần trước kết thúc bất thường (%s) → báo vào nhóm", reason)
		enqueue(m)
	}

	fmt.Printf("👀 Theo dõi mỗi %d phút (nhanh %s) | Khung %s–%s | Ca: %s | Báo trễ: %s\n",
		cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw(), minOrOff(cfg.lateMin()))
	if !inWatchWindow(time.Now(), cfg) {
		fmt.Printf("⚠️ %s nằm ngoài khung → chờ tới %s mới quét.\n",
			time.Now().Format("15:04"), cfg.watchFrom())
	}
	logf("[watch] Bắt đầu: mỗi %d phút (nhanh %s), khung %s-%s, ca %s, báo trễ %s",
		cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw(), minOrOff(cfg.lateMin()))

	safeGo("dọn nhật ký", cleanOldLogs)
	seen := loadSeen()
	replayMsgs(seen) // lần trước tắt máy giữa lúc ghi → tin nằm trong trạng thái được gửi tiếp
	safeGo("gửi tin", func() { outQ.run(botStop) })
	last := lastScanTime()
	// silent = chưa có gốc để so. Chỉ hạ cờ khi quét THÀNH CÔNG, nếu không lần
	// quét đầu lỗi sẽ làm lần sau coi mọi chuyến là mới.
	silent := !canResume(seen, last, time.Now())
	opening := true                     // tin mở đầu (👀 hoặc ▶️) chưa gửi
	afterUpd := justUpdated(time.Now()) // vừa khởi động lại vì cài bản mới
	if silent {
		logf("[watch] Chưa có dữ liệu gần đây → lần quét đầu chỉ ghi nhớ")
	} else {
		logf("[watch] Tiếp tục từ lần quét %s → báo bù thay đổi", last.Format("02/01 15:04"))
	}
	curShift := ""
	var shiftWait shiftHold
	for {
		now := time.Now()
		if fileExists(forceFlagPath()) { // --update gõ trên máy kho
			upd.requestNow(true)
		}
		if upd.isDue(cfg, now) && listIdle() && rawReadyToUpdate() { // tem từ máy kho đang chờ thì in xong đã
			if p, v, ok := upd.takePrepared(cfg, now); ok {
				latest, _, _, _, _ := upd.snapshot()
				if err := installUpdate(p, v, latest.Notes); err != nil {
					logf("[update] Cài v%s lỗi: %v", v, err)
					alert(cfg, "update", "⚠️ <b>Chưa cài được bản v"+esc(v)+"</b>\n"+esc(truncate(err.Error(), 200))+"\nBản hiện tại vẫn chạy bình thường.")
				} else {
					drainQueue(10 * time.Second)
					return // bản mới (--finish-update) nhận vòng theo dõi
				}
			}
			rawQ.resume() // chưa cài được → nhận lệnh in tiếp
		}
		trucRemindTick(now) // 🔔 tới giờ thì nhắc nhóm trực (1 lần/ngày)
		ckTick(now)         // 🎁 tới giờ thì tự nhận quà mỗi ngày (chạy nền)
		var up []Transport
		inWin := inWatchWindow(now, cfg)
		if summaryDue(cfg, seen.Day, now, inWin) {
			// hết khung giờ (hoặc máy bật lại sau giờ / qua ngày) → tổng kết một lần
			out := []outMsg{loud(summaryWithAI(cfg, seen.Day, now)).as("tongket")} // có chuông (chủ app chọn, 2.58.4)
			go sendNeedDigest(cfg, now)                                            // cụm từ anh em hỏi mà bot chưa hiểu → nhờ chủ app dạy (kèm nút 🎓)
			learnDay := dayOf(seen.Day, now)
			safeGo("tự học", func() { nightTurn(cfg, now, learnDay) }) // 🧠 soạn bài học gửi chủ app duyệt
			if day := dayOf(seen.Day, now); weeklyDue(day) {
				if w := weeklyMsg(cfg, weekTotals(day), loadRoster()); w != "" {
					out = append(out, quiet(w).as("tongket"))
				}
			}
			logf("[watch] Đã gửi tổng kết: %d xe vào kho", len(seen.Day.Arrived))
			seen.Day = newDay()
			commitMsgs(seen, out)
		}
		heartbeat(cfg, now)  // 💓 báo "còn sống" cho healthchecks.io
		autoBackup(cfg, now) // 💾 chưa có bản sao lưu nào → tự gửi 1 bản cho chủ app
		if botStale(now) {   // vòng nghe lệnh im quá 5 phút (báo xe vẫn chạy, nhưng lệnh /xe, AI… không nhận)
			alert(cfg, "botdead", "⚠️ <b>Bot không nhận lệnh</b> (quá 5 phút)\nTin báo xe vẫn gửi bình thường; lệnh /xe, /caidat, AI tạm không trả lời. "+
				"Nếu kéo dài: tắt / bật lại app trên máy kho.")
		}
		if cfg.AIEnabled || cfg.GeminiKey != "" || cfg.ClaudeKey != "" {
			if txt, ok := aiReportYesterday(cfg, now); ok { // qua nửa đêm: báo cáo AI hôm qua cho chủ app
				enqueue(quiet(txt).as("aibaocao"))
			}
		}
		if inWin && !cfg.Paused {
			arr, upList, msgs, ok := safePoll(&cfg, seen, silent)
			up = upList
			if ok {
				setSnapshotGap(arr, upList, lastGap, time.Now())
				noteShiftLoads(cfg, getSnapshot())
				confirmUpdate() // bản mới quét thành công → hết thử việc
				sealOldConfig()
			}
			sh, hasShift := currentShift(now, cfg)
			if ok {
				var out []outMsg
				note := gapNote(getSnapshot())
				if opening {
					opening = false
					if silent {
						out = append(out, quiet(startMsg(cfg, arr, up)+note).as("batapp"))
					} else if afterUpd && len(msgs) == 0 {
						// vừa cài bản mới, không có gì đổi → nhóm đã có tin 🆕 nâng cấp, khỏi báo thêm
						out = append(out, quiet(resumeQuietMsg(arr, up)+note).as("capnhat"))
					} else {
						out = append(out, quiet(resumeMsg(cfg, last, len(msgs), arr, up)+note).as("batapp"))
					}
					if hasShift {
						curShift = sh.Name // vừa bật: tin mở đầu đã có tóm tắt
					}
				}
				silent = false
				shiftDue := hasShift && sh.Name != curShift
				if shiftDue = shiftDue && !shiftWait.hold(getSnapshot(), sh.Name, now); !shiftDue && hasShift && sh.Name != curShift {
					logf("[watch] Chưa có danh sách sắp đến → đợi rồi mới gửi tin đầu ca")
				}
				commitMsgs(seen, append(out, dropNewIfShift(msgs, shiftDue)...))
				switch {
				case !hasShift:
					curShift = "" // ra khỏi ca → ca sau lại báo đầu ca
				case shiftDue:
					curShift = sh.Name
					fresh, gone := heldView(seen, arr, up)
					msg := shiftMsgHeld(cfg, sh.Name, arr, up, fresh, gone)
					if wx := shiftWeatherLine(cfg, sh.Name, now); wx != "" { // 🌦 thời tiết trong ca
						msg += "\n" + wx
					}
					msg += note
					heldClear(seen)
					commitMsgs(seen, []outMsg{quiet(msg).as("ca")}) // qua hàng đợi để đúng thứ tự
				}
				if out := offTick(cfg, seen, getSnapshot(), time.Now()); len(out) > 0 { // 🚫 12:30 mà ca 2 không có xe
					commitMsgs(seen, out)
				}
			}
			// quét lỗi: không đổi ca, không gửi tóm tắt rỗng — vòng sau thử lại
		}
		select { // ngủ tới vòng sau — "Cài ngay" đánh thức sớm
		case <-time.After(sleepFor(cfg, seen, up, time.Now())):
		case <-watchWake:
		}

		cfg = loadCfg()
		if !cfgReady(cfg) {
			logf("[watch] Mất cấu hình, chờ 1 phút")
			time.Sleep(time.Minute)
			continue
		}
		if cfg.liveMin() <= 0 {
			logf("[watch] Đã tắt theo dõi trong config")
			return
		}
	}
}

var pollPanics int // số vòng quét lỗi lạ liên tiếp (chỉ luồng theo dõi dùng)

// undoPoll: vòng quét chết giữa chừng, tin chưa kịp tạo → trả trạng thái về như trước để vòng sau báo lại.
// Lỗi lặp lại thì chấp nhận bỏ lần đó, không thì cứ vấp mãi một chỗ và không báo được gì nữa.
func undoPoll(seen *SeenStore, times int) {
	if times == 1 {
		*seen = *loadSeen()
		return
	}
	saveSeen(seen)
}

// safePoll: một vòng quét lỗi không được làm chết cả tiến trình.
func safePoll(cfg *Config, seen *SeenStore, silent bool) (arr, up []Transport, msgs []outMsg, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			logf("[watch] LỖI NGHIÊM TRỌNG: %v", r)
			alert(*cfg, "panic", "⚠️ <b>Vòng quét bị lỗi</b>\n"+esc(fmt.Sprint(r))+"\nApp vẫn chạy tiếp.")
			ok = false
			pollPanics++
			undoPoll(seen, pollPanics)
			return
		}
		pollPanics = 0
	}()
	return pollLive(cfg, seen, silent)
}

// ---------------------------------------------------------------- tiến trình nền

func watchLockPath() string { return filepath.Join(exeDir, "watch.lock") }

type watchLock struct {
	PID   int    `json:"pid"`
	Since string `json:"since"`
	Start int64  `json:"start,omitempty"` // giờ tạo tiến trình (chống PID bị cấp lại)
}

func readWatchLock() (watchLock, bool) {
	var l watchLock
	b, err := os.ReadFile(watchLockPath())
	if err != nil || json.Unmarshal(b, &l) != nil || l.PID <= 0 {
		return watchLock{}, false
	}
	return l, true
}

func acquireWatchLock() (func(), error) {
	if running, pid, since := watchRunning(); running {
		return nil, fmt.Errorf("đã có tiến trình theo dõi (PID %d, từ %s)", pid, since)
	}
	me := watchLock{PID: os.Getpid(), Since: time.Now().Format("02/01 15:04:05")}
	if st, ok := procStartTime(me.PID); ok {
		me.Start = st
	}
	b, _ := json.Marshal(me)
	if err := os.WriteFile(watchLockPath(), b, 0600); err != nil {
		logf("[watch] Không tạo được watch.lock (%v) — chạy không khoá", err)
		return func() {}, nil
	}
	return func() {
		// chỉ xoá nếu lock vẫn là của mình
		if l, ok := readWatchLock(); ok && l.PID == me.PID {
			_ = os.Remove(watchLockPath())
		}
	}, nil
}

// lockAlive: PID trong lock còn sống VÀ đúng là tiến trình đã ghi lock.
// Windows hay cấp lại PID cho chương trình khác; chỉ dựa vào PID thì menu
// báo nhầm ĐANG CHẠY và lệnh dừng có thể giết nhầm chương trình đó.
func lockAlive(l watchLock) bool {
	if !pidAlive(l.PID) {
		return false
	}
	if l.Start == 0 {
		return true // lock bản cũ (≤2.3.0) chưa có giờ tạo
	}
	cur, ok := procStartTime(l.PID)
	if !ok {
		return true // không đọc được (quyền) → tin PID
	}
	return cur == l.Start
}

func watchRunning() (bool, int, string) {
	l, ok := readWatchLock()
	if !ok || l.PID == os.Getpid() {
		return false, 0, ""
	}
	if !lockAlive(l) {
		return false, 0, ""
	}
	return true, l.PID, l.Since
}

func stopWatch(pid int) {
	if pid <= 0 {
		return
	}
	// kiểm lại ngay trước khi giết: đúng tiến trình theo dõi mới giết
	if l, ok := readWatchLock(); !ok || l.PID != pid || !lockAlive(l) {
		logf("[stop] PID %d không còn là tiến trình theo dõi — không giết", pid)
		_ = os.Remove(watchLockPath())
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
	time.Sleep(800 * time.Millisecond)
	if !pidAlive(pid) {
		_ = os.Remove(watchLockPath())
	}
}

// startHiddenWatch: chạy --watch ẩn, tách khỏi cửa sổ hiện tại.
func startHiddenWatch() error {
	clearStopIntent() // bật bằng tay → tự bật lại hoạt động trở lại
	exe := exePath()
	if runtime.GOOS != "windows" {
		cmd := exec.Command(exe, "--watch")
		detach(cmd)
		return cmd.Start()
	}
	content := "CreateObject(\"Wscript.Shell\").Run \"\"\"" + exe + "\"\" --watch\", 0, False\r\n"
	if err := os.WriteFile(watchVbsPath(), []byte(content), 0644); err != nil {
		return err
	}
	return exec.Command("wscript.exe", watchVbsPath()).Start()
}

func watchVbsPath() string { return filepath.Join(exeDir, "run-watch.vbs") }

func menuLive() {
	cfg := loadCfg()
	if running, pid, since := watchRunning(); running {
		fmt.Printf("🟢 Đang theo dõi — PID %d (từ %s).\n", pid, since)
		if t := lastScanTime(); !t.IsZero() {
			fmt.Printf("   Lần quét cuối: %s\n", t.Format("02/01 15:04:05"))
		}
		fmt.Println("   Đóng cửa sổ này KHÔNG dừng app.")
		if cfg.Paused && askYes("⏸ Đang tạm dừng báo (lệnh /tat). Báo lại ngay? (Y/n)", "Y") {
			cfg.Paused = false
			_ = saveCfg(cfg)
			fmt.Println("▶️ Đã bật lại báo.")
		}
		if askYes("Dừng theo dõi? (sẽ báo vào nhóm)", "N") {
			cmdStop()
		}
		waitEnter()
		return
	}

	fmt.Println("🔴 Chưa có tiến trình theo dõi nào đang chạy.")
	min := ask("Quét mỗi bao nhiêu phút? (1–60)", "5")
	n, err := strconv.Atoi(strings.TrimSpace(min))
	if err != nil || n < 1 || n > 60 {
		n = 5
	}
	cfg.LiveMin = intPtr(n)
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Lỗi lưu:", err)
		waitEnter()
		return
	}
	fmt.Printf("✅ Quét mỗi %d phút.\n", n)
	if !inWatchWindow(time.Now(), cfg) {
		fmt.Printf("⚠️ %s NGOÀI khung %s–%s → chờ tới %s mới quét (đổi ở mục 8).\n",
			time.Now().Format("15:04"), cfg.watchFrom(), cfg.watchTo(), cfg.watchFrom())
	}
	if askYes("Chạy nền ngay (ẩn — đóng cửa sổ vẫn chạy)? (Y/n)", "Y") {
		if err := startHiddenWatch(); err != nil {
			fmt.Println("❌ Không chạy nền được:", err)
			waitEnter()
			return
		}
		time.Sleep(2 * time.Second)
		if ok, pid, _ := watchRunning(); ok {
			fmt.Printf("▶️ Đang chạy nền — PID %d. Đóng cửa sổ này vẫn chạy.\n", pid)
			fmt.Println("   Dừng: mục 5, hoặc Ctrl+Alt+S (tạo ở mục 11).")
		} else {
			fmt.Println("⚠️ Chưa thấy tiến trình nền — chạy --doctor để xem.")
		}
		waitEnter()
		return
	}
	if askYes("Chạy trong cửa sổ này để xem log? (đóng cửa sổ là dừng) (y/N)", "N") {
		watch()
		return
	}
	waitEnter()
}

// cmdStop: dừng tiến trình nền và báo vào nhóm.
func cmdStop() bool {
	cfg := loadCfg()
	running, pid, since := watchRunning()
	if !running {
		fmt.Println("Không có tiến trình nào đang chạy.")
		return false
	}
	if !requirePIN("dừng theo dõi") {
		waitEnter()
		return false
	}
	fmt.Printf("Dừng PID %d (từ %s)...\n", pid, since)
	setStopIntent() // trước khi tắt, để lớp tự bật lại không bật lên
	stopWatch(pid)
	if l, ok := readWatchLock(); ok && l.PID == pid && lockAlive(l) {
		clearStopIntent()
		fmt.Println("❌ Không dừng được — mở Task Manager kết thúc ghn-tele.")
		return false
	}
	_ = os.Remove(watchLockPath())
	msg := "⏹ <b>ĐÃ DỪNG THEO DÕI</b>\n🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n" +
		"Dừng lúc " + time.Now().Format("02/01 15:04") + " (đã nhập đúng PIN).\nBật lại: mở app → mục 5."
	if err := sendKind(cfg, "caidat", msg); err != nil {
		fmt.Println("⚠️ Không gửi được thông báo Telegram:", err)
	} else {
		fmt.Println("✅ Đã báo vào nhóm Telegram.")
	}
	logf("[stop] Dừng theo dõi PID %d", pid)
	return true
}

// makeStopShortcut: shortcut Desktop, phím tắt Ctrl+Alt+S.
func makeStopShortcut() {
	if runtime.GOOS != "windows" {
		fmt.Println("Chỉ tạo phím tắt được trên Windows.")
		waitEnter()
		return
	}
	vbs := filepath.Join(exeDir, "stop-watch.vbs")
	content := "CreateObject(\"Wscript.Shell\").Run \"\"\"" + exePath() + "\"\" --stop\", 1, False\r\n" // 1 = hiện cửa sổ để nhập PIN
	if err := os.WriteFile(vbs, []byte(content), 0644); err != nil {
		fmt.Println("❌ Không tạo được stop-watch.vbs:", err)
		waitEnter()
		return
	}
	lnk := filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Dung GHN Tele.lnk")
	ps := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');`+
		`$s.TargetPath='wscript.exe';$s.Arguments='"%s"';$s.Hotkey='CTRL+ALT+S';$s.Save()`, lnk, vbs)
	if out, err := quietCmd("powershell", "-NoProfile", "-Command", ps).CombinedOutput(); err != nil {
		fmt.Println("❌ Không tạo được shortcut:", err, string(out))
		waitEnter()
		return
	}
	fmt.Println("✅ Đã tạo shortcut ngoài Desktop: Dung GHN Tele")
	fmt.Println("   Ctrl+Alt+S ở bất kỳ đâu = mở cửa sổ hỏi PIN để dừng (có báo vào nhóm).")
	waitEnter()
}

// dropNewIfShift: cùng vòng quét có tin đầu ca (đã liệt kê đủ xe sắp đến) → bỏ tin
// "XE MỚI SẮP ĐẾN" để nhóm không nhận 2 tin gần như giống hệt.
func dropNewIfShift(msgs []outMsg, shiftDue bool) []outMsg {
	if !shiftDue {
		return msgs
	}
	out := msgs[:0:0]
	for _, m := range msgs {
		if m.Kind == "moi" {
			continue
		}
		out = append(out, m)
	}
	return out
}

// sleepFor: nhịp ngủ tới vòng sau, có tính thói quen xe đã học; ghi log khi đổi giữa nhịp thường ↔ giờ vắng.
var lastStretched bool

func sleepFor(cfg Config, seen *SeenStore, up []Transport, now time.Time) time.Duration {
	d, stretched := scanSleep(cfg, nhipSnapshot(), pendingHandover(seen), up, now)
	if failing := netFailing(); failing {
		return netRetrySleep(d, failing) // đang mất kết nối → thử lại sớm để báo / hết báo đúng lúc
	}
	d = offSleep(cfg, d, now) // có 1 lần quét đúng giờ báo ca 2 off
	if stretched != lastStretched {
		lastStretched = stretched
		if stretched {
			logf("[nhịp] Giờ vắng theo thói quen đã học → quét thưa %v/lần", d)
		} else {
			logf("[nhịp] Hết giờ vắng / có xe → về nhịp %v", d)
		}
	}
	return d
}
