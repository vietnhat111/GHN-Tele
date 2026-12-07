package main

// 📅 Tổng kết tuần: gửi kèm tổng kết ngày Chủ nhật, tính từ lịch sử ngày (ngay.json).
//
//   📅 TỔNG KẾT TUẦN 30/11 – 06/12
//   🚚 Xe vào kho: 21 xe · TB 3 xe/ngày
//   📦 Tổng kiện: 2.150 · TB 307 kiện/ngày
//      • Cồng kềnh: 900
//   🔥 Đông nhất: Thứ năm 03/12 · 520 kiện
//   😌 Vắng nhất: Thứ hai 01/12 · 120 kiện
//   ✅ Bàn giao trung bình: 41p
//   ⏰ Xe trễ: 4 · hay trễ nhất: QB_HU_01 (3 lần)

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const weekMinDays = 2 // ít hơn 2 ngày có số liệu thì chưa gửi tổng kết tuần

// weeklyMsg: "" nếu chưa đủ số liệu.
func weeklyMsg(cfg Config, days []datedTotals, r roster) string {
	var act []datedTotals
	for _, d := range days {
		if d.Xe > 0 {
			act = append(act, d)
		}
	}
	if len(act) < weekMinDays || len(days) == 0 {
		return ""
	}
	var xe, kien, bulky, late int
	lateBy := map[string]int{}
	hi, lo := act[0], act[0]
	for _, d := range act {
		xe += d.Xe
		kien += d.Kien
		bulky += d.Bulky
		late += d.Late
		for r, n := range d.LateBy {
			lateBy[r] += n
		}
		if d.Kien > hi.Kien {
			hi = d
		}
		if d.Kien < lo.Kien {
			lo = d
		}
	}
	n := len(act)
	var b strings.Builder
	b.WriteString("📅 <b>TỔNG KẾT TUẦN " + days[0].Day.Format("02/01") + " – " + days[len(days)-1].Day.Format("02/01") + "</b>\n\n")
	b.WriteString(fmt.Sprintf("🚚 Xe vào kho: <b>%d</b> xe · TB %d xe/ngày\n", xe, (xe+n/2)/n))
	b.WriteString(fmt.Sprintf("📦 Tổng kiện: <b>%s</b> · TB %s kiện/ngày\n", thousands(kien), thousands((kien+n/2)/n)))
	if bulky > 0 {
		b.WriteString("   • Cồng kềnh: <b>" + thousands(bulky) + "</b>\n")
	}
	if hi.Kien > lo.Kien {
		b.WriteString(fmt.Sprintf("🔥 Đông nhất: %s %s · <b>%s</b> kiện\n", weekdayVi(hi.Day), hi.Day.Format("02/01"), thousands(hi.Kien)))
		b.WriteString(fmt.Sprintf("😌 Vắng nhất: %s %s · <b>%s</b> kiện\n", weekdayVi(lo.Day), lo.Day.Format("02/01"), thousands(lo.Kien)))
	}
	if cfg.lateMin() > 0 && late > 0 { // chỉ nhắc khi có xe đến trễ
		line := fmt.Sprintf("⏰ Xe trễ: <b>%d</b>", late)
		if rt, c := topRoute(lateBy); c > 1 {
			line += fmt.Sprintf(" · hay trễ nhất: %s (%d lần)", esc(rt), c)
		}
		b.WriteString(line + "\n")
	}
	if r.ready() { // 📅 lịch trực 7 ngày tới — mỗi ngày 1 dòng ngắn (không kèm tên để khỏi dài; xem tên: /truc)
		b.WriteString("\n📅 <b>Lịch trực tuần tới</b>\n")
		for i := 1; i <= 7; i++ {
			d := dayStart(days[len(days)-1].Day).AddDate(0, 0, i)
			b.WriteString(fmt.Sprintf("   %s %s · nhóm %d\n", thuShort(d), d.Format("02/01"), r.groupOn(d)))
		}
		b.WriteString("<i>Xem tên từng nhóm: /truc</i>\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// thuShort: "T2" … "T7", "CN".
func thuShort(t time.Time) string {
	return []string{"CN", "T2", "T3", "T4", "T5", "T6", "T7"}[t.Weekday()]
}

func topRoute(m map[string]int) (string, int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	best, bc := "", 0
	for _, k := range keys {
		if m[k] > bc {
			best, bc = k, m[k]
		}
	}
	return best, bc
}

// weeklyDue: tổng kết ngày của Chủ nhật → kèm tổng kết tuần.
func weeklyDue(day time.Time) bool { return day.Weekday() == time.Sunday }
