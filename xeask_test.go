package main

import (
	"strings"
	"testing"
	"time"
)

func TestXeAskBack(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	eta := now.Add(87 * time.Minute).Format("15:04")
	a := plain(xeAskBack(s, "", now))
	if !strings.HasPrefix(a, "Dạ, hiện có 1 xe trong kho và 2 xe sắp đến (gần nhất MT_HU_01 (…KG3Y), dự kiến "+eta+" tới).") ||
		!strings.Contains(a, "Anh muốn hỏi xe nào, chuyện gì ạ") || strings.Contains(a, "Đang có:") {
		t.Errorf("/xe trơn:\n%s", a)
	}
	a = plain(xeAskBack(s, "zzz", now))
	if !strings.HasPrefix(a, "Dạ, em chưa thấy xe nào khớp «zzz». Hiện có 1 xe trong kho") ||
		!strings.Contains(a, "Đang có: QB_HU_01 (…N64W), MT_HU_01 (…KG3Y), QB_HU_DN_01 (…E1L5).") {
		t.Errorf("/xe zzz:\n%s", a)
	}
	if a := plain(xeAskBack(snapshot{At: now}, "", now)); a != "Dạ, hiện không có xe nào trong kho hay sắp đến." {
		t.Errorf("không có xe: %q", a)
	}
	if a := xeAskBack(snapshot{}, "", now); !strings.Contains(a, "chưa quét được lần nào") {
		t.Error(a)
	}
	// nút bấm: có xe trong kho + sắp đến + 3 ca + xem hết
	kbd := xeAskButtons(Config{}, s)
	rows, _ := kbd["inline_keyboard"].([][]map[string]string)
	if len(rows) != 3 || len(rows[0]) != 3 || len(rows[1]) != len(surgeSegs(Config{})) || rows[2][0]["callback_data"] != "xq:all" {
		t.Errorf("nút hỏi nhanh: %+v", kbd)
	}
}

func TestXeLooseAndQuick(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	loose := func(q string) string {
		a, sel, ok := xeMatch(Config{}, q, s, now)
		if a, ok = xeLoose(a, sel, ok); !ok {
			return ""
		}
		return plain(xeNatural(a, sel, true, 150, xeHist{}, now))
	}
	// chỉ nêu xe → tổng quan giờ + kiện
	if g := loose("MT"); !strings.Contains(g, "Dạ, xe MT_HU_01 (…KG3Y) dự kiến") || !strings.Contains(g, "Xe chở 2 kiện") {
		t.Errorf("MT: %q", g)
	}
	if g := loose("ca 2"); !strings.Contains(g, "ca 2 (11:00–18:00) có 1 xe") || !strings.Contains(g, "112 kiện") {
		t.Errorf("ca 2: %q", g)
	}
	// chỉ nêu mục → mọi xe
	if g := loose("tài xế"); !strings.Contains(g, "hiện có 3 xe") || !strings.Contains(g, "Lân NCC") || !strings.Contains(g, "Đạt Minh Đăng") {
		t.Errorf("tài xế: %q", g)
	}
	for _, q := range []string{"thôi khỏi", "cảm ơn em", "ok"} {
		if g := loose(q); g != "" {
			t.Errorf("%q không phải câu trả lời về xe: %q", q, g)
		}
	}
	// nút → câu hỏi
	for d, want := range map[string]string{"xq:kho": "xe trong kho", "xq:up": "xe sắp đến", "xq:next": "xe tiếp theo", "xq:ca:2": "xe ca 2 thế nào", "xq:all": "*", "xq:ca:x": "", "xq:lạ": ""} {
		if g := xeQuickQ(d); (want == "") != (g == "") || !strings.HasPrefix(g, want) {
			t.Errorf("xeQuickQ(%q) = %q", d, g)
		}
	}
	// câu của từng nút phải ra câu trả lời
	setSnapshotForTest(s)
	defer setSnapshotForTest(snapshot{})
	for d, want := range map[string]string{"xq:kho": "có 1 xe đang trong kho là QB_HU_01", "xq:up": "có 2 xe sắp đến", "xq:next": "Tài xế là Đạt Minh Đăng, số 0334142566", "xq:ca:3": "ca 3 (18:00–21:00) có 2 xe"} {
		if g := plain(xeQuickAnswer(Config{}, d, true, now)); !strings.Contains(g, want) {
			t.Errorf("nút %s:\n%s", d, g)
		}
	}
}

func TestXeExpect(t *testing.T) {
	now := time.Now()
	xeExpectSet("-100x", "7", now)
	if xeExpectTake("-100x", "8", now) {
		t.Error("người khác không được tính")
	}
	if !xeExpectTake("-100x", "7", now.Add(time.Minute)) || xeExpectTake("-100x", "7", now.Add(time.Minute)) {
		t.Error("chờ đúng người, dùng 1 lần")
	}
	xeExpectSet("-100x", "7", now)
	if xeExpectTake("-100x", "7", now.Add(4*time.Minute)) {
		t.Error("quá 3 phút thì hết chờ")
	}
}

// setSnapshotForTest: đặt thẳng số liệu lần quét (không ghi sổ xe trong ngày) — chỉ dùng trong test.
func setSnapshotForTest(s snapshot) {
	snapMu.Lock()
	lastSnap = s
	snapMu.Unlock()
}
