// Cài máy in «Tem GHN» — chạy 1 lần trên máy kho (máy đang chạy bot). Tạo một máy in Windows gửi lệnh vào bot,
// bot chuyển sang trạm in. Chạy lại lúc nào cũng được: kiểm tra đường in, hoặc cài lại sạch từ đầu.
package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ghn-tele/drvpack"
	"ghn-tele/inproto"
	"ghn-tele/temcheck"
	"ghn-tele/winkit"
)

const (
	title     = "Cài máy in Tem GHN"
	driverURL = "https://www.bartendersoftware.com/resources/printer-drivers/hprt/hprt-lpq80"
	askWait   = 40 * time.Second // bot có thể phải dò trạm in cả mạng
	copyWait  = 10 * time.Minute
)

func warn(s string) { winkit.Box(title, s, winkit.BoxWarn) }

// fromStation: chép driver từ trạm in về dir.
func fromStation(info inproto.RawInfo, dir string) (drvpack.Found, error) {
	switch {
	case info.DrvMsg != "":
		return drvpack.Found{}, errors.New(info.DrvMsg)
	case !info.Drv:
		return drvpack.Found{}, errors.New("bot trên máy này là bản cũ, cần 2.99.0 trở lên.")
	}
	winkit.Box(title, "Bấm OK để chép driver máy in tem từ máy "+info.PC+" sang. Mất 1–3 phút, xong sẽ hiện bảng tiếp theo.", winkit.BoxInfo)
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+inproto.RawPort, 3*time.Second)
	if err != nil {
		return drvpack.Found{}, errors.New("mất liên lạc với bot")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(copyWait))
	if _, err := io.WriteString(c, inproto.RawWant); err != nil {
		return drvpack.Found{}, errors.New("mất liên lạc với bot")
	}
	return receive(c, dir, info.Driver)
}

func askBot() (r inproto.RawInfo, ok bool) {
	ok = ask(inproto.RawAsk, askWait, &r)
	return r, ok
}

// ask: hỏi bot 1 câu, trả lời dạng JSON.
func ask(q string, wait time.Duration, r interface{}) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+inproto.RawPort, 3*time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(wait))
	if _, err := io.WriteString(c, q); err != nil {
		return false
	}
	return json.NewDecoder(c).Decode(r) == nil
}

func readLog(file string) string {
	b, _ := os.ReadFile(file) // không có thì chỉ gửi câu lỗi
	return string(b)
}

// report: gửi nhật ký lỗi cho bot để bot nhắn chủ app.
func report(r inproto.RawReport) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+inproto.RawPort, 3*time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(askWait))
	return sendReport(c, r)
}

// desktop: thư mục Desktop của người đang dùng (có thể nằm trong OneDrive).
func desktop() string {
	for _, v := range []string{"USERPROFILE", "OneDrive"} {
		d := filepath.Join(os.Getenv(v), "Desktop")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return os.TempDir()
}

// driverDirs: nơi driver tải về thường nằm.
func driverDirs() []string {
	disk, home := os.Getenv("SystemDrive")+`\`, os.Getenv("USERPROFILE")
	l := []string{disk + "Seagull", disk + "HPRT"}
	if home != "" {
		l = append(l, filepath.Join(home, "Desktop"), filepath.Join(home, "Downloads"))
	}
	if exe, err := os.Executable(); err == nil {
		l = append(l, filepath.Dir(exe))
	}
	return l
}

// printUI: rundll32 tự đọc dòng lệnh → phải tự ghép.
func printUI(flag string) {
	c := exec.Command("rundll32.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `rundll32.exe printui.dll,PrintUIEntry ` + flag + ` /n "` + printerName + `"`}
	_ = c.Run()
}

func main() {
	fresh := false
	if have, err := winkit.Printers(); err == nil && hasPrinter(have) {
		switch winkit.Pick(title, "Máy này đã có máy in «"+printerName+"».\n\nYes: Kiểm tra (in thử 1 tem, chỉ ra chỗ hỏng)\nNo: Cài lại sạch từ đầu\nCancel: Thoát") {
		case 1:
			check()
			return
		case 2:
			fresh = true
		default:
			return
		}
	}
	if install(fresh) {
		check()
	}
}

func hasPrinter(l []winkit.Printer) bool {
	for _, p := range l {
		if strings.EqualFold(p.Name, printerName) {
			return true
		}
	}
	return false
}

// install: tạo máy in «Tem GHN». fresh = gỡ sạch driver cũ rồi cài lại từ đầu.
func install(fresh bool) bool {
	info, ok := askBot()
	if !ok {
		warn("Không thấy bot trên máy này.\n\nTiện ích phải chạy trên máy kho, bot đang chạy và từ bản 2.91.0 trở lên.")
		return false
	}
	if !info.OK {
		warn("Bot chưa in được:\n\n" + info.Msg)
		return false
	}
	out, err := winkit.RunPS(psDrivers)
	if err != nil {
		warn("Không đọc được danh sách driver: " + err.Error())
		return false
	}
	drv, setup, note := drvpack.Pick(winkit.Lines(out), info.Driver), "", ""
	logFile := filepath.Join(desktop(), logName)
	_ = os.Remove(logFile) // nhật ký lần trước
	if drv == "" || fresh {
		dir, err := os.MkdirTemp("", "driver-tem")
		if err != nil {
			warn("Không tạo được thư mục tạm: " + err.Error())
			return false
		}
		defer os.RemoveAll(dir)
		f, from, why := findDriver(info, dir)
		if f.Path == "" {
			noDriver(info, why)
			return false
		}
		drv, setup = f.Driver, scriptDriver(f, logFile, fresh)
		note = " (" + from + ")\nMất 1–3 phút. Windows chặn thì tự dọn sạch driver này rồi cài lại, dịch vụ in của máy sẽ khởi động lại."
		if why != "" {
			note += "\n" + why
		}
	}
	if !winkit.Box(title, "Sẽ tạo máy in «"+printerName+"» trên máy này.\n\nDriver: "+drv+note+"\nIn ra: trạm in "+info.PC+"\n\nWindows sẽ hỏi quyền, bấm Yes. Làm luôn?", winkit.BoxAsk) {
		return false
	}
	for {
		err := winkit.Admin(setup + scriptInstall(drv) + scriptForm(winkit.ModeForm(info.Mode), info.Paper.W, info.Paper.H))
		if err == nil {
			break
		}
		if !guarded(err.Error()) {
			sent := info.Log && report(inproto.RawReport{Ver: version, Driver: drv, Err: err.Error(), Log: trimLog(readLog(logFile))})
			warn("Chưa tạo được máy in: " + explain(err.Error(), logFile, sent))
			return false
		}
		if !winkit.Box(title, "Windows đang bật «chế độ in được bảo vệ» (Windows protected print mode) nên chặn mọi driver của hãng máy in.\n\nTắt chế độ này thì máy dùng lại được driver của hãng, đổi lại bớt một lớp bảo vệ của Windows. Mở trang cài đặt để anh tự tắt?", winkit.BoxAsk) {
			return false
		}
		_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", "ms-settings:printers").Start()
		if !winkit.Box(title, "Trong trang vừa mở, kéo xuống mục «Windows protected print mode», bấm Turn off.\n\nTắt xong bấm Yes để cài tiếp.", winkit.BoxAsk) {
			return false
		}
	}
	if !setPaper(info) && winkit.Box(title, "Đã tạo máy in «"+printerName+"».\n\nTiếp theo chọn khổ giấy 80 x 80 mm trong cửa sổ sắp mở, bấm OK. Mở luôn?", winkit.BoxAsk) {
		printUI("/e")
	}
	return true
}

// setPaper: chép cài đặt in của trạm in, rồi đo lại. false = phải chọn khổ giấy bằng tay.
func setPaper(info inproto.RawInfo) bool {
	if len(info.Mode) > 0 {
		_ = winkit.UseMode(printerName, info.Mode) // được hay không thì xem khổ đo được
	}
	return temcheck.Is80(winkit.PageSize(printerName))
}

// findDriver: lấy từ trạm in; không được thì tìm driver đã tải về máy này.
func findDriver(info inproto.RawInfo, dir string) (f drvpack.Found, from, why string) {
	f, err := fromStation(info, dir)
	if err == nil {
		return f, "chép từ máy " + info.PC, ""
	}
	return drvpack.Find(driverDirs(), info.Driver), "driver đã tải về máy này", "Chưa lấy được driver từ trạm in: " + err.Error()
}

func noDriver(info inproto.RawInfo, why string) {
	want := info.Driver
	if want == "" {
		want = "HPRT " + drvpack.DefModel
	}
	text := why + "\n\nMáy có máy in đang dùng driver: " + want +
		"\nTải driver về, mở ra cho nó bung vào C:\\Seagull (bộ cài báo Restart thì cứ đóng lại), rồi chạy lại tiện ích.\n\n"
	if drvpack.Model(want) != drvpack.DefModel || drvpack.Esc(want) {
		warn(text + "Lấy bộ cài driver ở máy đó chép sang là chắc nhất.")
		return
	}
	if winkit.Box(title, text+"Mở trang tải driver HPRT LPQ80 bây giờ?", winkit.BoxAsk) {
		_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", driverURL).Start()
	}
}
