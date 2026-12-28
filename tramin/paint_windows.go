package main

// Vẽ giao diện: khối bo góc bằng GDI+ (mịn cạnh), chữ bằng GDI (ClearType, đủ dấu tiếng Việt). Vẽ ra ảnh nền rồi
// chép 1 lần lên cửa sổ để khỏi nháy.

import (
	"math"
	"syscall"
	"unsafe"
)

type argb uint32

const (
	colBack    argb = 0xFFF4F5F7
	colCard    argb = 0xFFFFFFFF
	colEdge    argb = 0xFFE3E6EA
	colText    argb = 0xFF1C2430
	colMuted   argb = 0xFF667080
	colAccent  argb = 0xFFE8590C
	colAccentH argb = 0xFFD14E08 // rê chuột
	colAccentD argb = 0xFFB54206 // đang bấm
	colPlainH  argb = 0xFFF0F2F5
	colPlainD  argb = 0xFFE3E6EA
	colOff     argb = 0xFFB9C0CA
	colWhite   argb = 0xFFFFFFFF
	colBar     argb = 0xFFCBD1D9
)

// màu theo tình trạng: đậm, nền nhạt.
var kindColor = map[kind][2]argb{
	kInfo: {0xFF4A6FA5, 0xFFEAF0F8},
	kGood: {0xFF2B8A3E, 0xFFE6F5EA},
	kWarn: {0xFFD9780B, 0xFFFDF1DF},
	kBad:  {0xFFC92A2A, 0xFFFBE9E9},
	kOff:  {0xFFD5DAE1, 0xFFF4F5F7},
}

const (
	radCard, radBtn = 12, 8

	smoothAA                       = 4
	unitPixel                      = 2
	dtLeft, dtCenter, dtRight      = 0x0, 0x1, 0x2
	dtMiddle, dtSingle, dtEllipsis = 0x4, 0x20, 0x8000
	dtNoPrefix                     = 0x800
	bkTransparent                  = 1
)

var (
	gdiplus       = syscall.NewLazyDLL("gdiplus.dll")
	gpStartup     = gdiplus.NewProc("GdiplusStartup")
	gpFromHDC     = gdiplus.NewProc("GdipCreateFromHDC")
	gpDelete      = gdiplus.NewProc("GdipDeleteGraphics")
	gpSmooth      = gdiplus.NewProc("GdipSetSmoothingMode")
	gpClear       = gdiplus.NewProc("GdipGraphicsClear")
	gpBrush       = gdiplus.NewProc("GdipCreateSolidFill")
	gpDeleteBrush = gdiplus.NewProc("GdipDeleteBrush")
	gpPen         = gdiplus.NewProc("GdipCreatePen1")
	gpPenCaps     = gdiplus.NewProc("GdipSetPenLineCap197819")
	gpDeletePen   = gdiplus.NewProc("GdipDeletePen")
	gpPath        = gdiplus.NewProc("GdipCreatePath")
	gpPathArc     = gdiplus.NewProc("GdipAddPathArcI")
	gpPathClose   = gdiplus.NewProc("GdipClosePathFigure")
	gpDeletePath  = gdiplus.NewProc("GdipDeletePath")
	gpFillPath    = gdiplus.NewProc("GdipFillPath")
	gpDrawPath    = gdiplus.NewProc("GdipDrawPath")
	gpFillEllipse = gdiplus.NewProc("GdipFillEllipseI")
	gpLine        = gdiplus.NewProc("GdipDrawLineI")
	pCreateMemDC  = gdi32.NewProc("CreateCompatibleDC")
	pCreateBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject = gdi32.NewProc("SelectObject")
	pDeleteObject = gdi32.NewProc("DeleteObject")
	pBitBlt       = gdi32.NewProc("BitBlt")
	pSetTextColor = gdi32.NewProc("SetTextColor")
	pSetBkMode    = gdi32.NewProc("SetBkMode")
	pCreateFont   = gdi32.NewProc("CreateFontW")
	pDrawText     = user32.NewProc("DrawTextW")
)

// startGDIPlus: gọi 1 lần trước khi vẽ.
func startGDIPlus() bool {
	in := struct {
		Version  uint32
		Callback uintptr
		A, B     int32
	}{Version: 1}
	var token uintptr
	r, _, _ := gpStartup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
	return r == 0
}

type painter struct {
	scale float64
	fonts map[style]uintptr
}

// chữ: cỡ (điểm), đậm.
var fontSpec = map[style][2]int{
	stBody: {10, 400}, stTitle: {10, 600}, stHead: {15, 600}, stCode: {13, 700}, stMuted: {9, 400}, stMutedRight: {9, 400},
	stPrimary: {10, 600}, stPlain: {10, 400}, stLink: {9, 600},
	stKey: {15, 400}, stCenterHead: {15, 600}, stCenter: {9, 400}, stCenterBad: {9, 600},
}

func newPainter(scale float64) *painter {
	p := &painter{scale: scale, fonts: map[style]uintptr{}}
	for st, f := range fontSpec {
		p.fonts[st], _, _ = pCreateFont.Call(uintptr(-int(float64(f[0])*scale*baseDPI/72+0.5)), 0, 0, 0, uintptr(f[1]), 0, 0, 0,
			defaultCharset, 0, 0, clearType, 0, uintptr(unsafe.Pointer(wide(fontFace))))
	}
	return p
}

func (p *painter) px(n int) int { return int(math.Round(float64(n) * p.scale)) }

func (p *painter) rect(b box4) (x, y, w, h int) {
	x, y = p.px(b.X), p.px(b.Y)
	return x, y, p.px(b.X+b.W) - x, p.px(b.Y+b.H) - y
}

// look: nút đang ở trạng thái nào.
type look struct {
	hover, down, focus action
	busy               bool
}

// frame: vẽ 1 khung lên hdc của cửa sổ.
func (p *painter) frame(hdc uintptr, shapes []shape, lk look) {
	w, h := p.px(viewW), p.px(viewH)
	mem, _, _ := pCreateMemDC.Call(hdc)
	bmp, _, _ := pCreateBitmap.Call(hdc, uintptr(w), uintptr(h))
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer func() {
		pSelectObject.Call(mem, old)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mem)
	}()
	pSetBkMode.Call(mem, bkTransparent)

	var g uintptr
	gpFromHDC.Call(mem, uintptr(unsafe.Pointer(&g)))
	gpSmooth.Call(g, smoothAA)
	gpClear.Call(g, uintptr(colBack))
	for _, s := range shapes {
		p.block(g, s, lk)
	}
	gpDelete.Call(g) // xong khối mới tới chữ: GDI và GDI+ không vẽ xen kẽ
	for _, s := range shapes {
		if s.Type == shText || s.Type == shButton {
			p.label(mem, s, lk)
		}
	}
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, srcCopy)
}

func (p *painter) block(g uintptr, s shape, lk look) {
	x, y, w, h := p.rect(s.R)
	switch s.Type {
	case shCard:
		p.round(g, x, y, w, h, radCard, colCard, colEdge)
	case shTint:
		p.round(g, x, y, w, h, radCard, kindColor[s.Kind][1], 0)
	case shDot:
		fillCircle(g, x, y, w, h, kindColor[s.Kind][0])
	case shIcon:
		fillCircle(g, x, y, w, h, kindColor[s.Kind][0])
		p.glyph(g, x, y, w, s.Kind)
	case shLine:
		p.line(g, colEdge, 1, x, y, x+w, y)
	case shBar:
		p.round(g, x, y, w, h, 2, colBar, 0)
	case shFill:
		p.round(g, x, y, w, h, 4, kindColor[s.Kind][0], 0)
	case shButton:
		fill, edge := argb(0), argb(0)
		hover, down := lk.hover == s.Act && !lk.busy, lk.down == s.Act && !lk.busy
		switch s.Style {
		case stPrimary:
			fill = colAccent
			if lk.busy {
				fill = colOff
			} else if down {
				fill = colAccentD
			} else if hover {
				fill = colAccentH
			}
		case stPlain, stKey:
			fill, edge = colCard, colBar
		}
		if s.Style != stPrimary {
			if down {
				fill = colPlainD
			} else if hover {
				fill = colPlainH
			}
		}
		if fill != 0 {
			p.round(g, x, y, w, h, radBtn, fill, edge)
		}
		if lk.focus == s.Act { // viền cho người dùng bàn phím
			p.round(g, x+p.px(3), y+p.px(3), w-p.px(6), h-p.px(6), radBtn-3, 0, focusColor(s.Style))
		}
	}
}

func focusColor(s style) argb {
	if s == stPrimary {
		return colWhite
	}
	return colAccent
}

// glyph: dấu ✓ (tốt), ! (còn lại) trong vòng tròn.
func (p *painter) glyph(g uintptr, x, y, w int, k kind) {
	at := func(f float64) int { return int(f * float64(w)) }
	pen := float32(w) / 11
	if k == kGood {
		p.linef(g, colWhite, pen, x+at(.29), y+at(.52), x+at(.44), y+at(.66))
		p.linef(g, colWhite, pen, x+at(.44), y+at(.66), x+at(.72), y+at(.36))
		return
	}
	p.linef(g, colWhite, pen, x+at(.5), y+at(.27), x+at(.5), y+at(.55))
	d := at(.12)
	fillCircle(g, x+at(.5)-d/2, y+at(.67), d, d, colWhite)
}

func fillCircle(g uintptr, x, y, w, h int, c argb) {
	var b uintptr
	gpBrush.Call(uintptr(c), uintptr(unsafe.Pointer(&b)))
	gpFillEllipse.Call(g, b, uintptr(x), uintptr(y), uintptr(w), uintptr(h))
	gpDeleteBrush.Call(b)
}

func newPen(c argb, width float32) uintptr {
	var pen uintptr
	gpPen.Call(uintptr(c), uintptr(math.Float32bits(width)), unitPixel, uintptr(unsafe.Pointer(&pen)))
	return pen
}

func (p *painter) line(g uintptr, c argb, width int, x1, y1, x2, y2 int) {
	p.linef(g, c, float32(max(1, p.px(width))), x1, y1, x2, y2)
}

func (p *painter) linef(g uintptr, c argb, width float32, x1, y1, x2, y2 int) {
	pen := newPen(c, width)
	if width > 1.5 {
		gpPenCaps.Call(pen, 2, 2, 0) // đầu nét tròn
	}
	gpLine.Call(g, pen, uintptr(x1), uintptr(y1), uintptr(x2), uintptr(y2))
	gpDeletePen.Call(pen)
}

// round: hình bo góc; màu 0 = không tô / không viền.
func (p *painter) round(g uintptr, x, y, w, h, radius int, fill, edge argb) {
	d := min(2*p.px(radius), w, h)
	if edge != 0 { // viền nằm gọn trong khung
		w, h = w-1, h-1
	}
	var path uintptr
	gpPath.Call(0, uintptr(unsafe.Pointer(&path)))
	defer gpDeletePath.Call(path)
	for i, c := range [4][2]int{{x, y}, {x + w - d, y}, {x + w - d, y + h - d}, {x, y + h - d}} {
		start := float32((180 + 90*i) % 360)
		gpPathArc.Call(path, uintptr(c[0]), uintptr(c[1]), uintptr(d), uintptr(d),
			uintptr(math.Float32bits(start)), uintptr(math.Float32bits(90)))
	}
	gpPathClose.Call(path)
	if fill != 0 {
		var b uintptr
		gpBrush.Call(uintptr(fill), uintptr(unsafe.Pointer(&b)))
		gpFillPath.Call(g, b, path)
		gpDeleteBrush.Call(b)
	}
	if edge != 0 {
		pen := newPen(edge, float32(max(1, p.px(1))))
		gpDrawPath.Call(g, pen, path)
		gpDeletePen.Call(pen)
	}
}

func (p *painter) label(dc uintptr, s shape, lk look) {
	x, y, w, h := p.rect(s.R)
	c, flags := colText, uintptr(dtLeft)
	switch s.Style {
	case stMuted:
		c = colMuted
	case stMutedRight:
		c, flags = colMuted, dtRight
	case stPrimary:
		c = colWhite
	case stLink:
		c = colAccent
	case stCenterHead:
		flags = dtCenter
	case stCenter:
		c, flags = colMuted, dtCenter
	case stCenterBad:
		c, flags = kindColor[kBad][0], dtCenter
	}
	if s.Type == shButton {
		flags = dtCenter
		if lk.busy && s.Style != stPrimary {
			c = colOff
		}
	}
	pSelectObject.Call(dc, p.fonts[s.Style])
	pSetTextColor.Call(dc, uintptr(c>>16&0xFF|c&0xFF00|c&0xFF<<16)) // Windows xếp ngược: BGR
	r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
	pDrawText.Call(dc, uintptr(unsafe.Pointer(wide(s.Text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)),
		flags|dtMiddle|dtSingle|dtEllipsis|dtNoPrefix)
}
