package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

var (
	gdi32          = syscall.NewLazyDLL("gdi32.dll")
	winspool       = syscall.NewLazyDLL("winspool.drv")
	pCreateDC      = gdi32.NewProc("CreateDCW")
	pDeleteDC      = gdi32.NewProc("DeleteDC")
	pGetDeviceCaps = gdi32.NewProc("GetDeviceCaps")
	pStartDoc      = gdi32.NewProc("StartDocW")
	pEndDoc        = gdi32.NewProc("EndDoc")
	pAbortDoc      = gdi32.NewProc("AbortDoc")
	pStartPage     = gdi32.NewProc("StartPage")
	pEndPage       = gdi32.NewProc("EndPage")
	pStretchDIBits = gdi32.NewProc("StretchDIBits")
	pOpenPrinter   = winspool.NewProc("OpenPrinterW")
	pClosePrinter  = winspool.NewProc("ClosePrinter")
	pDocProps      = winspool.NewProc("DocumentPropertiesW")
	pGetPrinter    = winspool.NewProc("GetPrinterW")
	pGetJob        = winspool.NewProc("GetJobW")
	pSetJob        = winspool.NewProc("SetJobW")
)

const (
	capHorzRes, capVertRes, capDpiX, capDpiY = 8, 10, 88, 90

	dmOut, dmIn = 2, 8
	idOK        = 1
	// vị trí các ô trong DEVMODEW
	offFields, offOrient, offPaper, offLength, offWidth, offCopies = 72, 76, 78, 80, 82, 86
	fldOrient, fldPaper, fldLength, fldWidth, fldCopies            = 0x1, 0x2, 0x4, 0x8, 0x100
	paperUser                                                      = 256
	portrait                                                       = 1
	paperTenthMM                                                   = paperMM * 10

	srcCopy           = 0x00CC0020
	jobDelete         = 5
	errInvalidParam   = 87
	jobWait, jobEvery = 15 * time.Second, 400 * time.Millisecond
)

type win struct{}

func (win) PC() string                          { h, _ := os.Hostname(); return h }
func (win) Printers() ([]winkit.Printer, error) { return winkit.Printers() }

func openPrinter(name string) (uintptr, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var h uintptr
	if ok, _, e := pOpenPrinter.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&h)), 0); ok == 0 {
		return 0, fmt.Errorf("không thấy máy in «%s» trong Windows (%v)", name, e)
	}
	return h, nil
}

// query: gọi kiểu «hỏi cỡ rồi lấy» của winspool. []uint64 để con trỏ bên trong thẳng hàng.
func query(call func(buf unsafe.Pointer, size uint32, need *uint32) (bool, error)) ([]uint64, error) {
	var need uint32
	if ok, err := call(nil, 0, &need); !ok && need == 0 {
		return nil, err
	}
	buf := make([]uint64, need/8+1)
	if ok, err := call(unsafe.Pointer(&buf[0]), uint32(len(buf)*8), &need); !ok {
		return nil, err
	}
	return buf, nil
}

type printerInfo2 struct {
	ptrs                                                          [13]uintptr
	Attributes, Priority, DefPriority, Start, Until, Status, Jobs uint32
	PPM                                                           uint32
}

func (win) Trouble(name string) string {
	h, err := openPrinter(name)
	if err != nil {
		return err.Error()
	}
	defer pClosePrinter.Call(h)
	buf, err := query(func(b unsafe.Pointer, n uint32, need *uint32) (bool, error) {
		ok, _, e := pGetPrinter.Call(h, 2, uintptr(b), uintptr(n), uintptr(unsafe.Pointer(need)))
		return ok != 0, e
	})
	if err != nil {
		return "" // không hỏi được tình trạng thì cứ thử in
	}
	i := (*printerInfo2)(unsafe.Pointer(&buf[0]))
	return printerTrouble(i.Status, i.Attributes)
}

// paper80: cài đặt của máy in, đổi khổ giấy thành 80×80 mm cho riêng lệnh in này. nil = dùng cài đặt sẵn.
func paper80(h uintptr, name *uint16) []uint64 {
	n, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(name)), 0, 0, 0)
	if int32(n) <= offCopies {
		return nil
	}
	buf := make([]uint64, int32(n)/8+1)
	p := unsafe.Pointer(&buf[0])
	if r, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(name)), uintptr(p), 0, dmOut); int32(r) != idOK {
		return nil
	}
	set := func(off uintptr, v int16) { *(*int16)(unsafe.Add(p, off)) = v }
	set(offOrient, portrait)
	set(offPaper, paperUser)
	set(offLength, paperTenthMM)
	set(offWidth, paperTenthMM)
	set(offCopies, 1)
	*(*uint32)(unsafe.Add(p, offFields)) |= fldOrient | fldPaper | fldLength | fldWidth | fldCopies
	if r, _, _ := pDocProps.Call(0, h, uintptr(unsafe.Pointer(name)), uintptr(p), uintptr(p), dmIn|dmOut); int32(r) != idOK {
		return nil
	}
	return buf
}

type docInfo struct {
	Size                   int32
	Name, Output, Datatype *uint16
	Type                   uint32
}

type bmpHeader struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Rest          [6]uint32
}

func (win) Print(printer, title string, img image.Image, t inproto.Tune) error {
	runtime.LockOSThread() // GDI gắn với luồng
	defer runtime.UnlockOSThread()
	h, err := openPrinter(printer)
	if err != nil {
		return err
	}
	defer pClosePrinter.Call(h)
	job, err := draw(h, printer, title, img, t)
	if err != nil {
		return err
	}
	return watchJob(h, job)
}

func draw(h uintptr, printer, title string, img image.Image, t inproto.Tune) (uint32, error) {
	name, err := syscall.UTF16PtrFromString(printer)
	if err != nil {
		return 0, err
	}
	doc, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0, err
	}
	var mode unsafe.Pointer
	dm := paper80(h, name)
	if dm != nil {
		mode = unsafe.Pointer(&dm[0])
	}
	dc, _, e := pCreateDC.Call(0, uintptr(unsafe.Pointer(name)), 0, uintptr(mode))
	runtime.KeepAlive(dm)
	if dc == 0 {
		return 0, fmt.Errorf("không mở được máy in (%v)", e)
	}
	defer pDeleteDC.Call(dc)
	caps := func(i uintptr) int { r, _, _ := pGetDeviceCaps.Call(dc, i); return int(int32(r)) }
	pg := page{caps(capHorzRes), caps(capVertRes), caps(capDpiX), caps(capDpiY)}
	ink, w, ht := render(img, pg, t)
	if w < 1 || ht < 1 {
		return 0, errors.New("máy in báo khổ giấy sai")
	}
	bits := dib24(ink, w, ht)
	hdr := bmpHeader{Size: 40, Width: int32(w), Height: int32(ht), Planes: 1, Bits: 24}

	di := docInfo{Name: doc}
	di.Size = int32(unsafe.Sizeof(di))
	r, _, e := pStartDoc.Call(dc, uintptr(unsafe.Pointer(&di)))
	if int32(r) <= 0 {
		return 0, fmt.Errorf("Windows không nhận lệnh in (%v)", e)
	}
	job := uint32(r)
	stop := func(what string, e error) (uint32, error) {
		pAbortDoc.Call(dc)
		return 0, fmt.Errorf("%s (%v)", what, e)
	}
	if r, _, e := pStartPage.Call(dc); int32(r) <= 0 {
		return stop("không mở được trang in", e)
	}
	r, _, e = pStretchDIBits.Call(dc, 0, 0, uintptr(w), uintptr(ht), 0, 0, uintptr(w), uintptr(ht),
		uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&hdr)), 0, srcCopy)
	if int32(r) <= 0 {
		return stop("driver không vẽ được tem", e)
	}
	if r, _, e := pEndPage.Call(dc); int32(r) <= 0 {
		return stop("không kết thúc được trang in", e)
	}
	if r, _, e := pEndDoc.Call(dc); int32(r) <= 0 {
		return 0, fmt.Errorf("không gửi được lệnh in (%v)", e)
	}
	return job, nil
}

type jobInfo1 struct {
	ID     uint32
	ptrs   [6]uintptr
	Status uint32
	Rest   [8]uint32 // gồm SYSTEMTIME
}

// watchJob: đợi lệnh in xong. Máy in báo lỗi → xoá lệnh khỏi hàng đợi để không tự in lại lúc sửa xong.
func watchJob(h uintptr, job uint32) error {
	trouble := ""
	for end := time.Now().Add(jobWait); time.Now().Before(end); time.Sleep(jobEvery) {
		buf, err := query(func(b unsafe.Pointer, n uint32, need *uint32) (bool, error) {
			ok, _, e := pGetJob.Call(h, uintptr(job), 1, uintptr(b), uintptr(n), uintptr(unsafe.Pointer(need)))
			return ok != 0, e
		})
		if err != nil {
			var no syscall.Errno
			if errors.As(err, &no) && no == errInvalidParam { // lệnh đã rời hàng đợi = in xong
				return nil
			}
			return errQueued
		}
		var done bool
		if done, trouble = jobState((*jobInfo1)(unsafe.Pointer(&buf[0])).Status); done {
			return nil
		}
	}
	if trouble == "" {
		return errQueued
	}
	if ok, _, _ := pSetJob.Call(h, uintptr(job), 0, 0, jobDelete); ok == 0 {
		return fmt.Errorf("%s; lệnh in còn trong hàng đợi, sửa xong máy in có thể tự in", trouble)
	}
	return errors.New(trouble)
}
