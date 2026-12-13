package main

// 🧹 Tin gọn (2.54): mỗi xe ít tin nhất có thể mà không mất thông tin.
//   • đổi số kiện → 1 dòng (tài xế, SĐT, biển số đã có trong tin xe đến)
//   • đầu ca → chỉ kể xe trong ca, xe ca sau gom 1 dòng giờ đến
//   • bàn giao xong → sửa tin xe đến; chỉ gửi dòng riêng khi không còn tin để sửa
// Lõi thuần: changeLine, changesMsg, shiftWindow, splitByShift, laterLine.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	shiftLaterShow = 4 // dòng "xe ca sau" kể tối đa bấy nhiêu giờ đến
	changeListMax  = 10
)

// tripName: tên 1 xe trong tin gọn — mã chuyến ĐẦY ĐỦ + tuyến: "E261207HMBCLK14 — QB_HU_DN_01".
func tripName(it Transport) string {
	code := "<b>" + esc(strings.TrimSpace(it.PartnerTransportationCode)) + "</b>"
	if !blank(it.RouteScheduleName) {
		return code + " — " + esc(it.RouteScheduleName)
	}
	return code
}

// changeLine: 2 dòng —
//
//	🚚 QB_HU_DN_01 (…AC8M) · dự kiến 06:25 (còn 41p)
//	📦 7 → 187 kiện (+180) · bao 26 · kềnh 161
func changeLine(it Transport, o, n WillDropOff, now time.Time) string {
	head := "🚚 " + tripName(it)
	if !blank(it.ExpectedArrivalTime) {
		head += " · dự kiến " + fmtTimeShort(it.ExpectedArrivalTime)
		if eta, ok := parseISO(it.ExpectedArrivalTime); ok && eta.Sub(now) <= classicSoonMin*time.Minute { // "(còn …)" chỉ khi sắp tới
			if l := leftShort(it.ExpectedArrivalTime, now); l != "" {
				head += " (" + l + ")"
			}
		}
	}
	p := []string{"📦 " + changeHead(o, n)}
	if n.NumOfPkg > 0 {
		p = append(p, "bao "+strconv.Itoa(n.NumOfPkg))
	}
	if n.NumOfPkgBulky > 0 {
		p = append(p, "kềnh "+strconv.Itoa(n.NumOfPkgBulky))
	}
	if n.NumOfPkgFwd > 0 {
		p = append(p, "ctiếp "+strconv.Itoa(n.NumOfPkgFwd))
	}
	if n.NumOfPkgFragile > 0 {
		p = append(p, "⚠️ vỡ "+strconv.Itoa(n.NumOfPkgFragile))
	}
	return head + "\n" + strings.Join(p, " · ")
}

// changeCard: tin 1 xe đổi số kiện — cùng kiểu với tin xe đến kho, mỗi ý 1 dòng ngắn (không bị xuống dòng giữa chừng):
//
//	🔄 TĂNG 34 KIỆN
//	🚚 QB_HU_01 (…0I6J)
//	🕐 Dự kiến 13:15 · còn 40p
//	📦 Tổng: 4 → 38 kiện
//	   • Bao cần rã: 18
//	   • Cồng kềnh: 20
func changeCard(it Transport, o, n WillDropOff, big bool, now time.Time) string {
	d := totalPkg(n) - totalPkg(o)
	title := fmt.Sprintf("🔄 <b>TĂNG %d KIỆN</b>", d)
	switch {
	case big:
		title = fmt.Sprintf("🔥 <b>TĂNG MẠNH %d KIỆN</b>", d)
	case d < 0:
		title = fmt.Sprintf("🔄 <b>GIẢM %d KIỆN</b>", -d)
	case d == 0:
		title = "🔄 <b>ĐỔI LOẠI KIỆN</b>"
	}
	l := []string{title, tripHead(it)} // mã chuyến đầy đủ + tuyến, như tin xe đến kho
	if !blank(it.ExpectedArrivalTime) {
		when := "🕐 Dự kiến <b>" + fmtTimeShort(it.ExpectedArrivalTime) + "</b>"
		if eta, ok := parseISO(it.ExpectedArrivalTime); ok && eta.Sub(now) <= classicSoonMin*time.Minute {
			if left := leftShort(it.ExpectedArrivalTime, now); left != "" {
				when += " · " + left
			}
		}
		l = append(l, when)
	}
	l = append(l, fmt.Sprintf("📦 Tổng: %d → <b>%d</b> kiện", totalPkg(o), totalPkg(n)))
	for _, r := range pkgRows(n) {
		l = append(l, "   "+r)
	}
	return strings.Join(l, "\n")
}

// changesMsg: 1 hoặc nhiều xe đổi số kiện → 1 tin gọn. Tăng mạnh → dòng tiêu đề nổi bật.
func changesMsg(list []pkgChange, now time.Time) string {
	if len(list) == 0 {
		return ""
	}
	big := anyBigIncrease(list)
	if len(list) == 1 {
		c := list[0]
		return changeCard(c.It, sigToPkg(c.Old), sigToPkg(c.New), big, now)
	}
	var b strings.Builder
	if big {
		b.WriteString(fmt.Sprintf("🔄 <b>TĂNG MẠNH SỐ KIỆN · %d XE</b>\n", len(list)))
	} else {
		b.WriteString(fmt.Sprintf("🔄 <b>%d XE ĐỔI SỐ KIỆN</b>\n", len(list)))
	}
	for i, c := range list {
		if i >= changeListMax {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(list)-i))
			break
		}
		line := changeLine(c.It, sigToPkg(c.Old), sigToPkg(c.New), now)
		if bigIncrease(c.Old, c.New) {
			line = strings.Replace(line, "📦 ", "📦 ⬆️ ", 1)
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// shiftWindow: "11:00-14:00" → giờ kết thúc ca hôm nay (qua đêm thì sang ngày sau). ok=false: tên ca lạ.
func shiftWindow(name string, now time.Time) (time.Time, bool) {
	parts := strings.Split(strings.ReplaceAll(name, "–", "-"), "-")
	if len(parts) != 2 {
		return time.Time{}, false
	}
	hm := func(s string) (int, bool) {
		t, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return 0, false
		}
		return t.Hour()*60 + t.Minute(), true
	}
	a, ok1 := hm(parts[0])
	z, ok2 := hm(parts[1])
	if !ok1 || !ok2 {
		return time.Time{}, false
	}
	end := dayStart(now).Add(time.Duration(z) * time.Minute)
	if z <= a { // ca qua đêm
		if now.Hour()*60+now.Minute() >= a {
			end = end.AddDate(0, 0, 1)
		}
	}
	return end, true
}

// splitByShift: xe sắp đến trong ca (dự kiến trước giờ hết ca, kể cả xe đang trễ) và xe ca sau.
func splitByShift(up []Transport, end time.Time) (in, later []Transport) {
	for _, it := range up {
		if eta, ok := parseISO(it.ExpectedArrivalTime); ok && !eta.Before(end) {
			later = append(later, it)
			continue
		}
		in = append(in, it)
	}
	return in, later
}

// laterLine: "+3 xe ca sau (13:15, 19:30, 19:50)".
func laterLine(later []Transport) string {
	if len(later) == 0 {
		return ""
	}
	var t []string
	for i, it := range sortedByETA(later) {
		if i >= shiftLaterShow {
			t = append(t, "…")
			break
		}
		t = append(t, fmtTimeShort(it.ExpectedArrivalTime))
	}
	s := fmt.Sprintf("⏭ +%d xe ca sau (%s)", len(later), strings.Join(t, ", "))
	if n := totalPkg(sumPkg(later)); n > 0 {
		s += " · " + strconv.Itoa(n) + " kiện"
	}
	return s
}

// shiftBlocks: phần thân tin đầu ca — trong kho + xe trong ca + 1 dòng xe ca sau.
func shiftBlocks(arr, up []Transport, name string, maxArr, maxUp int, now time.Time) string {
	return shiftBlocksHeld(arr, up, name, maxArr, maxUp, now, nil)
}

const (
	freshNote    = "🆕 mới thêm"
	goneHeldShow = 5 // số chuyến huỷ in ra tối đa trong tin đầu ca
)

// goneHeldLines: "❌ Huỷ / đổi lịch: QB_HU_01 (dự kiến 13:15)".
func goneHeldLines(gone []heldGone) string {
	var b strings.Builder
	for i, g := range gone {
		if i >= goneHeldShow {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác không còn\n", len(gone)-i))
			break
		}
		name := g.Route
		if blank(name) {
			name = g.Code
		}
		line := "❌ Không còn: <b>" + esc(name) + "</b>"
		if _, ok := parseISO(g.ETA); ok {
			line += " (dự kiến " + fmtTimeShort(g.ETA) + ")"
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// shiftBlocksHeld: như shiftBlocks, xe có mã trong fresh được ghi chú "🆕 mới thêm".
func shiftBlocksHeld(arr, up []Transport, name string, maxArr, maxUp int, now time.Time, fresh map[string]bool) string {
	end, ok := shiftWindow(name, now)
	if !ok {
		return classicBlocks(arr, up, maxArr, maxUp, now)
	}
	in, later := splitByShift(sortedByETA(up), end)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🟠 Đang trong kho: <b>%d</b> xe", len(arr)) + sumKien(arr) + "\n")
	for i, it := range arr {
		if i >= maxArr {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(arr)-i))
			break
		}
		b.WriteString(bulletIn(it, len(arr) == 1))
	}
	b.WriteString(fmt.Sprintf("🔵 Sắp đến trong ca: <b>%d</b> xe", len(in)) + sumKien(in) + "\n")
	for i, it := range in {
		if i >= maxUp {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(in)-i))
			break
		}
		note := ""
		if fresh[it.PartnerTransportationCode] {
			note = freshNote
		}
		b.WriteString(bulletUp(it, now, note, len(in) == 1))
	}
	if l := laterLine(later); l != "" {
		if n := countFresh(later, fresh); n > 0 {
			l += fmt.Sprintf(" · 🆕 %d mới", n)
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}

func countFresh(list []Transport, fresh map[string]bool) int {
	n := 0
	for _, it := range list {
		if fresh[it.PartnerTransportationCode] {
			n++
		}
	}
	return n
}
