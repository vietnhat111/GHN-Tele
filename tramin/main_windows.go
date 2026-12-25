// Trạm in — chạy trên máy Windows có cắm máy in tem, nhận tem từ bot qua mạng LAN và in ra giấy.
// Thu nhỏ thì ẩn xuống biểu tượng cạnh đồng hồ, tắt ở đó; tự mở lại khi đăng nhập Windows (gỡ bằng mục 9).
package main

import (
	"bufio"
	"context"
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

	newName, oldName, badName = "tram-in-moi.exe", "tram-in-cu.exe", "tram-in-hong.exe"
	flagCheck                 = "--kiem" // chỉ in số bản rồi thoát
	flagReplace               = "--thay" // bản mới lên thay: đợi bản cũ nhả cổng
	flagTray                  = "--khay" // tự mở lúc bật máy: ẩn xuống cạnh đồng hồ
	checkWait                 = 30 * time.Second
	portWait                  = 20 * time.Second
	upWait                    = 40 * time.Second
	pollEvery                 = 300 * time.Millisecond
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
	pShowWindow.Call(consoleWnd(), swRestore) // đang thu nhỏ thì hiện lên cho thấy lỗi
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
		wakeOther()
		fail("Trạm in đang chạy rồi. Muốn cài bản mới: bấm chuột phải biểu tượng máy in cạnh đồng hồ, chọn Tắt trạm in (hoặc đóng cửa sổ trạm in), rồi mở lại tệp này.")
	}
	if err := os.MkdirAll(homeDir(), 0o700); err != nil {
		fail("Không tạo được thư mục: %v", err)
	}
	if err := copyFile(self, dst); err != nil {
		fail("Không chép được chương trình: %v", err)
	}
	if err := startWindow(dst, false, ""); err != nil {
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

func startWindow(exe string, small bool, flags string) error {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: startLine(exe, small, flags)}
	return c.Run()
}

func reg(cmdline string) error {
	c := exec.Command("reg.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "reg.exe " + cmdline}
	return c.Run()
}

func autostart(exe string) error {
	v := strings.ReplaceAll(`"`+exe+`" `+flagTray, `"`, `\"`)
	return reg(`add "` + runKey + `" /v ` + runName + ` /t REG_SZ /d "` + v + `" /f`)
}

// ---- lên bản mới

func inHome(name string) string { return filepath.Join(homeDir(), name) }

// Install: ghi ra tệp riêng, chạy thử, rồi đổi chỗ. Windows cho đổi tên tệp exe đang chạy.
func (win) Install(exe []byte, ver string) error {
	fresh, cur, old := inHome(newName), inHome(exeName), inHome(oldName)
	if err := os.WriteFile(fresh, exe, 0o700); err != nil {
		return fmt.Errorf("không ghi được bản mới: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, fresh, flagCheck).Output()
	if err != nil || strings.TrimSpace(string(out)) != ver {
		_ = os.Remove(fresh)
		return fmt.Errorf("bản mới chạy thử không được (%v)", err)
	}
	_ = os.Remove(old)
	if err := os.Rename(cur, old); err != nil {
		return fmt.Errorf("không cất được bản cũ: %w", err)
	}
	if err := os.Rename(fresh, cur); err != nil {
		_ = os.Rename(old, cur)
		return fmt.Errorf("không thế được bản mới: %w", err)
	}
	return nil
}

func waitPort(open bool, limit time.Duration) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(pollEvery) {
		if lan.Open("127.0.0.1", inproto.Port) == open {
			return true
		}
	}
	return false
}

// swap: nhả cổng, mở bản mới, thấy nó nhận lệnh thì thoát; không thì trả bản cũ về chỗ và chạy tiếp.
func swap(s *station, l *listener) {
	l.stop()
	err := startWindow(inHome(exeName), true, flagReplace)
	if err == nil && waitPort(true, upWait) {
		quit(0)
	}
	_ = os.Remove(inHome(badName))
	_ = os.Rename(inHome(exeName), inHome(badName))
	if e := os.Rename(inHome(oldName), inHome(exeName)); e != nil {
		say("Không trả được bản cũ về chỗ: %v", e)
	}
	if e := l.start(); e != nil {
		say("Trạm in ngừng nhận lệnh: %v. Đóng cửa sổ rồi mở lại.", e)
	}
	s.stay()
	say("Bản mới không mở được (%v), vẫn dùng bản %s.", err, version)
}

// listener: cổng nhận lệnh, đóng mở lại được.
type listener struct {
	h   http.Handler
	srv *http.Server
}

func (l *listener) start() error {
	ln, err := net.Listen("tcp4", ":"+inproto.Port)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: l.h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: readWait}
	l.srv = srv
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			say("Trạm in ngừng nhận lệnh: %v", err)
		}
	}()
	return nil
}

func (l *listener) stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if l.srv.Shutdown(ctx) != nil {
		_ = l.srv.Close()
	}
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
	replacing, inTray := false, false
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case flagCheck:
			fmt.Println(version)
			return
		case flagReplace:
			replacing, inTray = true, true
		case flagTray:
			inTray = true
		}
	}
	leaveTerminal()
	if inTray { // khỏi bật cửa sổ lên giữa màn hình
		pShowWindow.Call(consoleWnd(), swMinimize)
	}
	winkit.ConsoleUTF8()
	winkit.ConsoleNoFreeze()
	settle()
	say("=== TRẠM IN GHN %s ===", version)

	const busy = "Trạm in đang chạy ở cửa sổ khác, hoặc cổng %s bị chương trình khác dùng."
	if replacing {
		waitPort(false, portWait)
	}
	if lan.Open("127.0.0.1", inproto.Port) {
		if wakeOther() {
			return
		}
		fail(busy, inproto.Port)
	}
	exe := filepath.Join(homeDir(), exeName)
	st := loadConf()
	if inTray && !(st.Printer != "" && inproto.CleanCode(st.Code) != "" && st.Paired && st.Opened) { // còn việc phải làm
		inTray = false
		pShowWindow.Call(consoleWnd(), swRestore)
	}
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
	s := newStation(win{}, st, func(f string, v ...interface{}) { say("%s", stamp(time.Now(), f, v...)) })
	l := &listener{h: &s.srv}
	s.restart = func() { swap(s, l) }
	if err := l.start(); err != nil {
		fail(busy, inproto.Port)
	}
	startTray("Trạm in GHN · "+st.Printer, inTray, func() {
		if r := s.handleLocalTest(); !r.OK {
			say("Chưa in được: %s", r.Msg)
		}
	})
	menu(s)
	quit(0)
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
	say("Thu nhỏ cửa sổ thì nó ẩn xuống biểu tượng máy in cạnh đồng hồ và vẫn in. Đóng cửa sổ (X) là ngừng in.")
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
