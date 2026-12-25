package main

// Biểu tượng cạnh đồng hồ: cửa sổ thu nhỏ thì ẩn xuống đây, bấm vào là hiện lại. Luôn phải có biểu tượng rồi mới
// ẩn cửa sổ — người dùng máy lúc nào cũng thấy trạm in đang chạy và tắt được.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	classicWait = 10 * time.Second
	trayClass   = "TramInGHNTray"
	trayTick    = 500 // ms: xem cửa sổ có vừa bị thu nhỏ không, thử gắn lại biểu tượng
	pseudoClass = "PseudoConsoleWindow"
	envClassic  = "TRAMIN_CONHOST"
	menuShow    = 1
	menuTest    = 2
	menuQuit    = 3
	wmDestroy   = 0x0002
	wmNull      = 0x0000
	wmTimer     = 0x0113
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmTray      = 0x8001 // WM_APP + 1: chuột trên biểu tượng
	wmShowMe    = 0x8002 // WM_APP + 2: có người mở chương trình lần nữa
	swHide      = 0
	swMinimize  = 7
	swRestore   = 9
	nimAdd      = 0
	nimModify   = 1
	nimDelete   = 2
	nifMessage  = 0x1
	nifIcon     = 0x2
	nifTip      = 0x4
	nifInfo     = 0x10
	siidPrinter = 16
	shgsiIcon   = 0x100
	shgsiSmall  = 0x1
	idiApp      = 32512
	tpmFlags    = 0x100 | 0x80 | 0x2 // trả mã mục, không gửi thông báo, nhận chuột phải
	mbYesNoAsk  = 0x4 | 0x20 | 0x40000
	idYes       = 6
	mfSeparator = 0x800
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	pGetConsoleWnd = kernel32.NewProc("GetConsoleWindow")
	pGetModule     = kernel32.NewProc("GetModuleHandleW")
	pGetClassName  = user32.NewProc("GetClassNameW")
	pShowWindow    = user32.NewProc("ShowWindow")
	pIsIconic      = user32.NewProc("IsIconic")
	pIsVisible     = user32.NewProc("IsWindowVisible")
	pForeground    = user32.NewProc("SetForegroundWindow")
	pRegisterClass = user32.NewProc("RegisterClassExW")
	pCreateWindow  = user32.NewProc("CreateWindowExW")
	pDefWindowProc = user32.NewProc("DefWindowProcW")
	pGetMessage    = user32.NewProc("GetMessageW")
	pTranslate     = user32.NewProc("TranslateMessage")
	pDispatch      = user32.NewProc("DispatchMessageW")
	pPostMessage   = user32.NewProc("PostMessageW")
	pFindWindow    = user32.NewProc("FindWindowW")
	pRegisterMsg   = user32.NewProc("RegisterWindowMessageW")
	pSetTimer      = user32.NewProc("SetTimer")
	pLoadIcon      = user32.NewProc("LoadIconW")
	pCreateMenu    = user32.NewProc("CreatePopupMenu")
	pAppendMenu    = user32.NewProc("AppendMenuW")
	pDestroyMenu   = user32.NewProc("DestroyMenu")
	pTrackMenu     = user32.NewProc("TrackPopupMenu")
	pCursorPos     = user32.NewProc("GetCursorPos")
	pMessageBox    = user32.NewProc("MessageBoxW")
	pNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")
	pStockIcon     = shell32.NewProc("SHGetStockIconInfo")
)

type wndClassEx struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	IconSm                             uintptr
}

type notifyIcon struct {
	Size             uint32
	Wnd              uintptr
	ID, Flags, Msg   uint32
	Icon             uintptr
	Tip              [128]uint16
	State, StateMask uint32
	Info             [256]uint16
	Version          uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUID             [16]byte
	BalloonIcon      uintptr
}

type stockIcon struct {
	Size       uint32
	Icon       uintptr
	Sys, IIcon int32
	Path       [260]uint16
}

type point struct{ X, Y int32 }

type winMsg struct {
	Wnd     uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("?")
	}
	return p
}

func putWide(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	if len(u) > len(dst) {
		u = append(u[:len(dst)-1], 0)
	}
	copy(dst, u)
}

func consoleWnd() uintptr { h, _, _ := pGetConsoleWnd.Call(); return h }

func className(h uintptr) string {
	var b [64]uint16
	pGetClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}

// leaveTerminal: cửa sổ Windows Terminal (mặc định ở Windows 11) thì chương trình không tự ẩn được → mở lại bằng
// cửa sổ kiểu cũ rồi thoát. Bản kia không lên tiếng thì chạy tiếp ở đây, chỉ là không ẩn được.
func leaveTerminal() {
	mark := os.Getenv(envClassic)
	if mark != "" { // đây là bản được mở lại
		_ = os.WriteFile(mark, nil, 0o600)
		return
	}
	if className(consoleWnd()) != pseudoClass {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	dir, err := os.MkdirTemp("", "tramin")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	mark = filepath.Join(dir, "da-mo")
	c := exec.Command("conhost.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: classicLine(self, strings.Join(os.Args[1:], " "))}
	c.Env = append(os.Environ(), envClassic+"="+mark)
	if c.Start() != nil {
		return
	}
	for end := time.Now().Add(classicWait); time.Now().Before(end); time.Sleep(pollEvery) {
		if _, err := os.Stat(mark); err == nil {
			_ = os.RemoveAll(dir)
			os.Exit(0)
		}
	}
	_ = c.Process.Kill()
}

// wakeOther: trạm in đang chạy sẵn → hiện cửa sổ của nó lên.
func wakeOther() bool {
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(wide(trayClass))), 0)
	if h == 0 {
		return false
	}
	pForeground.Call(h)
	pPostMessage.Call(h, wmShowMe, 0, 0)
	return true
}

type tray struct {
	tip    string
	onTest func()

	con     uintptr // cửa sổ dòng lệnh
	wnd     uintptr
	icon    uintptr
	created uint32 // tin «thanh tác vụ vừa khởi động lại»
	added   atomic.Bool
	hide    bool // ẩn cửa sổ ngay khi gắn được biểu tượng
	told    bool // đã nhắc «vẫn chạy ở đây»
}

var theTray *tray // 1 tiến trình 1 biểu tượng

// startTray: gắn biểu tượng. hide = ẩn cửa sổ luôn (tự mở khi bật máy, lên bản mới).
func startTray(tip string, hide bool, onTest func()) {
	t := &tray{tip: tip, onTest: onTest, con: consoleWnd(), hide: hide, told: hide}
	theTray = t
	go func() {
		runtime.LockOSThread() // cửa sổ Windows gắn với luồng tạo ra nó
		t.loop()
	}()
}

// quit: gỡ biểu tượng rồi thoát.
func quit(code int) {
	if t := theTray; t != nil && t.added.Load() {
		t.notify(nimDelete, 0, "")
	}
	os.Exit(code)
}

func (t *tray) loop() {
	inst, _, _ := pGetModule.Call(0)
	cls := wndClassEx{Proc: syscall.NewCallback(t.proc), Instance: inst, Class: wide(trayClass)}
	cls.Size = uint32(unsafe.Sizeof(cls))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&cls)))
	m, _, _ := pRegisterMsg.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	t.created = uint32(m)
	t.icon = printerIcon()
	t.wnd, _, _ = pCreateWindow.Call(0, uintptr(unsafe.Pointer(cls.Class)), uintptr(unsafe.Pointer(wide("Trạm in GHN"))),
		0, 0, 0, 0, 0, 0, 0, inst, 0)
	if t.wnd == 0 {
		return // không có biểu tượng thì cửa sổ cứ hiện như cũ
	}
	pSetTimer.Call(t.wnd, 1, trayTick, 0)
	t.tick()
	var msg winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func printerIcon() uintptr {
	var s stockIcon
	s.Size = uint32(unsafe.Sizeof(s))
	if r, _, _ := pStockIcon.Call(siidPrinter, shgsiIcon|shgsiSmall, uintptr(unsafe.Pointer(&s))); int32(r) == 0 && s.Icon != 0 {
		return s.Icon
	}
	h, _, _ := pLoadIcon.Call(0, idiApp)
	return h
}

func (t *tray) notify(op uintptr, flags uint32, info string) bool {
	n := notifyIcon{Wnd: t.wnd, ID: 1, Flags: flags, Msg: wmTray, Icon: t.icon}
	n.Size = uint32(unsafe.Sizeof(n))
	putWide(n.Tip[:], t.tip)
	putWide(n.InfoTitle[:], "Trạm in GHN")
	putWide(n.Info[:], info)
	r, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&n)))
	return r != 0
}

// tick: chưa gắn được biểu tượng (vừa đăng nhập, thanh tác vụ chưa lên) thì gắn lại; cửa sổ thu nhỏ thì ẩn.
func (t *tray) tick() {
	if !t.added.Load() {
		if !t.notify(nimAdd, nifMessage|nifIcon|nifTip, "") {
			return
		}
		t.added.Store(true)
	}
	if t.con == 0 {
		return
	}
	small, _, _ := pIsIconic.Call(t.con)
	seen, _, _ := pIsVisible.Call(t.con)
	if t.hide || small != 0 && seen != 0 {
		t.hide = false
		pShowWindow.Call(t.con, swHide)
		if !t.told {
			t.told = true
			t.notify(nimModify, nifInfo, "Vẫn đang chạy ở đây. Bấm biểu tượng máy in để mở lại cửa sổ.")
		}
	}
}

func (t *tray) show() {
	t.hide = false
	pShowWindow.Call(t.con, swRestore)
	pForeground.Call(t.con)
}

func (t *tray) menu() {
	m, _, _ := pCreateMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	add := func(id uintptr, text string) { pAppendMenu.Call(m, 0, id, uintptr(unsafe.Pointer(wide(text)))) }
	add(menuShow, "Mở cửa sổ")
	add(menuTest, "In thử")
	pAppendMenu.Call(m, mfSeparator, 0, 0)
	add(menuQuit, "Tắt trạm in")
	var p point
	pCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pForeground.Call(t.wnd) // không có dòng này thì bấm ra ngoài menu không tự đóng
	id, _, _ := pTrackMenu.Call(m, tpmFlags, uintptr(p.X), uintptr(p.Y), 0, t.wnd, 0)
	pPostMessage.Call(t.wnd, wmNull, 0, 0)
	switch id {
	case menuShow:
		t.show()
	case menuTest:
		go t.onTest()
	case menuQuit:
		r, _, _ := pMessageBox.Call(t.wnd, uintptr(unsafe.Pointer(wide("Tắt trạm in? Bot sẽ không in tem được cho tới khi mở lại."))),
			uintptr(unsafe.Pointer(wide("Trạm in GHN"))), mbYesNoAsk)
		if r == idYes {
			quit(0)
		}
	}
}

func (t *tray) proc(wnd, msg, w, l uintptr) uintptr {
	switch m := uint32(msg); {
	case m == wmTimer:
		t.tick()
		return 0
	case m == wmTray && uint32(l) == wmLButtonUp, m == wmShowMe:
		t.show()
		return 0
	case m == wmTray && uint32(l) == wmRButtonUp:
		t.menu()
		return 0
	case m == t.created && m != 0: // Explorer khởi động lại → biểu tượng mất, gắn lại
		t.added.Store(false)
		t.tick()
		return 0
	}
	r, _, _ := pDefWindowProc.Call(wnd, msg, w, l)
	return r
}
