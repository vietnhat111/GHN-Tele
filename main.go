package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
	_ "time/tzdata"
)

// version: biến (không phải hằng) để build thử 2 bản khác nhau bằng -ldflags "-X main.version=…".
var version = "2.87.0"

const (
	appTitle  = "GHN Đã đến kho → Telegram"
	cfgName   = "config.json"
	logName   = "ghn-tele.log"
	httpTimeo = 20 * time.Second
	tgGap     = 1200 * time.Millisecond
	maxRows   = 20
	maxFetch  = 300
	tgMaxLen  = 3900
	tgRetries = 3
)

// biến (không phải const) để test trỏ sang server giả
var (
	apiBase = "https://inside-prd-api.ghn.vn"
	tgBase  = "https://api.telegram.org"
)

var (
	exeDir  string
	cfgPath string
	logPath string
	stdin   *bufio.Reader
	lastErr string
)

func main() {
	exePath, err := os.Executable()
	if err != nil {
		fmt.Println("Lỗi:", err)
		waitEnter()
		return
	}
	exePath, _ = filepath.Abs(exePath)
	exeDir = filepath.Dir(exePath)
	cfgPath = filepath.Join(exeDir, cfgName)
	logPath = filepath.Join(exeDir, logName)
	stdin = bufio.NewReader(os.Stdin)

	if runtime.GOOS == "windows" {
		_ = exec.Command("cmd", "/c", "chcp 65001 >nul").Run()
	}

	switch arg := ""; {
	case len(os.Args) > 1:
		arg = os.Args[1]
		switch arg {
		case "--run-once", "-r":
			runOnce()
			return
		case "--watch", "-w":
			watch()
			return
		case "--install-watch":
			installWatchTask()
			return
		case "--remove-watch":
			if requirePIN("gỡ tự chạy") {
				removeWatchTask()
			}
			return
		case "--ensure":
			cmdEnsure()
			return
		case "--selftest":
			dir := exeDir
			if len(os.Args) > 2 {
				dir = os.Args[2]
			}
			cmdSelfTest(dir)
			return
		case "--finish-update":
			pid := 0
			if len(os.Args) > 2 {
				pid, _ = strconv.Atoi(os.Args[2])
			}
			cmdFinishUpdate(pid)
			return
		case "--update":
			cmdUpdateNow()
			return
		case "--notes": // dùng trong GitHub Actions: in ghi chú nhúng của một bản
			if len(os.Args) > 2 {
				fmt.Print(htmlToPlain(notesText(notesBetween(prevVer(os.Args[2]), os.Args[2]), 6)))
			}
			return
		case "--notes-json": // bản cũ hỏi trước khi cài: "có gì mới" của chính exe này
			cmdNotesJSON(os.Args[2:])
			return
		case "--sign-checkin": // ký gói chương trình phụ tự nhận quà (.ghnchk)
			signCheckin = true
			cmdSignUpdate(os.Args[2:])
			return
		case "--sign-station": // nén + ký trạm in để nhúng vào bot (build-station.sh)
			cmdSignStation(os.Args[2:])
			return
		case "--sign-update":
			cmdSignUpdate(os.Args[2:])
			return
		case "--version", "-v":
			fmt.Println(appTitle, "v"+version)
			return
		case "--demo", "-d":
			runDemo()
			return
		case "--help", "-h", "/?":
			printHelp()
			return
		case "--session", "-s":
			refreshSessionCLI()
			return
		case "--stop":
			cmdStop()
			return
		case "--setup":
			if !cfgReady(loadCfg()) || requirePIN("cài lại") {
				wizard()
			}
			return
		case "--doctor":
			doctor()
			return
		case "--debug-session":
			arg := ""
			if len(os.Args) > 2 {
				arg = os.Args[2]
			}
			debugSession(arg)
			return
		}
	}
	menu()
}

// ------------------------------------------------------------------ hành động

func runOnce() {
	cfg := loadCfg()
	if !cfgReady(cfg) {
		logf("[run-once] Chưa đủ cấu hình. Mở exe để cài.")
		return
	}
	if err := ensureSession(&cfg); err != nil {
		lastErr = err.Error()
		logf("[run-once] %v", err)
		_ = sendKind(cfg, "kythuat", "⚠️ <b>Không gia hạn được SESSION GHN</b>\n"+esc(err.Error())+"\nHãy mở lại app để cập nhật SESSION mới.")
		return
	}
	_ = sendReportNow(cfg)
}

// sendReportNow: báo cáo ngay 1 lần (--run-once).

func testTelegram(c Config) {
	if c.TelegramToken == "" || len(c.targets()) == 0 {
		fmt.Println("Chưa có Telegram Token / Chat ID (nhóm hoặc riêng)")
		waitEnter()
		return
	}
	err := sendTelegram(c, "🧪 <b>Tin thử từ GHN Đã đến kho → Telegram</b>\nNếu bạn thấy tin này nghĩa là kết nối ổn. ("+time.Now().Format("15:04:05")+")")
	if err != nil {
		fmt.Println("❌ Lỗi:", err)
	} else {
		fmt.Println("✅ Đã gửi tin thử. Kiểm tra Telegram.")
	}
	waitEnter()
}

// exePathOverride: chỉ test dùng (giả lập vị trí exe).
var exePathOverride string

func exePath() string {
	if exePathOverride != "" {
		return exePathOverride
	}
	p, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	abs, _ := filepath.Abs(p)
	return abs
}
