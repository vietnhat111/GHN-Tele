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
	pStartDocP     = winspool.NewProc("StartDocPrinterW")
	pEndDocP       = winspool.NewProc("EndDocPrinter")
	pStartPageP    = winspool.NewProc("StartPagePrinter")
	pEndPageP      = winspool.NewProc("EndPagePrinter")
	pAbortP        = winspool.NewProc("AbortPrinter")
	pWriteP        = winspool.NewProc("WritePrinter")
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
	roundSlack                                                     = 3 // chấm in đổi ra mm bị làm tròn

	srcCopy           = 0x00CC0020
	errInvalidParam   = 87
	jobWait, jobEvery = 15 * time.Second, 50 * time.Millisecond // hỏi dày: tem sau được gửi ngay khi tem trước xong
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

// infoDriver: vị trí con trỏ tên driver trong PRINTER_INFO_2.
const infoDriver = 4

func printerInfo(name string) (buf []uint64, err error) {
	h, err := openPrinter(name)
	if err != nil {
		return nil, err
	}
	defer pClosePrinter.Call(h)
	buf, _ = query(func(b unsafe.Pointer, n uint32, need *uint32) (bool, error) {
		ok, _, e := pGetPrinter.Call(h, 2, uintptr(b), uintptr(n), uintptr(unsafe.Pointer(need)))
		return ok != 0, e
	})
	return buf, nil // buf rỗng: có máy in nhưng không hỏi được
}

func (win) Trouble(name string) string {
	buf, err := printerInfo(name)
	if err != nil {
		return err.Error()
	}
	if buf == nil {
		return "" // không hỏi được tình trạng thì cứ thử in
	}
	i := (*printerInfo2)(unsafe.Pointer(&buf[0]))
	return printerTrouble(i.Status, i.Attributes)
}

func (win) Driver(name string) string { return infoText(name, infoDriver) }

// infoText: 1 mục chữ trong PRINTER_INFO_2.
func infoText(name string, at int) string {
	buf, err := printerInfo(name)
	if err != nil || buf == nil {
		return ""
	}
	base := uintptr(unsafe.Pointer(&buf[0]))
	off := (*printerInfo2)(unsafe.Pointer(&buf[0])).ptrs[at] - base
	size := uintptr(len(buf) * 8)
	if off >= size { // con trỏ phải nằm trong chính vùng nhớ này
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(&buf[0]), off)), (size-off)/2))
}

const rawPiece = 256 << 10 // ghi từng khúc vào hàng đợi của Windows

type docInfo1 struct{ Name, Output, Datatype *uint16 }

// Raw: đẩy nguyên dữ liệu vào máy in, không qua driver.
func (win) Raw(printer, title string, data []byte) error {
	h, err := openPrinter(printer)
	if err != nil {
		return err
	}
	defer pClosePrinter.Call(h)
	doc, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return err
	}
	raw, _ := syscall.UTF16PtrFromString("RAW")
	di := docInfo1{Name: doc, Datatype: raw}
	job, _, e := pStartDocP.Call(h, 1, uintptr(unsafe.Pointer(&di)))
	if job == 0 {
		return fmt.Errorf("Windows không nhận lệnh in (%v)", e)
	}
	markOwn(uint32(job))
	if ok, _, e := pStartPageP.Call(h); ok == 0 {
		pAbortP.Call(h)
		return fmt.Errorf("không mở được trang in (%v)", e)
	}
	for left := data; len(left) > 0; {
		var n uint32
		ok, _, e := pWriteP.Call(h, uintptr(unsafe.Pointer(&left[0])), uintptr(min(len(left), rawPiece)), uintptr(unsafe.Pointer(&n)))
		if ok == 0 || n == 0 {
			pAbortP.Call(h)
			return fmt.Errorf("%w (%v)", errPartial, e)
		}
		left = left[n:]
	}
	pEndPageP.Call(h)
	if ok, _, e := pEndDocP.Call(h); ok == 0 {
		return fmt.Errorf("%w (%v)", errPartial, e)
	}
	return waitJob(h, uint32(job))
}

// labelMode: cài đặt giấy cho tem của bot. Khổ có sẵn trong driver in đủ 80×80 thì giữ (khổ đó đã tính khe giữa hai tem),
// không thì xin khổ 80×80 riêng. nil = để driver tự lo.
func labelMode(h uintptr, name *uint16) []uint64 {
	stock := editMode(h, name, false)
	if stock == nil {
		return editMode(h, name, true)
	}
	have := measure(name, stock)
	if have.Is80() && min(have.InW, have.InH) >= paperTenthMM-roundSlack { // đủ cỡ rồi, khỏi hỏi thêm
		return stock
	}
	custom := editMode(h, name, true)
	if custom == nil || have.Fits(measure(name, custom)) {
		if have.Is80() {
			return stock
		}
		return nil
	}
	return custom
}

// editMode: chép cài đặt của máy in cho riêng lệnh in này: in dọc, 1 bản; paper = đổi khổ giấy thành 80×80 mm.
func editMode(h uintptr, name *uint16, paper bool) []uint64 {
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
	set(offCopies, 1)
	fields := uint32(fldOrient | fldCopies)
	if paper {
		set(offPaper, paperUser)
		set(offLength, paperTenthMM)
		set(offWidth, paperTenthMM)
		fields |= fldPaper | fldLength | fldWidth
	}
	*(*uint32)(unsafe.Add(p, offFields)) |= fields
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
	dm := labelMode(h, name)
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
	markOwn(job)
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

// Control: như bấm Pause / Resume / Cancel ở cửa sổ hàng đợi của Windows.
func (win) Control(printer string, job uint32, cmd uintptr) error {
	h, err := openPrinter(printer)
	if err != nil {
		return err
	}
	defer pClosePrinter.Call(h)
	if ok, _, e := pSetJob.Call(h, uintptr(job), 0, 0, cmd); ok == 0 {
		return fmt.Errorf("Windows không cho (%v)", e)
	}
	return nil
}

type jobInfo1 struct {
	ID     uint32
	ptrs   [6]uintptr
	Status uint32
	Rest   [8]uint32 // gồm SYSTEMTIME
}

// watchJob: đợi lệnh in xong. Máy in báo lỗi → xoá lệnh khỏi hàng đợi để không tự in lại lúc sửa xong.
func watchJob(h uintptr, job uint32) error {
	err := waitJob(h, job)
	if err == nil || err == errQueued {
		return err
	}
	if ok, _, _ := pSetJob.Call(h, uintptr(job), 0, 0, jobCtlDelete); ok == 0 {
		return fmt.Errorf("%v; lệnh in còn trong hàng đợi, sửa xong máy in có thể tự in", errors.Unwrap(err))
	}
	return errors.Unwrap(err)
}

// jobTrouble: máy in báo lỗi khi lệnh còn trong hàng đợi — vẫn là errQueued với ai không xoá lệnh.
type jobTrouble struct{ why error }

func (j jobTrouble) Error() string        { return j.why.Error() }
func (j jobTrouble) Unwrap() error        { return j.why }
func (j jobTrouble) Is(target error) bool { return target == errQueued }

// waitJob: đợi lệnh in rời hàng đợi, không xoá gì.
func waitJob(h uintptr, job uint32) error {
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
	return jobTrouble{errors.New(trouble)}
}
