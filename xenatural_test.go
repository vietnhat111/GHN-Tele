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
	return plain(xeNatural(a, sel, phoneOK, cfg.reactHot(), now))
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
		{"tài xế xe MT là ai", "Dạ, xe MT_HU_01 (…KG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Đạt Minh Đăng, số 0334142566.", true},
		{"sđt tài xế xe MT", "Dạ, xe MT_HU_01 (…KG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Đạt Minh Đăng.", false},
		{"xe QB_HU_01 mấy kiện, nhiều không", "Dạ, xe QB_HU_01 (…N64W) vào kho từ " + in + " rồi. Cần nhận 112 kiện, trong đó 94 cồng kềnh — mức vừa thôi.", true},
		{"biển số xe MT", "Dạ, xe MT_HU_01 (…KG3Y) dự kiến " + eta + " tới, còn khoảng 1 tiếng 27 phút nữa. Biển số 43H-02327.", true},
		{"tài xế xe QB_HU_DN_01", "Chưa gán tài xế.", true},
	} {
		if a := natural(t, Config{}, c.q, s, c.phone, now); !strings.Contains(a, c.want) {
			t.Errorf("%q:\n có: %s\ncần: %s", c.q, a, c.want)
		}
	}
	// nhiều xe: 1 câu mở đầu + mỗi xe 1 dòng
	a := natural(t, Config{}, "xe sắp đến mấy kiện", s, true, now)
	if !strings.HasPrefix(a, "Dạ, có 2 xe sắp đến, tổng 2 kiện:") || !strings.Contains(a, "• MT_HU_01 (…KG3Y): dự kiến "+eta+" tới; 2 kiện") ||
		!strings.Contains(a, "• QB_HU_DN_01 (…E1L5):") || strings.Contains(a, "📦") || strings.Contains(a, "🕐") {
		t.Errorf("nhiều xe:\n%s", a)
	}
	// nhóm chỉ có 1 xe → nói liền một mạch, không lặp tổng
	if a := natural(t, Config{}, "xe trong kho bao nhiêu kiện", s, true, now); a != "Dạ, có 1 xe đang trong kho là QB_HU_01 (…N64W), vào kho từ "+in+" rồi, chưa bàn giao. Cần nhận 112 kiện, trong đó 94 cồng kềnh." &&
		a != "Dạ, có 1 xe đang trong kho là QB_HU_01 (…N64W), vào kho từ "+in+" rồi. Cần nhận 112 kiện, trong đó 94 cồng kềnh." {
		t.Errorf("nhóm 1 xe: %q", a)
	}
	// hỏi chung về ca, không có chữ "xe"
	for _, q := range []string{"ca 2 thế nào bot", "ca 2 sao rồi", "tình hình ca 2"} {
		if a := natural(t, Config{}, q, s, true, now); !strings.HasPrefix(a, "Dạ, ca 2 (11:00–18:00) có 1 xe là QB_HU_01 (…N64W), vào kho từ "+in+" rồi") || !strings.Contains(a, "Cần nhận 112 kiện") {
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
	facts := "Dạ, xe MT_HU_01 (…KG3Y) dự kiến 19:30 tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Đạt Minh Đăng, số 0334142566."
	must := []string{"MT_HU_01", "Đạt Minh Đăng", "0334142566"}
	for ans, want := range map[string]bool{
		"Dạ anh Thành, xe MT_HU_01 đuôi KG3Y 19:30 mới tới, còn 1 tiếng 27 phút nữa. Anh Đạt Minh Đăng lái, số 0334142566 nha.": true,
		"Dạ xe MT_HU_01 19:30 tới, còn khoảng 1 tiếng rưỡi. Tài xế Đạt Minh Đăng, số 0334142566.":                               true,  // không thêm số nào
		"Dạ xe MT_HU_01 19:45 tới. Tài xế Đạt Minh Đăng, số 0334142566.":                                                        false, // đổi giờ
		"Dạ xe MT_HU_01 19:30 tới, chở 50 kiện. Tài xế Đạt Minh Đăng 0334142566.":                                               false, // bịa số kiện
		"Dạ xe MT_HU_01 19:30 tới. Tài xế Đăng, số 0334142566.":                                                                 false, // cắt tên
		"Dạ xe MT_HU_01 19:30 tới. Tài xế Đạt Minh Đăng, số 0334142567.":                                                        false, // sai SĐT
		"": false,
		strings.Repeat("xe MT_HU_01 Đạt Minh Đăng 0334142566 ", 40): false, // dài quá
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
	nat := xeNatural(a, sel, true, cfg.reactHot(), now)

	reply = "ạ, xe MT_HU_01 đuôi KG3Y " + eta + " mới tới anh, còn 1 tiếng 27 phút nữa. Lái là anh Đạt Minh Đăng, số 0334142566 nha."
	said := xePhrase(cfg, a, sel, true, nat, "Đỗ Tiến Thành", q, now)
	if said == "" {
		t.Fatalf("AI nói đúng số liệu → phải dùng. Gửi AI: %s", seen)
	}
	if !strings.Contains(seen, "SỐ LIỆU") || !strings.Contains(seen, "0334142566") || !strings.Contains(seen, "Thành") {
		t.Errorf("lời nhờ AI thiếu số liệu / người hỏi: %s", seen)
	}
	html := xeLinkPhones(esc(fixReplyStart(said)), sel.List)
	if !strings.HasPrefix(html, "Dạ, xe MT_HU_01") || !strings.Contains(html, `<a href="tel:`) {
		t.Errorf("câu gửi đi: %s", html)
	}
	reply = "Dạ xe MT_HU_01 khoảng 20:00 tới, tài xế Đạt Minh Đăng 0334142566."
	if xePhrase(cfg, a, sel, true, nat, "Thành", q, now) != "" {
		t.Error("AI đổi giờ → phải bỏ, dùng câu tự ghép")
	}
	status = 500
	if xePhrase(cfg, a, sel, true, nat, "Thành", q, now) != "" {
		t.Error("AI lỗi → dùng câu tự ghép")
	}
}
