package main

import (
	"strings"
	"testing"
	"time"
)

func TestListLayoutClean(t *testing.T) {
	now := time.Date(2026, 11, 29, 5, 3, 0, 0, time.Local)
	mk := func(code, route string, h, m, pkg int) Transport {
		it := tripAt(code, time.Date(2026, 11, 29, h, m, 0, 0, time.Local))
		it.RouteScheduleName = route
		it.WillDropOff = WillDropOff{NumOfPkg: pkg}
		return it
	}
	list := []Transport{mk("E261127I33DMH8B", "QB_HU_DN_01", 6, 25, 2), mk("E261128DGWCWFV4", "QB_HU_01", 13, 15, 0), mk("E2611285ZK5QHDK", "MT_HU_01", 19, 30, 0)}
	m := plain(newTripsMsgAt(list, now))
	for _, w := range []string{
		"🔵 3 XE MỚI SẮP ĐẾN KHO · 2 kiện\n• E261127I33DMH8B — QB_HU_DN_01\n  Dự kiến 06:25 (còn 1h22p) · 2 kiện\n",
		"• E261128DGWCWFV4 — QB_HU_01\n  Dự kiến 13:15 · 0 kiện\n",
		"• E2611285ZK5QHDK — MT_HU_01\n  Dự kiến 19:30 · 0 kiện",
	} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	if strings.Contains(m, "\n\n") || strings.Contains(m, "còn 8h") {
		t.Errorf("không dòng trống; xe xa không ghi còn bao lâu:\n%s", m)
	}
	list[1].WillDropOff = WillDropOff{NumOfPkg: 5}
	if !strings.Contains(plain(newTripsMsgAt(list, now)), "3 XE MỚI SẮP ĐẾN KHO · 7 kiện") {
		t.Error("≥ 2 xe có kiện → có dòng tổng")
	}
	if shortDur(52) != "52p" || shortDur(82) != "1h22p" || shortDur(120) != "2h" || shortDur(65) != "1h05p" {
		t.Error("shortDur")
	}
}

func TestBigIncreaseLoud(t *testing.T) {
	now := time.Now()
	it := tripAt("E261127I33DMH8B", now.Add(52*time.Minute))
	small := diffMessages(scanDiff{Changes: []pkgChange{{It: it, Old: "2 0 0 0", New: "10 0 0 0"}}}, now)
	if len(small) != 1 || !small[0].Quiet || strings.Contains(small[0].Text, "TĂNG MẠNH") {
		t.Error("tăng ít → tin im lặng như cũ")
	}
	big := diffMessages(scanDiff{Changes: []pkgChange{{It: it, Old: "2 0 0 0", New: "31 132 0 0"}}}, now)
	if len(big) != 1 || big[0].Quiet || !strings.Contains(big[0].Text, "TĂNG MẠNH 161 KIỆN") || !strings.Contains(plain(big[0].Text), "🚚 Chuyến: E261127I33DMH8B\n🕐 Dự kiến ") || !strings.Contains(plain(big[0].Text), "📦 Tổng: 2 → 163 kiện\n   • Bao cần rã: 31\n   • Cồng kềnh: 132") || strings.Contains(big[0].Text, "Tài xế") || big[0].Kind != "tangmanh" {
		t.Errorf("2 → 163 kiện (132 cồng kềnh) → có chuông, tiêu đề tăng mạnh: %+v", big)
	}
	bulky := diffMessages(scanDiff{Changes: []pkgChange{{It: it, Old: "10 0 0 0", New: "5 35 0 0"}}}, now)
	if bulky[0].Quiet {
		t.Error("thêm ≥ 30 cồng kềnh → có chuông")
	}
	two := diffMessages(scanDiff{Changes: []pkgChange{{It: it, Old: "2 0 0 0", New: "80 0 0 0"}, {It: tripAt("X", now), Old: "1 0 0 0", New: "2 0 0 0"}}}, now)
	if two[0].Quiet || !strings.Contains(plain(two[0].Text), "TĂNG MẠNH SỐ KIỆN · 2 XE") || !strings.Contains(plain(two[0].Text), "📦 ⬆️ 2 → 80 kiện (+78)") {
		t.Errorf("gộp nhiều chuyến có 1 chuyến tăng mạnh:\n%s", plain(two[0].Text))
	}
}
