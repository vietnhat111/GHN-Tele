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
	actPhone                // nhận in từ điện thoại
	actPause                // dừng cả máy sau tem đang in
	actGo                   // chạy tiếp
	actDrop                 // xoá lượt đang in
	actRollNew              // vừa lắp cuộn giấy mới
	actRollOld              // vẫn cuộn cũ
	actDigit   action = 100 // 100…109: phím số
	actBack    action = 150 // 150 + số tem: in lại mấy tem cuối
	actRow     action = 200 // 200…: nút ở từng dòng danh sách
	actFirst   action = 400 // 400…: nút In trước ở từng dòng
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
	Arg   string // lượt in / mã đơn của nút
	Name  string // nút này làm gì, để hỏi lại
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
	shBar                     // thanh cuộn, nền thanh tiến độ
	shFill                    // phần đã xong của thanh tiến độ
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
	Events  []event        // mới nhất đứng đầu
	Scroll  int            // số dòng đã cuộn
	Today   string         // ngày hôm nay (dayOf)
	Pad     *pinPad        // khác nil: đang hỏi PIN
	Tune    *tunePad       // khác nil: đang mở bảng chỉnh tem
	Board   *inproto.Board // hàng đợi in của bot, nil = chưa biết
	Linked  bool           // đang nối với bot
	Asking  bool           // vừa bấm, đợi bot
	Beam    string         // khác rỗng: đang phát Bluetooth với tên này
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
	case v.busyNow() && v.Board.Paused:
		if v.Board.By == "" {
			return kWarn, "Đang dừng", "Xem lại máy in rồi bấm Tiếp tục"
		}
		if v.Board.By == holdHere {
			return kWarn, "Đang tạm dừng", "bấm Tiếp tục để in tiếp"
		}
		return kWarn, "Đang tạm dừng", v.Board.By + " bấm"
	case v.busyNow():
		return kGood, "Đang in", ""
	case v.Beam != "":
		return kInfo, "Đang phát Bluetooth", "Trên điện thoại, tìm tên " + v.Beam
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
)

// rows: vùng danh sách và số dòng hiện vừa.
func (v view) rows() (area box4, n int) {
	mid := statH
	if !v.St.Paired {
		mid = pairH
	}
	y := midY + mid + 12 + btnH + 12
	if len(v.lastCodes()) > 0 {
		y += backH + 10
	}
	if v.busyNow() {
		y = headY + v.cardH() + 12 + btnH + 12
	}
	area = box4{pad, y, viewW - 2*pad, viewH - footH - y}
	return area, (area.H - 44) / rowH
}

const idleHide = time.Minute // không ai đụng bấy lâu thì cửa sổ tự ẩn

// ready: cài đặt xong hết, không còn việc gì cần người làm trên cửa sổ.
func (c settings) ready() bool { return c.Printer != "" && c.Opened && c.Paired }

// tuckNow: tới lúc tự ẩn cửa sổ. held = đang mở menu, hộp hỏi hoặc đang chạy việc của 1 nút.
func tuckNow(st settings, held bool, idle time.Duration) bool {
	return st.ready() && !held && idle >= idleHide
}

// clampScroll: không cuộn quá dòng cuối.
func (v view) clampScroll(s int) int {
	_, n := v.rows()
	return max(0, min(s, len(v.items())-1-n)) // dòng đầu là tên mục, nằm ở đầu khung
}

func (v view) compose() []shape {
	if v.Pad != nil {
		return v.Pad.compose()
	}
	if v.Tune != nil {
		return v.Tune.compose()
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
	if v.busyNow() {
		out = append(v.jobCard(in), v.buttons(headY+v.cardH()+12, in)...)
		return append(append(out, v.list()...), v.foot(in)...)
	}
	if v.St.Paired && v.St.Roll.Ask {
		out = append(out, rollAskCard(in)...)
	} else if v.St.Paired {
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
	out = append(out, v.buttons(midY+mid+12, in)...)
	out = append(out, v.lastRow(midY+mid+12+btnH+10, in)...)
	return append(append(out, v.list()...), v.foot(in)...)
}

// rollAskCard: vừa hết giấy rồi in lại được, đứng chỗ 2 ô số đếm tới khi có người trả lời.
func rollAskCard(in int) []shape {
	const bw, bh, gap = 112, 36, 8
	x := pad + in - 16 - bw
	return []shape{{Type: shCard, R: box4{pad, midY, in, statH}},
		{Type: shText, R: box4{pad + 14, midY + 11, in - 2*bw - 44, 20}, Text: "Vừa hết giấy", Style: stMuted},
		{Type: shText, R: box4{pad + 14, midY + 32, in - 2*bw - 44, 24}, Text: "Lắp cuộn mới?", Style: stTitle},
		{Type: shButton, R: box4{x - gap - bw, midY + 16, bw, bh}, Text: "Vẫn cuộn cũ", Style: stPlain, Act: actRollOld},
		{Type: shButton, R: box4{x, midY + 16, bw, bh}, Text: "Cuộn mới", Style: stPlain, Act: actRollNew}}
}

func (v view) foot(in int) []shape {
	fy := viewH - footH
	foot := "Bấm X để ẩn"
	if v.St.ready() && !v.St.Held { // đang dừng thì cửa sổ ở lại
		foot = "Tự ẩn sau 1 phút"
	}
	phone := "Bluetooth…"
	if v.St.Phone {
		phone = "Bluetooth: bật"
	}
	return []shape{
		{Type: shText, R: box4{pad, fy + 10, in - 230, 24}, Text: foot, Style: stMuted},
		{Type: shButton, R: box4{pad + in - 84 - 136, fy + 7, 128, 30}, Text: phone, Style: stLink, Act: actPhone},
		{Type: shButton, R: box4{pad + in - 84, fy + 7, 84, 30}, Text: "Thêm…", Style: stLink, Act: actMore}}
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
	if v.busyNow() { // nút chính lúc này là Tạm dừng
		first.Style = stPlain
	}
	if v.Busy {
		first.Text = "Chờ chút…"
	}
	return []shape{first, second}
}

func (v view) list() []shape {
	area, n := v.rows()
	items := v.items()
	from := v.clampScroll(v.Scroll)
	sec := ""
	for _, it := range items[:from+1] {
		if it.head != "" {
			sec = it.head
		}
	}
	out := []shape{{Type: shCard, R: area},
		{Type: shText, R: box4{area.X + 16, area.Y + 12, 110, 22}, Text: sec, Style: stTitle}}
	if v.busyNow() { // các ô «Hôm nay», «Cuộn giấy» nhường chỗ cho thẻ tiến độ
		s := fmt.Sprintf("Hôm nay %d tem", v.today())
		if v.St.Roll.Size > 0 {
			s = joinDot(s, "giấy "+strings.ToLower(v.rollText()))
		}
		out = append(out, shape{Type: shText, R: box4{area.X + 126, area.Y + 12, area.W - 142, 22}, Text: s, Style: stMutedRight})
	}
	if len(items) == 1 {
		return append(out, shape{Type: shText, R: box4{area.X + 16, area.Y + 48, area.W - 32, 22}, Text: "Chưa có gì, tem in ra sẽ hiện ở đây.", Style: stMuted})
	}
	rows := items[1:]
	for i, it := range rows[from:min(len(rows), from+n)] {
		y := area.Y + 40 + i*rowH
		if i > 0 {
			out = append(out, shape{Type: shLine, R: box4{area.X + 16, y, area.W - 32, 1}})
		}
		act := actRow + action(i)
		switch {
		case it.head != "":
			out = append(out, shape{Type: shText, R: box4{area.X + 16, y + 12, area.W - 32, 22}, Text: it.head, Style: stTitle})
		case it.job != nil:
			j, note := *it.job, temText(*it.job)
			l := []shape{{Text: "Xóa", Act: act, Arg: j.ID, Name: dropText(j)}}
			if j.First {
				note = joinDot(note, "in trước")
			} else if canFirst(j) {
				l = append(l, shape{Text: "In trước", Act: actFirst + action(i), Arg: j.ID})
			}
			out = append(out, rowShapes(area, y, kInfo, j.Name, note, "", l...)...)
		default:
			e := it.ev
			when := e.At.Format("15:04")
			if dayOf(e.At) != v.Today {
				when = e.At.Format("15:04 02/01")
			}
			if code := v.again(e); code != "" {
				out = append(out, rowShapes(area, y, e.Kind, e.Title, joinDot(when, e.Note), "",
					shape{Text: "In lại", Act: act, Arg: againMark + code, Name: "in lại tem " + code})...)
				continue
			}
			out = append(out, rowShapes(area, y, e.Kind, e.Title, e.Note, when)...)
		}
	}
	if len(rows) > n {
		track := area.H - 56
		h := max(24, track*n/len(rows))
		out = append(out, shape{Type: shBar, R: box4{area.X + area.W - 9, area.Y + 40 + (track-h)*from/(len(rows)-n), 4, h}})
	}
	return out
}

const againMark = "in:" // Arg của nút In lại, để phân biệt với số lượt in

// canFirst: lượt của bot mới đổi thứ tự được; hàng đợi Windows và máy kho thì không.
func canFirst(j inproto.BoardJob) bool {
	return !strings.HasPrefix(j.ID, winPrefix) && !strings.HasPrefix(j.ID, rawMark)
}

// rowShapes: 1 dòng có chấm màu, tên, ghi chú, bên phải là giờ hoặc các nút, từ phải sang.
func rowShapes(area box4, y int, k kind, name, note, when string, btns ...shape) []shape {
	title := box4{area.X + 38, y + 4, area.W - 38 - 100, 20}
	if note == "" {
		title.Y += 8
	}
	noteW := area.W - 38 - 16
	const btnW = 72
	if n := len(btns); n > 0 {
		title.W = area.W - 38 - 28 - n*btnW
		noteW = title.W
	}
	out := []shape{{Type: shDot, R: box4{area.X + 18, title.Y + 6, 8, 8}, Kind: k}, {Type: shText, R: title, Text: name}}
	if when != "" {
		out = append(out, shape{Type: shText, R: box4{area.X + area.W - 16 - 84, title.Y, 84, 20}, Text: when, Style: stMutedRight})
	}
	if note != "" {
		out = append(out, shape{Type: shText, R: box4{title.X, y + 23, noteW, 18}, Text: note, Style: stMuted})
	}
	for i, b := range btns {
		b.Type, b.Style, b.R = shButton, stLink, box4{area.X + area.W - 16 - (i+1)*btnW, y + 5, btnW, rowH - 10}
		out = append(out, b)
	}
	return out
}

func hitShape(shapes []shape, x, y int) shape {
	for _, s := range shapes {
		if s.Type == shButton && s.R.has(x, y) {
			return s
		}
	}
	return shape{}
}

func pairText(code string) string { return "/in tram " + inproto.Pretty(inproto.CleanCode(code)) }

// addEvent: thêm vào đầu danh sách, giữ tối đa eventMax.
func addEvent(l []event, e event) []event {
	l = append([]event{e}, l...)
	return l[:min(len(l), eventMax)]
}
