package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestXeAskBack(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	eta := now.Add(87 * time.Minute).Format("15:04")
	a := plain(xeAskBack(s, "", topicAll, now))
	if !strings.HasPrefix(a, "Dạ, hiện có 1 xe trong kho và 2 xe sắp đến (gần nhất MT_HU_01 (E2612011TNIKG3Y), dự kiến "+eta+" tới).") ||
		!strings.Contains(a, "🟠 QB_HU_01 (E261205OD0TN64W): vào kho từ") || !strings.Contains(a, "· 112 kiện") ||
		!strings.Contains(a, "🔵 MT_HU_01 (E2612011TNIKG3Y): dự kiến "+eta+" tới") || !strings.Contains(a, "bấm nút") || strings.Contains(a, "Đang có:") {
		t.Errorf("/xe trơn:\n%s", a)
	}
	a = plain(xeAskBack(s, "zzz", topicAll, now))
	if !strings.HasPrefix(a, "Dạ, em chưa thấy xe nào khớp «zzz». Hiện có 1 xe trong kho") ||
		!strings.Contains(a, "Đang có: QB_HU_01 (E261205OD0TN64W), MT_HU_01 (E2612011TNIKG3Y), QB_HU_DN_01 (E2612013I36E1L5).") {
		t.Errorf("/xe zzz:\n%s", a)
	}
	if a := plain(xeAskBack(snapshot{At: now}, "", topicAll, now)); a != "Dạ, hiện không có xe nào trong kho hay sắp đến." {
		t.Errorf("không có xe: %q", a)
	}
	if a := xeAskBack(snapshot{}, "", topicAll, now); !strings.Contains(a, "chưa quét được lần nào") {
		t.Error(a)
	}
	// nút bấm: có xe trong kho + sắp đến + 3 ca + xem hết
	kbd := xeAskButtons(Config{}, s, topicAll)
	rows, _ := kbd["inline_keyboard"].([][]map[string]string)
	if len(rows) != 5 || len(rows[0]) != 3 || len(rows[1]) != len(surgeSegs(Config{})) || rows[4][0]["callback_data"] != "xq:g:all" ||
		rows[2][0]["text"] != "🚚 QB_HU_01 (…N64W)" || rows[2][1]["callback_data"] != "xq:g:x:E2612011TNIKG3Y" || len(rows[3]) != 1 {
		t.Errorf("nút hỏi nhanh: %+v", kbd)
	}
}

func TestXeLooseAndQuick(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	loose := func(q string) string {
		a, sel, ok := xeMatch(Config{}, q, s, now)
		if a, ok = xeLoose(a, sel, ok, ""); !ok {
			return ""
		}
		return plain(xeNatural(a, sel, true, 150, xeHist{}, now))
	}
	// chỉ nêu xe → tổng quan giờ + kiện
	if g := loose("MT"); !strings.Contains(g, "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến") || !strings.Contains(g, "Xe chở 2 kiện") {
		t.Errorf("MT: %q", g)
	}
	if g := loose("ca 2"); !strings.Contains(g, "ca 2 (11:00–14:00) có 1 xe") || !strings.Contains(g, "112 kiện") {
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
	take := func(uid string, at time.Time) (string, bool) { return xeExpectTake("-100x", uid, at) }
	xeExpectSet("-100x", "7", topicKien, now)
	if _, ok := take("8", now); ok {
		t.Error("người khác không được tính")
	}
	if tp, ok := take("7", now.Add(time.Minute)); !ok || tp != topicKien {
		t.Error("chờ đúng người, nhớ đúng chủ đề")
	}
	if _, ok := take("7", now.Add(time.Minute)); ok {
		t.Error("dùng 1 lần")
	}
	xeExpectSet("-100x", "7", topicAll, now)
	if _, ok := take("7", now.Add(4*time.Minute)); ok {
		t.Error("quá 3 phút thì hết chờ")
	}
}

// setSnapshotForTest: đặt thẳng số liệu lần quét (không ghi sổ xe trong ngày) — chỉ dùng trong test.
func setSnapshotForTest(s snapshot) {
	snapMu.Lock()
	lastSnap = s
	snapMu.Unlock()
}

// /kien /taixe /caxe: hiểu đúng chủ đề, hỏi lại đúng chuyện
func TestXeTopicCommands(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	ans := func(arg, topic string) string {
		q := xeCmdQuestion(arg, topic)
		a, sel, ok := xeMatch(Config{}, q, s, now)
		if a, ok = xeLoose(a, sel, ok, topic); !ok || !sel.Named {
			return ""
		}
		return plain(xeNatural(a, sel, true, 150, xeHist{}, now))
	}
	if g := ans("MT", topicKien); !strings.Contains(g, "MT_HU_01") || !strings.Contains(g, "Xe chở 2 kiện") || strings.Contains(g, "Tài xế") {
		t.Errorf("/kien MT: %q", g)
	}
	if g := ans("MT", topicDriver); !strings.Contains(g, "Tài xế là Đạt Minh Đăng, số 0334142566") || strings.Contains(g, "kiện") {
		t.Errorf("/taixe MT: %q", g)
	}
	if g := ans("2", topicCa); !strings.Contains(g, "ca 2 (11:00–14:00) có 1 xe") || !strings.Contains(g, "112 kiện") {
		t.Errorf("/caxe 2: %q", g)
	}
	if g := ans("ca 2", topicKien); !strings.Contains(g, "ca 2 (11:00–14:00) có 1 xe") || !strings.Contains(g, "112 kiện") {
		t.Errorf("/kien ca 2: %q", g)
	}
	if g := ans("MT biển số", topicKien); !strings.Contains(g, "Biển số 43H-02327") {
		t.Errorf("/kien MT biển số → người hỏi nói rõ mục thì theo người hỏi: %q", g)
	}
	if ans("zzz", topicKien) != "" {
		t.Error("/kien zzz → không khớp, phải hỏi lại")
	}
	// hỏi lại theo chủ đề
	if a := plain(xeAskBack(s, "", topicKien, now)); !strings.Contains(a, "Trong kho cần nhận 112 kiện, sắp đến 2 kiện.") || !strings.Contains(a, "số kiện xe nào, ca nào") {
		t.Errorf("/kien trơn:\n%s", a)
	}
	if a := plain(xeAskBack(s, "", topicDriver, now)); !strings.Contains(a, "Anh cần tài xế xe nào ạ?") {
		t.Errorf("/taixe trơn:\n%s", a)
	}
	if a := plain(xeAskBack(s, "", topicCa, now)); !strings.Contains(a, "Anh muốn xem ca nào ạ?") {
		t.Errorf("/caxe trơn:\n%s", a)
	}
	// nút theo chủ đề; /caxe chỉ có nút ca
	rows, _ := xeAskButtons(Config{}, s, topicCa)["inline_keyboard"].([][]map[string]string)
	if len(rows) != 2 || rows[0][0]["callback_data"] != "xq:c:ca:1" {
		t.Errorf("nút /caxe: %+v", rows)
	}
	for d, want := range map[string]string{"xq:k:kho": "xe trong kho mấy kiện, nhiều không", "xq:t:next": "xe tiếp theo tài xế là ai", "xq:k:ca:2": "xe ca 2 mấy kiện, nhiều không",
		"xq:c:ca:3": "xe ca 3 thế nào", "xq:g:up": "xe sắp đến mấy kiện, khi nào tới", "xq:t:all": "*"} {
		if g := xeQuickQ(d); g != want {
			t.Errorf("xeQuickQ(%q) = %q, muốn %q", d, g, want)
		}
	}
	// sau "/taixe", nhắn "MT" → tài xế xe MT; nhắn "thôi" → bỏ qua
	a, sel, ok := xeMatch(Config{}, "MT", s, now)
	if a, ok = xeLoose(a, sel, ok, topicDriver); !ok || !a.Driver || a.Pkg {
		t.Errorf("/taixe rồi «MT»: %+v %v", a, ok)
	}
	a, sel, ok = xeMatch(Config{}, "thôi", s, now)
	if _, ok = xeLoose(a, sel, ok, topicDriver); ok {
		t.Error("/taixe rồi «thôi» → không trả lời")
	}
}

// nút chọn từng xe → thông tin xe đó theo chủ đề lệnh
func TestXeCarButtons(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	setSnapshotForTest(s)
	defer setSnapshotForTest(snapshot{})
	g := plain(xeQuickAnswer(Config{}, "xq:g:x:E2612011TNIKG3Y", true, now))
	if !strings.Contains(g, "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến") || !strings.Contains(g, "Xe chở 2 kiện") || !strings.Contains(g, "Tài xế là Đạt Minh Đăng, số 0334142566") ||
		!strings.Contains(g, "Biển số 43H-02327") {
		t.Errorf("nút xe (lệnh /xe): %s", g)
	}
	g = plain(xeQuickAnswer(Config{}, "xq:t:x:E261205OD0TN64W", true, now))
	if !strings.Contains(g, "QB_HU_01") || !strings.Contains(g, "Tài xế là Lân NCC, số 0983340897") || strings.Contains(g, "kiện") {
		t.Errorf("nút xe (lệnh /taixe): %s", g)
	}
	g = plain(xeQuickAnswer(Config{}, "xq:k:x:E261205OD0TN64W", true, now))
	if !strings.Contains(g, "Cần nhận 112 kiện") || strings.Contains(g, "Tài xế") {
		t.Errorf("nút xe (lệnh /kien): %s", g)
	}
	rows, _ := xeAskButtons(Config{}, s, topicCa)["inline_keyboard"].([][]map[string]string)
	if len(rows) != 2 {
		t.Errorf("/caxe không có nút từng xe: %+v", rows)
	}
}

func TestXeBareListCap(t *testing.T) {
	now := time.Now()
	var up []Transport
	for i := 0; i < xeBareMax+3; i++ {
		up = append(up, Transport{PartnerTransportationCode: fmt.Sprintf("E%02d", i), RouteScheduleName: "R", ExpectedArrivalTime: now.Add(time.Hour).UTC().Format(time.RFC3339)})
	}
	l := plain(xeBareList(nil, up, now))
	if strings.Count(l, "🔵") != xeBareMax || !strings.Contains(l, "và 3 xe nữa") {
		t.Errorf("%s", l)
	}
}
