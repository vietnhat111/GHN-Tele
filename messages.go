package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- tin nhắn

func tripHead(it Transport) string {
	line := "🚚 Chuyến: <b>" + esc(it.PartnerTransportationCode) + "</b>"
	t := typeOpsVi(it.TypeOps)
	switch {
	case !blank(it.RouteScheduleName) && t != "-":
		line += "\n🛣 Tuyến: " + esc(it.RouteScheduleName) + " (" + esc(t) + ")"
	case !blank(it.RouteScheduleName):
		line += "\n🛣 Tuyến: " + esc(it.RouteScheduleName)
	case t != "-": // GHN chưa đặt tên tuyến → chỉ ghi loại chuyến, không ghi "chưa có tên"
		line += "\n🛣 Loại chuyến: " + esc(t)
	}
	return line
}

// blank: GHN để trống hoặc "-" khi chưa gán tài xế / xe.
func blank(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || s == "-" || s == "--"
}

// driverLine: mỗi thông tin 1 dòng có nhãn; SĐT để riêng sau 📞 cho Telegram tự nhận thành số bấm gọi được.
func driverLine(it Transport) string {
	if blank(it.DriverName) && blank(it.DriverPhone) && blank(it.VehiclePlate) {
		return "👤 Tài xế, xe: chưa gán"
	}
	name := "chưa gán"
	if !blank(it.DriverName) {
		name = esc(strings.TrimSpace(it.DriverName))
	}
	l := []string{"👤 Tài xế: " + name}
	if !blank(it.DriverPhone) {
		l = append(l, "📞 "+phoneLink(it.DriverPhone))
	}
	v := "chưa gán"
	if !blank(it.VehiclePlate) {
		v = esc(strings.TrimSpace(it.VehiclePlate))
		if kg := kgStr(it.Capacity); kg != "" {
			v += " (" + kg + ")"
		}
	}
	l = append(l, "🚛 Xe: "+v)
	return strings.Join(l, "\n")
}

// kgStr: tải trọng "1.900 kg"; trống / 0 / "-" → "".
func kgStr(v interface{}) string {
	c := strings.TrimSpace(capStr(v))
	if blank(c) || c == "0" {
		return ""
	}
	n, err := strconv.Atoi(c)
	if err != nil {
		return esc(c) + " kg"
	}
	return thousands(n) + " kg"
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// pkgDetail: "cồng kềnh 1 · cần rã 8 · chuyển tiếp 5" — đúng 3 nhóm như web GHN.
func pkgDetail(w WillDropOff) string {
	var p []string
	if w.NumOfPkg > 0 {
		p = append(p, fmt.Sprintf("  • Bao cần rã: %d", w.NumOfPkg))
	}
	if w.NumOfPkgBulky > 0 {
		p = append(p, fmt.Sprintf("  • Kiện cồng kềnh: %d", w.NumOfPkgBulky))
	}
	if w.NumOfPkgFwd > 0 {
		p = append(p, fmt.Sprintf("  • Bao chuyển tiếp: %d", w.NumOfPkgFwd))
	}
	return strings.Join(p, "\n")
}

func cargoLine(it Transport) string {
	return pkgLine(it.WillDropOff) + extraLines(it)
}

// cargoUp: xe CHƯA đến kho → "📦 Số kiện: …" (CẦN NHẬN chỉ dùng khi xe đã vào kho).
func cargoUp(it Transport) string {
	return pkgBlock(it.WillDropOff, "📦 Số kiện: ", "   ") + extraLines(it)
}

// extraLines: dễ vỡ (GHN đếm riêng, không cộng vào tổng) + nhóm hàng.
func extraLines(it Transport) string {
	if g := groupLine(it); g != "" {
		return "\n" + g
	}
	return ""
}

// groupLine: nhóm hàng của chuyến, như cột "Nhóm hàng" trên web.
func groupLine(it Transport) string {
	clean := func(in []string) []string {
		var out []string
		for _, x := range in {
			if !blank(x) {
				out = append(out, esc(strings.TrimSpace(x)))
			}
		}
		return out
	}
	if ex := clean(it.ExcludeSortGroupCodes); len(ex) > 0 {
		return "🏷 Ngoại trừ nhóm: " + strings.Join(ex, ", ")
	}
	if in := clean(it.IncludeSortGroupCodes); len(in) > 0 {
		return "🏷 Thuộc nhóm: " + strings.Join(in, ", ")
	}
	return ""
}

// etaLeft: "còn 40 phút" / "còn 1 giờ 5 phút" / "trễ 15 phút" so với giờ dự kiến.
func etaLeft(iso string, now time.Time) string {
	eta, ok := parseISO(iso)
	if !ok {
		return ""
	}
	diff := int(eta.Sub(now).Round(time.Minute).Minutes())
	if diff == 0 {
		return "sắp tới nơi"
	}
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	txt := fmt.Sprintf("%d phút", abs%60)
	if h := abs / 60; h > 0 {
		txt = fmt.Sprintf("%d giờ", h)
		if abs%60 > 0 {
			txt += fmt.Sprintf(" %d phút", abs%60)
		}
	}
	if diff > 0 {
		return "còn " + txt
	}
	return "trễ " + txt
}

// etaShort: dạng gọn cho danh sách: "40'", "1h05", "trễ 15'".
func etaShort(iso string, now time.Time) string {
	eta, ok := parseISO(iso)
	if !ok {
		return ""
	}
	diff := int(eta.Sub(now).Round(time.Minute).Minutes())
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	txt := fmt.Sprintf("%d'", abs)
	if abs >= 60 {
		txt = fmt.Sprintf("%dh%02d", abs/60, abs%60)
	}
	if diff < 0 {
		return "trễ " + txt
	}
	return txt
}

// firstMsg: lần đầu thấy chuyến trong "Sắp đến kho" (kể cả 0 kiện).
func firstMsg(it Transport) string { return firstMsgAt(it, time.Now()) }

func firstMsgAt(it Transport, now time.Time) string { return firstMsgNote(it, now, "") }

// firstMsgNote: tin 🔵 + dòng ghi chú (vd. "➕ XE TĂNG CƯỜNG…") ngay dưới giờ dự kiến.
func firstMsgNote(it Transport, now time.Time, note string) string {
	head := "🔵 <b>XE SẮP ĐẾN KHO</b>\n"
	if note != "" {
		head = "🔵 <b>XE TĂNG CƯỜNG SẮP ĐẾN KHO</b>\n"
		note += "\n"
	}
	return head +
		tripHead(it) + "\n" +
		etaBlock(it, now) + "\n" +
		note +
		driverLine(it) + "\n" +
		cargoUp(it)
}

// etaBlock: "🕐 Dự kiến đến: …" + dòng "⏳ Còn … / Đã trễ …".
func etaBlock(it Transport, now time.Time) string {
	out := "🕐 Dự kiến đến: <b>" + fmtTime(it.ExpectedArrivalTime) + "</b>"
	if l := leftShort(it.ExpectedArrivalTime, now); l != "" {
		out += " · " + l
	}
	return out
}

// pkgInline: "Bao cần rã 2 · Kiện cồng kềnh 19" (bỏ loại = 0); "" nếu chưa có kiện.
func pkgInline(w WillDropOff) string {
	var p []string
	if w.NumOfPkg > 0 {
		p = append(p, fmt.Sprintf("Bao cần rã %d", w.NumOfPkg))
	}
	if w.NumOfPkgBulky > 0 {
		p = append(p, fmt.Sprintf("Cồng kềnh %d", w.NumOfPkgBulky))
	}
	if w.NumOfPkgFwd > 0 {
		p = append(p, fmt.Sprintf("Chuyển tiếp %d", w.NumOfPkgFwd))
	}
	if w.NumOfPkgFragile > 0 {
		p = append(p, fmt.Sprintf("⚠️ dễ vỡ %d", w.NumOfPkgFragile))
	}
	return strings.Join(p, " · ")
}

// sumPkg: cộng kiện của cả danh sách.
func sumPkg(list []Transport) WillDropOff {
	var s WillDropOff
	for _, it := range list {
		s.NumOfPkg += it.WillDropOff.NumOfPkg
		s.NumOfPkgBulky += it.WillDropOff.NumOfPkgBulky
		s.NumOfPkgFwd += it.WillDropOff.NumOfPkgFwd
		s.NumOfPkgFragile += it.WillDropOff.NumOfPkgFragile
	}
	return s
}

// ---------------------------------------------------------------- khối 1 xe trong danh sách
// Giờ đứng đầu (đồng hồ đúng giờ), mã + tuyến, kiện — các xe cách nhau 1 dòng trống.
//
//   🕕 06:25 · còn 1h22p
//   🚚 E261127I33DMH8B · QB_HU_DN_01
//   📦 2 kiện — Bao cần rã 2

var clockFaces = []string{"🕛", "🕐", "🕑", "🕒", "🕓", "🕔", "🕕", "🕖", "🕗", "🕘", "🕙", "🕚"}
var clockHalf = []string{"🕧", "🕜", "🕝", "🕞", "🕟", "🕠", "🕡", "🕢", "🕣", "🕤", "🕥", "🕦"}

// clockOf: biểu tượng đồng hồ gần giờ đó nhất.
func clockOf(iso string) string {
	t, ok := parseISO(iso)
	if !ok {
		return "🕐"
	}
	t = t.Local()
	h, m := t.Hour()%12, t.Minute()
	switch {
	case m < 15:
		return clockFaces[h]
	case m < 45:
		return clockHalf[h]
	}
	return clockFaces[(h+1)%12]
}

// shortDur: 82 → "1h22p", 52 → "52p", 120 → "2h".
func shortDur(min int) string {
	if min < 60 {
		return strconv.Itoa(min) + "p"
	}
	s := strconv.Itoa(min/60) + "h"
	if min%60 > 0 {
		s += fmt.Sprintf("%02dp", min%60)
	}
	return s
}

// leftShort: "còn 1h22p" / "⏰ trễ 45p" / "sắp tới".
func leftShort(iso string, now time.Time) string {
	eta, ok := parseISO(iso)
	if !ok {
		return ""
	}
	d := int(eta.Sub(now).Round(time.Minute).Minutes())
	switch {
	case d > 0:
		return "còn " + shortDur(d)
	case d < 0:
		return "⏰ trễ " + shortDur(-d)
	}
	return "sắp tới"
}

func codeLine(it Transport) string {
	l := "     " + esc(it.PartnerTransportationCode)
	if !blank(it.RouteScheduleName) {
		l += " · " + esc(it.RouteScheduleName)
	}
	return l
}

// pkgLine: "📦 15 kiện — Bao cần rã 12 · Kiện cồng kềnh 3" / "📦 chưa có kiện".
func pkgLine(w WillDropOff) string {
	return pkgBlock(w, "📦 CẦN NHẬN: ", "   ")
}

// pkgBlock: phần anh em cần nhất — tổng kiện rồi MỖI LOẠI MỘT DÒNG, số in đậm.
//
//	📦 CẦN NHẬN: 163 kiện
//	   • Bao cần rã: 31
//	   • Cồng kềnh: 132
func pkgBlock(w WillDropOff, head, ind string) string {
	n := totalPkg(w)
	if n == 0 && w.NumOfPkgFragile == 0 {
		return head + "chưa có kiện"
	}
	b := head + "<b>" + strconv.Itoa(n) + "</b> kiện"
	for _, l := range pkgRows(w) {
		b += "\n" + ind + l
	}
	return b
}

func pkgRows(w WillDropOff) []string {
	var r []string
	if w.NumOfPkg > 0 {
		r = append(r, "• Bao cần rã: <b>"+strconv.Itoa(w.NumOfPkg)+"</b>")
	}
	if w.NumOfPkgBulky > 0 {
		r = append(r, "• Cồng kềnh: <b>"+strconv.Itoa(w.NumOfPkgBulky)+"</b>")
	}
	if w.NumOfPkgFwd > 0 {
		r = append(r, "• Bao chuyển tiếp: <b>"+strconv.Itoa(w.NumOfPkgFwd)+"</b>")
	}
	if w.NumOfPkgFragile > 0 {
		r = append(r, "• ⚠️ Dễ vỡ: <b>"+strconv.Itoa(w.NumOfPkgFragile)+"</b>")
	}
	return r
}

// pkgOnlyChanged: chỉ những loại có đổi số, "cũ → mới".
func pkgOnlyChanged(o, n WillDropOff) []string {
	var r []string
	row := func(label string, a, b int) {
		if a != b {
			r = append(r, fmt.Sprintf("• %s: %d → <b>%d</b>", label, a, b))
		}
	}
	row("Bao cần rã", o.NumOfPkg, n.NumOfPkg)
	row("Cồng kềnh", o.NumOfPkgBulky, n.NumOfPkgBulky)
	row("Bao chuyển tiếp", o.NumOfPkgFwd, n.NumOfPkgFwd)
	row("⚠️ Dễ vỡ", o.NumOfPkgFragile, n.NumOfPkgFragile)
	return r
}

func changeHead(o, n WillDropOff) string {
	a, b := totalPkg(o), totalPkg(n)
	t := fmt.Sprintf("%d → <b>%d</b> kiện", a, b)
	if d := b - a; d > 0 {
		t += fmt.Sprintf(" (+%d)", d)
	} else if d < 0 {
		t += fmt.Sprintf(" (%d)", d)
	}
	return t
}

// otherPkg: dòng chi tiết gọn cho danh sách nhiều xe, số nào cũng in đậm:
// "📦 Bao rã 8 · Cồng kềnh 1 · Chuyển tiếp 5 · ⚠️ dễ vỡ 1".
func otherPkg(w WillDropOff) string {
	var p []string
	add := func(label string, v int) {
		if v > 0 {
			p = append(p, label+" <b>"+strconv.Itoa(v)+"</b>")
		}
	}
	add("Bao rã", w.NumOfPkg)
	add("Cồng kềnh", w.NumOfPkgBulky)
	add("Chuyển tiếp", w.NumOfPkgFwd)
	add("⚠️ dễ vỡ", w.NumOfPkgFragile)
	if len(p) == 0 {
		return ""
	}
	return "📦 " + strings.Join(p, " · ")
}

// upBlock: xe sắp đến.
func upBlock(it Transport, now time.Time, note string) string {
	t := clockOf(it.ExpectedArrivalTime) + " <b>" + fmtTimeShort(it.ExpectedArrivalTime) + "</b>"
	if l := leftShort(it.ExpectedArrivalTime, now); l != "" {
		t += " · " + l
	}
	t += " · " + kienShort(it.WillDropOff)
	b := t + "\n" + codeLine(it) + pkgExtra(it.WillDropOff)
	if note != "" {
		b += "\n     " + note
	}
	return b + "\n"
}

// inBlock: xe đã vào kho (kèm trễ bao lâu, tình trạng bàn giao nếu cần).
func inBlock(it Transport, withStatus bool) string {
	t := "🟠 <b>" + fmtTimeShort(it.ArrivalTime) + "</b>"
	if a, ok1 := parseISO(it.ArrivalTime); ok1 {
		if e, ok2 := parseISO(it.ExpectedArrivalTime); ok2 {
			if d := int(a.Sub(e).Round(time.Minute).Minutes()); d >= 5 {
				t += " · trễ " + shortDur(d)
			}
		}
	}
	t += " · " + kienShort(it.WillDropOff)
	if withStatus {
		if st := statusVi(it.StopSessionStatus); st != "-" {
			t += " · " + esc(st)
		}
	}
	return t + "\n" + codeLine(it) + pkgExtra(it.WillDropOff) + "\n"
}

// kienShort: "<b>163</b> kiện" / "chưa có kiện".
func kienShort(w WillDropOff) string {
	if n := totalPkg(w); n > 0 {
		return "<b>" + strconv.Itoa(n) + "</b> kiện"
	}
	return "chưa có kiện"
}

// pkgExtra: dòng 📦 chi tiết từng loại (danh sách nhiều xe).
func pkgExtra(w WillDropOff) string {
	if x := otherPkg(w); x != "" {
		return "\n     " + x
	}
	return ""
}

// blocksTotal: dòng tổng chỉ khi từ 2 xe có kiện trở lên (1 xe thì trùng dòng của xe đó).
func blocksTotal(list []Transport) string {
	with := 0
	for _, it := range list {
		if totalPkg(it.WillDropOff) > 0 {
			with++
		}
	}
	if with < 2 {
		return ""
	}
	return totalLine(list)
}

// listHead: "🔵 Sắp đến kho: 4 xe · 21 kiện" + dòng chi tiết loại kiện.
func listHead(icon, label string, list []Transport) string {
	w := sumPkg(list)
	line := fmt.Sprintf("%s %s: <b>%d</b> xe", icon, label, len(list))
	if n := totalPkg(w); n > 0 {
		line += fmt.Sprintf(" · <b>%d</b> kiện\n   📦 %s", n, pkgInline(w))
	}
	return line + "\n"
}

// listItemPkg: như listItem, thêm dòng 📦 chi tiết loại kiện khi xe đã có kiện.
func listItemPkg(it Transport, detail string) string {
	s := listItem(it, detail)
	if d := pkgInline(it.WillDropOff); d != "" {
		s += "   📦 " + d + "\n"
	}
	return s
}

// listItem: một xe trong tin gộp — 2 dòng: mã + tuyến, rồi chi tiết.
func listItem(it Transport, detail string) string {
	line := "• <b>" + esc(it.PartnerTransportationCode) + "</b>"
	if !blank(it.RouteScheduleName) {
		line += " — " + esc(it.RouteScheduleName)
	}
	return line + "\n   " + detail + "\n"
}

// upDetail: "Dự kiến đến 17:19 (còn 40 phút) · 14 kiện" / "(⏰ trễ 45 phút)".
func upDetail(it Transport, now time.Time) string {
	d := "Dự kiến đến " + fmtTimeShort(it.ExpectedArrivalTime)
	if l := etaLeft(it.ExpectedArrivalTime, now); l != "" {
		if strings.HasPrefix(l, "trễ ") {
			d += " (⏰ " + l + ")"
		} else {
			d += " (" + l + ")"
		}
	}
	return d + " · " + strconv.Itoa(totalPkg(it.WillDropOff)) + " kiện"
}

// inDetail: "Đến kho lúc 16:39 (trễ 15 phút) · 15 kiện · Chưa bàn giao".
func inDetail(it Transport, withStatus bool) string {
	d := "Đến kho lúc " + fmtTimeShort(it.ArrivalTime)
	if lt := lateText(it); strings.HasPrefix(lt, "Đến trễ") {
		d += " (" + esc(strings.ToLower(strings.TrimPrefix(lt, "Đến "))) + ")"
	}
	d += " · " + strconv.Itoa(totalPkg(it.WillDropOff)) + " kiện"
	if withStatus {
		if st := statusVi(it.StopSessionStatus); st != "-" {
			d += " · " + esc(st)
		}
	}
	return d
}

// totalLine: "📦 Tổng cần nhận: 60 kiện (Bao cần rã 48 · Kiện cồng kềnh 12)".
func totalLine(list []Transport) string {
	w := sumPkg(list)
	t := "📦 Tổng cần nhận: <b>" + strconv.Itoa(totalPkg(w)) + "</b> kiện"
	if p := pkgInline(w); p != "" {
		t += "\n   " + p
	}
	return t
}

// newTripsMsg: nhiều chuyến cùng xuất hiện trong một vòng quét → một tin.
func newTripsMsg(list []Transport) string { return newTripsMsgAt(list, time.Now()) }

func newTripsMsgAt(list []Transport, now time.Time) string { return newTripsMsgNote(list, now, nil) }

func newTripsMsgNote(list []Transport, now time.Time, notes map[string]string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🔵 <b>%d XE MỚI SẮP ĐẾN KHO</b>", len(list)) + sumKien(list) + "\n")
	for i, it := range list {
		if i >= 8 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		b.WriteString(bulletUp(it, now, notes[it.PartnerTransportationCode], len(list) == 1))
	}
	return strings.TrimRight(b.String(), "\n")
}

// headTotal: " · 208 kiện" gắn vào tiêu đề khi từ 2 xe có kiện (1 xe thì trùng dòng của xe đó).
func headTotal(list []Transport) string {
	with := 0
	for _, it := range list {
		if totalPkg(it.WillDropOff) > 0 {
			with++
		}
	}
	if with < 2 {
		return ""
	}
	return " · " + strconv.Itoa(totalPkg(sumPkg(list))) + " kiện"
}

// Tăng mạnh: thêm ≥ 50 kiện, hoặc thêm ≥ 30 kiện cồng kềnh → tin 🔄 có chuông + tiêu đề nổi bật.
const (
	surgePkgUp   = 50
	surgeBulkyUp = 30
)

func bigIncrease(oldSig, newSig string) bool {
	o, n := sigToPkg(oldSig), sigToPkg(newSig)
	return totalPkg(n)-totalPkg(o) >= surgePkgUp || n.NumOfPkgBulky-o.NumOfPkgBulky >= surgeBulkyUp
}

func anyBigIncrease(list []pkgChange) bool {
	for _, c := range list {
		if bigIncrease(c.Old, c.New) {
			return true
		}
	}
	return false
}

// updatesMsg: nhiều chuyến đổi số kiện trong cùng vòng quét → một tin.
func updatesMsg(list []pkgChange) string {
	var b strings.Builder
	if anyBigIncrease(list) {
		b.WriteString(fmt.Sprintf("🔄 <b>TĂNG MẠNH SỐ KIỆN — %d CHUYẾN ĐỔI</b>\n", len(list)))
	} else {
		b.WriteString(fmt.Sprintf("🔄 <b>CẬP NHẬT SỐ KIỆN — %d CHUYẾN</b>\n", len(list)))
	}
	for i, c := range list {
		if i >= 10 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		b.WriteString(bulletChange(c.It, sigToPkg(c.Old), sigToPkg(c.New), bigIncrease(c.Old, c.New), len(list) == 1))
	}
	return strings.TrimRight(b.String(), "\n")
}

// updateMsg: số kiện thay đổi (báo mỗi lần đổi, tới khi xe vào kho). Tăng mạnh → tiêu đề nổi bật.
func updateMsg(it Transport, oldSig, newSig string) string {
	o, nw := sigToPkg(oldSig), sigToPkg(newSig)
	head := "🔄 <b>CẬP NHẬT SỐ KIỆN</b>\n"
	if bigIncrease(oldSig, newSig) {
		head = fmt.Sprintf("🔄 <b>TĂNG MẠNH SỐ KIỆN (+%d)</b>\n", totalPkg(nw)-totalPkg(o))
	}
	body := "📦 Thay đổi:"
	for _, r := range pkgOnlyChanged(o, nw) {
		body += "\n   " + r
	}
	body += "\n📦 Tổng số kiện: " + changeHead(o, nw)
	return head + tripHead(it) + "\n" + etaBlock(it, time.Now()) + "\n" + driverLine(it) + "\n" + body
}

// etaParen: " (còn 40 phút)" / " (đã trễ 45 phút)".
func etaParen(iso string) string {
	l := etaLeft(iso, time.Now())
	if l == "" {
		return ""
	}
	if strings.HasPrefix(l, "trễ ") {
		return " (đã " + l + ")"
	}
	return " (" + l + ")"
}

// arrivedMsg: xe đã vào kho — chốt, không báo nữa.
func arrivedMsg(it Transport) string {
	t := "🕐 <b>" + clockShort(it.ArrivalTime) + "</b>"
	if a, ok1 := parseISO(it.ArrivalTime); ok1 {
		if e, ok2 := parseISO(it.ExpectedArrivalTime); ok2 {
			switch d := int(a.Sub(e).Round(time.Minute).Minutes()); {
			case d >= 5:
				t += " · trễ " + shortDur(d)
			case d <= -5:
				t += " · sớm " + shortDur(-d)
			}
		}
	}
	lines := []string{"🟠 <b>XE ĐÃ ĐẾN KHO" + titleKien(it.WillDropOff) + "</b>", tripShort(it), t}
	if who := stuckWho(it); who != "" {
		lines = append(lines, who)
	}
	lines = append(lines, kindsLine(it.WillDropOff)+extraLines(it))
	msg := strings.Join(lines, "\n")
	if st := statusVi(it.StopSessionStatus); st != "-" {
		msg += "\n📋 " + esc(st) // dòng cuối: bàn giao xong thì withDone thay bằng ✅
	}
	return msg
}

// tripShort: 1 dòng "🚚 QB_HU_DN_01 (E261211LTSSJF5V)"; chưa có tuyến → "🚚 E261214QBE2VF7N · Lấy".
func tripShort(it Transport) string {
	code := "<b>" + esc(strings.TrimSpace(it.PartnerTransportationCode)) + "</b>"
	if !blank(it.RouteScheduleName) {
		return "🚚 <b>" + esc(strings.TrimSpace(it.RouteScheduleName)) + "</b> (" + esc(strings.TrimSpace(it.PartnerTransportationCode)) + ")"
	}
	if t := typeOpsVi(it.TypeOps); t != "-" {
		return "🚚 " + code + " · " + esc(t)
	}
	return "🚚 " + code
}

// kindsLine: các loại kiện trên 1 dòng (tổng đã ở tiêu đề): "📦 Bao 17 · cồng kềnh 187".
// Chỉ 1 loại thì ghi tên loại đó; 0 kiện → "📦 Chưa có kiện".
func kindsLine(w WillDropOff) string {
	var p []string
	for _, r := range []struct {
		label string
		v     int
	}{{"bao", w.NumOfPkg}, {"cồng kềnh", w.NumOfPkgBulky}, {"chuyển tiếp", w.NumOfPkgFwd}, {"⚠️ dễ vỡ", w.NumOfPkgFragile}} {
		if r.v > 0 {
			p = append(p, fmt.Sprintf("%s <b>%d</b>", r.label, r.v))
		}
	}
	if len(p) == 0 {
		return "📦 Chưa có kiện"
	}
	s := strings.Join(p, " · ")
	return "📦 " + strings.ToUpper(s[:1]) + s[1:]
}

// startMsg: tin duy nhất khi mới bật theo dõi (chưa có dữ liệu cũ).
func startMsg(cfg Config, arr, up []Transport) string {
	msg := "👀 <b>BẮT ĐẦU THEO DÕI</b>\n" +
		"🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n" +
		fmt.Sprintf("🟠 Trong kho: <b>%d</b> • 🔵 Sắp đến: <b>%d</b>\n", len(arr), len(up))
	msg += "Mỗi chuyến: báo lần đầu khi xuất hiện → báo khi số kiện đổi → dừng khi xe vào kho."
	return msg
}

// resumeMsg: bật lại khi còn dữ liệu cũ → các tin bù đi ngay sau tin này.
func resumeMsg(cfg Config, last time.Time, n int, arr, up []Transport) string {
	msg := "▶️ <b>TIẾP TỤC THEO DÕI</b>\n" +
		"🏭 Kho: <code>" + esc(cfg.LocationID) + "</code> • quét lần cuối " + last.Format("02/01 15:04") + "\n" +
		fmt.Sprintf("🟠 Trong kho: <b>%d</b> • 🔵 Sắp đến: <b>%d</b>\n", len(arr), len(up))
	if n > 0 {
		msg += fmt.Sprintf("Bù %d tin thay đổi trong lúc tắt ↓", n)
	} else {
		msg += "Không có thay đổi trong lúc tắt."
	}
	return msg
}

// resumeQuietMsg: sau khi cài bản mới mà không có thay đổi → chỉ báo chủ app 1 dòng.
func resumeQuietMsg(arr, up []Transport) string {
	return fmt.Sprintf("▶️ v%s đã chạy, tiếp tục theo dõi · 🟠 Trong kho: <b>%d</b> · 🔵 Sắp đến: <b>%d</b>", version, len(arr), len(up))
}

// arrivedListMsg: nhiều xe vào kho cùng vòng (thường là sáng ra, bù đêm) → 1 tin.
func arrivedListMsg(list []Transport) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🟠 <b>%d XE ĐÃ ĐẾN KHO</b>", len(list)) + sumKien(list) + "\n")
	for i, it := range list {
		if i >= 15 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-15))
			break
		}
		b.WriteString(bulletInS(it, false, len(list) == 1))
	}
	return strings.TrimRight(b.String(), "\n")
}

// lateBy: "45 phút" / "1 giờ 10 phút" xe đã trễ.
func lateBy(it Transport, now time.Time) string {
	l := etaLeft(it.ExpectedArrivalTime, now)
	return strings.TrimPrefix(l, "trễ ")
}

// shiftTitle: "🕐 BẮT ĐẦU CA 1 · 05–08h" (không xác định được số ca thì ghi khung giờ).
func shiftTitle(cfg Config, name string) string {
	for i, sh := range parseShifts(cfg.shiftsRaw()) {
		if sh.Name == name {
			return fmt.Sprintf("🕐 <b>BẮT ĐẦU CA %d</b> · %s", i+1, shiftShort(sh.Start, sh.End))
		}
	}
	return "🕐 <b>BẮT ĐẦU CA " + esc(name) + "</b>"
}

// lateShort: số phút xe đã quá giờ dự kiến, viết gọn "45p" / "1h10p" ("" nếu không rõ).
func lateShort(it Transport, now time.Time) string {
	eta, ok := parseISO(it.ExpectedArrivalTime)
	if !ok || !now.After(eta) {
		return ""
	}
	return shortDur(int(now.Sub(eta).Round(time.Minute).Minutes()))
}

// lateMsg: xe quá giờ dự kiến mà chưa vào kho — báo 1 lần, gọn như tin xe đến:
//
//	⏰ XE TRỄ 45p · CHƯA VÀO KHO
//	🚚 QB_HU_01 (E2612123SVRLY6F)
//	🕐 Dự kiến 06:25
//	👤 Tên · 📞 số
//	📦 164 kiện · bao 16 · cồng kềnh 148
//	📍 Xem xe đang ở đâu
func lateMsg(it Transport, now time.Time, mapURL string) string {
	title := "⏰ <b>XE TRỄ"
	if l := lateShort(it, now); l != "" {
		title += " " + l
	}
	lines := []string{title + " · CHƯA VÀO KHO</b>", tripShort(it), "🕐 Dự kiến " + clockShortAt(it.ExpectedArrivalTime, now)}
	if who := stuckWho(it); who != "" {
		lines = append(lines, who)
	}
	lines = append(lines, stuckCargo(it.WillDropOff)+extraLines(it))
	if mapURL != "" {
		lines = append(lines, "📍 <a href=\""+esc(mapURL)+"\">Xem xe đang ở đâu</a>")
	}
	return strings.Join(lines, "\n")
}

// lateListMsg: nhiều xe trễ — mỗi xe 2 dòng: "• 06:25 QB_HU_01 · 164 kiện" / "  mã · trễ 45p · 📞 số · 📍".
func lateListMsg(list []Transport, now time.Time, maps map[string]string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("⏰ <b>%d XE TRỄ · CHƯA VÀO KHO</b>\n", len(list)))
	for i, it := range list {
		if i >= 10 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		var tail []string
		if l := lateShort(it, now); l != "" {
			tail = append(tail, "trễ "+l)
		}
		if !blank(it.DriverPhone) {
			tail = append(tail, "📞 "+phoneLink(it.DriverPhone))
		}
		if u := maps[it.PartnerTransportationCode]; u != "" {
			tail = append(tail, "<a href=\""+esc(u)+"\">📍</a>")
		}
		b.WriteString(bulletLines(fmtTimeShort(it.ExpectedArrivalTime), it, it.WillDropOff, tail))
	}
	return strings.TrimRight(b.String(), "\n")
}

// fullDay: khung theo dõi cả ngày (không có lúc "hết khung").
func fullDay(cfg Config) bool {
	from, to := hhmmToMin(cfg.watchFrom()), hhmmToMin(cfg.watchTo())
	if from < 0 || to < 0 || from == to {
		return true
	}
	span := to - from
	if span < 0 {
		span += 24 * 60
	}
	return span >= 24*60-30 // vd. 00:00–23:59
}

// summaryDue: lúc gửi 📊. Bình thường = vừa ra khỏi khung giờ.
// Khung cả ngày thì gửi khi qua ngày mới; phòng hờ: phiên kéo dài quá 20 giờ.
func summaryDue(cfg Config, d DayStats, now time.Time, inWindow bool) bool {
	if !d.Pending || d.From == 0 {
		return false
	}
	from := time.UnixMilli(d.From)
	if !inWindow && !fullDay(cfg) {
		return true
	}
	if fullDay(cfg) && from.YearDay() != now.YearDay() {
		return true
	}
	return now.Sub(from) > 20*time.Hour
}

// shiftMsg: tóm tắt đầu ca — lặp lại mỗi ca.
func shiftMsg(cfg Config, name string, arr, up []Transport) string {
	return shiftMsgHeld(cfg, name, arr, up, nil, nil)
}

// shiftMsgHeld: tin đầu ca kèm việc dồn lại từ ca trước — 🆕 xe mới thêm, ❌ chuyến huỷ.
func shiftMsgHeld(cfg Config, name string, arr, up []Transport, fresh map[string]bool, gone []heldGone) string {
	var b strings.Builder
	b.WriteString(shiftTitle(cfg, name) + "\n")
	if sv := surgeSummary(cfg, time.Now()); sv != "" {
		b.WriteString(sv + "\n")
	}
	b.WriteString(shiftBlocksHeld(arr, up, name, 6, 8, time.Now(), fresh))
	b.WriteString(goneHeldLines(gone))
	return strings.TrimRight(b.String(), "\n")
}

// xeBlocks: phần "đang trong kho" + "sắp đến" dùng chung cho tin đầu ca và /xe.
func xeBlocks(arr, up []Transport, maxArr, maxUp int, now time.Time) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("\n🟠 <b>Trong kho: %d xe</b>", len(arr)) + sumText(arr) + "\n")
	for i, it := range arr {
		if i >= maxArr {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(arr)-i))
			break
		}
		b.WriteString(inBlock(it, true))
	}
	b.WriteString(fmt.Sprintf("\n🔵 <b>Sắp đến: %d xe</b>", len(up)) + sumText(up) + "\n")
	for i, it := range up {
		if i >= maxUp {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(up)-i))
			break
		}
		b.WriteString(upBlock(it, now, ""))
	}
	return b.String()
}

func sumText(list []Transport) string {
	if n := totalPkg(sumPkg(list)); n > 0 {
		return " · " + strconv.Itoa(n) + " kiện"
	}
	return ""
}

// phoneLink: SĐT bấm gọi được trên mọi máy (thẻ tel:, Telegram hiện thành liên kết gọi điện).
func phoneLink(p string) string {
	p = strings.TrimSpace(p)
	var d strings.Builder
	for _, r := range p {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	n := d.String()
	switch {
	case len(n) < 8 || len(n) > 13:
		return esc(p)
	case strings.HasPrefix(p, "+"):
		n = "+" + n
	case strings.HasPrefix(n, "84") && len(n) >= 11:
		n = "+" + n
	case strings.HasPrefix(n, "0"):
		n = "+84" + n[1:]
	}
	return `<a href="tel:` + n + `">` + esc(p) + `</a>`
}

// titleKien: " · 155 kiện" trên dòng tiêu đề (xe chưa có kiện thì thôi).
func titleKien(w WillDropOff) string {
	if n := totalPkg(w); n > 0 {
		return fmt.Sprintf(" · %d KIỆN", n)
	}
	return ""
}
