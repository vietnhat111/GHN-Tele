package main

import (
	"strings"
	"testing"
	"time"
)

func TestSummaryLayout(t *testing.T) {
	now := time.Date(2026, 12, 6, 21, 1, 0, 0, time.Local)
	d := DayStats{From: time.Date(2026, 12, 6, 5, 0, 0, 0, time.Local).UnixMilli(),
		Arrived: map[string]int{"E1": 155, "E2": 100, "E3": 48}, Bulky: map[string]int{"E1": 129},
		Done: map[string]int{"E1": 45, "E2": 30, "E3": 39}}
	past := []dayTotals{{Xe: 3, Kien: 250}, {Xe: 3, Kien: 280}, {Xe: 3, Kien: 280}}
	m := plain(summaryMsgWith(Config{LocationID: "22127000"}, d, now, past))
	for _, w := range []string{"TỔNG KẾT NGÀY 06/12 (Chủ nhật)", "🕐 05:00 → 21:01 · Kho <code>22127000</code>", "🚚 Xe vào kho: 3 xe",
		"📦 Tổng kiện: 303 kiện", "• Cồng kềnh: 129", "• Bao, kiện thường: 174", "🏆 Nhiều nhất: E1 · 155 kiện",
		"✅ Bàn giao xong: 3/3 xe", "• Trung bình 38p · nhanh nhất 30p · lâu nhất 45p",
		"📈 So với 3 ngày qua: kiện cao hơn 12% · xe ngang mức thường", "😴 Bot nghỉ"} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	if strings.Contains(m, "App vẫn chạy") || strings.Contains(m, "Còn chưa đến") || strings.Contains(m, "Chưa xong") {
		t.Errorf("không in dòng thừa:\n%s", m)
	}
	if c := compareLine(dayTotals{Xe: 3, Kien: 303}, past[:2]); c != "" {
		t.Error("chưa đủ 3 ngày thì không so")
	}
	empty := plain(summaryMsg(Config{}, DayStats{From: d.From}, now))
	if !strings.Contains(empty, "không có xe nào vào kho") || strings.Contains(empty, "Bàn giao") {
		t.Errorf("ngày không xe:\n%s", empty)
	}
}

func TestRemarkOK(t *testing.T) {
	if remarkOK("3 xe, 303 kiện, avg 38p/bàn giao. Cảm ơn!") {
		t.Error("lời bình liệt kê số / viết tắt tiếng Anh phải bị loại")
	}
	if !remarkOK("Hôm nay hàng về nhiều hơn mọi ngày mà anh em vẫn bàn giao gọn gàng, không xe nào trễ. Cảm ơn cả nhà, nghỉ ngơi nha!") {
		t.Error("câu nói chuyện bình thường phải đạt")
	}
}

func TestDayHistory(t *testing.T) {
	defer botTestDir(t)()
	base := time.Date(2026, 12, 1, 21, 0, 0, 0, time.Local)
	for i := 0; i < 95; i++ {
		recordDay(base.AddDate(0, 0, i), dayTotals{Xe: 2, Kien: 100 + i})
	}
	p := pastTotals(base.AddDate(0, 0, 94))
	if len(p) != caCmpRecent || p[len(p)-1].Kien != 193 {
		t.Fatalf("so với 30 ngày gần nhất, theo thứ tự: %d %+v", len(p), p[len(p)-1])
	}
	if _, ok := dayTotalOf(base.AddDate(0, 0, 4)); ok {
		t.Error("chỉ nhớ 90 ngày — ngày cũ hơn phải bị xoá")
	}
	if d, ok := dayTotalOf(base.AddDate(0, 0, 5)); !ok || d.Kien != 105 {
		t.Errorf("phải còn nhớ đủ 90 ngày: %+v %v", d, ok)
	}
}
