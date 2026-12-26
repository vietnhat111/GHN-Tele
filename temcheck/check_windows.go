package temcheck

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"ghn-tele/winkit"
)

const (
	testDoc = "Tem thử máy kho"

	capHorz, capVert, capDpi = 8, 10, 88
	penNull, brushBlack      = 8, 4 // GetStockObject
	fontNormal, fontBold     = 400, 700
)

var (
	gdi32       = syscall.NewLazyDLL("gdi32.dll")
	pCreateDC   = gdi32.NewProc("CreateDCW")
	pDeleteDC   = gdi32.NewProc("DeleteDC")
	pCaps       = gdi32.NewProc("GetDeviceCaps")
	pStartDoc   = gdi32.NewProc("StartDocW")
	pEndDoc     = gdi32.NewProc("EndDoc")
	pAbortDoc   = gdi32.NewProc("AbortDoc")
	pStartPage  = gdi32.NewProc("StartPage")
	pEndPage    = gdi32.NewProc("EndPage")
	pRectangle  = gdi32.NewProc("Rectangle")
	pTextOut    = gdi32.NewProc("TextOutW")
	pCreateFont = gdi32.NewProc("CreateFontW")
	pSelect     = gdi32.NewProc("SelectObject")
	pDelete     = gdi32.NewProc("DeleteObject")
	pStock      = gdi32.NewProc("GetStockObject")
)

// Probe: máy in «Tem GHN» đang đặt ra sao, vùng in được (0,1 mm).
func Probe() (l Look, w, h int, err error) {
	out, err := winkit.RunPS(script())
	if err != nil {
		return l, 0, 0, err
	}
	w, h = winkit.PageSize(PrinterName)
	return parse(out), w, h, nil
}

// TestPage: in 1 tem thử qua driver.
func TestPage() error { return testPage(PrinterName) }

type docInfo struct {
	Size                   int32
	Name, Output, Datatype *uint16
	Type                   uint32
}

// testPage: 1 trang có khung sát mép và vài dòng chữ, in qua driver như phần mềm thường.
func testPage(printer string) error {
	runtime.LockOSThread() // GDI gắn với luồng
	defer runtime.UnlockOSThread()
	name, _ := syscall.UTF16PtrFromString(printer)
	doc, _ := syscall.UTF16PtrFromString(testDoc)
	dc, _, e := pCreateDC.Call(0, uintptr(unsafe.Pointer(name)), 0, 0)
	if dc == 0 {
		return fmt.Errorf("Không mở được máy in (%v)", e)
	}
	defer pDeleteDC.Call(dc)
	caps := func(i uintptr) int { r, _, _ := pCaps.Call(dc, i); return int(int32(r)) }
	w, h, dpi := caps(capHorz), caps(capVert), caps(capDpi)
	if w <= 0 || h <= 0 || dpi <= 0 {
		return errors.New("Driver báo khổ giấy sai")
	}
	di := docInfo{Name: doc}
	di.Size = int32(unsafe.Sizeof(di))
	if r, _, e := pStartDoc.Call(dc, uintptr(unsafe.Pointer(&di))); int32(r) <= 0 {
		return fmt.Errorf("Windows không nhận lệnh in (%v)", e)
	}
	if r, _, e := pStartPage.Call(dc); int32(r) <= 0 {
		pAbortDoc.Call(dc)
		return fmt.Errorf("Không mở được trang in (%v)", e)
	}
	drawTest(dc, w, h, dpi)
	if r, _, e := pEndPage.Call(dc); int32(r) <= 0 {
		pAbortDoc.Call(dc)
		return fmt.Errorf("Không kết thúc được trang in (%v)", e)
	}
	if r, _, e := pEndDoc.Call(dc); int32(r) <= 0 {
		return fmt.Errorf("Không gửi được lệnh in (%v)", e)
	}
	return nil
}

func drawTest(dc uintptr, w, h, dpi int) {
	mm := func(n int) int { return n * dpi * 10 / 254 }
	stock := func(i uintptr) uintptr { r, _, _ := pStock.Call(i); return r }
	pSelect.Call(dc, stock(brushBlack))
	pSelect.Call(dc, stock(penNull))
	bar := func(x0, y0, x1, y1 int) { pRectangle.Call(dc, uintptr(x0), uintptr(y0), uintptr(x1), uintptr(y1)) }
	in, thick := mm(2), max(mm(1)/2, 2)
	bar(in, in, w-in, in+thick)
	bar(in, h-in-thick, w-in, h-in)
	bar(in, in, in+thick, h-in)
	bar(w-in-thick, in, w-in, h-in)

	face, _ := syscall.UTF16PtrFromString("Arial")
	line := func(y, size, weight int, s string) {
		u := syscall.StringToUTF16(s)
		f, _, _ := pCreateFont.Call(uintptr(-mm(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(face)))
		old, _, _ := pSelect.Call(dc, f)
		pTextOut.Call(dc, uintptr(mm(7)), uintptr(mm(y)), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
		pSelect.Call(dc, old)
		pDelete.Call(f)
	}
	line(12, 9, fontBold, "IN THỬ")
	line(27, 5, fontNormal, "Máy kho → bot → trạm in")
	line(37, 5, fontNormal, time.Now().Format("15:04:05  02/01/2006"))
	line(50, 4, fontNormal, "Khung đủ 4 cạnh là đúng khổ.")
}
