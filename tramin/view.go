package main

// Lõi thuần của giao diện: tình trạng → các ô cần vẽ. Toạ độ theo màn hình 96 dpi; paint_windows.go nhân lên khi vẽ.

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ghn-tele/inproto"
)

const (
	viewW, viewH = 440, 580
	pad          = 16
	rowH         = 44
	btnH         = 40
	eventMax     = 200
	testTitle    = "Trang thu" // tên lệnh in thử gửi cho Windows (không dấu)
)

// kind: loại sự việc / tình trạng → màu.
type kind int

const (
	kInfo kind = iota
	kGood
	kWarn
	kBad
	kOff // xám: ô PIN chưa nhập
)

// event: 1 dòng trong «Gần đây».
type event struct {
	At    time.Time
	Kind  kind
	Title string
	Note  string
}

// Nút bấm.
type action int

const (
	actNone action = iota
	actTest
	actPrinter
	actOpen // mở tường lửa cho bot gọi vào
	actCopy
	actMore
	actErase
	actEnter
	actCancel
	actScan               // in lại tem theo mã vừa quét
	actDigit action = 100 // 100…109: phím số
)

type box4 struct{ X, Y, W, H int }

func (b box4) has(x, y int) bool { return x >= b.X && y >= b.Y && x < b.X+b.W && y < b.Y+b.H }

// shape: 1 thứ cần vẽ.
type shape struct {
	Type  shapeType
	R     box4
	Text  string
	Style style
	Kind  kind
	Act   action
}

type shapeType int

const (
	shCard   shapeType = iota // nền thẻ trắng
	shTint                    // nền thẻ theo màu tình trạng
	shText                    // 1 dòng chữ, dài quá thì «…»
	shButton                  // nút; Style = stPrimary / stPlain / stLink
	shIcon                    // vòng tròn tình trạng
	shDot                     // chấm màu
	shLine                    // vạch ngăn
	shBar                     // thanh cuộn
)

type style int

const (
	stBody style = iota
	stTitle
	stHead // tiêu đề to
	stCode
	stMuted
	stMutedRight
	stPrimary
	stPlain
	stLink
	stKey // phím số
	stCenterHead
	stCenter
	stCenterBad
)

// view: mọi thứ giao diện cần biết.
type view struct {
	St      settings
	Trouble string // "" = máy in sẵn sàng
	Busy    bool   // đang chạy việc của 1 nút
	Copied  bool
	Events  []event // mới nhất đứng đầu
	Scroll  int     // số dòng đã cuộn
	Today   string  // ngày hôm nay (dayOf)
	Pad     *pinPad // khác nil: đang hỏi PIN
	Scan    string  // mã đang quét / gõ
}

func dayOf(t time.Time) string { return t.Format("2006-01-02") }

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// headline: câu tình trạng to nhất trên cửa sổ — việc cần người làm thì đứng trước.
func (v view) headline() (k kind, head, sub string) {
	name := v.St.Printer
	switch {
	case name == "":
		return kWarn, "Chưa chọn máy in", "Bấm Chọn máy in để bắt đầu"
	case !v.St.Opened:
		return kWarn, "Bot chưa vào được máy này", "Bấm Cho phép bot, rồi chọn Yes"
	case v.Trouble != "":
		return kBad, upperFirst(v.Trouble), name
	case !v.St.Paired:
		return kWarn, "Chờ ghép nối với bot", name
	}
	return kGood, "Sẵn sàng in", name
}

func (v view) today() int {
	if v.St.Day == v.Today {
		return v.St.Count
	}
	return 0
}

// lastLabel: tem in được gần nhất.
func (v view) lastLabel() string {
	for _, e := range v.Events {
		if e.Kind == kGood && strings.HasPrefix(e.Title, "Tem ") {
			return e.At.Format("15:04") + " · " + strings.TrimPrefix(e.Title, "Tem ")
		}
	}
	return "Chưa có"
}

func (v view) rollText() string {
	if n := v.St.Roll.left(); n > 0 {
		return fmt.Sprintf("Còn khoảng %d tem", n)
	}
	return "Hết, thay cuộn mới"
}

const (
	headY, headH = pad, 84
	midY         = headY + headH + 12
	pairH, statH = 104, 68
	footH        = 44
	scanH        = 52
)

// rows: vùng danh sách và số dòng hiện vừa.
func (v view) rows() (area box4, n int) {
	mid := statH
	if !v.St.Paired {
		mid = pairH
	}
	y := midY + mid + 12 + btnH + 12
	if v.canScan() {
		y += scanH + 12
	}
	area = box4{pad, y, viewW - 2*pad, viewH - footH - y}
	return area, (area.H - 44) / rowH
}

// canScan: có ô quét mã khi đã ghép nối và chọn máy in.
func (v view) canScan() bool { return v.St.Paired && v.St.Printer != "" }

func (v view) scanBox(y, in int) []shape {
	const btn = 84
	text, st := "Quét hoặc gõ mã đơn, bấm Enter", stMuted
	if v.Scan != "" {
		text, st = v.Scan, stCode
	}
	return []shape{{Type: shCard, R: box4{pad, y, in, scanH}},
		{Type: shText, R: box4{pad + 16, y + 9, in - 32 - btn, 34}, Text: text, Style: st},
		{Type: shButton, R: box4{pad + in - 9 - btn, y + 9, btn, 34}, Text: "In lại", Style: stPlain, Act: actScan}}
}

// clampScroll: không cuộn quá dòng cuối.
func (v view) clampScroll(s int) int {
	_, n := v.rows()
	return max(0, min(s, len(v.Events)-n))
}

func (v view) compose() []shape {
	if v.Pad != nil {
		return v.Pad.compose()
	}
	in := viewW - 2*pad
	k, head, sub := v.headline()
	out := []shape{
		{Type: shTint, R: box4{pad, headY, in, headH}, Kind: k},
		{Type: shIcon, R: box4{pad + 16, headY + 20, 44, 44}, Kind: k},
		{Type: shText, R: box4{pad + 74, headY + 16, in - 88, 30}, Text: head, Style: stHead},
		{Type: shText, R: box4{pad + 74, headY + 46, in - 88, 22}, Text: sub, Style: stMuted},
	}
	mid := statH
	if v.St.Paired {
		half := (in - 12) / 2
		second := [2]string{"Tem gần nhất", v.lastLabel()}
		if v.St.Roll.Size > 0 {
			second = [2]string{"Cuộn giấy", v.rollText()}
		}
		for i, c := range [][2]string{{"Hôm nay", fmt.Sprintf("%d tem", v.today())}, second} {
			x := pad + i*(half+12)
			out = append(out, shape{Type: shCard, R: box4{x, midY, half, statH}},
				shape{Type: shText, R: box4{x + 14, midY + 11, half - 28, 18}, Text: c[0], Style: stMuted},
				shape{Type: shText, R: box4{x + 14, midY + 32, half - 28, 24}, Text: c[1], Style: stTitle})
		}
	} else {
		mid = pairH
		copyText := "Chép"
		if v.Copied {
			copyText = "Đã chép"
		}
		out = append(out, shape{Type: shCard, R: box4{pad, midY, in, pairH}},
			shape{Type: shText, R: box4{pad + 16, midY + 14, in - 32, 20}, Text: "Nhắn dòng này cho bot, trong chat riêng:", Style: stMuted},
			shape{Type: shText, R: box4{pad + 16, midY + 46, in - 32 - 96, 34}, Text: pairText(v.St.Code), Style: stCode},
			shape{Type: shButton, R: box4{pad + in - 16 - 84, midY + 46, 84, 34}, Text: copyText, Style: stPlain, Act: actCopy})
	}
	below := midY + mid + 12
	if v.canScan() {
		out = append(out, v.buttons(below+scanH+12, in)...) // phím Tab vẫn tới «In thử» trước
		out = append(out, v.scanBox(below, in)...)
	} else {
		out = append(out, v.buttons(below, in)...)
	}
	out = append(out, v.list()...)
	fy := viewH - footH
	return append(out,
		shape{Type: shText, R: box4{pad, fy + 10, in - 100, 24}, Text: "Bấm X để ẩn, trạm in vẫn chạy", Style: stMuted},
		shape{Type: shButton, R: box4{pad + in - 84, fy + 7, 84, 30}, Text: "Thêm…", Style: stLink, Act: actMore})
}

func (v view) buttons(y, in int) []shape {
	half := (in - 12) / 2
	first := shape{Type: shButton, R: box4{pad, y, half, btnH}, Text: "In thử", Style: stPrimary, Act: actTest}
	second := shape{Type: shButton, R: box4{pad + half + 12, y, half, btnH}, Text: "Đổi máy in", Style: stPlain, Act: actPrinter}
	switch {
	case v.St.Printer == "":
		first.Text, first.Act = "Chọn máy in", actPrinter
		first.R.W = in
		if v.Busy {
			first.Text = "Chờ chút…"
		}
		return []shape{first}
	case !v.St.Opened:
		first.Text, first.Act = "Cho phép bot", actOpen
	}
	if v.Busy {
		first.Text = "Chờ chút…"
	}
	return []shape{first, second}
}

func (v view) list() []shape {
	area, n := v.rows()
	out := []shape{{Type: shCard, R: area},
		{Type: shText, R: box4{area.X + 16, area.Y + 12, area.W - 32, 22}, Text: "Gần đây", Style: stTitle}}
	if len(v.Events) == 0 {
		return append(out, shape{Type: shText, R: box4{area.X + 16, area.Y + 48, area.W - 32, 22}, Text: "Chưa có gì, tem in ra sẽ hiện ở đây.", Style: stMuted})
	}
	from := v.clampScroll(v.Scroll)
	for i, e := range v.Events[from:min(len(v.Events), from+n)] {
		y := area.Y + 40 + i*rowH
		if i > 0 {
			out = append(out, shape{Type: shLine, R: box4{area.X + 16, y, area.W - 32, 1}})
		}
		title := box4{area.X + 38, y + 4, area.W - 38 - 100, 20}
		if e.Note == "" {
			title.Y += 8
		}
		when := e.At.Format("15:04")
		if dayOf(e.At) != v.Today {
			when = e.At.Format("15:04 02/01")
		}
		out = append(out, shape{Type: shDot, R: box4{area.X + 18, title.Y + 6, 8, 8}, Kind: e.Kind},
			shape{Type: shText, R: title, Text: e.Title},
			shape{Type: shText, R: box4{area.X + area.W - 16 - 84, title.Y, 84, 20}, Text: when, Style: stMutedRight})
		if e.Note != "" {
			out = append(out, shape{Type: shText, R: box4{title.X, y + 23, area.W - 38 - 16, 18}, Text: e.Note, Style: stMuted})
		}
	}
	if len(v.Events) > n {
		track := area.H - 56
		h := max(24, track*n/len(v.Events))
		out = append(out, shape{Type: shBar, R: box4{area.X + area.W - 9, area.Y + 40 + (track-h)*from/(len(v.Events)-n), 4, h}})
	}
	return out
}

// hit: nút dưới con trỏ.
func hit(shapes []shape, x, y int) action {
	for _, s := range shapes {
		if s.Type == shButton && s.R.has(x, y) {
			return s.Act
		}
	}
	return actNone
}

// nextFocus: phím Tab sang nút kế (dir = 1 / -1).
func nextFocus(shapes []shape, cur action, dir int) action {
	var acts []action
	at := -1
	for _, s := range shapes {
		if s.Type == shButton {
			if s.Act == cur {
				at = len(acts)
			}
			acts = append(acts, s.Act)
		}
	}
	if len(acts) == 0 {
		return actNone
	}
	if at < 0 && dir < 0 {
		at = 0
	}
	return acts[((at+dir)%len(acts)+len(acts))%len(acts)]
}

func pairText(code string) string { return "/in tram " + inproto.Pretty(inproto.CleanCode(code)) }

// addEvent: thêm vào đầu danh sách, giữ tối đa eventMax.
func addEvent(l []event, e event) []event {
	l = append([]event{e}, l...)
	return l[:min(len(l), eventMax)]
}
