package main

// 📦 /backlog bản gọn (2.140.0): mỗi loại 1 dòng, chỉ tách phần tồn từ 24 giờ. Bản từng mốc giờ: /backlog full.
// tonTable: cùng số liệu xếp thành bảng (rich message của Telegram), dùng khi chủ app bật ở 🧪 Tính năng mới.
// Lõi thuần: tonOld, tonShiftList, tonBrief, tonTable.

import (
	"fmt"
	"strings"
	"time"
)

const tonFullHint = "<i>Từng mốc giờ: /backlog full</i>"

// tonName: tên ngắn của 1 loại.
func tonName(g tonGroup) string {
	if n := tonTypeVi[g.OrderType]; n != "" {
		return strings.Replace(n, "Giao ưu tiên", "Ưu tiên", 1)
	}
	return "• " + g.OrderType
}

// tonOld: số đơn tồn từ tonOldHours giờ, và từng mốc «24–36h: 76».
func tonOld(g tonGroup) (n int, parts []string) {
	for _, k := range tonSorted(g.Buckets) {
		label, from := tonDuration(k.Duration)
		if k.TotalOrder == 0 || from < tonOldHours {
			continue
		}
		n += k.TotalOrder
		label = strings.NewReplacer(" giờ", "h", "trên ", ">").Replace(label)
		parts = append(parts, fmt.Sprintf("%s: %s", label, thousands(k.TotalOrder)))
	}
	return n, parts
}

// tonShiftList: hạn theo ca, «quá hạn» in đậm.
func tonShiftList(g tonGroup) []string {
	var out []string
	for _, s := range g.Shifts {
		if s.TotalOrder == 0 {
			continue
		}
		key := strings.ToUpper(s.Shift)
		n := tonShiftVi[key]
		if n == "" {
			n = strings.ReplaceAll(strings.ToLower(s.Shift), "_", " ")
		}
		item := fmt.Sprintf("%s %s", esc(n), thousands(s.TotalOrder))
		if key == "OVERDUE" {
			item = "<b>" + item + "</b>"
		}
		out = append(out, item)
	}
	return out
}

func tonOldMark() string { return fmt.Sprintf("&gt;%dh", tonOldHours) }

// tonBrief: thuần — bản gọn.
func tonBrief(groups []tonGroup, at time.Time, stale bool) string {
	head := fmt.Sprintf("📦 <b>BACKLOG · %s</b>", at.Format("15:04"))
	if len(groups) == 0 {
		return head + "\nGHN không trả số liệu nào."
	}
	l := []string{head}
	for _, g := range groups {
		s := fmt.Sprintf("%s <b>%s</b>", esc(tonName(g)), thousands(g.TotalOrder))
		if g.TotalOrder > 0 {
			s += " · " + tonKg(g.TotalWeight)
			old, parts := tonOld(g)
			if old == 0 {
				s += " · ✅"
			} else {
				s += fmt.Sprintf(" · ⚠️ %s: <b>%s</b>", tonOldMark(), thousands(old))
				if len(parts) > 1 {
					s += "\n(" + esc(strings.Join(parts, " · ")) + ")"
				}
			}
			if sh := tonShiftList(g); len(sh) > 0 {
				s += "\n⏰ Theo ca: " + strings.Join(sh, " · ")
			}
		}
		l = append(l, "", s)
	}
	l = append(l, "", tonFullHint)
	if stale {
		l = append(l, "<i>Số vừa lấy cách đây chưa tới 2 phút nên em dùng lại.</i>")
	}
	return strings.Join(l, "\n")
}

// tonTable: thuần — bảng 4 cột, các mốc trễ và hạn theo ca ghi dưới bảng.
func tonTable(groups []tonGroup, at time.Time, stale bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<h3>📦 Backlog · %s</h3>", at.Format("15:04"))
	b.WriteString(`<table striped compact><tr><th>Loại</th><th align="right">Đơn</th><th align="right">Kg</th><th align="right">` + tonOldMark() + `</th></tr>`)
	var notes []string
	for _, g := range groups {
		kg, old := "", "✅"
		if g.TotalOrder > 0 {
			kg = strings.TrimSuffix(tonKg(g.TotalWeight), " kg")
		}
		n, parts := tonOld(g)
		if n > 0 {
			old = "<b>" + thousands(n) + "</b>"
		}
		fmt.Fprintf(&b, `<tr><td>%s</td><td align="right"><b>%s</b></td><td align="right">%s</td><td align="right">%s</td></tr>`,
			esc(tonName(g)), thousands(g.TotalOrder), kg, old)
		if len(parts) > 1 {
			notes = append(notes, esc(tonName(g))+" trễ: "+esc(strings.Join(parts, " · ")))
		}
		if sh := tonShiftList(g); len(sh) > 0 {
			notes = append(notes, esc(tonName(g))+" theo ca: "+strings.Join(sh, " · "))
		}
	}
	b.WriteString("</table>")
	for _, n := range notes {
		b.WriteString("<p>" + n + "</p>")
	}
	foot := "Từng mốc giờ: /backlog full"
	if stale {
		foot += " · số vừa lấy chưa tới 2 phút nên em dùng lại"
	}
	b.WriteString("<footer>" + foot + "</footer>")
	return b.String()
}
