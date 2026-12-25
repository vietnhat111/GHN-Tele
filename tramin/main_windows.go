// Trạm in — chạy trên máy Windows có cắm máy in tem, nhận tem từ bot qua mạng LAN và in ra giấy.
// Có cửa sổ, đóng cửa sổ là dừng; tự mở lại khi đăng nhập Windows (gỡ bằng mục 9).
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/lan"
	"ghn-tele/winkit"
)

const (
	exeName  = "tram-in.exe"
	confName = "tram-in.json"
	runKey   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	runName  = "TramInGHN"
	readWait = 60 * time.Second
)

var (
	entropy = []byte("ghn-tele:tram-in:v1")
	stdin   = bufio.NewReader(os.Stdin)
	inputUp = true
)

func homeDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "TramInGHN") }

func say(f string, v ...interface{}) { fmt.Printf(f+"\n", v...) }

func ask(q string) string {
	fmt.Print(q + " ")
	s, err := stdin.ReadString('\n')
	if err != nil {
		inputUp = false
	}
	return strings.TrimSpace(s)
}

func fail(f string, v ...interface{}) {
	say("\n"+f, v...)
	ask("Bấm Enter để đóng.")
	os.Exit(1)
}

// ---- cài đặt

type confFile struct {
	settings
	Sealed string `json:"code"`
}

func loadConf() settings {
	var c confFile
	b, err := os.ReadFile(filepath.Join(homeDir(), confName))
	if err != nil || json.Unmarshal(b, &c) != nil {
		return settings{}
	}
	if raw, err := base64.StdEncoding.DecodeString(c.Sealed); err == nil && len(raw) > 0 {
		if p, err := winkit.Unprotect(raw, entropy); err == nil {
			c.settings.Code = string(p)
		}
	}
	return c.settings
}

func (win) Save(s settings) error {
	c := confFile{settings: s}
	raw, err := winkit.Protect([]byte(s.Code), entropy)
	if err != nil {
		return err
	}
	c.Sealed = base64.StdEncoding.EncodeToString(raw)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(homeDir(), confName)
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// ---- tự cài

// settle: chép vào thư mục riêng rồi mở bản đó (tệp tải về xoá đi cũng không sao).
func settle() {
	self, err := os.Executable()
	if err != nil {
		fail("Không xác định được tệp chương trình: %v", err)
	}
	dst := filepath.Join(homeDir(), exeName)
	if strings.EqualFold(self, dst) {
		return
	}
	if lan.Open("127.0.0.1", inproto.Port) {
		fail("Trạm in đang chạy rồi. Muốn cài bản mới: đóng cửa sổ trạm in cũ rồi mở lại tệp này.")
	}
	if err := os.MkdirAll(homeDir(), 0o700); err != nil {
		fail("Không tạo được thư mục: %v", err)
	}
	if err := copyFile(self, dst); err != nil {
		fail("Không chép được chương trình: %v", err)
	}
	if err := startWindow(dst, false); err != nil {
		fail("Không mở được bản đã cài: %v", err)
	}
	os.Exit(0)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Close()
	} else {
		out.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(dst+".tmp", dst)
}

// startLine: mở cửa sổ riêng; lúc tự chạy thì thu nhỏ dưới thanh tác vụ.
func startLine(exe string, small bool) string {
	opt := ""
	if small {
		opt = "/min "
	}
	return `cmd.exe /d /c start "Tram in GHN" ` + opt + `"` + exe + `"`
}

func startWindow(exe string, small bool) error {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: startLine(exe, small)}
	return c.Run()
}

func reg(cmdline string) error {
	c := exec.Command("reg.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "reg.exe " + cmdline}
	return c.Run()
}

func autostart(exe string) error {
	v := strings.ReplaceAll(startLine(exe, true), `"`, `\"`)
	return reg(`add "` + runKey + `" /v ` + runName + ` /t REG_SZ /d "` + v + `" /f`)
}

// ---- chọn máy in

func choosePrinter(cur string) string {
	ps, err := winkit.Printers()
	if err != nil {
		say("Không đọc được danh sách máy in: %v", err)
		return cur
	}
	if cur == "" {
		if n, ok := autoPick(ps); ok {
			return n
		}
	}
	ps = winkit.Real(ps)
	if len(ps) == 0 {
		say("Máy này chưa có máy in thật. Cài driver máy in tem và in thử trước.")
		return cur
	}
	for i, p := range ps {
		say("  %d. %s", i+1, p.Name)
	}
	n, err := strconv.Atoi(ask("Chọn số máy in tem:"))
	if err != nil || n < 1 || n > len(ps) {
		return cur
	}
	return ps[n-1].Name
}

func main() {
	winkit.ConsoleUTF8()
	winkit.ConsoleNoFreeze()
	settle()
	say("=== TRẠM IN GHN %s ===", version)

	const busy = "Trạm in đang chạy ở cửa sổ khác, hoặc cổng %s bị chương trình khác dùng."
	if lan.Open("127.0.0.1", inproto.Port) {
		fail(busy, inproto.Port)
	}
	exe := filepath.Join(homeDir(), exeName)
	st := loadConf()
	for st.Printer == "" {
		if st.Printer = choosePrinter(""); st.Printer == "" {
			if ask("Cài xong máy in thì bấm Enter để dò lại."); !inputUp {
				os.Exit(1)
			}
		}
	}
	if inproto.CleanCode(st.Code) == "" {
		var err error
		if st.Code, err = inproto.NewCode(); err != nil {
			fail("Không tạo được mã ghép nối: %v", err)
		}
		st.Paired = false
	}
	if !st.Opened {
		say("Windows sẽ hỏi quyền để bot gọi vào được, anh bấm Yes.")
		if err := winkit.Admin(scriptOpen(exe)); err != nil {
			say("CHƯA MỞ ĐƯỢC ĐƯỜNG VÀO: %v\nBot sẽ không thấy máy này. Đóng cửa sổ rồi mở lại để thử lần nữa.", err)
		} else {
			st.Opened = true
		}
	}
	if err := (win{}).Save(st); err != nil {
		fail("Không lưu được cài đặt: %v", err)
	}
	if err := autostart(exe); err != nil {
		say("Không đặt được tự mở khi bật máy: %v", err)
	}

	// mở cổng SAU khi có luật tường lửa, để Windows khỏi hiện thêm hộp hỏi riêng
	ln, err := net.Listen("tcp4", ":"+inproto.Port)
	if err != nil {
		fail(busy, inproto.Port)
	}
	s := newStation(win{}, st, func(f string, v ...interface{}) { say("%s", stamp(time.Now(), f, v...)) })
	srv := &http.Server{Handler: &s.srv, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: readWait}
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			say("Trạm in ngừng nhận lệnh: %v", err)
		}
	}()
	menu(s)
}

func showCode(code string) {
	say("\n  MÃ GHÉP NỐI:  %s", inproto.Pretty(inproto.CleanCode(code)))
	say("  Nhắn cho bot trong CHAT RIÊNG:  /in tram %s\n", inproto.Pretty(inproto.CleanCode(code)))
}

func menu(s *station) {
	st := s.get()
	say("Máy in tem: %s", st.Printer)
	if t := s.m.Trouble(st.Printer); t != "" {
		say("Lưu ý: %s.", t)
	}
	if !st.Paired {
		showCode(st.Code)
	}
	say("Cứ để cửa sổ này mở (thu nhỏ được). Đóng cửa sổ là ngừng in.")
	for inputUp {
		switch ask("1 in thử · 2 đổi máy in · 3 đổi mã ghép nối · 9 gỡ trạm in >") {
		case "1":
			if r := s.handleLocalTest(); !r.OK {
				say("Chưa in được: %s", r.Msg)
			}
		case "2":
			if n := choosePrinter(s.get().Printer); n != s.get().Printer {
				if err := s.edit(func(c *settings) { c.Printer = n }); err != nil {
					say("Không lưu được: %v", err)
				}
			}
			say("Máy in tem: %s", s.get().Printer)
		case "3":
			if code, err := s.renew(); err != nil {
				say("Không đổi được: %v", err)
			} else {
				showCode(code)
			}
		case "9":
			if a := strings.ToLower(ask("Gỡ trạm in khỏi máy này? (c = có):")); a == "c" || a == "có" {
				remove()
				return
			}
		}
	}
	select {} // không còn bàn phím: vẫn nhận lệnh in
}

func remove() {
	if err := winkit.Admin(scriptClose); err != nil {
		say("Chưa gỡ được luật tường lửa: %v", err)
	}
	_ = reg(`delete "` + runKey + `" /v ` + runName + ` /f`)
	_ = os.Remove(filepath.Join(homeDir(), confName))
	say("Đã gỡ, máy sẽ không tự mở trạm in nữa. Thư mục còn lại, xoá tay được: %s", homeDir())
	ask("Bấm Enter để đóng.")
}
