package main

import (
	"strings"
	"testing"
	"time"
)

func TestCompactChangeLine(t *testing.T) {
	now := time.Date(2026, 12, 9, 5, 41, 0, 0, time.Local)
	it := Transport{PartnerTransportationCode: "E261207HMBCLK14", RouteScheduleName: "QB_HU_DN_01",
		ExpectedArrivalTime: time.Date(2026, 12, 9, 6, 25, 0, 0, time.Local).UTC().Format(time.RFC3339),
		DriverName:          "Trần Công Bình", DriverPhone: "0900000006", VehiclePlate: "43H-00002"}
	m := plain(changesMsg([]pkgChange{{It: it, Old: "4 0 0 0", New: "29 147 0 0"}}, now))
	if m != "🔥 TĂNG MẠNH 172 KIỆN\n🚚 Chuyến: E261207HMBCLK14\n🛣 Tuyến: QB_HU_DN_01\n🕐 Dự kiến 06:25 · còn 44p\n📦 Tổng: 4 → 176 kiện\n   • Bao cần rã: 29\n   • Cồng kềnh: 147" {
		t.Errorf("tin tăng mạnh gọn:\n%s", m)
	}
	// GHN chưa đặt tên tuyến → mã chuyến đầy đủ, không "chưa có tên"
	noRoute := Transport{PartnerTransportationCode: "E261210VOI159L2", TypeOps: "delivery",
		ExpectedArrivalTime: time.Date(2026, 12, 9, 13, 15, 0, 0, time.Local).UTC().Format(time.RFC3339)}
	if m := plain(changesMsg([]pkgChange{{It: noRoute, Old: "0 0 0 0", New: "2 0 0 0"}}, now)); m != "🔄 TĂNG 2 KIỆN\n🚚 Chuyến: E261210VOI159L2\n🛣 Loại chuyến: Giao\n🕐 Dự kiến 13:15\n📦 Tổng: 0 → 2 kiện\n   • Bao cần rã: 2" {
		t.Errorf("đổi ít, chưa có tuyến: %q", m)
	}
	if m := plain(changesMsg([]pkgChange{{It: noRoute, Old: "9 0 0 0", New: "5 0 0 0"}}, now)); !strings.HasPrefix(m, "🔄 GIẢM 4 KIỆN\n") {
		t.Errorf("giảm kiện: %q", m)
	}
	if h := plain(tripHead(noRoute)); strings.Contains(h, "chưa có tên") || strings.Contains(h, "Tuyến") {
		t.Errorf("không ghi «Tuyến: chưa có tên»: %q", h)
	}
}

func TestDoneOnlyWhenNothingToEdit(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	rememberSent("HAS", chatTarget{chat: "-100"}, 55, "🟠 XE ĐÃ ĐẾN KHO", now)
	hits := []doneHit{{Code: "HAS", At: now.UnixMilli(), Mins: 31}, {Code: "OLD", At: now.UnixMilli(), Mins: 590}}
	rest := doneUnsent(hits)
	if len(rest) != 1 || rest[0].Code != "OLD" {
		t.Fatalf("chỉ gửi dòng riêng cho xe không còn tin để sửa: %+v", rest)
	}
	out := diffMessages(scanDiff{Done: hits}, now)
	if len(out) != 2 || out[1].Kind != "xong" || strings.Contains(out[1].Text, "HAS") || !strings.Contains(out[1].Text, "OLD") {
		t.Errorf("tin gửi: %+v", out)
	}
}
