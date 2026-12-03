package main

import (
	"strings"
	"testing"
	"time"
)

func TestFixReplyStart(t *testing.T) {
	for in, want := range map[string]string{
		"ạ, em đã hiểu ý rồi ạ 😄": "Dạ, em đã hiểu ý rồi ạ 😄",
		"ạ ơi, ngủ thôi nè":       "Dạ ơi, ngủ thôi nè",
		"hey đỗ ạ, bot chỉ…":      "Hey đỗ ạ, bot chỉ…",
		"Dạ em đây!":              "Dạ em đây!",
		"😄 ok anh":                "😄 ok anh",
	} {
		if got := fixReplyStart(in); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
}

func TestTonePromptAndSettings(t *testing.T) {
	defer botTestDir(t)()
	_ = saveCfg(Config{})
	cfg := loadCfg()
	if cfg.toneLabel() != "😄 Vui đùa · Vừa" {
		t.Fatalf("mặc định phải là Vui đùa mức 2: %s", cfg.toneLabel())
	}
	if !strings.Contains(aiSystemPrompt(cfg), "không mở đầu câu trả lời bằng \"ạ\"") {
		t.Error("prompt phải dặn không mở đầu bằng ạ")
	}
	applyAISetting(cfg, "tone", "nghiem")
	applyAISetting(loadCfg(), "tonelvl", "3")
	cfg = loadCfg()
	p := aiSystemPrompt(cfg)
	if cfg.toneLabel() != "🎩 Nghiêm túc · Rất gọn" || !strings.Contains(p, "như báo cáo") || strings.Contains(p, "hay đùa") {
		t.Errorf("đổi giọng không vào prompt: %s", cfg.toneLabel())
	}
	txt, _ := toneView(cfg)
	if !strings.Contains(txt, "Nghiêm túc · Rất gọn") {
		t.Error("trang giọng điệu thiếu giọng hiện tại")
	}
	applyAISetting(cfg, "tone", "cute")
	if !strings.Contains(aiSystemPrompt(loadCfg()), "Siêu dễ thương") {
		t.Error("giữ mức 3 khi đổi kiểu")
	}
}

func TestJustUpdatedQuietResume(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	if justUpdated(now) {
		t.Fatal("chưa cập nhật gì")
	}
	saveUpdateState(updateState{From: "2.30.7", To: version, At: now.UnixMilli()})
	if !justUpdated(now) {
		t.Fatal("vừa cài bản mới phải nhận ra")
	}
	if justUpdated(now.Add(time.Hour)) {
		t.Error("quá 30 phút thì coi như khởi động bình thường")
	}
	saveUpdateState(updateState{From: "2.30.7", To: version, At: now.UnixMilli(), Confirmed: true})
	if justUpdated(now) {
		t.Error("đã quét xong thì không còn là vừa cài")
	}
	if m := resumeQuietMsg(nil, make([]Transport, 2)); !strings.Contains(m, "Sắp đến: <b>2</b>") {
		t.Error(m)
	}
}

func TestNoDuplicateNewListAtShiftStart(t *testing.T) {
	msgs := []outMsg{loud("4 XE MỚI").as("moi"), loud("TĂNG").as("doikien")}
	if got := dropNewIfShift(msgs, true); len(got) != 1 || got[0].Kind != "doikien" {
		t.Fatalf("đầu ca phải bỏ tin xe mới trùng: %+v", got)
	}
	if got := dropNewIfShift(msgs, false); len(got) != 2 {
		t.Fatal("không phải đầu ca thì giữ nguyên")
	}
}

func TestPhoneLinkAndRouteMemo(t *testing.T) {
	for in, want := range map[string]string{
		"0334142566":   `<a href="tel:+84334142566">0334142566</a>`,
		"84966123132":  `<a href="tel:+84966123132">84966123132</a>`,
		"+84912345678": `<a href="tel:+84912345678">+84912345678</a>`,
		"12":           "12",
	} {
		if got := phoneLink(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
	up := []Transport{{PartnerTransportationCode: "X1", RouteScheduleName: "QB_HU_01"}}
	fillRoutes(up)
	arr := []Transport{{PartnerTransportationCode: "X1"}, {PartnerTransportationCode: "X2"}}
	fillRoutes(arr)
	if arr[0].RouteScheduleName != "QB_HU_01" || arr[1].RouteScheduleName != "" {
		t.Errorf("phải điền tuyến nhớ từ danh sách sắp đến: %+v", arr)
	}
	if h := tripHead(Transport{PartnerTransportationCode: "X2", TypeOps: "DELIVER"}); strings.Contains(h, "Tuyến: (") {
		t.Errorf("tuyến trống không được ra Tuyến: (Giao): %s", h)
	}
}

func TestFriendlyName(t *testing.T) {
	for in, want := range map[string]string{
		"3041592 - DUY - NVPTTT-306 Lê Duẩn": "Duy",
		"3022131_ Nhật Lê":                   "Nhật Lê",
		"Đỗ tiến Thành":                      "Đỗ Tiến Thành",
		"Cuu Ghn":                            "Cuu",
		"Hoàng phú thịnh Ggh":                "Hoàng Phú Thịnh",
		"@abc":                               "@abc",
		"3093905":                            "3093905",
	} {
		if got := friendlyName(in); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
	if c := callName("Hoàng phú thịnh Ggh"); !strings.HasPrefix(c, "anh/chị Thịnh") {
		t.Error(c)
	}
	if c := callName("Đỗ tiến Thành"); !strings.HasPrefix(c, "anh/chị Thành") {
		t.Error(c)
	}
	if c := callName("3041592 - DUY - NVPTTT-306 Lê Duẩn"); !strings.HasPrefix(c, "anh/chị Duy") || strings.Contains(c, "3041592") {
		t.Error(c)
	}
}
