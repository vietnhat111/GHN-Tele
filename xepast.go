package main

// 📅 Hỏi số xe / số kiện của ngày đã qua: "hôm qua ca 2 bao nhiêu kiện", "hôm kia mấy xe", "3 ngày trước ca tối nhiều không",
// "ngày 5/12 mấy kiện". Trả lời từ lịch sử ca (cahist.json), thiếu thì từ tổng ngày (ngay.json).
// Lõi thuần: pastDay (hiểu ngày), pastAnswer (ghép câu). Không có số liệu → "" để AI trả lời.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	pastAgoRe  = regexp.MustCompile(`(\d{1,2}) (?:ngay|hom) truoc`)
	pastDateRe = regexp.MustCompile(`(?:ngay|hom) (\d{1,2})[/\-.](\d{1,2})`)
)

// pastDay: câu hỏi nhắc ngày nào đã qua; label = cách gọi ("hôm qua", "3 ngày trước"…). ok=false: không nhắc.
func pastDay(folded string, now time.Time) (day time.Time, label string, ok bool) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case strings.Contains(folded, " hom qua"):
		return today.AddDate(0, 0, -1), "hôm qua", true
	case strings.Contains(folded, " hom kia"):
		return today.AddDate(0, 0, -2), "hôm kia", true
	}
	if m := pastAgoRe.FindStringSubmatch(folded); m != nil {
		if n, _ := strconv.Atoi(m[1]); n >= 1 && n <= histKeepDays {
			return today.AddDate(0, 0, -n), m[1] + " ngày trước", true
		}
	}
	if m := pastDateRe.FindStringSubmatch(folded); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if d >= 1 && d <= 31 && mo >= 1 && mo <= 12 {
			t := time.Date(now.Year(), time.Month(mo), d, 0, 0, 0, 0, now.Location())
			if t.Day() != d { // 31/2…
				return day, "", false
			}
			if !t.Before(today) { // ngày đó năm nay chưa tới → năm ngoái
				t = t.AddDate(-1, 0, 0)
			}
			if today.Sub(t) <= histKeepDays*24*time.Hour {
				return t, "ngày", true
			}
		}
	}
	return day, "", false
}

// pastAnswer: ghép câu trả lời. ca = số thứ tự ca được hỏi (0 = cả ngày). loads: lịch sử ca của ngày đó (có thể nil);
// tot: tổng ngày (dùng khi không có lịch sử ca). Không có số liệu phù hợp → "".
func pastAnswer(segs []surgeSeg, ca int, day time.Time, label string, loads map[string]caLoad, tot dayTotals, hasTot bool) string {
	when := upperFirst(label) + " (" + day.Format("02/01") + ")"
	if label == "ngày" {
		when = "Ngày " + day.Format("02/01")
	}
	load := func(l caLoad) string {
		s := fmt.Sprintf("<b>%d</b> xe, tổng <b>%d</b> kiện", l.Xe, l.Kien)
		if l.Kenh > 0 {
			s += fmt.Sprintf(" (%d cồng kềnh)", l.Kenh)
		}
		return s
	}
	if ca >= 1 && ca <= len(segs) {
		if loads == nil {
			return "" // ngày đó chưa ghi theo ca
		}
		seg := segs[ca-1]
		l := loads[caKey(seg)]
		if l.Xe == 0 {
			return "Dạ, " + lowerFirst(when) + " " + seg.label() + " không có xe nào."
		}
		return "Dạ, " + lowerFirst(when) + " " + seg.label() + " có " + load(l) + "."
	}
	if len(loads) > 0 {
		var sum caLoad
		var lines []string
		for _, seg := range segs {
			l := loads[caKey(seg)]
			if l.Xe == 0 {
				continue
			}
			sum.Xe, sum.Kien, sum.Kenh = sum.Xe+l.Xe, sum.Kien+l.Kien, sum.Kenh+l.Kenh
			lines = append(lines, fmt.Sprintf("• %s: %d xe, %d kiện", upperFirst(seg.label()), l.Xe, l.Kien))
		}
		if sum.Xe > 0 {
			s := "Dạ, " + lowerFirst(when) + " có " + load(sum)
			if len(lines) > 1 {
				return s + ":\n" + strings.Join(lines, "\n")
			}
			return s + "."
		}
	}
	if hasTot && tot.Xe > 0 {
		s := fmt.Sprintf("Dạ, %s có <b>%d</b> xe vào kho, tổng <b>%d</b> kiện", lowerFirst(when), tot.Xe, tot.Kien)
		if tot.Bulky > 0 {
			s += fmt.Sprintf(" (%d cồng kềnh)", tot.Bulky)
		}
		return s + "."
	}
	return ""
}

// pastWhenLabel: "hôm qua (06/12)" / "ngày 06/12".
func pastWhenLabel(day time.Time, label string) string {
	if label == "ngày" {
		return "ngày " + day.Format("02/01")
	}
	return label + " (" + day.Format("02/01") + ")"
}

// xePastDetail: trả lời từ sổ xe nhiều ngày khi câu hỏi chỉ rõ xe / ca / tuyến, hoặc hỏi tài xế, biển số, giờ đến.
// list = các xe của ngày đó. Không hợp → "" (để phần tổng theo ca / AI lo).
func xePastDetail(cfg Config, q string, list []Transport, day time.Time, label string, phoneOK bool) string {
	if len(list) == 0 {
		return ""
	}
	a := parseXeAsk(q)
	noon := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, day.Location())
	sel := pickXe(cfg, q, snapshot{Gone: list, At: noon}, noon)
	detail := a.Driver || a.Phone || a.Plate || a.Time
	if !sel.Named && !detail {
		return "" // "hôm qua bao nhiêu kiện" → phần tổng theo ca trả lời gọn hơn
	}
	if !sel.Named {
		sel.List = list
	}
	if !a.any() {
		a.Pkg, a.Time = true, true
	}
	a.Rate, a.Handover = false, false
	return pastXeNatural(a, sel, pastWhenLabel(day, label), phoneOK)
}

// xePast: câu hỏi về xe / kiện của ngày đã qua → câu trả lời ("" = không phải / không có số liệu → để AI lo).
func xePast(cfg Config, q string, phoneOK bool, now time.Time) string {
	if strings.TrimSpace(q) == "" || len([]rune(q)) > 120 {
		return ""
	}
	f := " " + foldVi(q) + " "
	day, label, ok := pastDay(f, now)
	if !ok {
		return ""
	}
	if hasAnyFold(f, "tai sao", "vi sao", "so sanh", "trung binh", " tre") {
		return ""
	}
	a := parseXeAsk(q)
	segs := surgeSegs(cfg)
	ca := shiftIndex(strings.ToLower(q), f, segs, now) + 1
	if !a.any() && ca == 0 && !hasAnyFold(f, " xe ", " may xe", " chuyen ") {
		return ""
	}
	if d := xePastDetail(cfg, q, pastXeList(day), day, label, phoneOK); d != "" {
		return d
	}
	if a.Driver || a.Phone || a.Plate || a.Handover { // ngày đó không có sổ xe chi tiết
		return ""
	}
	tot, hasTot := dayTotalOf(day)
	return pastAnswer(segs, ca, day, label, dayShiftLoads(day), tot, hasTot)
}
