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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/lan"
	"ghn-tele/winkit"
)

const (
	exeName    = "tram-in.exe"
	confName   = "tram-in.json"
	noticeName = "tin-bao.json" // tin báo chủ app chưa giao được
	runKey     = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	runName    = "TramInGHN"
	readWait   = 60 * time.Second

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

// fail: lỗi không chạy tiếp được.
func fail(f string, v ...interface{}) {
	box(0, fmt.Sprintf(f, v...), mbError)
	quit(1)
}

// ---- cài đặt

type confFile struct {
	settings
	Sealed    string `json:"code"`
	SealedPIN string `json:"pin,omitempty"`
}

func unseal(s string) string {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(raw) == 0 {
		return ""
	}
	p, err := winkit.Unprotect(raw, entropy)
	if err != nil {
		return ""
	}
	return string(p)
}

func seal(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	raw, err := winkit.Protect([]byte(s), entropy)
	return base64.StdEncoding.EncodeToString(raw), err
}

func loadConf() settings {
	var c confFile
	b, err := os.ReadFile(inHome(confName))
	if err != nil || json.Unmarshal(b, &c) != nil {
		return settings{}
	}
	c.settings.Code, c.settings.PIN = unseal(c.Sealed), unseal(c.SealedPIN)
	return c.settings
}

// sealed: mã đã mã hoá, để mỗi tem ra khỏi mã hoá lại mã ghép nối và PIN không đổi.
var sealed = struct {
	sync.Mutex
	of map[string]string
}{of: map[string]string{}}

const sealedMax = 4

func sealOnce(s string) (string, error) {
	sealed.Lock()
	defer sealed.Unlock()
	if v, ok := sealed.of[s]; ok {
		return v, nil
	}
	v, err := seal(s)
	if err != nil {
		return "", err
	}
	if len(sealed.of) >= sealedMax { // đổi mã, đổi PIN: quên các mã cũ
		clear(sealed.of)
	}
	sealed.of[s] = v
	return v, nil
}

func (win) Save(s settings) (err error) {
	c := confFile{settings: s}
	if c.Sealed, err = sealOnce(s.Code); err != nil {
		return err
	}
	if c.SealedPIN, err = sealOnce(s.PIN); err != nil {
		return err
	}
	return writeJSON(confName, c)
}

func writeJSON(name string, v interface{}) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	p := inHome(name)
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (win) SaveNotices(l []inproto.Notice) error { return writeJSON(noticeName, l) }

func loadNotices() (l []inproto.Notice) {
	if b, err := os.ReadFile(inHome(noticeName)); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func (win) Who() string { return os.Getenv("USERNAME") }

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
		say(kBad, "Không trả được bản cũ về chỗ", e.Error())
	}
	if e := l.start(); e != nil {
		say(kBad, "Trạm in ngừng nhận lệnh", "Thoát rồi mở lại. "+e.Error())
	}
	s.stay()
	say(kWarn, "Bản mới không mở được", "Vẫn dùng bản "+version)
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
			say(kBad, "Trạm in ngừng nhận lệnh", err.Error())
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
		say(kBad, "Không đọc được danh sách máy in", err.Error())
		return nil, ""
	}
	var names []string
	for _, p := range winkit.Real(ps) {
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		say(kWarn, "Máy này chưa có máy in thật", "Cài driver máy in tem trước, rồi chọn lại")
	}
	return names, s.get().Printer
}

func setPrinter(s *station, name string) {
	old := s.get().Printer
	if name == old {
		return
	}
	if err := s.edit(func(c *settings) { c.Printer = name }); err != nil {
		say(kBad, "Không lưu được cài đặt", err.Error())
		return
	}
	say(kInfo, "Đã chọn máy in", name)
	if old != "" {
		s.report("đổi máy in từ «" + old + "» sang «" + name + "»")
	}
}

func newCode(s *station) {
	s.report("tạo mã ghép nối mới, bot phải ghép nối lại mới in được")
	s.box.flush(deliverWait) // đổi mã xong thì bot này không lấy tin được nữa
	if _, err := s.renew(); err != nil {
		say(kBad, "Không đổi được mã", err.Error())
		return
	}
	say(kInfo, "Đã tạo mã ghép nối mới", "Nhắn lại cho bot dòng chữ ở trên")
}

func remove(s *station) {
	s.report("gỡ trạm in khỏi máy")
	if s.desk.holding() { // không còn trạm in thì không ai bấm Tiếp tục được
		s.hold(false, "")
		time.Sleep(spoolIdle)
	}
	s.box.flush(deliverWait)
	if err := winkit.Admin(scriptClose); err != nil {
		say(kBad, "Chưa gỡ được luật tường lửa", err.Error())
	}
	_ = reg(`delete "` + runKey + `" /v ` + runName + ` /f`)
	_ = os.Remove(inHome(confName))
	_ = os.Remove(inHome(noticeName))
	box(0, "Đã gỡ, máy sẽ không tự mở trạm in nữa. Thư mục còn lại, xoá tay được:\n"+homeDir(), 0)
	quit(0)
}

func quitByUser(s *station) {
	s.report("tắt trạm in (bấm Thoát), bot không in được cho tới khi mở lại")
	s.box.flush(deliverWait)
	quit(0)
}

// openFirewall: Windows hỏi quyền, người dùng bấm Yes. Bấm No thì nút «Cho phép bot» vẫn còn để thử lại.
func openFirewall(s *station) {
	if err := winkit.Admin(scriptOpen(inHome(exeName))); err != nil {
		say(kWarn, "Chưa cho bot vào được", upperFirst(err.Error()))
		return
	}
	if err := s.edit(func(c *settings) { c.Opened = true }); err != nil {
		say(kBad, "Không lưu được cài đặt", err.Error())
		return
	}
	say(kGood, "Đã cho phép bot gọi vào", "")
}

var pressing atomic.Bool

// pressAside: làm việc của nút ở luồng khác: ghi đĩa, hỏi hàng đợi Windows có khi chậm, cửa sổ không được đứng.
// Đang làm việc trước thì bỏ qua cú bấm.
func pressAside(s *station, c inproto.Cmd) {
	if !pressing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer redraw()
		defer pressing.Store(false)
		safely(s, "Nút vừa bấm", func() { s.press(c) })
	}()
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
	s := newStation(win{}, st, say)
	s.box = newInbox(loadNotices(), win{}.SaveNotices)
	s.box.more = s.waiting
	s.fresh = redraw
	l := &listener{h: &s.srv}
	radio, kick := &beamer{}, make(chan struct{}, 1)
	s.restart = func() { swap(s, l) }
	hidden := inTray && st.Printer != "" && st.Paired && st.Opened // còn việc phải làm thì để cửa sổ hiện
	if !startUI(actions{
		test: func() { s.handleLocalTest() }, open: func() { openFirewall(s) }, code: func() { newCode(s) }, remove: func() { remove(s) }, quit: func() { quitByUser(s) },
		tune: s.tuneNow, tunePress: s.tunePress, tuneDone: s.tuneDone,
		swapRoll: s.swapRoll, rollAnswer: func(isNew bool) { s.rollAnswer(isNew) },
		phone: func(on bool) {
			s.setPhone(on)
			select {
			case kick <- struct{}{}:
			default:
			}
			if !on {
				radio.stop()
			}
		},
		beam: func() { radio.beam(s) }, beaming: radio.beaming,
		printers: func() ([]string, string) { return printerNames(s) }, setPrinter: func(n string) { setPrinter(s, n) },
		pinAlarm: func() { s.report(fmt.Sprintf("có người nhập sai PIN %d lần liền", pinTries)) },
		board:    func() (*inproto.Board, bool, bool) { return s.desk.shown(time.Now()) }, order: func(c inproto.Cmd) { pressAside(s, c) }, orderCheck: s.orderCheck,
		settings: s.get, canReset: func() bool { return s.canReset(time.Now()) }, trouble: func() string { return s.trouble(s.get().Printer) },
	}, hidden) {
		fail("Không mở được cửa sổ trạm in.")
	}
	if st.Printer == "" {
		if ps, err := winkit.Printers(); err != nil {
			say(kBad, "Không đọc được danh sách máy in", err.Error())
		} else if n, ok := autoPick(ps); ok {
			setPrinter(s, n)
		}
	}
	if !st.Opened {
		openFirewall(s)
	}
	if err := autostart(inHome(exeName)); err != nil {
		say(kWarn, "Không đặt được tự mở khi bật máy", err.Error())
	}
	// mở cổng SAU khi có luật tường lửa, để Windows khỏi hiện thêm hộp hỏi riêng
	if err := l.start(); err != nil {
		fail(busy, inproto.Port)
	}
	go func() {
		for { // luồng này chết thì nút Tạm dừng và số đếm tem đứng luôn
			safely(s, "Theo dõi hàng đợi in", func() { countDirect(s, nil) })
			time.Sleep(spoolRetry)
		}
	}()
	s.linked = radio.stop // nối được rồi thì thôi phát, để dành sóng cho dữ liệu
	go s.phoneRun(btOpen, kick)
	select {} // cửa sổ, cổng nhận lệnh đều chạy ở luồng riêng; thoát bằng quit
}
