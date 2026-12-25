package main

// Cửa sổ trạm in và biểu tượng cạnh đồng hồ. Bấm X hay thu nhỏ đều chỉ ẩn xuống biểu tượng; tắt hẳn: chuột phải
// biểu tượng → Thoát. Phải có biểu tượng rồi mới ẩn — người dùng máy luôn thấy trạm in đang chạy và tắt được.

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	uiClass    = "TramInGHNTray" // giữ tên cũ: bản mới gọi được cửa sổ bản cũ lên
	uiTitle    = "Trạm in GHN"
	uiTick     = 500 // ms: gắn lại biểu tượng khi thanh tác vụ chưa sẵn sàng
	noIconMax  = 60  // số nhịp chờ biểu tượng khi chạy ẩn; quá thì để cửa sổ ở thanh tác vụ
	logMax     = 200 // số dòng nhật ký giữ lại
	baseDPI    = 96
	uiW, uiH   = 560, 420
	uiPad      = 14
	uiBtnH     = 32
	fontNormal = 9
	fontBig    = 14
	fontFace   = "Segoe UI"

	menuShow, menuTest, menuQuit                 = 1, 2, 3
	btnTest, btnPrinter, btnCode, btnRemove      = 101, 102, 103, 104
	pickBase                                     = 1000 // mục chọn máy in trong menu
	wmDestroy, wmSize, wmClose, wmNull           = 0x2, 0x5, 0x10, 0x0
	wmSetFont, wmCommand, wmTimer, wmCtlStatic   = 0x30, 0x111, 0x113, 0x138
	wmLButtonUp, wmRButtonUp                     = 0x202, 0x205
	wmTray, wmShowMe, wmRefresh, wmPick          = 0x8001, 0x8002, 0x8003, 0x8004 // WM_APP + …
	emSetSel, emScrollCaret                      = 0xB1, 0xB7
	swHide, swShow, swMinimize, swRestore        = 0, 5, 7, 9
	sizeMinimized                                = 1
	nimAdd, nimModify, nimDelete                 = 0, 1, 2
	nifMessage, nifIcon, nifTip, nifInfo         = 0x1, 0x2, 0x4, 0x10
	siidPrinter, shgsiIcon, shgsiSmall, idiApp   = 16, 0x100, 0x1, 32512
	idcArrow, colorBtnFace                       = 32512, 15
	tpmFlags                                     = 0x100 | 0x80 | 0x2 // trả mã mục, không gửi thông báo, nhận chuột phải
	mfChecked, mfSeparator                       = 0x8, 0x800
	mbYesNo, mbQuestion, mbError, mbTop          = 0x4, 0x20, 0x10, 0x40000
	idYes                                        = 6
	wsWindow                                     = 0xC00000 | 0x80000 | 0x20000 // tiêu đề, menu hệ thống, nút thu nhỏ
	wsChild, wsVisible, wsTab, wsBorder, wsVScr  = 0x40000000, 0x10000000, 0x10000, 0x800000, 0x200000
	esMultiline, esReadonly, esAutoV             = 0x4, 0x800, 0x40
	cwDefault                                    = 0x80000000
	defaultCharset, clearType, weightNormal, dpi = 1, 5, 400, 88
	weightBold                                   = 700
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	pGetModule     = kernel32.NewProc("GetModuleHandleW")
	pShowWindow    = user32.NewProc("ShowWindow")
	pIsVisible     = user32.NewProc("IsWindowVisible")
	pForeground    = user32.NewProc("SetForegroundWindow")
	pRegisterClass = user32.NewProc("RegisterClassExW")
	pCreateWindow  = user32.NewProc("CreateWindowExW")
	pDefWindowProc = user32.NewProc("DefWindowProcW")
	pGetMessage    = user32.NewProc("GetMessageW")
	pIsDialogMsg   = user32.NewProc("IsDialogMessageW")
	pTranslate     = user32.NewProc("TranslateMessage")
	pDispatch      = user32.NewProc("DispatchMessageW")
	pPostMessage   = user32.NewProc("PostMessageW")
	pSendMessage   = user32.NewProc("SendMessageW")
	pSetText       = user32.NewProc("SetWindowTextW")
	pFindWindow    = user32.NewProc("FindWindowW")
	pRegisterMsg   = user32.NewProc("RegisterWindowMessageW")
	pSetTimer      = user32.NewProc("SetTimer")
	pLoadIcon      = user32.NewProc("LoadIconW")
	pLoadCursor    = user32.NewProc("LoadCursorW")
	pCreateMenu    = user32.NewProc("CreatePopupMenu")
	pAppendMenu    = user32.NewProc("AppendMenuW")
	pDestroyMenu   = user32.NewProc("DestroyMenu")
	pTrackMenu     = user32.NewProc("TrackPopupMenu")
	pCursorPos     = user32.NewProc("GetCursorPos")
	pMessageBox    = user32.NewProc("MessageBoxW")
	pGetDC         = user32.NewProc("GetDC")
	pReleaseDC     = user32.NewProc("ReleaseDC")
	pAdjustRect    = user32.NewProc("AdjustWindowRect")
	pCreateFont    = gdi32.NewProc("CreateFontW")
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

type rect struct{ L, T, R, B int32 }

type winMsg struct {
	Wnd     uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("?")
	}
	return p
}

func putWide(dst []uint16, s string) {
	u := syscall.StringToUTF16(strings.ReplaceAll(s, "\x00", ""))
	if len(u) > len(dst) {
		u = append(u[:len(dst)-1], 0)
	}
	copy(dst, u)
}

// box: hộp thoại Windows; trả nút đã bấm.
func box(owner uintptr, text string, flags uintptr) uintptr {
	r, _, _ := pMessageBox.Call(owner, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(uiTitle))), flags|mbTop)
	return r
}

// wakeOther: trạm in đang chạy sẵn → hiện cửa sổ của nó lên.
func wakeOther() bool {
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(wide(uiClass))), 0)
	if h == 0 {
		return false
	}
	pForeground.Call(h)
	pPostMessage.Call(h, wmShowMe, 0, 0)
	return true
}

// actions: việc của các nút. Chạy ngoài luồng cửa sổ, mỗi lúc 1 việc.
type actions struct {
	test, code, remove func()
	printers           func() (names []string, current string)
	setPrinter         func(string)
	head               func() (printer, state string) // 2 dòng đầu cửa sổ
}

type ui struct {
	act    actions
	hidden bool // chạy ẩn ngay từ đầu

	wnd, icon             uintptr
	hPrinter, hState, log uintptr
	created               uint32 // tin «thanh tác vụ vừa khởi động lại»
	scale                 float64
	added                 atomic.Bool
	busy                  atomic.Bool
	told                  bool // đã nhắc «vẫn chạy ở đây»
	waited                int  // số nhịp đang ẩn mà chưa có biểu tượng
	ready                 chan bool

	mu    sync.Mutex
	lines []string
	names []string // máy in đang chờ chọn
	cur   string
}

var theUI *ui // 1 tiến trình 1 cửa sổ

// startUI: mở cửa sổ (hoặc chỉ biểu tượng). Trả về khi cửa sổ đã sẵn sàng nhận chữ.
func startUI(act actions, hidden bool) bool {
	u := &ui{act: act, hidden: hidden, told: hidden, ready: make(chan bool, 1)}
	theUI = u
	go func() {
		runtime.LockOSThread() // cửa sổ Windows gắn với luồng tạo ra nó
		u.loop()
	}()
	return <-u.ready
}

// say: thêm 1 dòng vào nhật ký trên cửa sổ.
func say(text string) {
	u := theUI
	if u == nil {
		return
	}
	u.mu.Lock()
	u.lines = append(u.lines, text)
	if n := len(u.lines); n > logMax {
		u.lines = u.lines[n-logMax:]
	}
	u.mu.Unlock()
	pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
}

// quit: gỡ biểu tượng rồi thoát.
func quit(code int) {
	if u := theUI; u != nil && u.added.Load() {
		u.notify(nimDelete, 0, "")
	}
	os.Exit(code)
}

func (u *ui) px(n int) uintptr { return uintptr(int(float64(n) * u.scale)) }

func (u *ui) font(size, weight int) uintptr {
	h, _, _ := pCreateFont.Call(uintptr(-int(float64(size)*u.scale*baseDPI/72)), 0, 0, 0, uintptr(weight), 0, 0, 0,
		defaultCharset, 0, 0, clearType, 0, uintptr(unsafe.Pointer(wide(fontFace))))
	return h
}

func (u *ui) child(class, text string, style, id uintptr, x, y, w, h int, font uintptr) uintptr {
	inst, _, _ := pGetModule.Call(0)
	c, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))),
		wsChild|wsVisible|style, u.px(x), u.px(y), u.px(w), u.px(h), u.wnd, id, inst, 0)
	pSendMessage.Call(c, wmSetFont, font, 1)
	return c
}

func (u *ui) build() {
	normal, bold, big := u.font(fontNormal, weightNormal), u.font(fontNormal, weightBold), u.font(fontBig, weightBold)
	in := uiW - 2*uiPad
	u.hPrinter = u.child("STATIC", "", 0, 0, uiPad, 12, in, 20, bold)
	u.hState = u.child("EDIT", "", esReadonly, 0, uiPad, 36, in, 30, big) // ô chữ để chép được mã
	u.log = u.child("EDIT", "", wsBorder|wsVScr|esMultiline|esReadonly|esAutoV, 0, uiPad, 76, in, 244, normal)
	const n, gap = 4, 8
	w := (in - (n-1)*gap) / n
	for i, b := range []struct {
		text string
		id   uintptr
	}{{"In thử", btnTest}, {"Đổi máy in", btnPrinter}, {"Mã ghép nối mới", btnCode}, {"Gỡ trạm in", btnRemove}} {
		u.child("BUTTON", b.text, wsTab, b.id, uiPad+i*(w+gap), 330, w, uiBtnH, normal)
	}
	u.child("STATIC", "Bấm X thì cửa sổ ẩn xuống biểu tượng máy in cạnh đồng hồ, vẫn in bình thường.\r\nTắt hẳn: chuột phải biểu tượng, chọn Thoát.",
		0, 0, uiPad, 372, in, 40, normal)
}

func (u *ui) loop() {
	dc, _, _ := pGetDC.Call(0)
	d, _, _ := pGetDeviceCaps.Call(dc, dpi)
	pReleaseDC.Call(0, dc)
	if u.scale = float64(d) / baseDPI; u.scale < 1 {
		u.scale = 1
	}
	inst, _, _ := pGetModule.Call(0)
	u.icon = printerIcon()
	arrow, _, _ := pLoadCursor.Call(0, idcArrow)
	cls := wndClassEx{Proc: syscall.NewCallback(u.proc), Instance: inst, Class: wide(uiClass), Icon: u.icon, IconSm: u.icon,
		Cursor: arrow, Background: colorBtnFace + 1}
	cls.Size = uint32(unsafe.Sizeof(cls))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&cls)))
	m, _, _ := pRegisterMsg.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	u.created = uint32(m)
	r := rect{R: int32(u.px(uiW)), B: int32(u.px(uiH))}
	pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsWindow, 0)
	u.wnd, _, _ = pCreateWindow.Call(0, uintptr(unsafe.Pointer(cls.Class)), uintptr(unsafe.Pointer(wide(uiTitle+" "+version))),
		wsWindow, cwDefault, cwDefault, uintptr(r.R-r.L), uintptr(r.B-r.T), 0, 0, inst, 0)
	if u.wnd == 0 {
		u.ready <- false
		return
	}
	u.build()
	pSetTimer.Call(u.wnd, 1, uiTick, 0)
	u.tick()
	if !u.hidden {
		u.show()
	}
	u.ready <- true
	var msg winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if ok, _, _ := pIsDialogMsg.Call(u.wnd, uintptr(unsafe.Pointer(&msg))); ok != 0 { // phím Tab giữa các nút
			continue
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

func (u *ui) notify(op uintptr, flags uint32, info string) bool {
	n := notifyIcon{Wnd: u.wnd, ID: 1, Flags: flags, Msg: wmTray, Icon: u.icon}
	n.Size = uint32(unsafe.Sizeof(n))
	putWide(n.Tip[:], uiTitle)
	putWide(n.InfoTitle[:], uiTitle)
	putWide(n.Info[:], info)
	r, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&n)))
	return r != 0
}

// tick: chưa có biểu tượng (vừa đăng nhập, thanh tác vụ chưa lên) thì gắn lại; ẩn mà mãi không gắn được → hiện
// cửa sổ ở thanh tác vụ, không chạy mà không ai thấy.
func (u *ui) tick() {
	if u.added.Load() {
		return
	}
	if u.notify(nimAdd, nifMessage|nifIcon|nifTip, "") {
		u.added.Store(true)
		u.waited = 0
		return
	}
	if v, _, _ := pIsVisible.Call(u.wnd); v == 0 && !u.hidden || u.hidden && u.waited >= noIconMax {
		u.hidden = false
		pShowWindow.Call(u.wnd, swMinimize)
	}
	u.waited++
}

func (u *ui) show() {
	u.hidden = false
	pShowWindow.Call(u.wnd, swRestore)
	pForeground.Call(u.wnd)
}

// tuck: ẩn xuống biểu tượng.
func (u *ui) tuck() {
	if !u.added.Load() {
		pShowWindow.Call(u.wnd, swMinimize)
		return
	}
	pShowWindow.Call(u.wnd, swHide)
	if !u.told {
		u.told = true
		u.notify(nimModify, nifInfo, "Vẫn đang chạy ở đây. Bấm biểu tượng để mở lại, chuột phải chọn Thoát để tắt.")
	}
}

// do: chạy việc của nút ở luồng khác để cửa sổ không đứng; đang bận thì bỏ qua.
func (u *ui) do(f func()) {
	if !u.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer u.busy.Store(false)
		f()
		pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
	}()
}

func (u *ui) refresh() {
	p, st := u.act.head()
	pSetText.Call(u.hPrinter, uintptr(unsafe.Pointer(wide(p))))
	pSetText.Call(u.hState, uintptr(unsafe.Pointer(wide(st))))
	u.mu.Lock()
	text := strings.Join(u.lines, "\r\n")
	u.mu.Unlock()
	pSetText.Call(u.log, uintptr(unsafe.Pointer(wide(text))))
	end := uintptr(len(syscall.StringToUTF16(text)) - 1)
	pSendMessage.Call(u.log, emSetSel, end, end)
	pSendMessage.Call(u.log, emScrollCaret, 0, 0)
}

type menuItem struct {
	id    uintptr
	text  string // "" = vạch ngăn
	check bool
}

func (u *ui) popup(items []menuItem) uintptr {
	m, _, _ := pCreateMenu.Call()
	if m == 0 {
		return 0
	}
	defer pDestroyMenu.Call(m)
	for _, it := range items {
		var flags uintptr
		if it.text == "" {
			flags = mfSeparator
		}
		if it.check {
			flags |= mfChecked
		}
		pAppendMenu.Call(m, flags, it.id, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(it.text, "&", "&&")))))
	}
	var p point
	pCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pForeground.Call(u.wnd) // không có dòng này thì bấm ra ngoài menu không tự đóng
	id, _, _ := pTrackMenu.Call(m, tpmFlags, uintptr(p.X), uintptr(p.Y), 0, u.wnd, 0)
	pPostMessage.Call(u.wnd, wmNull, 0, 0)
	return id
}

func (u *ui) trayMenu() {
	switch u.popup([]menuItem{{menuShow, "Mở cửa sổ", false}, {menuTest, "In thử", false}, {}, {menuQuit, "Thoát", false}}) {
	case menuShow:
		u.show()
	case menuTest:
		u.do(u.act.test)
	case menuQuit:
		quit(0)
	}
}

func (u *ui) pickPrinter() {
	u.mu.Lock()
	names, cur := u.names, u.cur
	u.mu.Unlock()
	var items []menuItem
	for i, n := range names {
		items = append(items, menuItem{pickBase + uintptr(i), n, n == cur})
	}
	if id := int(u.popup(items)) - pickBase; id >= 0 && id < len(names) {
		u.do(func() { u.act.setPrinter(names[id]) })
	}
}

func (u *ui) button(id uintptr) {
	switch id {
	case btnTest:
		u.do(u.act.test)
	case btnPrinter:
		u.do(func() { // hỏi Windows mất vài giây → lấy xong mới bật menu ở luồng cửa sổ
			names, cur := u.act.printers()
			if len(names) == 0 {
				return
			}
			u.mu.Lock()
			u.names, u.cur = names, cur
			u.mu.Unlock()
			pPostMessage.Call(u.wnd, wmPick, 0, 0)
		})
	case btnCode:
		if box(u.wnd, "Tạo mã ghép nối mới? Bot phải ghép nối lại mới in được.", mbYesNo|mbQuestion) == idYes {
			u.do(u.act.code)
		}
	case btnRemove:
		if box(u.wnd, "Gỡ trạm in khỏi máy này? Bot sẽ không in được nữa.", mbYesNo|mbQuestion) == idYes {
			u.do(u.act.remove)
		}
	}
}

func (u *ui) proc(wnd, msg, w, l uintptr) uintptr {
	switch m := uint32(msg); {
	case m == wmTimer:
		u.tick()
		return 0
	case m == wmClose, m == wmSize && w == sizeMinimized && u.added.Load():
		u.tuck()
		return 0
	case m == wmTray && uint32(l) == wmLButtonUp, m == wmShowMe:
		u.show()
		return 0
	case m == wmTray && uint32(l) == wmRButtonUp:
		u.trayMenu()
		return 0
	case m == wmRefresh:
		u.refresh()
		return 0
	case m == wmPick:
		u.pickPrinter()
		return 0
	case m == wmCommand && l != 0:
		if id := w & 0xffff; id >= btnTest && id <= btnRemove && w>>16 == 0 { // 0 = bấm nút
			u.button(id)
		}
		return 0
	case m == u.created && m != 0: // Explorer khởi động lại → biểu tượng mất, gắn lại
		u.added.Store(false)
		u.tick()
		return 0
	}
	r, _, _ := pDefWindowProc.Call(wnd, msg, w, l)
	return r
}
