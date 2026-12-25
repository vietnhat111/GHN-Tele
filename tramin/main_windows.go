// Trạm in — chạy trên máy Windows có cắm máy in tem, nhận tem từ bot qua mạng LAN và in ra giấy.
// Cửa sổ và biểu tượng cạnh đồng hồ: ui_windows.go. Tự mở lại khi đăng nhập Windows (gỡ bằng nút Gỡ trạm in).
package main

import (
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
	noWindow                  = 0x08000000
)

var entropy = []byte("ghn-tele:tram-in:v1")

func homeDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "TramInGHN") }

func sayf(f string, v ...interface{}) { say(stamp(time.Now(), f, v...)) }

// fail: lỗi không chạy tiếp được.
func fail(f string, v ...interface{}) {
	box(0, fmt.Sprintf(f, v...), mbError)
	quit(1)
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
		fail("Trạm in đang chạy rồi. Muốn cài bản mới: bấm chuột phải biểu tượng máy in cạnh đồng hồ, chọn Thoát, rồi mở lại tệp này.")
	}
	if err := os.MkdirAll(homeDir(), 0o700); err != nil {
		fail("Không tạo được thư mục: %v", err)
	}
	if err := copyFile(self, dst); err != nil {
		fail("Không chép được chương trình: %v", err)
	}
	if err := startSelf(dst); err != nil {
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

func startSelf(exe string, flags ...string) error {
	c := exec.Command(exe, flags...)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

func reg(cmdline string) error {
	c := exec.Command("reg.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "reg.exe " + cmdline, CreationFlags: noWindow}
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
	err := startSelf(inHome(exeName), flagReplace)
	if err == nil && waitPort(true, upWait) {
		quit(0)
	}
	_ = os.Remove(inHome(badName))
	_ = os.Rename(inHome(exeName), inHome(badName))
	if e := os.Rename(inHome(oldName), inHome(exeName)); e != nil {
		sayf("Không trả được bản cũ về chỗ: %v", e)
	}
	if e := l.start(); e != nil {
		sayf("Trạm in ngừng nhận lệnh: %v. Chuột phải biểu tượng cạnh đồng hồ, chọn Thoát, rồi mở lại.", e)
	}
	s.stay()
	sayf("Bản mới không mở được (%v), vẫn dùng bản %s.", err, version)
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
			sayf("Trạm in ngừng nhận lệnh: %v", err)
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

// ---- việc của các nút

func printerNames(s *station) ([]string, string) {
	ps, err := winkit.Printers()
	if err != nil {
		sayf("Không đọc được danh sách máy in: %v", err)
		return nil, ""
	}
	var names []string
	for _, p := range winkit.Real(ps) {
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		sayf("Máy này chưa có máy in thật. Cài driver máy in tem, in thử được trong Windows rồi bấm Đổi máy in.")
	}
	return names, s.get().Printer
}

func setPrinter(s *station, name string) {
	if err := s.edit(func(c *settings) { c.Printer = name }); err != nil {
		sayf("Không lưu được: %v", err)
		return
	}
	sayf("Máy in tem: %s", name)
}

func newCode(s *station) {
	if _, err := s.renew(); err != nil {
		sayf("Không đổi được mã: %v", err)
		return
	}
	sayf("Đã tạo mã ghép nối mới, nhắn lại cho bot dòng chữ to ở trên.")
}

func remove() {
	if err := winkit.Admin(scriptClose); err != nil {
		sayf("Chưa gỡ được luật tường lửa: %v", err)
	}
	_ = reg(`delete "` + runKey + `" /v ` + runName + ` /f`)
	_ = os.Remove(inHome(confName))
	box(0, "Đã gỡ, máy sẽ không tự mở trạm in nữa. Thư mục còn lại, xoá tay được:\n"+homeDir(), 0)
	quit(0)
}

func openFirewall(s *station) {
	sayf("Windows sẽ hỏi quyền để bot gọi vào được, anh bấm Yes.")
	if err := winkit.Admin(scriptOpen(inHome(exeName))); err != nil {
		sayf("CHƯA MỞ ĐƯỢC ĐƯỜNG VÀO: %v. Bot sẽ không thấy máy này. Chuột phải biểu tượng cạnh đồng hồ, chọn Thoát, rồi mở lại để thử lần nữa.", err)
		return
	}
	if err := s.edit(func(c *settings) { c.Opened = true }); err != nil {
		sayf("Không lưu được: %v", err)
	}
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
	settle()
	const busy = "Cổng %s đang bị chương trình khác dùng, trạm in không chạy được."
	if replacing {
		waitPort(false, portWait)
	}
	if lan.Open("127.0.0.1", inproto.Port) {
		if wakeOther() {
			return
		}
		fail(busy, inproto.Port)
	}
	st := loadConf()
	if inproto.CleanCode(st.Code) == "" {
		code, err := inproto.NewCode()
		if err != nil {
			fail("Không tạo được mã ghép nối: %v", err)
		}
		st.Code, st.Paired = code, false
	}
	if err := (win{}).Save(st); err != nil {
		fail("Không lưu được cài đặt: %v", err)
	}
	s := newStation(win{}, st, sayf)
	l := &listener{h: &s.srv}
	s.restart = func() { swap(s, l) }
	hidden := inTray && st.Printer != "" && st.Paired && st.Opened // còn việc phải làm thì để cửa sổ hiện
	if !startUI(actions{
		test: func() { s.handleLocalTest() }, code: func() { newCode(s) }, remove: remove,
		printers: func() ([]string, string) { return printerNames(s) }, setPrinter: func(n string) { setPrinter(s, n) },
		head: func() (string, string) { return headText(s.get()) },
	}, hidden) {
		fail("Không mở được cửa sổ trạm in.")
	}
	sayf("Trạm in %s", version)
	if st.Printer == "" {
		if ps, err := winkit.Printers(); err != nil {
			sayf("Không đọc được danh sách máy in: %v", err)
		} else if n, ok := autoPick(ps); ok {
			setPrinter(s, n)
		} else {
			sayf("Bấm «Đổi máy in» để chọn máy in tem.")
		}
	}
	if !st.Opened {
		openFirewall(s)
	}
	if err := autostart(inHome(exeName)); err != nil {
		sayf("Không đặt được tự mở khi bật máy: %v", err)
	}
	// mở cổng SAU khi có luật tường lửa, để Windows khỏi hiện thêm hộp hỏi riêng
	if err := l.start(); err != nil {
		fail(busy, inproto.Port)
	}
	if t := s.trouble(s.get().Printer); t != "" {
		sayf("Lưu ý: %s.", t)
	} else {
		sayf("Sẵn sàng nhận lệnh in.")
	}
	select {} // cửa sổ, cổng nhận lệnh đều chạy ở luồng riêng; thoát bằng quit
}
