package winkit

import (
	"syscall"
	"unsafe"
)

var pMessageBox = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

// Kiểu hộp thoại.
const (
	BoxInfo  = 0x40
	BoxWarn  = 0x30
	BoxAsk   = 0x4 | 0x20 // Yes / No
	boxTop   = 0x40000
	boxIDYes = 6
	boxIDNo  = 7
	boxPick  = 0x3 | 0x20 // Yes / No / Cancel
)

// Box: hộp thoại Windows. Trả true khi bấm Yes.
func Box(title, text string, kind uintptr) bool {
	t, err1 := syscall.UTF16PtrFromString(title)
	b, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return false
	}
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), kind|boxTop)
	return r == boxIDYes
}

// Pick: hộp thoại 3 nút Yes / No / Cancel → 1 / 2 / 0.
func Pick(title, text string) int {
	t, err1 := syscall.UTF16PtrFromString(title)
	b, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return 0
	}
	switch r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), boxPick|boxTop); r {
	case boxIDYes:
		return 1
	case boxIDNo:
		return 2
	}
	return 0
}
