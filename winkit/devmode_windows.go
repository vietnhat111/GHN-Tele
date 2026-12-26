package winkit

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	winspool    = syscall.NewLazyDLL("winspool.drv")
	gdi32       = syscall.NewLazyDLL("gdi32.dll")
	pOpenPrn    = winspool.NewProc("OpenPrinterW")
	pClosePrn   = winspool.NewProc("ClosePrinter")
	pDocProps   = winspool.NewProc("DocumentPropertiesW")
	pSetPrinter = winspool.NewProc("SetPrinterW")
	pCreateDC   = gdi32.NewProc("CreateDCW")
	pDeleteDC   = gdi32.NewProc("DeleteDC")
	pDevCaps    = gdi32.NewProc("GetDeviceCaps")
)

const (
	dmOut, dmIn  = 2, 8
	dmOK         = 1
	levelUserDM  = 9 // PRINTER_INFO_9: cài đặt mặc định của riêng người đang dùng
	capW, capH   = 8, 10
	capDX, capDY = 88, 90
	tenthInch    = 254
)

func withPrinter(name string, f func(h uintptr, n *uint16) error) error {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var h uintptr
	if ok, _, e := pOpenPrn.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&h)), 0); ok == 0 {
		return fmt.Errorf("không mở được máy in «%s» (%v)", name, e)
	}
	defer pClosePrn.Call(h)
	return f(h, n)
}

func modeOf(h uintptr, n *uint16) ([]byte, error) {
	size, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(n)), 0, 0, 0)
	if int32(size) < modeMin || int32(size) > modeMax {
		return nil, errors.New("driver không cho đọc cài đặt in")
	}
	buf := make([]uint64, int32(size)/8+1)
	if r, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&buf[0])), 0, dmOut); int32(r) != dmOK {
		return nil, errors.New("driver không cho đọc cài đặt in")
	}
	b := TrimMode(unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8))
	if b == nil {
		return nil, errors.New("cài đặt in của driver có dạng lạ")
	}
	return append([]byte(nil), b...), nil
}

// ReadMode: cài đặt in đang dùng của máy in.
func ReadMode(name string) (b []byte, err error) {
	err = withPrinter(name, func(h uintptr, n *uint16) error { b, err = modeOf(h, n); return err })
	return b, err
}

// UseMode: đặt cài đặt lấy từ máy khác làm mặc định cho người đang dùng máy này.
func UseMode(name string, from []byte) error {
	return withPrinter(name, func(h uintptr, n *uint16) error {
		mine, err := modeOf(h, n)
		if err != nil {
			return err
		}
		b, err := MoveMode(from, mine, name)
		if err != nil {
			return err
		}
		in, out := make([]uint64, len(b)/8+1), make([]uint64, len(b)/8+1)
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&in[0])), len(b)), b)
		// cho driver tự soát lại trước khi lưu
		if r, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&in[0])), dmIn|dmOut); int32(r) != dmOK {
			return errors.New("driver không nhận cài đặt")
		}
		info := struct{ mode unsafe.Pointer }{unsafe.Pointer(&out[0])}
		ok, _, e := pSetPrinter.Call(h, levelUserDM, uintptr(unsafe.Pointer(&info)), 0)
		runtime.KeepAlive(out)
		if ok == 0 {
			return fmt.Errorf("Windows không lưu được cài đặt (%v)", e)
		}
		return nil
	})
}

// PageSize: vùng in được theo cài đặt mặc định, đơn vị 0,1 mm. 0 = không hỏi được.
func PageSize(name string) (w, h int) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_ = withPrinter(name, func(p uintptr, n *uint16) error {
		var mode uintptr
		b, err := modeOf(p, n)
		if err != nil {
			return err
		}
		buf := make([]uint64, len(b)/8+1)
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(b)), b)
		mode = uintptr(unsafe.Pointer(&buf[0]))
		dc, _, _ := pCreateDC.Call(0, uintptr(unsafe.Pointer(n)), 0, mode)
		runtime.KeepAlive(buf)
		if dc == 0 {
			return nil
		}
		defer pDeleteDC.Call(dc)
		caps := func(i uintptr) int { r, _, _ := pDevCaps.Call(dc, i); return int(int32(r)) }
		if x, y := caps(capDX), caps(capDY); x > 0 && y > 0 {
			w, h = caps(capW)*tenthInch/x, caps(capH)*tenthInch/y
		}
		return nil
	})
	return w, h
}
