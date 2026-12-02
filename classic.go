package main

// Kiểu danh sách "cổ điển" (gọn như bản cũ) cho tin đầu ca và tin xe mới sắp đến:
//   • MÃ — TUYẾN
//     Dự kiến 06:25 (còn 1h22p) · 5 kiện: rã 5 · kềnh 2

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const classicSoonMin = 180 // "(còn …)" chỉ ghi cho xe tới trong 3 tiếng

// pkgMini: nhiều xe → chỉ tổng "<b>155</b> kiện"; 1 xe (detail) → "<b>155</b> kiện: kềnh 129 · ctiếp 3 · ⚠️ vỡ 1" (không ghi bao rã).
func pkgMini(w WillDropOff, detail bool) string {
	n := totalPkg(w)
	s := "<b>" + strconv.Itoa(n) + "</b> kiện"
	if !detail {
		return s
	}
	var p []string
	add := func(label string, v int) {
		if v > 0 {
			p = append(p, label+" "+strconv.Itoa(v))
		}
	}
	add("kềnh", w.NumOfPkgBulky)
	add("ctiếp", w.NumOfPkgFwd)
	add("⚠️ vỡ", w.NumOfPkgFragile)
	if n > 0 && len(p) > 0 {
		s += ": " + strings.Join(p, " · ")
	}
	return s
}

func bulletHead(it Transport) string {
	l := "• <b>" + esc(it.PartnerTransportationCode) + "</b>"
	if !blank(it.RouteScheduleName) {
		l += " — " + esc(it.RouteScheduleName)
	}
	return l
}

// bulletUp: xe sắp đến.
func bulletUp(it Transport, now time.Time, note string, detail bool) string {
	t := "  Dự kiến " + fmtTimeShort(it.ExpectedArrivalTime)
	if eta, ok := parseISO(it.ExpectedArrivalTime); ok {
		d := int(eta.Sub(now).Round(time.Minute).Minutes())
		switch {
		case d < 0:
			t += " (⏰ trễ " + shortDur(-d) + ")"
		case d <= classicSoonMin:
			t += " (còn " + shortDur(d) + ")"
		}
	}
	b := bulletHead(it) + "\n" + t + " · " + pkgMini(it.WillDropOff, detail) + "\n"
	if note != "" {
		b += "  " + note + "\n"
	}
	return b
}

// bulletIn: xe đã vào kho. withStatus: kèm trạng thái bàn giao (tin đầu ca, /xe).
func bulletIn(it Transport, detail bool) string { return bulletInS(it, true, detail) }

func bulletInS(it Transport, withStatus, detail bool) string {
	t := "  Đến " + fmtTimeShort(it.ArrivalTime)
	if a, ok1 := parseISO(it.ArrivalTime); ok1 {
		if e, ok2 := parseISO(it.ExpectedArrivalTime); ok2 {
			switch d := int(a.Sub(e).Round(time.Minute).Minutes()); {
			case d >= 5:
				t += " (trễ " + shortDur(d) + ")"
			case d <= -5:
				t += " (sớm " + shortDur(-d) + ")"
			}
		}
	}
	t += " · " + pkgMini(it.WillDropOff, detail)
	if withStatus {
		if st := statusVi(it.StopSessionStatus); st != "-" {
			t += " · " + esc(st)
		}
	}
	return bulletHead(it) + "\n" + t + "\n"
}

// bulletChange: xe đổi số kiện (tin gộp nhiều chuyến).
func bulletChange(it Transport, o, n WillDropOff, big, detail bool) string {
	t := "  Dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + " · " + changeHead(o, n)
	if big {
		t += " ⬆️"
	}
	if d := pkgMiniDetail(n); detail && d != "" {
		t += ": " + d
	}
	return bulletHead(it) + "\n" + t + "\n"
}

// pkgMiniDetail: "kềnh 129 · ctiếp 3" (không có tổng).
func pkgMiniDetail(w WillDropOff) string {
	if totalPkg(w) == 0 {
		return ""
	}
	full := pkgMini(w, true)
	if i := strings.Index(full, ": "); i >= 0 {
		return full[i+2:]
	}
	return ""
}

func sumKien(list []Transport) string {
	if n := totalPkg(sumPkg(list)); n > 0 {
		return " · " + strconv.Itoa(n) + " kiện"
	}
	return ""
}

// classicBlocks: phần trong kho + sắp đến của tin đầu ca (không dòng trống).
func classicBlocks(arr, up []Transport, maxArr, maxUp int, now time.Time) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🟠 Đang trong kho: <b>%d</b> xe", len(arr)) + sumKien(arr) + "\n")
	for i, it := range arr {
		if i >= maxArr {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(arr)-i))
			break
		}
		b.WriteString(bulletIn(it, len(arr) == 1))
	}
	b.WriteString(fmt.Sprintf("🔵 Sắp đến kho: <b>%d</b> xe", len(up)) + sumKien(up) + "\n")
	for i, it := range up {
		if i >= maxUp {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(up)-i))
			break
		}
		b.WriteString(bulletUp(it, now, "", len(up) == 1))
	}
	return b.String()
}
