package main

// Cửa sổ trạm in và biểu tượng cạnh đồng hồ. Bấm X hay thu nhỏ đều chỉ ẩn xuống biểu tượng; tắt hẳn: chuột phải
// biểu tượng → Thoát. Phải có biểu tượng rồi mới ẩn — người dùng máy luôn thấy trạm in đang chạy và tắt được.

import (
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"ghn-tele/inproto"
)

const (
	uiClass    = "TramInGHNTray" // giữ tên cũ: bản mới gọi được cửa sổ bản cũ lên
	uiTitle    = "Trạm in GHN"
	uiTick     = 500              // ms: gắn lại biểu tượng khi thanh tác vụ chưa sẵn sàng
	noIconMax  = 60               // số nhịp chờ biểu tượng khi chạy ẩn; quá thì để cửa sổ ở thanh tác vụ
	hideTick   = 3000             // ms: đang ẩn và đã có biểu tượng thì không cần dày
	askEvery   = 5 * time.Second  // hỏi lại tình trạng máy in
	askHidden  = 30 * time.Second // đang ẩn: chỉ để chữ ở biểu tượng đúng
	copiedShow = 2 * time.Second
	baseDPI    = 96
	screenKeep = 40 // chừa cho thanh tiêu đề khi màn hình thấp
	fontFace   = "Segoe UI"
	iconIDs    = 8 // số hiệu biểu tượng nhúng trong exe nằm trong khoảng 1…iconIDs

	menuShow, menuTest, menuQuit, menuCode, menuRemove, menuRoll, menuBeam, menuPhone, menuTune = 1, 2, 3, 4, 5, 6, 7, 8, 9
	pickBase                                                                                    = 1000 // mục chọn máy in trong menu

	wmMouseActivate, mouseNoActivate          = 0x21, 3
	wmMove                                    = 0x3
	wmNull, wmSize, wmPaint, wmClose, wmErase = 0x0, 0x5, 0xF, 0x10, 0x14
	wmSetCursor, wmTimer                      = 0x20, 0x113
	wmMouseMove, wmLButtonDown, wmLButtonUp   = 0x200, 0x201, 0x202
	wmRButtonUp, wmMouseWheel, wmMouseLeave   = 0x205, 0x20A, 0x2A3
	wmTray, wmShowMe, wmRefresh, wmPick       = 0x8001, 0x8002, 0x8003, 0x8004 // WM_APP + …
	swHide, swMinimize                        = 0, 7
	sizeMinimized, htClient, tmeLeave         = 1, 1, 2
	nimAdd, nimModify, nimDelete              = 0, 1, 2
	nifMessage, nifIcon, nifTip, nifInfo      = 0x1, 0x2, 0x4, 0x10
	idiApp, idcArrow, idcHand                 = 32512, 32512, 32649
	tpmFlags                                  = 0x100 | 0x80 | 0x2 // trả mã mục, không gửi thông báo, nhận chuột phải
	mfGrayed, mfChecked, mfSeparator          = 0x1, 0x8, 0x800
	mbYesNo, mbQuestion, mbError, mbTop       = 0x4, 0x20, 0x10, 0x40000
	mbNo                                      = 0x100 // chọn sẵn «Không»
	idYes                                     = 6
	wsWindow                                  = 0xC00000 | 0x80000 | 0x20000 // tiêu đề, menu hệ thống, nút thu nhỏ
	cwDefault                                 = 0x80000000
	// Phần mềm khác đóng cửa sổ thì Windows không tự chọn trạm in, bấm nút ở đây cũng không giành bàn phím: súng quét mã
	// vẫn gõ vào đúng chỗ đang dùng. Vẫn hiện ở thanh tác vụ.
	exQuiet                              = 0x08000000 | 0x40000 // WS_EX_NOACTIVATE | WS_EX_APPWINDOW
	defaultCharset, clearType            = 1, 5
	cfUnicode, gmemMoveable, spiWorkArea = 13, 2, 0x30
	wheelNotch                           = 120
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	pGetModule     = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	pGlobalLock    = kernel32.NewProc("GlobalLock")
	pGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	pGlobalFree    = kernel32.NewProc("GlobalFree")
	pMoveMemory    = kernel32.NewProc("RtlMoveMemory")
	pShowWindow    = user32.NewProc("ShowWindow")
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
	pLoadCursor    = user32.NewProc("LoadCursorW")
	pSetCursor     = user32.NewProc("SetCursor")
	pCreateMenu    = user32.NewProc("CreatePopupMenu")
	pAppendMenu    = user32.NewProc("AppendMenuW")
	pDestroyMenu   = user32.NewProc("DestroyMenu")
	pTrackMenu     = user32.NewProc("TrackPopupMenu")
	pCursorPos     = user32.NewProc("GetCursorPos")
	pMessageBox    = user32.NewProc("MessageBoxW")
	pGetDC         = user32.NewProc("GetDC")
	pReleaseDC     = user32.NewProc("ReleaseDC")
	pAdjustRect    = user32.NewProc("AdjustWindowRect")
	pSysParams     = user32.NewProc("SystemParametersInfoW")
	pBeginPaint    = user32.NewProc("BeginPaint")
	pEndPaint      = user32.NewProc("EndPaint")
	pInvalidate    = user32.NewProc("InvalidateRect")
	pSetCapture    = user32.NewProc("SetCapture")
	pReleaseCap    = user32.NewProc("ReleaseCapture")
	pTrackMouse    = user32.NewProc("TrackMouseEvent")
	pKeyState      = user32.NewProc("GetKeyState")
	pOpenClip      = user32.NewProc("OpenClipboard")
	pCloseClip     = user32.NewProc("CloseClipboard")
	pEmptyClip     = user32.NewProc("EmptyClipboard")
	pSetClip       = user32.NewProc("SetClipboardData")
	pNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")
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

type paintStruct struct {
	DC          uintptr
	Erase       int32
	Paint       rect
	Restore, In int32
	Reserved    [32]byte
}

type trackMouse struct {
	Size, Flags uint32
	Wnd         uintptr
	Hover       uint32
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
	pPostMessage.Call(h, wmShowMe, 0, 0)
	return true
}

// actions: việc của các nút. Chạy ngoài luồng cửa sổ, mỗi lúc 1 việc.
type actions struct {
	test, open, code, remove, quit func()
	swapRoll                       func() // đã thay cuộn giấy
	rollAnswer                     func(isNew bool)
	printers                       func() (names []string, current string)
	setPrinter                     func(string)
	settings                       func() settings
	canReset                       func() bool // được hiện mục gỡ, đổi mã
	trouble                        func() string
	pinAlarm                       func() // sai PIN nhiều lần
	phone                          func(on bool)
	beam                           func()        // phát Bluetooth cho điện thoại tìm
	beaming                        func() string // đang phát với tên gì, "" = không
	board                          func() (b *inproto.Board, linked, asking bool)
	order                          func(inproto.Cmd) // nhờ bot làm
	orderCheck                     func()
	tune                           func() (t inproto.Tune, known, unsent bool) // chỉnh tem đang dùng
	tunePress                      func(act string)
	tuneDone                       func(before inproto.Tune)
}

type ui struct {
	act    actions
	hidden bool // chạy ẩn ngay từ đầu

	// chỉ luồng cửa sổ dùng
	wnd, icon, arrow, hand uintptr
	created                uint32 // tin «thanh tác vụ vừa khởi động lại»
	paint                  *painter
	shapes                 []shape
	hover, down            action
	downArg                string // nút đang giữ thuộc lượt nào: danh sách có thể vừa dời chỗ
	scroll                 int
	pad                    *pinPad      // đang hỏi PIN
	tuning                 bool         // đang mở bảng chỉnh tem
	tuneFrom               inproto.Tune // cài đặt lúc mở bảng
	pending                func()       // việc làm sau khi đúng PIN
	gate                   pinGate
	told                   bool      // đã nhắc «vẫn chạy ở đây»
	tip                    string    // chữ đang hiện khi rê vào biểu tượng
	touched                time.Time // lần cuối có người đụng vào cửa sổ
	mouse                  uintptr   // vị trí chuột lần trước: Windows gửi tin chuột cả khi chuột đứng yên
	held                   bool      // đang mở menu / hộp hỏi
	giving                 int       // còn mấy nhịp trả bàn phím
	wasBusy                bool      // lần vẽ trước nút có đang mờ không
	pace                   uintptr   // nhịp đồng hồ đang đặt
	waited                 int       // số nhịp đang ẩn mà chưa có biểu tượng
	ready                  chan bool

	added  atomic.Bool
	busy   atomic.Bool
	asking atomic.Bool

	mu      sync.Mutex
	events  []event
	trouble string
	asked   time.Time
	copied  time.Time
	alert   string // in hỏng, chưa báo ở biểu tượng
	names   []string
	cur     string
}

var theUI *ui // 1 tiến trình 1 cửa sổ

// startUI: mở cửa sổ (hoặc chỉ biểu tượng). Trả về khi cửa sổ đã sẵn sàng.
func startUI(act actions, hidden bool) bool {
	u := &ui{act: act, hidden: hidden, told: hidden, tip: uiTitle, ready: make(chan bool, 1)}
	u.trouble = act.trouble()
	u.asked = time.Now()
	theUI = u
	go func() {
		runtime.LockOSThread() // cửa sổ Windows gắn với luồng tạo ra nó
		u.loop()
	}()
	return <-u.ready
}

// say: thêm 1 dòng vào «Gần đây».
func say(k kind, title, note string) {
	u := theUI
	if u == nil {
		return
	}
	u.mu.Lock()
	u.events = addEvent(u.events, event{time.Now(), k, title, note})
	if bubble(title) {
		u.alert = title
		if note != "" {
			u.alert += ": " + note
		}
	}
	u.asked = time.Time{} // vừa in xong: hỏi lại máy in ngay
	u.mu.Unlock()
	pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
}

// redraw: hàng đợi in vừa đổi.
func redraw() {
	if u := theUI; u != nil {
		pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
	}
}

// quit: gỡ biểu tượng rồi thoát.
func quit(code int) {
	if u := theUI; u != nil && u.added.Load() {
		u.notify(nimDelete, 0, "")
	}
	os.Exit(code)
}

// screenScale: phóng theo màn hình, nhưng không cao quá phần màn hình còn trống.
func screenScale() float64 {
	dc, _, _ := pGetDC.Call(0)
	d, _, _ := pGetDeviceCaps.Call(dc, capDpiX)
	pReleaseDC.Call(0, dc)
	scale := max(1, float64(d)/baseDPI)
	var work rect
	if ok, _, _ := pSysParams.Call(spiWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 && work.B > work.T {
		scale = min(scale, float64(work.B-work.T-screenKeep)/viewH)
	}
	return scale
}

func (u *ui) loop() {
	if !startGDIPlus() {
		u.ready <- false
		return
	}
	u.paint = newPainter(screenScale())
	inst, _, _ := pGetModule.Call(0)
	u.icon = appIcon(inst)
	u.arrow, _, _ = pLoadCursor.Call(0, idcArrow)
	u.hand, _, _ = pLoadCursor.Call(0, idcHand)
	cls := wndClassEx{Proc: syscall.NewCallback(u.proc), Instance: inst, Class: wide(uiClass), Icon: u.icon, IconSm: u.icon}
	cls.Size = uint32(unsafe.Sizeof(cls))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&cls)))
	m, _, _ := pRegisterMsg.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	u.created = uint32(m)
	r := rect{R: int32(u.paint.px(viewW)), B: int32(u.paint.px(viewH))}
	pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsWindow, 0)
	u.shapes = u.view().compose()
	u.wnd, _, _ = pCreateWindow.Call(exQuiet, uintptr(unsafe.Pointer(cls.Class)), uintptr(unsafe.Pointer(wide(uiTitle+" "+version))),
		wsWindow, cwDefault, cwDefault, uintptr(r.R-r.L), uintptr(r.B-r.T), 0, 0, inst, 0)
	if u.wnd == 0 {
		u.ready <- false
		return
	}
	u.setPace(uiTick)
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
		pTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// appIcon: biểu tượng nhúng trong exe (app.ico); không có thì dùng biểu tượng chung của Windows.
func appIcon(inst uintptr) uintptr {
	for id := uintptr(1); id <= iconIDs; id++ {
		if h, _, _ := pLoadIcon.Call(inst, id); h != 0 {
			return h
		}
	}
	h, _, _ := pLoadIcon.Call(0, idiApp)
	return h
}

// view: chụp tình trạng hiện tại để vẽ.
func (u *ui) view() view {
	st := u.act.settings()
	now := time.Now()
	board, linked, asking := u.act.board()
	tuned, _, unsent := u.act.tune()
	u.mu.Lock()
	defer u.mu.Unlock()
	var tp *tunePad
	if u.tuning {
		tp = &tunePad{T: tuned, Unsent: unsent, Busy: u.busy.Load()}
	}
	return view{Tune: tp, Board: board, Linked: linked, Asking: asking, St: st, Trouble: u.trouble, Busy: u.busy.Load(), Copied: now.Sub(u.copied) < copiedShow,
		Events: append([]event(nil), u.events...), Scroll: u.scroll, Today: dayOf(now), Pad: u.pad, Beam: u.act.beaming()}
}

func (u *ui) notify(op uintptr, flags uint32, info string) bool {
	n := notifyIcon{Wnd: u.wnd, ID: 1, Flags: flags, Msg: wmTray, Icon: u.icon}
	n.Size = uint32(unsafe.Sizeof(n))
	putWide(n.Tip[:], u.tip)
	putWide(n.InfoTitle[:], uiTitle)
	putWide(n.Info[:], info)
	r, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&n)))
	return r != 0
}

// tick: chưa có biểu tượng (vừa đăng nhập, thanh tác vụ chưa lên) thì gắn lại; ẩn mà mãi không gắn được → hiện
// cửa sổ ở thanh tác vụ, không chạy mà không ai thấy.
func (u *ui) tick() {
	u.askPrinter()
	u.act.orderCheck()
	// phải có biểu tượng rồi mới tự ẩn: người dùng máy luôn thấy trạm in đang chạy
	if u.added.Load() && u.visible() && tuckNow(u.act.settings(), u.held || u.busy.Load() || u.act.settings().Held || u.act.beaming() != "", time.Since(u.touched)) {
		u.told = true // tự ẩn thì im, khỏi hiện bong bóng
		u.tuck()
	}
	if u.added.Load() {
		if !u.visible() {
			u.setPace(hideTick)
		}
		return
	}
	u.setPace(uiTick)
	if u.notify(nimAdd, nifMessage|nifIcon|nifTip, "") {
		u.added.Store(true)
		u.waited = 0
		return
	}
	if !u.visible() && !u.hidden || u.hidden && u.waited >= noIconMax {
		u.hidden = false
		pShowWindow.Call(u.wnd, swMinimize)
	}
	u.waited++
}

// setPace: đổi nhịp đồng hồ của cửa sổ.
func (u *ui) setPace(ms uintptr) {
	if u.pace != ms {
		u.pace = ms
		pSetTimer.Call(u.wnd, 1, ms, 0)
	}
}

func (u *ui) visible() bool { v, _, _ := pIsVisible.Call(u.wnd); return v != 0 }

// askPrinter: vài giây hỏi máy in 1 lần, ở luồng khác (máy in qua mạng có thể trả lời chậm).
func (u *ui) askPrinter() {
	every := askEvery
	if !u.visible() {
		every = askHidden
	}
	u.mu.Lock()
	due := time.Since(u.asked) >= every
	u.mu.Unlock()
	if !due || !u.asking.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer u.asking.Store(false)
		t := u.act.trouble()
		u.mu.Lock()
		u.trouble, u.asked = t, time.Now()
		u.mu.Unlock()
		pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
	}()
}

func (u *ui) show() {
	u.hidden, u.touched = false, time.Now()
	u.mu.Lock()
	u.asked = time.Time{} // lúc ẩn ít hỏi: mở ra thì hỏi lại máy in ngay
	u.mu.Unlock()
	u.setPace(uiTick)
	pShowWindow.Call(u.wnd, swShowQuiet)
	u.raise()
	u.giveSoon() // vừa bấm biểu tượng thì bàn phím đang ở thanh tác vụ
	u.refresh()
}

// tuck: ẩn xuống biểu tượng.
func (u *ui) tuck() {
	u.closePad()
	u.closeTune()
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
	u.refresh()
	go func() {
		defer func() {
			u.busy.Store(false)
			pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
		}()
		f()
	}()
}

// refresh: dựng lại hình, cập nhật chữ và tin báo ở biểu tượng.
func (u *ui) refresh() {
	v := u.view()
	u.scroll = v.clampScroll(u.scroll)
	v.Scroll = u.scroll
	if shapes := v.compose(); v.Busy != u.wasBusy || !slices.Equal(shapes, u.shapes) { // không đổi gì thì khỏi vẽ lại
		u.shapes, u.wasBusy = shapes, v.Busy
		u.redraw()
	}
	_, head, _ := v.headline()
	if tip := uiTitle + " · " + head; tip != u.tip {
		u.tip = tip
		if u.added.Load() {
			u.notify(nimModify, nifTip, "")
		}
	}
	u.mu.Lock()
	alert := u.alert
	u.alert = ""
	u.mu.Unlock()
	if alert != "" && u.added.Load() && !u.visible() { // cửa sổ đang mở thì đã thấy rồi
		u.notify(nimModify, nifInfo, alert)
	}
}

func (u *ui) redraw() { pInvalidate.Call(u.wnd, 0, 0) }

func (u *ui) draw() {
	var ps paintStruct
	dc, _, _ := pBeginPaint.Call(u.wnd, uintptr(unsafe.Pointer(&ps)))
	u.paint.frame(dc, u.shapes, look{u.hover, u.down, u.busy.Load()})
	pEndPaint.Call(u.wnd, uintptr(unsafe.Pointer(&ps)))
}

// at: nút ở toạ độ trong tin chuột.
func (u *ui) at(l uintptr) action { return u.shapeAt(l).Act }

func (u *ui) shapeAt(l uintptr) shape {
	x, y := int(int16(l)), int(int16(l>>16))
	return hitShape(u.shapes, int(float64(x)/u.paint.scale), int(float64(y)/u.paint.scale))
}

func (u *ui) mouseMove(l uintptr) {
	if l != u.mouse {
		u.mouse, u.touched = l, time.Now()
	}
	if a := u.at(l); a != u.hover {
		u.hover = a
		u.redraw()
	}
	t := trackMouse{Flags: tmeLeave, Wnd: u.wnd}
	t.Size = uint32(unsafe.Sizeof(t))
	pTrackMouse.Call(uintptr(unsafe.Pointer(&t)))
}

func (u *ui) mouseUp(l uintptr) {
	pReleaseCap.Call()
	a := u.down
	u.down = actNone
	u.redraw()
	if s := u.shapeAt(l); a != actNone && a == s.Act && s.Arg == u.downArg { // kéo ra ngoài rồi thả = thôi
		u.press(s)
	}
}

func (u *ui) wheel(w uintptr) {
	u.scroll -= int(int16(w>>16)) / wheelNotch
	u.refresh()
}

// copyText: chép vào bộ nhớ tạm.
func (u *ui) copyText(text string) bool {
	data := syscall.StringToUTF16(text)
	size := uintptr(len(data) * 2)
	if ok, _, _ := pOpenClip.Call(u.wnd); ok == 0 {
		return false
	}
	defer pCloseClip.Call()
	pEmptyClip.Call()
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return false
	}
	pMoveMemory.Call(p, uintptr(unsafe.Pointer(&data[0])), size)
	pGlobalUnlock.Call(h)
	if ok, _, _ := pSetClip.Call(cfUnicode, h); ok == 0 { // được nhận thì Windows giữ vùng nhớ
		pGlobalFree.Call(h)
		return false
	}
	return true
}

type menuItem struct {
	id    uintptr
	text  string // "" = vạch ngăn
	check bool
	off   bool // chỉ để đọc, không bấm được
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
		if it.off {
			flags |= mfGrayed
		}
		pAppendMenu.Call(m, flags, it.id, uintptr(unsafe.Pointer(wide(strings.ReplaceAll(it.text, "&", "&&")))))
	}
	var p point
	pCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	u.held = true
	pForeground.Call(u.wnd) // không có dòng này thì bấm ra ngoài menu không tự đóng; đóng rồi trả bàn phím ngay
	id, _, _ := pTrackMenu.Call(m, tpmFlags, uintptr(p.X), uintptr(p.Y), 0, u.wnd, 0)
	u.held, u.touched = false, time.Now()
	pPostMessage.Call(u.wnd, wmNull, 0, 0)
	u.giveSoon()
	return id
}

// rollItem: mục thay cuộn giấy, chỉ có khi chủ app đã khai cuộn mấy tem.
func (u *ui) rollItem() []menuItem {
	n := u.act.settings().Roll.Size
	if n <= 0 {
		return nil
	}
	return []menuItem{{id: menuRoll, text: "Đã thay cuộn giấy (" + strconv.Itoa(n) + " tem)"}}
}

func (u *ui) trayMenu() {
	items := append([]menuItem{{id: menuShow, text: "Mở cửa sổ"}, {id: menuTest, text: "In thử"}}, u.rollItem()...)
	switch u.popup(append(items, menuItem{}, menuItem{id: menuQuit, text: "Thoát"})) {
	case menuRoll:
		u.do(u.act.swapRoll)
	case menuShow:
		u.show()
	case menuTest:
		u.do(u.act.test)
	case menuQuit:
		u.guard("thoát trạm in", func() { u.tuck(); go u.act.quit() })
	}
}

func (u *ui) pickPrinter() {
	u.mu.Lock()
	names, cur := u.names, u.cur
	u.mu.Unlock()
	var items []menuItem
	for i, n := range names {
		items = append(items, menuItem{id: pickBase + uintptr(i), text: n, check: n == cur})
	}
	if id := int(u.popup(items)) - pickBase; id >= 0 && id < len(names) {
		u.do(func() { u.act.setPrinter(names[id]) })
	}
}

// press: bấm 1 nút trên cửa sổ.
func (u *ui) press(s shape) {
	if u.tuning && s.Act >= actTune {
		u.tuneKey(s.Act)
		return
	}
	switch a := s.Act; a {
	case actPause:
		u.order(inproto.DoPause, "")
	case actGo:
		u.order(inproto.DoResume, "")
	case actRollNew, actRollOld:
		u.do(func() { u.act.rollAnswer(a == actRollNew) })
	case actDrop:
		u.sure(s.Name, func() { u.order(inproto.DoDrop, s.Arg) })
	case actTest:
		u.do(u.act.test)
	case actOpen:
		u.do(u.act.open)
	case actPrinter:
		u.guard("đổi máy in", u.askPrinters)
	case actCopy:
		if u.copyText(pairText(u.act.settings().Code)) {
			u.mu.Lock()
			u.copied = time.Now()
			u.mu.Unlock()
			time.AfterFunc(copiedShow, func() { pPostMessage.Call(u.wnd, wmRefresh, 0, 0) })
			u.refresh()
		}
	case actMore:
		u.moreMenu()
	case actPhone:
		u.phoneMenu()
	default: // phím trên bảng PIN, nút ở từng dòng
		if a > actBack && a <= actBack+inproto.BackMax {
			if s.Arg != "" && !u.ask(s.Name) { // máy rảnh: xem lại các mã rồi mới in
				return
			}
			u.send(inproto.Cmd{Do: inproto.DoBack, N: int(a - actBack), ID: s.Arg}) // không hỏi PIN: người gỡ kẹt giấy phải tự làm được, nhiều nhất 5 tem
		} else if a >= actFirst {
			u.order(inproto.DoFirst, s.Arg)
		} else if a < actRow {
			u.padKey(a)
		} else if code, ok := strings.CutPrefix(s.Arg, againMark); ok {
			u.sure(s.Name, func() { u.order(inproto.DoAgain, code) })
		} else {
			u.sure(s.Name, func() { u.order(inproto.DoDrop, s.Arg) })
		}
	}
}

func (u *ui) order(do, id string) { u.send(inproto.Cmd{Do: do, ID: id}) }

func (u *ui) send(c inproto.Cmd) {
	u.act.order(c)
	u.refresh()
}

// sure: việc khó lấy lại thì phải nhập PIN; máy chưa đặt PIN thì hỏi Có / Không.
func (u *ui) sure(what string, f func()) {
	if u.act.settings().PIN == "" && !u.ask(upperFirst(what)+"?") {
		return
	}
	u.guard(what, f)
}

// guard: có đặt PIN thì hỏi trước, đúng mới làm f. Mỗi lần đúng chỉ mở cho 1 việc.
func (u *ui) guard(title string, f func()) {
	if u.act.settings().PIN == "" {
		f()
		return
	}
	u.pad, u.pending = &pinPad{Title: title}, f
	u.show()
}

// openTune: mở bảng chỉnh tem. Bot chưa nối vào lần nào thì chưa biết cài đặt đang lưu, chưa cho chỉnh.
func (u *ui) openTune() {
	t, known, _ := u.act.tune()
	if !known {
		return
	}
	u.tuning, u.tuneFrom = true, t
	u.refresh()
}

func (u *ui) closeTune() {
	if u.tuning {
		u.tuning = false
		u.act.tuneDone(u.tuneFrom)
		u.refresh()
	}
}

// tuneKey: 1 nút trên bảng chỉnh tem.
func (u *ui) tuneKey(a action) {
	switch a {
	case actTuneClose:
		u.closeTune()
	case actTuneTest:
		u.do(u.act.test)
	default:
		if act := tuneActOf(a); act != "" {
			u.act.tunePress(act)
			u.refresh()
		}
	}
}

func (u *ui) closePad() {
	if u.pad != nil {
		u.pad, u.pending = nil, nil
		u.refresh()
	}
}

func (u *ui) padKey(a action) {
	if u.pad == nil {
		return
	}
	submit, cancel := u.pad.feed(a)
	if cancel {
		u.closePad()
		return
	}
	if submit {
		ok, msg, alarm := u.gate.check(u.act.settings().PIN, u.pad.Entry, time.Now())
		if alarm {
			go u.act.pinAlarm()
		}
		if ok {
			f := u.pending
			u.closePad()
			f()
			return
		}
		u.pad.Entry, u.pad.Err = "", msg
	}
	u.refresh()
}

// askPrinters: hỏi danh sách máy in rồi bật menu chọn.
func (u *ui) askPrinters() {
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
}

// ask: hỏi Có / Không, chọn sẵn «Không».
func (u *ui) ask(text string) bool {
	u.held = true
	r := box(u.wnd, text, mbYesNo|mbQuestion|mbNo)
	u.held, u.touched = false, time.Now()
	u.giveSoon()
	return r == idYes
}

// phoneMenu: đang tắt thì bấm 1 phát là bật và phát luôn.
func (u *ui) phoneMenu() {
	if !u.act.settings().Phone {
		u.guard("bật nhận in từ điện thoại", func() {
			u.do(func() { u.act.phone(true); u.act.beam() })
		})
		return
	}
	switch u.popup([]menuItem{{id: menuBeam, text: "Phát Bluetooth để ghép thêm điện thoại"}, {}, {id: menuPhone, text: "Tắt nhận in từ điện thoại"}}) {
	case menuBeam:
		u.do(u.act.beam)
	case menuPhone:
		u.guard("tắt nhận in từ điện thoại", func() { u.do(func() { u.act.phone(false) }) })
	}
}

func (u *ui) moreMenu() {
	items := append(u.rollItem(), menuItem{id: menuCode, text: "Mã ghép nối mới…"}, menuItem{id: menuRemove, text: "Gỡ trạm in khỏi máy này…"})
	if !u.act.canReset() {
		items = append(u.rollItem(), menuItem{text: "Gỡ, đổi mã ghép nối: chủ app đặt PIN trước", off: true})
	}
	if _, known, _ := u.act.tune(); known {
		items = append([]menuItem{{id: menuTune, text: "Chỉnh tem…"}}, items...)
	} else {
		items = append([]menuItem{{text: "Chỉnh tem: đợi bot nối vào", off: true}}, items...)
	}
	// PIN đúng rồi mới hỏi lại cho chắc: người lạ không tới được câu hỏi
	switch u.popup(items) {
	case menuTune:
		u.openTune()
	case menuRoll:
		u.do(u.act.swapRoll)
	case menuCode:
		u.guard("tạo mã ghép nối mới", func() {
			if u.ask("Tạo mã ghép nối mới? Bot phải ghép nối lại mới in được. Chủ app sẽ nhận được thông báo.") {
				u.do(u.act.code)
			}
		})
	case menuRemove:
		u.guard("gỡ trạm in", func() {
			if u.ask("Gỡ trạm in khỏi máy này? Bot sẽ không in được nữa. Chủ app sẽ nhận được thông báo.") {
				u.do(u.act.remove)
			}
		})
	}
}

func (u *ui) proc(wnd, msg, w, l uintptr) uintptr {
	m := uint32(msg)
	if m == wmMove || m == wmLButtonDown || m == wmMouseWheel {
		u.touched = time.Now()
	}
	switch {
	case m == wmPaint:
		u.draw()
		return 0
	case m == wmErase:
		return 1 // tự vẽ kín cửa sổ, khỏi nháy
	case m == wmTimer && w == giveTimer, m == wmGiveBack:
		u.giveBack()
		return 0
	case m == wmActivate && w&0xffff != 0: // bị chọn vì bất cứ lý do gì (thanh tác vụ, kéo cửa sổ, đóng hộp hỏi): trả lại
		pPostMessage.Call(wnd, wmGiveBack, 0, 0)
		u.giveSoon()
		return 0
	case m == wmTimer:
		u.tick()
		return 0
	case m == wmMouseActivate: // bấm nút vẫn được, nhưng bàn phím ở lại phần mềm đang dùng
		return mouseNoActivate
	case m == wmMouseMove:
		u.mouseMove(l)
		return 0
	case m == wmMouseLeave:
		u.hover = actNone
		u.redraw()
		return 0
	case m == wmLButtonDown:
		hold := u.shapeAt(l)
		u.down, u.downArg = hold.Act, hold.Arg
		pSetCapture.Call(wnd)
		u.redraw()
		return 0
	case m == wmLButtonUp:
		u.mouseUp(l)
		return 0
	case m == wmMouseWheel:
		u.wheel(w)
		return 0
	case m == wmSetCursor && l&0xffff == htClient:
		c := u.arrow
		if u.hover != actNone {
			c = u.hand
		}
		pSetCursor.Call(c)
		return 1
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
	case m == u.created && m != 0: // Explorer khởi động lại → biểu tượng mất, gắn lại
		u.added.Store(false)
		u.tick()
		return 0
	}
	r, _, _ := pDefWindowProc.Call(wnd, msg, w, l)
	return r
}
