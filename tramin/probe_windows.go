package main

// Hỏi driver qua Windows và hỏi thẳng máy in qua cáp USB. Cổng USB chỉ mở vài giây lúc hàng đợi trống, không giữ
// thường trực để khỏi vướng việc in.

import (
	"errors"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

var (
	pCreateEvent = kernel32.NewProc("CreateEventW")
	pResetEvent  = kernel32.NewProc("ResetEvent")
	pCancelIoEx  = kernel32.NewProc("CancelIoEx")
	pOverResult  = kernel32.NewProc("GetOverlappedResult")
	pReadFile    = kernel32.NewProc("ReadFile")
	pWriteFile   = kernel32.NewProc("WriteFile")
	pDevIoctl    = kernel32.NewProc("DeviceIoControl")
)

const (
	usbClasses  = `SYSTEM\CurrentControlSet\Control\DeviceClasses\{28d78fad-5a12-11d1-ae5b-0000f803a8c2}`
	usbStatus   = 0x220030 // IOCTL_USBPRINT_GET_LPT_STATUS
	overlapped  = 0x40000000
	usbAskWait  = 1500 * time.Millisecond
	usbSendWait = 2 * time.Second

	offForm, formLen             = 102, 32 // dmFormName
	capPhysW, capPhysH           = 110, 111
	tenthPerInch                 = 254
	askStatus, askMiles, askName = "\x1b!?", "~!@", "~!T" // TSPL: tình trạng 1 byte; quãng giấy đã chạy; tên máy
)

func probe(name string) *inproto.DriverInfo {
	d := &inproto.DriverInfo{Name: win{}.Driver(name)}
	if buf, err := printerInfo(name); err == nil && buf != nil {
		d.Status = (*printerInfo2)(unsafe.Pointer(&buf[0])).Status
	}
	h, err := openPrinter(name)
	if err != nil {
		d.USBErr = err.Error()
		return d
	}
	defer pClosePrinter.Call(h)
	if n, err := syscall.UTF16PtrFromString(name); err == nil {
		readPaper(h, n, d)
	}
	if out, err := winkit.RunPS(psProbe(name)); err == nil {
		parseProbe(out, d)
	}
	if jobs, ok := listJobs(h); !ok {
		d.Blind = true
	} else if d.Waiting = len(jobs); d.Waiting > 0 { // đang in: chen lệnh hỏi vào có thể làm hỏng tem
		d.USBErr = "đang có lệnh in trong hàng đợi, lúc rảnh thử lại"
		return d
	}
	askUSB(d)
	return d
}

// readPaper: khổ giấy đang đặt trong driver, và khổ driver nhận khi trạm in xin 80 × 80.
func readPaper(h uintptr, name *uint16, d *inproto.DriverInfo) {
	runtime.LockOSThread() // GDI gắn với luồng
	defer runtime.UnlockOSThread()
	n, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(name)), 0, 0, 0)
	if int32(n) >= offForm+formLen*2 {
		buf := make([]uint64, int32(n)/8+1)
		p := unsafe.Pointer(&buf[0])
		if r, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(name)), uintptr(p), 0, dmOut); int32(r) == idOK {
			d.Form = syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Add(p, offForm)), formLen))
			d.Set = measure(name, buf)
		}
	}
	d.Got = measure(name, paper80(h, name))
}

func measure(name *uint16, dm []uint64) (a inproto.Area) {
	var mode uintptr
	if dm != nil {
		mode = uintptr(unsafe.Pointer(&dm[0]))
	}
	dc, _, _ := pCreateDC.Call(0, uintptr(unsafe.Pointer(name)), 0, mode)
	if dc == 0 {
		return a
	}
	defer pDeleteDC.Call(dc)
	caps := func(i uintptr) int { r, _, _ := pGetDeviceCaps.Call(dc, i); return int(int32(r)) }
	x, y := caps(capDpiX), caps(capDpiY)
	if x <= 0 || y <= 0 {
		return a
	}
	return inproto.Area{DPI: x, W: caps(capPhysW) * tenthPerInch / x, H: caps(capPhysH) * tenthPerInch / y,
		InW: caps(capHorzRes) * tenthPerInch / x, InH: caps(capVertRes) * tenthPerInch / y}
}

// ---- hỏi thẳng máy in

func askUSB(d *inproto.DriverInfo) {
	port := usbName(d.Port)
	if port == 0 {
		d.USBErr = "máy in không nằm ở cổng USB trực tiếp"
		return
	}
	path := usbDevice(uint32(port))
	if path == "" {
		d.USBErr = "không tìm thấy thiết bị ở cổng " + d.Port
		return
	}
	u, err := openUSB(path)
	if err != nil {
		d.USBErr = "không mở được cổng USB (" + err.Error() + ")"
		return
	}
	defer u.close()
	if b, ok := u.lptStatus(); ok {
		d.LPT, d.HasLPT = int(b), true
	}
	r, err := u.ask(askStatus)
	if err != nil || len(r) == 0 {
		return // không trả lời: đừng gửi tiếp, máy ở chế độ khác có thể in chữ ra giấy
	}
	d.TSPL, d.HasTSPL = int(r[0]), true
	if escStatus(r[0]) {
		return // máy trả lời kiểu ESC/POS: lệnh hỏi kiểu TSPL có thể đọng lại hoặc in thành chữ
	}
	if r, err := u.ask(askMiles); err == nil {
		d.Miles = cleanReply(r)
	}
	if r, err := u.ask(askName); err == nil {
		d.Model = cleanReply(r)
	}
}

// usbDevice: tìm trong registry thiết bị in đang giữ số cổng này. Máy cắm qua nhiều lỗ thì có nhiều mục cũ → thử mở.
func usbDevice(port uint32) string {
	if port == 0 {
		return ""
	}
	var root syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, wide(usbClasses), 0, syscall.KEY_READ, &root) != nil {
		return ""
	}
	defer syscall.RegCloseKey(root)
	for i := uint32(0); ; i++ {
		var name [512]uint16
		n := uint32(len(name))
		if syscall.RegEnumKeyEx(root, i, &name[0], &n, nil, nil, nil, nil) != nil {
			return ""
		}
		key := syscall.UTF16ToString(name[:n])
		path, ok := usbPath(key)
		if !ok || regNumber(root, key+`\#\Device Parameters`, "Port Number") != port {
			continue
		}
		if u, err := openUSB(path); err == nil {
			u.close()
			return path
		}
	}
}

func regNumber(root syscall.Handle, sub, value string) uint32 {
	var k syscall.Handle
	if syscall.RegOpenKeyEx(root, wide(sub), 0, syscall.KEY_READ, &k) != nil {
		return 0
	}
	defer syscall.RegCloseKey(k)
	var v, kind uint32
	size := uint32(4)
	if syscall.RegQueryValueEx(k, wide(value), nil, &kind, (*byte)(unsafe.Pointer(&v)), &size) != nil || kind != syscall.REG_DWORD {
		return 0
	}
	return v
}

type usbPrinter struct {
	h  syscall.Handle
	ev uintptr
}

func openUSB(path string) (*usbPrinter, error) {
	h, err := syscall.CreateFile(wide(path), syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, overlapped, 0)
	if err != nil {
		return nil, err
	}
	ev, _, e := pCreateEvent.Call(0, 1, 0, 0)
	if ev == 0 {
		syscall.CloseHandle(h)
		return nil, e
	}
	return &usbPrinter{h, ev}, nil
}

func (u *usbPrinter) close() {
	syscall.CloseHandle(syscall.Handle(u.ev))
	syscall.CloseHandle(u.h)
}

// io: chạy 1 việc có hạn giờ; quá hạn thì huỷ và đợi Windows nhả vùng nhớ.
func (u *usbPrinter) io(limit time.Duration, start func(ov *syscall.Overlapped) (ok bool, e error)) (int, error) {
	ov := &syscall.Overlapped{HEvent: syscall.Handle(u.ev)}
	pResetEvent.Call(u.ev)
	if ok, e := start(ov); !ok && !errors.Is(e, syscall.ERROR_IO_PENDING) {
		return 0, e
	}
	late := false
	if r, _, _ := pWaitSingle.Call(u.ev, uintptr(limit.Milliseconds())); r != 0 {
		late = true
		pCancelIoEx.Call(uintptr(u.h), uintptr(unsafe.Pointer(ov)))
	}
	var n uint32
	ok, _, e := pOverResult.Call(uintptr(u.h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 1)
	if ok == 0 {
		if late {
			return 0, errors.New("máy in không trả lời")
		}
		return 0, e
	}
	return int(n), nil
}

// lptStatus: byte tình trạng chuẩn của máy in USB.
func (u *usbPrinter) lptStatus() (byte, bool) {
	var b [4]byte
	n, err := u.io(usbAskWait, func(ov *syscall.Overlapped) (bool, error) {
		ok, _, e := pDevIoctl.Call(uintptr(u.h), usbStatus, 0, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, uintptr(unsafe.Pointer(ov)))
		return ok != 0, e
	})
	return b[0], err == nil && n > 0
}

func (u *usbPrinter) ask(q string) ([]byte, error) {
	out := []byte(q)
	if _, err := u.io(usbSendWait, func(ov *syscall.Overlapped) (bool, error) {
		ok, _, e := pWriteFile.Call(uintptr(u.h), uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0, uintptr(unsafe.Pointer(ov)))
		return ok != 0, e
	}); err != nil {
		return nil, err
	}
	in := make([]byte, 512)
	for end := time.Now().Add(usbAskWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		n, err := u.io(usbAskWait, func(ov *syscall.Overlapped) (bool, error) {
			ok, _, e := pReadFile.Call(uintptr(u.h), uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)), 0, uintptr(unsafe.Pointer(ov)))
			return ok != 0, e
		})
		if err != nil {
			return nil, err
		}
		if n > 0 {
			return in[:n], nil
		}
	}
	return nil, errors.New("máy in không trả lời")
}

func (win) Probe(name string) *inproto.DriverInfo { return probe(name) }

// ---- cờ hết giấy chuẩn USB. Chỉ hỏi qua kênh điều khiển, không gửi gì vào luồng in nên không chen vào tem được.

const (
	paperEvery = 5 * time.Second
	paperScan  = time.Minute // tìm lại thiết bị sau khi rút dây
	lptNoPaper = 0x20
)

var usbSense struct { // chỉ luồng theo dõi hàng đợi dùng
	name, path string
	at, scan   time.Time
	out        bool
}

func usbNoPaper(name string) bool {
	u, now := &usbSense, time.Now()
	if name != u.name {
		*u = struct {
			name, path string
			at, scan   time.Time
			out        bool
		}{name: name}
	}
	if now.Sub(u.at) < paperEvery {
		return u.out
	}
	u.at = now
	if u.path == "" {
		if now.Sub(u.scan) < paperScan {
			return u.out
		}
		u.scan = now
		if u.path = usbDevice(uint32(usbName(portOf(name)))); u.path == "" {
			return u.out
		}
	}
	d, err := openUSB(u.path)
	if err != nil { // máy in tắt hoặc đang bận: giữ kết quả cũ
		u.path = ""
		return u.out
	}
	defer d.close()
	if b, ok := d.lptStatus(); ok {
		u.out = b&lptNoPaper != 0
	}
	return u.out
}
