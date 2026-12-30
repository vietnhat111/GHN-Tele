package main

import (
	"syscall"
	"unsafe"
)

const (
	wmActivate, wmGiveBack     = 0x6, 0x8005
	giveTimer, giveEvery       = 2, 80 // ms
	giveTries                  = 4     // cửa sổ kia lên trước hơi trễ: đặt lại trạm in lên trên vài lần
	swShowQuiet                = 4     // SW_SHOWNOACTIVATE
	gwNext                     = 2
	gwlExStyle                 = ^uintptr(19) // -20
	vkLButton                  = 0x1
	swpQuiet                   = 0x1 | 0x2 | 0x10 // giữ cỡ, giữ chỗ, không chọn
	hwndTopmost, hwndNoTopmost = ^uintptr(0), ^uintptr(1)
	dwmCloaked                 = 14
	maxWindows                 = 2000
)

var (
	pGetForeground = user32.NewProc("GetForegroundWindow")
	pTopWindow     = user32.NewProc("GetTopWindow")
	pGetWindow     = user32.NewProc("GetWindow")
	pIsEnabled     = user32.NewProc("IsWindowEnabled")
	pIsIconic      = user32.NewProc("IsIconic")
	pWindowLong    = user32.NewProc("GetWindowLongW")
	pClassName     = user32.NewProc("GetClassNameW")
	pWindowProcess = user32.NewProc("GetWindowThreadProcessId")
	pSetWindowPos  = user32.NewProc("SetWindowPos")
	pKillTimer     = user32.NewProc("KillTimer")
	pDwmAttr       = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

func topWindows() (l []topWin) {
	me := uint32(syscall.Getpid())
	h, _, _ := pTopWindow.Call(0)
	for ; h != 0 && len(l) < maxWindows; h, _, _ = pGetWindow.Call(h, gwNext) {
		if v, _, _ := pIsVisible.Call(h); v == 0 {
			continue
		}
		enabled, _, _ := pIsEnabled.Call(h)
		small, _, _ := pIsIconic.Call(h)
		ex, _, _ := pWindowLong.Call(h, gwlExStyle)
		var pid, cloaked uint32
		pWindowProcess.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pDwmAttr.Find() == nil {
			pDwmAttr.Call(h, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
		}
		l = append(l, topWin{Wnd: h, Visible: true, Enabled: enabled != 0, Small: small != 0, Offstage: cloaked != 0, Mine: pid == me, Ex: uint32(ex)})
	}
	return l
}

func classOf(h uintptr) string {
	var b [64]uint16
	n, _, _ := pClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:min(int(n), len(b))])
}

// raise: đưa cửa sổ lên trên các cửa sổ khác mà không chọn nó.
func (u *ui) raise() {
	pSetWindowPos.Call(u.wnd, hwndTopmost, 0, 0, 0, 0, swpQuiet)
	pSetWindowPos.Call(u.wnd, hwndNoTopmost, 0, 0, 0, 0, swpQuiet)
}

// giveSoon: trả bàn phím ở nhịp kế, và giữ cửa sổ nằm trên nếu đang mở.
func (u *ui) giveSoon() {
	u.giving = giveTries
	pSetTimer.Call(u.wnd, giveTimer, giveEvery, 0)
}

// giveBack: bàn phím đang ở trạm in hoặc thanh tác vụ → trả cho phần mềm vừa dùng.
func (u *ui) giveBack() {
	if u.held { // đang mở menu hay hộp hỏi: xong sẽ trả
		return
	}
	if k, _, _ := pKeyState.Call(vkLButton); int16(k) < 0 { // đang giữ chuột kéo cửa sổ: thả ra rồi trả
		return
	}
	fg, _, _ := pGetForeground.Call()
	if fg == 0 || fg == u.wnd || shellBar(classOf(fg)) {
		if app := nextApp(topWindows()); app != 0 {
			pForeground.Call(app)
		}
	}
	if u.visible() {
		u.raise()
	}
	if u.giving--; u.giving <= 0 {
		pKillTimer.Call(u.wnd, giveTimer)
	}
}
