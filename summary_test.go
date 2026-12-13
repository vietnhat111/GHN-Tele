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
	d.Routes = map[string]string{"E1": "MT_HU_01"}
	r := roster{Groups: [][]string{{"An", "Bình"}, {"Dũng", "Em"}, {"Hải"}, {"Minh"}}, Anchor: "2026-12-06", AnchorGroup: 4}
	m := plain(summaryMsgWith(Config{LocationID: "22127000"}, d, now, past, r))
	for _, w := range []string{"TỔNG KẾT NGÀY 06/12 (Chủ nhật)\n🚚 Xe vào kho: 3 xe",
		"📦 Tổng kiện: 303 kiện", "• Cồng kềnh: 129", "• Bao, kiện thường: 174", "🏆 Nhiều nhất: MT_HU_01 (155)",
		"📈 Kiện cao hơn 12% so với 3 ngày qua",
		"👥 Trực hôm nay: nhóm 4\n   Minh\n👥 Trực ngày mai (thứ hai): nhóm 1\n   An, Bình\n\n😴 Bot nghỉ", "😴 Bot nghỉ"} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	// bỏ hẳn: giờ quét, bàn giao xong / thời gian bàn giao; xe trễ = 0 thì không in
	for _, bad := range []string{"App vẫn chạy", "Còn chưa đến", "Chưa bàn giao", "Bàn giao xong", "Xe trễ", "Trung bình", "nhanh nhất", "🕐", "Kho 22127000"} {
		if strings.Contains(m, bad) {
			t.Errorf("không in %q nữa:\n%s", bad, m)
		}
	}
	// còn xe chưa bàn giao xong thì vẫn nhắc; chưa khai lịch trực thì không có mục lịch trực
	d2 := d
	d2.Done = map[string]int{"E1": 45}
	if m2 := plain(summaryMsgWith(Config{}, d2, now, nil, roster{})); !strings.Contains(m2, "⏳ Chưa bàn giao xong: ") || strings.Contains(m2, "Trực hôm nay") {
		t.Errorf("xe chưa xong / chưa khai lịch trực:\n%s", m2)
	}
	if f := summaryFacts(Config{}, d, now, past); strings.Contains(f, "trung bình") || strings.Contains(f, "Bàn giao xong") {
		t.Errorf("số liệu đưa AI viết lời bình không còn chuyện bàn giao / trễ:\n%s", f)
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

func TestRemarkRejectsCliches(t *testing.T) {
	for _, bad := range []string{"Cảm ơn anh em đã vất vả cả ngày hôm nay nhé", "Hôm nay làm tốt lắm, chúc anh em ngủ ngon", "Một ngày tuyệt vời của cả kho mình"} {
		if remarkOK(bad) {
			t.Errorf("câu sáo rỗng phải bị loại: %q", bad)
		}
	}
	for _, bad := range []string{"Tuyến QB hôm nay “đè” cả kho với 204 kiện, khiến không gian bỗng chật hơn bình thường", "Anh em hít thở nhẹ trước khi tắt đèn nhé"} {
		if remarkOK(bad) {
			t.Errorf("câu vẽ cảnh phải bị loại: %q", bad)
		}
	}
	if !remarkOK("Hôm nay gần hết là hàng cồng kềnh, riêng tuyến Quảng Bình đã hơn hai trăm kiện. Anh em bốc nặng rồi, nghỉ cho lại sức.") {
		t.Error("câu nói thật theo số liệu phải đạt")
	}
	if !remarkOK("Ca sáng gánh gần hết xe, chiều tối lại thưa hẳn. Mai đầu tuần, chắc tuyến Quảng Bình lại nặng.") {
		t.Error("câu quan sát cụ thể phải đạt")
	}
}

func TestYesterdayLine(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	y := func(xe, kien int) []dayTotals {
		return []dayTotals{{Xe: 9, Kien: 9, Day: "2026-12-10"}, {Xe: xe, Kien: kien, Day: "2026-12-12"}}
	}
	if got := yesterdayLine(dayTotals{Xe: 5, Kien: 823}, day, y(6, 735)); got != "↕️ So với hôm qua: kiện <b>tăng 11%</b> (735 → 823) · xe 6 → 5" {
		t.Errorf("tăng: %s", got)
	}
	if got := yesterdayLine(dayTotals{Xe: 3, Kien: 500}, day, y(6, 1000)); !strings.Contains(got, "giảm 50%</b> (1.000 → 500) · xe 6 → 3") {
		t.Errorf("giảm: %s", got)
	}
	if got := yesterdayLine(dayTotals{Xe: 6, Kien: 735}, day, y(6, 735)); !strings.Contains(got, "bằng hôm qua") {
		t.Errorf("bằng: %s", got)
	}
	for name, past := range map[string][]dayTotals{
		"không có lịch sử":                 nil,
		"ngày gần nhất không phải hôm qua": {{Xe: 6, Kien: 735, Day: "2026-12-11"}},
		"không rõ ngày":                    {{Xe: 6, Kien: 735}},
		"hôm qua 0 kiện":                   {{Xe: 1, Kien: 0, Day: "2026-12-12"}},
	} {
		if got := yesterdayLine(dayTotals{Xe: 5, Kien: 823}, day, past); got != "" {
			t.Errorf("%s: phải bỏ dòng, được %s", name, got)
		}
	}
}

func TestTrendLineAndRemarkPlace(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	var week []dayTotals
	for i := 7; i >= 2; i-- {
		week = append(week, dayTotals{Xe: 5, Kien: 700, Day: day.AddDate(0, 0, -i).Format("2006-01-02")})
	}
	week = append(week, dayTotals{Xe: 6, Kien: 735, Day: "2026-12-12"})
	got := trendLine(dayTotals{Xe: 5, Kien: 823}, day, week)
	if !strings.HasPrefix(got, "📈 Kiện <b>tăng 11%</b> so với hôm qua (735)\n   • cao hơn ") || !strings.HasSuffix(got, " so với 7 ngày qua") {
		t.Errorf("gộp 2 vế: %s", got)
	}
	if got := trendLine(dayTotals{Kien: 823}, day, []dayTotals{{Xe: 6, Kien: 735, Day: "2026-12-12"}}); got != "📈 Kiện <b>tăng 11%</b> so với hôm qua (735)" {
		t.Errorf("chỉ có hôm qua: %s", got)
	}
	noY := week[:len(week)-1]
	if got := trendLine(dayTotals{Kien: 823}, day, noY); strings.Contains(got, "hôm qua") || !strings.Contains(got, "ngày qua") {
		t.Errorf("không có hôm qua thì chỉ còn vế trung bình: %s", got)
	}
	if trendLine(dayTotals{Kien: 823}, day, nil) != "" {
		t.Error("không có lịch sử thì không có dòng")
	}
	msg := summaryMsgFull(Config{LocationID: "1"}, DayStats{Arrived: map[string]int{"A": 823}, Done: map[string]int{}}, day.Add(21*time.Hour), week, roster{}, "")
	if strings.Count(msg, "ngày qua") != 1 || strings.Count(msg, "📈") != 1 {
		t.Errorf("tổng kết chỉ còn 1 dòng so sánh:\n%s", msg)
	}
	base := "📊 X\n🚚 Y\n\n😴 Bot nghỉ, quét lại lúc 05:00"
	if got := withRemark(base, "Hôm nay <ổn>."); got != "📊 X\n🚚 Y\n\n💬 <i>Hôm nay &lt;ổn&gt;.</i>\n😴 Bot nghỉ, quét lại lúc 05:00" {
		t.Errorf("vị trí lời bình: %q", got)
	}
	if got := withRemark("📊 X", "ổn"); got != "📊 X\n\n💬 <i>ổn</i>" {
		t.Errorf("không có dòng nghỉ: %q", got)
	}
}

func TestTrendIcons(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	y := func(k int) []dayTotals { return []dayTotals{{Xe: 5, Kien: k, Day: "2026-12-12"}} }
	for want, past := range map[string][]dayTotals{"📈": y(700), "📉": y(1000), "➖": y(823)} {
		if got := trendLine(dayTotals{Kien: 823}, day, past); !strings.HasPrefix(got, want+" Kiện ") {
			t.Errorf("muốn %s, được %s", want, got)
		}
	}
	old := []dayTotals{{Kien: 1000, Day: "2026-12-01"}, {Kien: 1000, Day: "2026-12-02"}, {Kien: 1000, Day: "2026-12-03"}}
	if got := trendLine(dayTotals{Kien: 500}, day, old); !strings.HasPrefix(got, "📉 Kiện thấp hơn") {
		t.Errorf("không có hôm qua → biểu tượng theo trung bình: %s", got)
	}
}

func TestTrendHidesAverageOnNormalDay(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	var week []dayTotals
	for i := 7; i >= 2; i-- {
		week = append(week, dayTotals{Xe: 5, Kien: 800, Day: day.AddDate(0, 0, -i).Format("2006-01-02")})
	}
	week = append(week, dayTotals{Xe: 6, Kien: 735, Day: "2026-12-12"})
	if got := trendLine(dayTotals{Kien: 823}, day, week); got != "📈 Kiện <b>tăng 11%</b> so với hôm qua (735)" {
		t.Errorf("ngày bình thường không in vế 7 ngày: %q", got)
	}
	if got := trendLine(dayTotals{Kien: 1200}, day, week); !strings.Contains(got, "\n   • cao hơn ") {
		t.Errorf("ngày lệch rõ phải có vế 7 ngày ở dòng dưới: %q", got)
	}
	if got := trendLine(dayTotals{Kien: 800}, day, week[:6]); got != "➖ Kiện ngang mức 6 ngày qua" {
		t.Errorf("không có hôm qua, ngày bình thường: %q", got)
	}
	for _, c := range []struct {
		a, b int
		want string
	}{{300, 480, "05–08h"}, {330, 480, "05:30–08:00"}} {
		if got := shiftShort(c.a, c.b); got != c.want {
			t.Errorf("shiftShort: %s", got)
		}
	}
	// mọi dòng của tổng kết mẫu phải ngắn (≤ 40 ký tự hiển thị) để không rớt dòng trên điện thoại
	for _, line := range strings.Split(plain(trendLine(dayTotals{Kien: 12345}, day, week)+"\n"+tonShort([]tonGroup{{OrderType: "PICK", TotalOrder: 999}, {OrderType: "DELIVER", TotalOrder: 9999}, {OrderType: "DELIVER_PRIORITY", TotalOrder: 112}, {OrderType: "RETURN", TotalOrder: 999}})), "\n") {
		if n := len([]rune(line)); n > 40 {
			t.Errorf("dòng dài %d ký tự: %q", n, line)
		}
	}
}
