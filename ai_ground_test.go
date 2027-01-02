package main

import (
	"strings"
	"testing"
	"time"
)

func TestAIFactsBlockShifts(t *testing.T) {
	f := aiFactsBlock(Config{Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"})
	for _, want := range []string{"Ca 1: 05:00–08:00", "Ca 3: 18:00–21:00", "/backlog", "/in MÃĐƠN", "KHÔNG LÀM ĐƯỢC"} {
		if !strings.Contains(f, want) {
			t.Errorf("thiếu %q:\n%s", want, f)
		}
	}
	if strings.Contains(f, "/nhatky") || strings.Contains(f, "/hoi") {
		t.Error("không liệt kê lệnh kỹ thuật / lệnh hỏi AI")
	}
}

func TestOrderCodesAndNhipAsk(t *testing.T) {
	if got := strings.Join(orderCodesIn("mã GRL7TST4 đi đâu, xe 19h30 với 45P"), ","); got != "GRL7TST4" {
		t.Errorf("mã đơn: %q", got)
	}
	if len(orderCodesIn("xe QB tới chưa")) != 0 {
		t.Error("không có mã")
	}
	if !nhipAsk("xe hay đến mấy giờ") || !nhipAsk("giờ nào xe thường tới") || nhipAsk("xe QB tới chưa") {
		t.Error("nhipAsk")
	}
}

func TestAIToolBlockCode(t *testing.T) {
	defer botTestDir(t)()
	b := aiToolBlock(Config{}, "GRL7TST4 tới đâu rồi", time.Now())
	if !strings.Contains(b, "/don GRL7TST4") || !strings.Contains(b, "/in GRL7TST4") {
		t.Errorf("ghi chú mã đơn:\n%s", b)
	}
	if aiToolBlock(Config{}, "chào bot", time.Now()) != "" {
		t.Error("câu thường không thêm gì")
	}
}

func TestUngroundedClocks(t *testing.T) {
	ground := "Ca 1: 05:00–08:00\nCa 2: 11:00–14:00\n- MT | đến lúc 19:42"
	if bad := ungroundedClocks("Ca 1 từ 5h00 đến 08:00, xe MT tới 19:42", ground); len(bad) != 0 {
		t.Errorf("giờ có trong dữ liệu: %v", bad)
	}
	if bad := ungroundedClocks("Ca 1 từ 05:00 đến 11:00", ground); len(bad) != 0 {
		t.Errorf("11:00 có trong dữ liệu: %v", bad)
	}
	if bad := ungroundedClocks("Ca 3 bắt đầu 17:30", ground); len(bad) != 1 || bad[0] != "17:30" {
		t.Errorf("giờ bịa: %v", bad)
	}
}

func TestDropPromises(t *testing.T) {
	in := "Dạ, em không tra được mã GRL7TST4. Nếu có cập nhật mới em sẽ báo ngay cho anh nhé! Anh gõ /in GRL7TST4 để xem tem."
	out := dropPromises(in)
	if strings.Contains(out, "báo ngay") || !strings.Contains(out, "/in GRL7TST4") || !strings.Contains(out, "không tra được") {
		t.Errorf("bỏ câu hứa: %q", out)
	}
	if dropPromises("Em sẽ báo lại.") != "Em sẽ báo lại." {
		t.Error("cả câu là hứa → giữ nguyên (không trả rỗng)")
	}
	if s := "Hôm nay có 12 xe."; dropPromises(s) != s {
		t.Error("câu thường giữ nguyên")
	}
}

func TestSelfAsk(t *testing.T) {
	for q, want := range map[string]bool{"E viết bằng ngôn ngữ gì bot": true, "em viết bằng gì": true, "Em được viết bằng ngôn ngữ nào?": true, "ai làm ra em": true,
		"bot ơi ai viết mi rứa": true, "mày code bằng gì": true, "website viết bằng ngôn ngữ gì": false, "ngôn ngữ nào khó nhất": false, "ai viết bài hát này": false, "xe tới chưa em": false} {
		if selfAsk(q) != want {
			t.Errorf("%q → %v", q, !want)
		}
	}
	if s := selfNote(true); !strings.Contains(s, "Go") || !strings.Contains(s, version) {
		t.Error(s)
	}
	if s := selfNote(false); strings.Contains(s, "Go") || strings.Contains(s, "Windows") || strings.Contains(s, "Gemini") {
		t.Error("người ngoài không được biết chi tiết:", s)
	}
}
