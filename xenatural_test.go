package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func natural(t *testing.T, cfg Config, q string, s snapshot, phoneOK bool, now time.Time) string {
	t.Helper()
	a, sel, ok := xeMatch(cfg, q, s, now)
	if !ok {
		return ""
	}
	return plain(xeNatural(a, sel, phoneOK, cfg.reactHot(), xeHist{}, now))
}

func TestXeNatural(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	eta := now.Add(87 * time.Minute).Format("15:04")
	in := now.Add(-30 * time.Minute).Format("15:04")
	for _, c := range []struct {
		q, want string
		phone   bool
	}{
		{"tài xế xe MT là ai", "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Tú Minh Khang, số 0900000001.", true},
		{"sđt tài xế xe MT", "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Tú Minh Khang.", false},
		{"xe QB_HU_01 mấy kiện, nhiều không", "Dạ, xe QB_HU_01 (E261205OD0TN64W) vào kho từ " + in + " rồi. Cần nhận 112 kiện, trong đó 94 cồng kềnh — mức vừa thôi.", true},
		{"biển số xe MT", "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Biển số 43H-00001.", true},
		{"tài xế xe QB_HU_DN_01", "Chưa gán tài xế.", true},
	} {
		if a := natural(t, Config{}, c.q, s, c.phone, now); !strings.Contains(a, c.want) {
			t.Errorf("%q:\n có: %s\ncần: %s", c.q, a, c.want)
		}
	}
	// nhiều xe: 1 câu mở đầu + mỗi xe 1 dòng
	a := natural(t, Config{}, "xe sắp đến mấy kiện", s, true, now)
	if !strings.HasPrefix(a, "Dạ, có 2 xe sắp đến, tổng 2 kiện.\n🔵 "+eta+" · MT_HU_01 · còn 1g27 · 2 kiện\n🔵 ") ||
		!strings.HasSuffix(a, " · QB_HU_DN_01 · còn 1g47 · chưa có kiện") || strings.Contains(a, "E26") || strings.Contains(a, "•") {
		t.Errorf("nhiều xe:\n%s", a)
	}
	// hỏi tài xế nhiều xe: cùng kiểu dòng, cột cuối là tài xế (chat lạ thì không có số)
	if a := natural(t, Config{}, "xe sắp đến tài xế là ai", s, true, now); !strings.Contains(a, "🔵 "+eta+" · MT_HU_01 · còn 1g27 · Tú Minh Khang 0900000001") || strings.Contains(a, "kiện") {
		t.Errorf("tài xế nhiều xe:\n%s", a)
	}
	if a := natural(t, Config{}, "xe sắp đến tài xế là ai", s, false, now); strings.Contains(a, "0900000001") || !strings.Contains(a, "Tú Minh Khang") {
		t.Errorf("chat lạ không được thấy số:\n%s", a)
	}
	if pkgShort(WillDropOff{NumOfPkg: 9, NumOfPkgBulky: 3}) != "12 kiện (3 CK)" || pkgShort(WillDropOff{}) != "chưa có kiện" {
		t.Error("pkgShort")
	}
	// nhóm chỉ có 1 xe → nói liền một mạch, không lặp tổng
	if a := natural(t, Config{}, "xe trong kho bao nhiêu kiện", s, true, now); a != "Dạ, có 1 xe đang trong kho là QB_HU_01 (E261205OD0TN64W), vào kho từ "+in+" rồi, chưa bàn giao. Cần nhận 112 kiện, trong đó 94 cồng kềnh." &&
		a != "Dạ, có 1 xe đang trong kho là QB_HU_01 (E261205OD0TN64W), vào kho từ "+in+" rồi. Cần nhận 112 kiện, trong đó 94 cồng kềnh." {
		t.Errorf("nhóm 1 xe: %q", a)
	}
	// hỏi chung về ca, không có chữ "xe"
	for _, q := range []string{"ca 2 thế nào bot", "ca 2 sao rồi", "tình hình ca 2"} {
		if a := natural(t, Config{}, q, s, true, now); !strings.HasPrefix(a, "Dạ, ca 2 (11:00–14:00) có 1 xe là QB_HU_01 (E261205OD0TN64W), vào kho từ "+in+" rồi") || !strings.Contains(a, "Cần nhận 112 kiện") {
			t.Errorf("%q: %q", q, a)
		}
	}
	if natural(t, Config{}, "ca 2 mấy người làm", s, true, now) != "" {
		t.Error("hỏi chuyện khác về ca → để AI lo")
	}
	// không có xe
	if a := natural(t, Config{}, "xe đã rời kho mấy kiện", s, true, now); a != "Dạ, không có xe nào đã rời kho hôm nay." {
		t.Errorf("không có xe: %q", a)
	}
	// xe trễ
	late := s
	late.Up = []Transport{{PartnerTransportationCode: "E2612011TNIKG3Y", RouteScheduleName: "MT_HU_01",
		ExpectedArrivalTime: now.Add(-20 * time.Minute).UTC().Format("2006-01-02T15:04:05Z")}}
	if a := natural(t, Config{}, "xe MT tới chưa", late, true, now); !strings.Contains(a, "nhưng đang trễ 20 phút rồi") {
		t.Errorf("xe trễ: %s", a)
	}
	if natural(t, Config{}, "mấy giờ rồi", s, true, now) != "" || natural(t, Config{}, "giá vàng hôm nay", s, true, now) != "" {
		t.Error("câu không phải hỏi xe → để AI lo")
	}
}

func TestXeSaysTrue(t *testing.T) {
	facts := "Dạ, xe MT_HU_01 (E2612011TNIKG3Y) dự kiến 19:30 tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Tú Minh Khang, số 0900000001."
	must := []string{"MT_HU_01", "Tú Minh Khang", "0900000001"}
	for ans, want := range map[string]bool{
		"Dạ anh Thành, xe MT_HU_01 đuôi KG3Y 19:30 mới tới, còn 1 tiếng 27 phút nữa. Anh Tú Minh Khang lái, số 0900000001 nha.": true,
		"Dạ xe MT_HU_01 19:30 tới, còn khoảng 1 tiếng rưỡi. Tài xế Tú Minh Khang, số 0900000001.":                               true,  // không thêm số nào
		"Dạ xe MT_HU_01 19:45 tới. Tài xế Tú Minh Khang, số 0900000001.":                                                        false, // đổi giờ
		"Dạ xe MT_HU_01 19:30 tới, chở 50 kiện. Tài xế Tú Minh Khang 0900000001.":                                               false, // bịa số kiện
		"Dạ xe MT_HU_01 19:30 tới. Tài xế Khang, số 0900000001.":                                                                false, // cắt tên
		"Dạ xe MT_HU_01 19:30 tới. Tài xế Tú Minh Khang, số 0900000099.":                                                        false, // sai SĐT
		"": false,
		strings.Repeat("xe MT_HU_01 Tú Minh Khang 0900000001 ", 40): false, // dài quá
	} {
		if xeSaysTrue(ans, facts, must) != want {
			t.Errorf("xeSaysTrue(%q) phải = %v", clip(ans, 60), want)
		}
	}
}

// AI nói đúng → dùng câu AI (SĐT bấm gọi được); AI đổi số → dùng câu tự ghép; AI lỗi → câu tự ghép.
func TestXePhraseWithAI(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	s := xeSnap(now)
	eta := now.Add(87 * time.Minute).Format("15:04")
	reply, status := "", 200
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = string(b)
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer srv.Close()
	old := groqBase
	groqBase = srv.URL
	defer func() { groqBase = old }()
	k, _ := sealSecret("gsk_groq-key-123456789")
	cfg := Config{GroqKey: k, GroqModel: "openai/gpt-oss-120b", AIEnabled: true}
	q := "tài xế xe MT là ai"
	a, sel, ok := xeMatch(cfg, q, s, now)
	if !ok {
		t.Fatal("phải nhận ra câu hỏi xe")
	}
	nat := xeNatural(a, sel, true, cfg.reactHot(), xeHist{}, now)

	reply = "ạ, xe MT_HU_01 đuôi KG3Y " + eta + " mới tới anh, còn 1 tiếng 27 phút nữa. Lái là anh Tú Minh Khang, số 0900000001 nha."
	said := xePhrase(cfg, nat, xeMust(a, sel.List, true), "Đỗ Tiến Thành", q, now)
	if said == "" {
		t.Fatalf("AI nói đúng số liệu → phải dùng. Gửi AI: %s", seen)
	}
	if !strings.Contains(seen, "SỐ LIỆU") || !strings.Contains(seen, "0900000001") || !strings.Contains(seen, "Thành") {
		t.Errorf("lời nhờ AI thiếu số liệu / người hỏi: %s", seen)
	}
	html := xeLinkPhones(esc(fixReplyStart(said)), sel.List)
	if !strings.HasPrefix(html, "Dạ, xe MT_HU_01") || !strings.Contains(html, `<a href="tel:`) {
		t.Errorf("câu gửi đi: %s", html)
	}
	wrong := now.Add(150 * time.Minute).Format("15:04") // giờ khác hẳn giờ thật (trước ghi cứng 20:00: chạy test lúc 18:33 thì trùng)
	reply = "Dạ xe MT_HU_01 khoảng " + wrong + " tới, tài xế Tú Minh Khang 0900000001."
	if xePhrase(cfg, nat, xeMust(a, sel.List, true), "Thành", q, now) != "" {
		t.Error("AI đổi giờ → phải bỏ, dùng câu tự ghép")
	}
	// nhiều xe: AI chỉ viết câu mở đầu; lệch số hoặc tự liệt kê (xuống dòng) thì bỏ
	la, lsel, _ := xeMatch(cfg, "xe sắp đến mấy kiện", s, now)
	lead, rows, _ := strings.Cut(xeNatural(la, lsel, true, cfg.reactHot(), xeHist{}, now), "\n")
	reply = "Dạ còn 2 xe nữa anh, xe đầu " + eta + " mới tới nên còn thong thả, tổng có 2 kiện thôi."
	if said := xePhraseLead(cfg, lead, rows, "Thành", "xe sắp đến mấy kiện", now); said != reply || !strings.Contains(seen, "RIÊNG LẦN NÀY") {
		t.Errorf("câu mở đầu đúng số thì dùng: %q", said)
	}
	reply = "Dạ còn 2 xe, tổng 9 kiện anh."
	if xePhraseLead(cfg, lead, rows, "Thành", "xe sắp đến mấy kiện", now) != "" {
		t.Error("câu mở đầu lệch số → bỏ")
	}
	reply = "Dạ còn 2 xe anh.\nMT_HU_01 " + eta
	if xePhraseLead(cfg, lead, rows, "Thành", "xe sắp đến mấy kiện", now) != "" {
		t.Error("AI tự liệt kê từng xe → bỏ")
	}
	status = 500
	if xePhrase(cfg, nat, xeMust(a, sel.List, true), "Thành", q, now) != "" {
		t.Error("AI lỗi → dùng câu tự ghép")
	}
}

func TestShiftCompare(t *testing.T) {
	for _, c := range []struct {
		today int
		past  []int
		want  string
	}{
		{130, []int{100, 90, 110}, "nhiều hơn mọi ngày khoảng 30% (thường khoảng 100 kiện)"},
		{60, []int{100, 90, 110}, "ít hơn mọi ngày khoảng 40% (thường khoảng 100 kiện)"},
		{105, []int{100, 90, 110}, "ngang mọi ngày (thường khoảng 100 kiện)"},
		{310, []int{100, 90, 110}, "gấp khoảng 3 lần mọi ngày (thường khoảng 100 kiện)"},
		{130, []int{100, 90}, ""}, // chưa đủ ngày
		{130, []int{0, 0, 0}, ""},
	} {
		if g := shiftCompare(c.today, c.past); g != c.want {
			t.Errorf("shiftCompare(%d, %v) = %q, muốn %q", c.today, c.past, g, c.want)
		}
	}
}

// ghi tải từng ca mỗi lần quét → hôm sau hỏi "ca 2 thế nào" có câu so với mọi ngày
func TestShiftHistoryFeedsAnswer(t *testing.T) {
	defer botTestDir(t)()
	caHistLast = ""
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	cfg := Config{}
	for d := 3; d >= 1; d-- { // 3 ngày trước: ca 2 mỗi ngày 1 xe 56 kiện
		at := now.AddDate(0, 0, -d)
		it := Transport{PartnerTransportationCode: "OLD" + at.Format("0102"), RouteScheduleName: "QB_HU_01",
			ExpectedArrivalTime: at.Add(-20 * time.Minute).UTC().Format("2006-01-02T15:04:05Z"), WillDropOff: WillDropOff{NumOfPkg: 56}}
		noteShiftLoads(cfg, snapshot{Arr: []Transport{it}, At: at})
	}
	s := xeSnap(now)
	noteShiftLoads(cfg, s)
	a, sel, ok := xeMatch(cfg, "ca 2 thế nào bot", s, now)
	if !ok || sel.Ca != 2 || !a.Rate {
		t.Fatalf("phải hiểu là hỏi ca 2, kèm nhận định: ok=%v ca=%d rate=%v", ok, sel.Ca, a.Rate)
	}
	got := plain(xeNatural(a, sel, true, cfg.reactHot(), xeHistOf(cfg, sel, now), now))
	if !strings.Contains(got, "Cần nhận 112 kiện, trong đó 94 cồng kềnh — nhiều đó 🔥, gấp khoảng 2 lần mọi ngày (thường khoảng 56 kiện).") {
		t.Errorf("câu so với mọi ngày:\n%s", got)
	}
	// ca 3 (18:00–21:00) chưa hết giờ → ghi rõ "tính tới giờ"
	for d := 3; d >= 1; d-- {
		at := now.AddDate(0, 0, -d)
		it := Transport{PartnerTransportationCode: "OLD3" + at.Format("0102"), RouteScheduleName: "MT_HU_01",
			ExpectedArrivalTime: at.Add(30 * time.Minute).UTC().Format("2006-01-02T15:04:05Z"), WillDropOff: WillDropOff{NumOfPkg: 40}}
		noteShiftLoads(cfg, snapshot{Up: []Transport{it}, At: at})
	}
	a, sel, _ = xeMatch(cfg, "ca 3 thế nào", s, now)
	if g := plain(xeNatural(a, sel, true, cfg.reactHot(), xeHistOf(cfg, sel, now), now)); !strings.Contains(g, "tổng 2 kiện — ca chưa hết nên còn có thể thêm, mức thường ngày của ca này là khoảng 40 kiện.\n🔵 ") {
		t.Errorf("ca chưa hết giờ:\n%s", g)
	}
	// hỏi 1 xe cụ thể thì không so theo ca
	a, sel, _ = xeMatch(cfg, "xe MT mấy kiện", s, now)
	if g := plain(xeNatural(a, sel, true, cfg.reactHot(), xeHistOf(cfg, sel, now), now)); strings.Contains(g, "mọi ngày") {
		t.Errorf("hỏi 1 xe không so theo ca: %s", g)
	}
}

func TestXeFollowUp(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	chat := "-100follow"
	a, sel, _ := xeMatch(Config{}, "xe MT tới chưa", s, now)
	xeRemember(chat, sel, now)
	follow := func(q string, at time.Time) string {
		a, sel, _ = xeMatch(Config{}, q, s, at)
		fs, ok := xeFollowUp(q, a, sel, xeRecall(chat, at), s)
		if !ok {
			return ""
		}
		return plain(xeNatural(a, fs, true, 150, xeHist{}, at))
	}
	if g := follow("ai lái vậy", now.Add(time.Minute)); !strings.Contains(g, "MT_HU_01") || !strings.Contains(g, "Tài xế là Tú Minh Khang, số 0900000001") {
		t.Errorf("hỏi tiếp tài xế: %q", g)
	}
	if g := follow("mấy kiện?", now.Add(2*time.Minute)); !strings.Contains(g, "MT_HU_01") || !strings.Contains(g, "2 kiện") || strings.Contains(g, "QB_") {
		t.Errorf("hỏi tiếp số kiện: %q", g)
	}
	for _, q := range []string{"khi nào nghỉ", "còn xe nào không", "tất cả mấy kiện", "bot ơi hôm nay ăn gì"} {
		if g := follow(q, now.Add(time.Minute)); g != "" {
			t.Errorf("%q không phải hỏi tiếp về xe vừa nhắc: %q", q, g)
		}
	}
	if g := follow("ai lái vậy", now.Add(6*time.Minute)); g != "" {
		t.Errorf("quá 5 phút thì quên: %q", g)
	}
	// câu trước nói về nhiều xe quá → không nhớ
	a, sel, _ = xeMatch(Config{}, "xe ca 3 mấy kiện", s, now)
	sel.List = append(sel.List, sel.List...)
	xeRemember(chat, sel, now)
	if xeRecall(chat, now) != nil {
		t.Error("hơn 3 xe thì không nhớ")
	}
}

func TestXePast(t *testing.T) {
	defer botTestDir(t)()
	caHistLast = ""
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	cfg := Config{}
	y := now.AddDate(0, 0, -1)
	at := func(h int) string {
		return time.Date(y.Year(), y.Month(), y.Day(), h, 0, 0, 0, time.Local).UTC().Format("2006-01-02T15:04:05Z")
	}
	noteShiftLoads(cfg, snapshot{At: y, Arr: []Transport{
		{PartnerTransportationCode: "A1", ExpectedArrivalTime: at(8), WillDropOff: WillDropOff{NumOfPkg: 40}},
		{PartnerTransportationCode: "A2", ExpectedArrivalTime: at(13), WillDropOff: WillDropOff{NumOfPkg: 20, NumOfPkgBulky: 94}},
		{PartnerTransportationCode: "A3", ExpectedArrivalTime: at(14), WillDropOff: WillDropOff{NumOfPkg: 30}},
	}})
	recordDay(now.AddDate(0, 0, -2), dayTotals{Xe: 4, Kien: 321, Bulky: 50})
	ask := func(q string) string { return plain(xePast(cfg, q, true, now)) }
	for q, want := range map[string]string{
		"hôm qua ca 2 bao nhiêu kiện": "Dạ, hôm qua (06/12) ca 2 (11:00–14:00) có 2 xe, tổng 144 kiện (94 cồng kềnh).",
		"hôm qua ca tối mấy kiện":     "Dạ, hôm qua (06/12) ca 3 (18:00–21:00) không có xe nào.",
		"hôm qua mấy xe":              "Dạ, hôm qua (06/12) có 3 xe, tổng 184 kiện (94 cồng kềnh):\n• Ca 1 (05:00–08:00): 1 xe, 40 kiện\n• Ca 2 (11:00–14:00): 2 xe, 144 kiện",
		"1 ngày trước ca 1 mấy kiện":  "Dạ, 1 ngày trước (06/12) ca 1 (05:00–08:00) có 1 xe, tổng 40 kiện.",
		"ngày 6/12 ca 1 mấy kiện":     "Dạ, ngày 06/12 ca 1 (05:00–08:00) có 1 xe, tổng 40 kiện.",
		"hôm kia bao nhiêu kiện":      "Dạ, hôm kia (05/12) có 4 xe vào kho, tổng 321 kiện (50 cồng kềnh).",
		"hôm kia ca 2 mấy kiện":       "", // ngày đó chưa ghi theo ca → để AI
		"hôm qua tài xế xe MT là ai":  "", // không giữ tài xế ngày cũ
		"hôm qua ai trực":             "",
		"5 ngày trước mấy kiện":       "", // không có số liệu
		"xe ca 2 mấy kiện":            "",
	} {
		if g := ask(q); g != want {
			t.Errorf("%q:\n có: %q\ncần: %q", q, g, want)
		}
	}
}

func TestShiftRateByHistory(t *testing.T) {
	past := []int{100, 90, 110, 500} // 1 ngày đột biến không kéo lệch mức thường ngày (trung vị 105)
	if u, ok := usualKien(past); !ok || u != 105 {
		t.Fatalf("mức thường ngày = %d %v", u, ok)
	}
	for today, want := range map[int]string{140: "nhiều đó 🔥", 100: "mức vừa thôi", 70: "ít thôi, nhẹ nhàng 😎", 0: ""} {
		if g := shiftRate(today, past); g != want {
			t.Errorf("shiftRate(%d) = %q, muốn %q", today, g, want)
		}
	}
	if shiftRate(140, []int{100, 90}) != "" {
		t.Error("chưa đủ 3 ngày → dùng mốc cố định")
	}
	// tắt AI nói lại trong cài đặt → xeSay trả nguyên câu tự ghép, không gọi AI
	cfg := Config{AIEnabled: true, XePlain: true}
	if g := xeSay(cfg, chatTarget{}, &tgIncoming{From: &tgUser{}}, "q", "Dạ, câu tự ghép.", nil, nil, time.Now()); g != "Dạ, câu tự ghép." {
		t.Errorf("XePlain: %q", g)
	}
}

// sang ngày mới → sổ xe hôm trước được cất; hỏi "hôm qua ai lái xe MT" trả lời được
func TestPastXeDetail(t *testing.T) {
	defer botTestDir(t)()
	dayLogMu.Lock()
	dayLog = nil
	dayLogMu.Unlock()
	defer func() { dayLogMu.Lock(); dayLog = nil; dayLogMu.Unlock() }()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	y := time.Date(2026, 12, 6, 18, 3, 0, 0, time.Local)
	s := xeSnap(y)
	noteToday(s.Arr, s.Up, y) // hôm qua thấy 3 xe
	cfg := Config{}
	in := y.Add(-30 * time.Minute).Format("15:04")
	eta := y.Add(87 * time.Minute).Format("15:04")
	// chưa quét lần nào hôm nay → vẫn đọc được từ sổ trong ngày của hôm qua
	want := "Dạ, hôm qua (06/12) xe MT_HU_01 (E2612011TNIKG3Y) dự kiến " + eta + ", em không ghi được giờ vào kho. Tài xế là Tú Minh Khang, số 0900000001."
	if g := plain(xePast(cfg, "hôm qua ai lái xe MT", true, now)); g != want {
		t.Errorf("trước lần quét đầu ngày:\n có: %s\ncần: %s", g, want)
	}
	noteToday(nil, nil, now) // lần quét đầu hôm nay → cất sổ hôm qua
	if l := pastXeList(y); len(l) != 3 {
		t.Fatalf("sổ hôm qua phải có 3 xe: %d", len(l))
	}
	for q, w := range map[string]string{
		"hôm qua ai lái xe MT":         want,
		"hôm qua xe QB_HU_01 mấy kiện": "Dạ, hôm qua (06/12) xe QB_HU_01 (E261205OD0TN64W) vào kho lúc " + in + " (dự kiến " + y.Add(-20*time.Minute).Format("15:04") + "). Xe chở 112 kiện, trong đó 94 cồng kềnh.",
		"hôm qua biển số xe MT":        "Biển số 43H-00001.",
		"hôm qua ca 2 mấy kiện":        "Dạ, hôm qua (06/12) ca 2 (11:00–14:00) có 1 xe, tổng 112 kiện (94 cồng kềnh):\n• QB_HU_01 (E261205OD0TN64W): vào kho lúc " + in + "; 112 kiện, trong đó 94 cồng kềnh",
		"hôm qua tài xế nào chạy":      "• QB_HU_DN_01 (E2612013I36E1L5): dự kiến",
	} {
		if g := plain(xePast(cfg, q, true, now)); !strings.Contains(g, w) {
			t.Errorf("%q:\n có: %s\ncần: %s", q, g, w)
		}
	}
	if g := plain(xePast(cfg, "hôm qua sđt tài xế xe MT", false, now)); strings.Contains(g, "0900000001") || !strings.Contains(g, "Tú Minh Khang") {
		t.Errorf("chat lạ không đưa SĐT: %s", g)
	}
	if g := xePast(cfg, "hôm kia ai lái xe MT", true, now); g != "" {
		t.Errorf("ngày không có sổ → để AI: %q", g)
	}
	if g := xePast(cfg, "hôm qua ai trực", true, now); g != "" {
		t.Errorf("không phải chuyện xe: %q", g)
	}
}

// "Ca2 báo cáo" lúc đầu ca, ca chưa có xe (2 xe sắp đến thuộc ca 3) → trả lời thẳng, không để AI đoán
func TestShiftReportQuestion(t *testing.T) {
	now := time.Date(2026, 12, 7, 11, 0, 0, 0, time.Local)
	iso := func(h, m int) string {
		return time.Date(2026, 12, 7, h, m, 0, 0, time.Local).UTC().Format("2006-01-02T15:04:05Z")
	}
	s := snapshot{At: now, Up: []Transport{
		{PartnerTransportationCode: "E261206H4KL4SLS", RouteScheduleName: "MT_HU_01", ExpectedArrivalTime: iso(19, 30)},
		{PartnerTransportationCode: "E261206MI0TH8U7", RouteScheduleName: "QB_HU_DN_01", ExpectedArrivalTime: iso(19, 50)}},
		Gone: []Transport{{PartnerTransportationCode: "E261206AAAA1111", RouteScheduleName: "QB_HU_01", ExpectedArrivalTime: iso(6, 0), ArrivalTime: iso(6, 5), WillDropOff: WillDropOff{NumOfPkg: 50}}}}
	cfg := Config{}
	for _, q := range []string{"Ca2 báo cáo", "ca 2 báo cáo", "báo cáo ca 2", "ca 2", "ca2 bc nha", "tình hình ca 2", "ca 2 sao"} {
		a, sel, ok := xeMatch(cfg, q, s, now)
		if !ok || sel.Ca != 2 || !a.Pkg {
			t.Errorf("%q phải hiểu là hỏi tình hình xe ca 2: ok=%v ca=%d", q, ok, sel.Ca)
			continue
		}
		g := plain(xeEmptyShift(cfg, sel, s, now))
		if g != "Dạ, ca 2 (11:00–14:00) chưa có xe nào. Xe kế tiếp: MT_HU_01, dự kiến 19:30 (ca 3)." {
			t.Errorf("%q:\n%s", q, g)
		}
	}
	// ca đã qua mà không có xe → "không có"; ca có xe → không dùng câu này
	a, sel, _ := xeMatch(cfg, "ca 2 báo cáo", s, now.Add(8*time.Hour))
	if g := plain(xeEmptyShift(cfg, sel, s, now.Add(8*time.Hour))); !strings.HasPrefix(g, "Dạ, ca 2 (11:00–14:00) không có xe nào.") {
		t.Errorf("ca đã hết giờ: %s", g)
	}
	_, sel, _ = xeMatch(cfg, "ca 1 báo cáo", s, now)
	if xeEmptyShift(cfg, sel, s, now) != "" || len(sel.List) != 1 {
		t.Error("ca 1 có 1 xe → trả lời bình thường")
	}
	_ = a
	// hỏi tổng quan không nhắc ca
	for q, want := range map[string]bool{"báo cáo xe": true, "tình hình xe thế nào": true, "xe MT thế nào": true, "xe MT sao rồi": true,
		"ca 2 mấy người làm": false, "ca 2 ai trực": false, "ca 2 sao không ai làm": false, "ca 2 mấy giờ bắt đầu": false, "báo cáo": false, "thế nào rồi": false, "hôm nay ăn gì": false} {
		if _, _, ok := xeMatch(cfg, q, s, now); ok != want {
			t.Errorf("xeMatch(%q) = %v, muốn %v", q, ok, want)
		}
	}
}

// Đúng câu "Ca2" lúc 10:58 ngày 29/12: xe duy nhất của ca đã mất → không được nói «hiện có 1 xe».
func TestShiftAnswerLostTruck(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 58, 0, 0, time.Local)
	iso := func(h, m int) string {
		return time.Date(2026, 12, 29, h, m, 0, 0, time.Local).UTC().Format("2006-01-02T15:04:05Z")
	}
	lost := Transport{PartnerTransportationCode: "E261228AAAA1111", RouteScheduleName: "QB_HU_01", ExpectedArrivalTime: iso(11, 30)}
	left := Transport{PartnerTransportationCode: "E261228BBBB2222", RouteScheduleName: "MT_HU_01", ExpectedArrivalTime: iso(11, 0), ArrivalTime: iso(11, 5), WillDropOff: WillDropOff{NumOfPkg: 9}}
	s := snapshot{At: now, Gone: []Transport{lost}}
	_, sel, ok := xeMatch(Config{}, "Ca2", s, now)
	if !ok || len(sel.List) != 0 || len(sel.Lost) != 1 {
		t.Fatalf("%v %+v", ok, sel)
	}
	if g := plain(xeEmptyShift(Config{}, sel, s, now) + lostLine(sel)); g != "Dạ, ca 2 (11:00–14:00) chưa có xe nào.\n❌ QB_HU_01 (11:30) đã mất khỏi danh sách GHN." {
		t.Error(g)
	}
	s.Gone = append(s.Gone, left) // xe đã vào rồi rời kho vẫn tính là xe của ca
	if _, sel, _ = xeMatch(Config{}, "ca 2", s, now); len(sel.List) != 1 || len(sel.Lost) != 1 {
		t.Errorf("%+v", sel)
	}
	if _, sel, _ = xeMatch(Config{}, "xe QB_HU_01", s, now); len(sel.List) != 1 || lostLine(sel) != "" {
		t.Errorf("hỏi đích danh thì vẫn trả lời về xe đó: %+v", sel)
	}
}

// Chủ app dặn ngày 29/12: quá 12h mà ca 2 không có xe thì nói thẳng là off.
func TestShiftOffAnswer(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 29, h, m, 0, 0, time.Local) }
	iso := func(h, m int) string { return at(h, m).UTC().Format("2006-01-02T15:04:05Z") }
	lost := Transport{PartnerTransportationCode: "E261228AAAA1111", RouteScheduleName: "QB_HU_01", ExpectedArrivalTime: iso(13, 15)}
	next := Transport{PartnerTransportationCode: "E261228CCCC3333", RouteScheduleName: "MT_HU_01", ExpectedArrivalTime: iso(19, 30)}
	left := Transport{PartnerTransportationCode: "E261228BBBB2222", RouteScheduleName: "QB_HU_02", ExpectedArrivalTime: iso(11, 30), ArrivalTime: iso(11, 40)}
	say := func(q string, s snapshot, now time.Time) string {
		_, sel, ok := xeMatch(Config{}, q, s, now)
		if !ok {
			t.Fatalf("%q không hiểu là hỏi ca", q)
		}
		return plain(xeEmptyShift(Config{}, sel, s, now) + lostLine(sel))
	}
	s := snapshot{At: at(14, 0), Up: []Transport{next}, Gone: []Transport{lost}}
	const tail = " hôm nay off, không có xe. Xe kế tiếp: MT_HU_01, dự kiến 19:30 (ca 3).\n❌ QB_HU_01 (13:15) đã mất khỏi danh sách GHN."
	if g := say("ca 2 off phải ko bot", s, at(14, 1)); g != "Dạ đúng, ca 2"+tail {
		t.Error(g)
	}
	if g := say("ca 2", s, at(14, 1)); g != "Dạ, ca 2"+tail {
		t.Error(g)
	}
	if g := offAIText(Config{}, s, at(14, 1)); !strings.Contains(g, "ca 2 hôm nay OFF") || strings.Contains(g, "ca 3") {
		t.Error("AI phải biết:", g)
	}
	s.At = at(11, 25)
	if g := say("ca 2 off phải ko", s, at(11, 30)); !strings.Contains(g, "chưa có xe nào. Tới 12:00 mà vẫn chưa có thì mới tính là off.") {
		t.Error("chưa tới 12h:", g)
	}
	if g := say("ca 2", s, at(14, 1)); strings.Contains(g, "off") {
		t.Error("số liệu cũ từ 11:25 thì không dám nói off:", g)
	}
	s.At, s.Gap = at(14, 0), scanGap{Up: true}
	if g := say("ca 2", s, at(14, 1)); strings.Contains(g, "off") {
		t.Error("GHN trả thiếu thì không dám nói off:", g)
	}
	s.Gap, s.Gone = scanGap{}, []Transport{left}
	if _, sel, _ := xeMatch(Config{}, "ca 2 off phải ko", s, at(14, 1)); len(sel.List) != 1 || !sel.AskOff || shiftOff(surgeSegs(Config{}), 1, s, at(14, 1)) {
		t.Errorf("có xe đã vào rồi rời thì không off: %+v", sel)
	}
	for _, q := range []string{"ca 2 ai off", "ca 2 em off nha", "anh Tí off ca 2"} {
		if _, sel, ok := xeMatch(Config{}, q, s, at(14, 1)); ok || sel.AskOff {
			t.Errorf("%q: chuyện người nghỉ, không phải chuyện xe", q)
		}
	}
	for _, q := range []string{"Ko có xe tức là ca 2 off", "ca 2 hôm nay off à", "ca 2 nghỉ phải không"} {
		if _, sel, ok := xeMatch(Config{}, q, s, at(14, 1)); !ok || !sel.AskOff {
			t.Errorf("%q: đang hỏi ca có off không", q)
		}
	}
}

func TestCommandWithAccents(t *testing.T) {
	for in, want := range map[string]string{"/dạy a = b": "day", "/Đơn X": "don", "/in X": "in", "/day@BaoCaoxebot x": "day"} {
		if c, _ := cmdArgs(in); c != want {
			t.Errorf("%q → %q", in, c)
		}
	}
}

func TestClockTimesMustMatchWhole(t *testing.T) {
	facts := "Xe MT_HU_01 dự kiến 00:20, vào kho 08:05."
	for ans, want := range map[string]bool{"Xe MT_HU_01 00:20 tới": true, "Xe MT_HU_01 0h20 tới": false, "MT_HU_01 00:20 20:00": false, "xe MT_HU_01 8h05 vào kho rồi": false, "MT_HU_01 lúc 08h05": true, "MT_HU_01 lúc 20:00": false, "MT_HU_01 lúc 05:08": false} {
		if xeSaysTrue(ans, facts, []string{"MT_HU_01"}) != want {
			t.Errorf("%q phải %v", ans, want)
		}
	}
}
