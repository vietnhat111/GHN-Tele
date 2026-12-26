// Cài máy in «Tem GHN» — chạy 1 lần trên máy kho (máy đang chạy bot). Tạo một máy in Windows gửi lệnh vào bot,
// bot chuyển sang trạm in. Chạy lại lúc nào cũng được (tạo lại từ đầu).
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
	winkit.Box(title, "Máy này chưa có driver của máy in tem.\n\nBấm OK để chép driver từ máy "+info.PC+" sang. Mất 1–3 phút, xong sẽ hiện bảng tiếp theo.", winkit.BoxInfo)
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
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+inproto.RawPort, 3*time.Second)
	if err != nil {
		return r, false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(askWait))
	if _, err := io.WriteString(c, inproto.RawAsk); err != nil {
		return r, false
	}
	return r, json.NewDecoder(c).Decode(&r) == nil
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
	info, ok := askBot()
	if !ok {
		warn("Không thấy bot trên máy này.\n\nTiện ích phải chạy trên máy kho, bot đang chạy và từ bản 2.91.0 trở lên.")
		return
	}
	if !info.OK {
		warn("Bot chưa in được:\n\n" + info.Msg)
		return
	}
	out, err := winkit.RunPS(psDrivers)
	if err != nil {
		warn("Không đọc được danh sách driver: " + err.Error())
		return
	}
	drv := drvpack.Pick(winkit.Lines(out), info.Driver)
	setup, logFile := "", filepath.Join(desktop(), logName)
	from, why := "", ""
	if drv == "" {
		dir, err := os.MkdirTemp("", "driver-tem")
		if err != nil {
			warn("Không tạo được thư mục tạm: " + err.Error())
			return
		}
		defer os.RemoveAll(dir)
		f, err := fromStation(info, dir)
		if from = "chép từ máy " + info.PC; err != nil {
			why = "Chưa lấy được driver từ trạm in: " + err.Error()
			from = "driver đã tải về máy này"
			f = drvpack.Find(driverDirs(), info.Driver)
		}
		if f.Path != "" {
			drv, setup = f.Driver, scriptDriver(f, logFile)
		}
	}
	if drv == "" {
		want := info.Driver
		if want == "" {
			want = "HPRT " + drvpack.DefModel
		}
		text := why + "\n\nMáy có máy in đang dùng driver: " + want +
			"\nTải driver về, mở ra cho nó bung vào C:\\Seagull (bộ cài báo Restart thì cứ đóng lại), rồi chạy lại tiện ích.\n\n"
		if drvpack.Model(want) == drvpack.DefModel && !drvpack.Esc(want) {
			if winkit.Box(title, text+"Mở trang tải driver HPRT LPQ80 bây giờ?", winkit.BoxAsk) {
				_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", driverURL).Start()
			}
			return
		}
		warn(text + "Lấy bộ cài driver ở máy đó chép sang là chắc nhất.")
		return
	}
	note := ""
	if setup != "" {
		note = " (" + from + ")\nCài mất khoảng 1 phút, dịch vụ in của máy có thể khởi động lại."
	}
	if why != "" {
		note += "\n" + why
	}
	if !winkit.Box(title, "Sẽ tạo máy in «"+printerName+"» trên máy này.\n\nDriver: "+drv+note+"\nIn ra: trạm in "+info.PC+"\n\nWindows sẽ hỏi quyền, bấm Yes. Làm luôn?", winkit.BoxAsk) {
		return
	}
	if err := winkit.Admin(setup + scriptInstall(drv)); err != nil {
		warn("Chưa tạo được máy in: " + explain(err.Error(), logFile))
		return
	}
	if winkit.Box(title, "Đã tạo máy in «"+printerName+"».\n\nTiếp theo chọn khổ giấy 80 x 80 mm trong cửa sổ sắp mở, bấm OK. Mở luôn?", winkit.BoxAsk) {
		printUI("/e")
	}
	if winkit.Box(title, "In thử một trang của Windows ra «"+printerName+"»?\n(Trang này dài hơn tem nên có thể tốn vài tờ.)", winkit.BoxAsk) {
		printUI("/k")
	}
	last := "Xong. Trong phần mềm bấm In (Ctrl+P), chọn máy in «" + printerName + "»."
	if m := strings.TrimSpace(info.Msg); m != "" {
		last += "\n\nLưu ý: " + m
	}
	winkit.Box(title, last, winkit.BoxInfo)
}
