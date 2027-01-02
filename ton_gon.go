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

const tonLongHours = 48 // tồn từ ngần này giờ gộp thành 1 mốc «>48h»

// tonOld: số đơn tồn từ tonOldHours giờ, gộp còn 2 mốc cho vừa 1 dòng trên điện thoại: «24–48h 154», «>48h 51».
func tonOld(g tonGroup) (n int, parts []string) {
	mid, long := tonLateSplit(g)
	if mid > 0 {
		parts = append(parts, fmt.Sprintf("%s %s", tonMidLabel(), thousands(mid)))
	}
	if long > 0 {
		parts = append(parts, fmt.Sprintf("%s %s", tonLongLabel(), thousands(long)))
	}
	return mid + long, parts
}

func tonMidLabel() string  { return fmt.Sprintf("%d–%dh", tonOldHours, tonLongHours) }
func tonLongLabel() string { return fmt.Sprintf(">%dh", tonLongHours) }

// tonLateSplit: thuần — số đơn tồn 24–48 giờ và từ 48 giờ.
func tonLateSplit(g tonGroup) (mid, long int) {
	_, mid, long = tonSplit(g)
	return mid, long
}

// tonSplit: thuần — chia số đơn theo 3 mốc: dưới 24 giờ, 24–48 giờ, từ 48 giờ. Cộng 3 mốc là tổng các mốc GHN trả.
func tonSplit(g tonGroup) (fresh, mid, long int) {
	for _, k := range g.Buckets {
		switch _, from := tonDuration(k.Duration); {
		case from >= tonLongHours:
			long += k.TotalOrder
		case from >= tonOldHours:
			mid += k.TotalOrder
		default:
			fresh += k.TotalOrder
		}
	}
	return fresh, mid, long
}

func tonFreshLabel() string { return fmt.Sprintf("<%dh", tonOldHours) }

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

// tonLate: «Trễ 205: 24–48h 154 · >48h 51». Chỉ 1 mốc thì ghi luôn mốc đó, khỏi lặp số.
func tonLate(old int, parts []string) string {
	if len(parts) == 1 {
		return "Trễ " + esc(parts[0])
	}
	return fmt.Sprintf("Trễ <b>%s</b>: %s", thousands(old), esc(strings.Join(parts, " · ")))
}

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
			if old, parts := tonOld(g); old == 0 {
				s += " · ✅"
			} else {
				s += "\n⚠️ " + tonLate(old, parts)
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

// tonTable: thuần — bảng 5 cột: loại, tổng đơn, rồi 3 mốc giờ cộng lại đúng bằng tổng (dưới 24 giờ, 24–48 giờ, trên 48 giờ).
// GHN trả các mốc cộng lại lệch tổng thì ghi rõ dưới bảng. Hạn theo ca ghi dưới bảng. Cân nặng xem ở /backlog full.
func tonTable(groups []tonGroup, at time.Time, stale bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<h3>📦 Backlog · %s</h3>", at.Format("15:04"))
	b.WriteString(`<table striped compact><tr><th>Loại</th><th align="right">Đơn</th><th align="right">` + esc(tonFreshLabel()) + `</th><th align="right">` + esc(tonMidLabel()) + `</th><th align="right">` + esc(tonLongLabel()) + `</th></tr>`)
	var notes []string
	for _, g := range groups {
		cell := func(n int) string {
			if n == 0 {
				return ""
			}
			return "<b>" + thousands(n) + "</b>"
		}
		fresh, mid, long := tonSplit(g)
		freshCell := ""
		if fresh > 0 {
			freshCell = thousands(fresh)
		}
		fmt.Fprintf(&b, `<tr><td>%s</td><td align="right"><b>%s</b></td><td align="right">%s</td><td align="right">%s</td><td align="right">%s</td></tr>`,
			esc(tonName(g)), thousands(g.TotalOrder), freshCell, cell(mid), cell(long))
		if gap := g.TotalOrder - fresh - mid - long; gap != 0 {
			notes = append(notes, fmt.Sprintf("⚠️ %s: GHN trả các mốc giờ cộng lại lệch tổng %s đơn", esc(tonName(g)), thousands(int(abs64(int64(gap))))))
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
