package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nhatkySample = `2026-12-17 19:30:58 [watch] Quét: 3 xe sắp đến, 2 xe trong kho
2026-12-17 19:31:00 [telegram] Tin lỗi định dạng (Telegram: Bad Request: can't parse entities: x (http 400)) — đoạn đầu: "🟠 E261216I2GSG2UI"
2026-12-17 19:31:05 [telegram] Gửi lỗi (gửi tới 42: Post "https://api.telegram.org/bot123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw/sendMessage": context deadline exceeded) — thử lại 1 nơi sau 5s
2026-12-17 19:32:00 [session] SESSION eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U còn 120 phút
2026-12-17 19:33:00 [ai] Gemini lỗi https://x.googleapis.com/v1?key=AIzaSyA1234567890abcdefghijklmnop&alt=json
2026-12-17 19:34:00 [watch] Đã sửa tin xe E261216I2GSG2UI → bàn giao xong
`

func TestNhatkyRedactAndFilter(t *testing.T) {
	all := plain(nhatkyMsg(nhatkySample, "", []string{"MYSECRETSESSIONVALUE"}))
	for _, leak := range []string{"AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw", "eyJhbGciOiJIUzI1NiJ9", "AIzaSyA1234567890", "123456789:"} {
		if strings.Contains(all, leak) {
			t.Errorf("lộ bí mật %q:\n%s", leak, all)
		}
	}
	if !strings.Contains(all, "?key=•••") || !strings.Contains(all, "Quét: 3 xe") {
		t.Errorf("che giá trị, giữ phần còn lại:\n%s", all)
	}
	errs := plain(nhatkyMsg(nhatkySample, "loi", nil))
	if !strings.Contains(errs, "lỗi định dạng") || !strings.Contains(errs, "Gửi lỗi") || strings.Contains(errs, "Quét: 3 xe") || strings.Contains(errs, "bàn giao xong") {
		t.Errorf("lọc lỗi sai:\n%s", errs)
	}
	code := plain(nhatkyMsg(nhatkySample, "e261216i2gsg2ui", nil))
	if strings.Count(code, "E261216I2GSG2UI") != 2 {
		t.Errorf("lọc theo mã chuyến (không phân biệt hoa thường):\n%s", code)
	}
	if m := plain(nhatkyMsg(nhatkySample, "khongco", nil)); !strings.Contains(m, "Không có dòng nào khớp") {
		t.Error("không khớp phải báo")
	}
	if r := redactLine("x MYSECRETSESSIONVALUE y", []string{"MYSECRETSESSIONVALUE"}); r != "x ••• y" {
		t.Errorf("che giá trị cấu hình: %q", r)
	}
}

func TestNhatkyLimitsAndTail(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 500; i++ {
		b.WriteString("2026-12-17 20:00:00 [watch] dòng số " + strings.Repeat("x", 120) + "\n")
	}
	m := nhatkyMsg(b.String(), "", nil)
	if len(m) > 4096 {
		t.Fatalf("tin dài %d, quá giới hạn Telegram", len(m))
	}
	if !strings.Contains(plain(m), "dòng mới nhất") {
		t.Error("phải ghi đang xem bao nhiêu dòng mới nhất")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "a.log")
	_ = os.WriteFile(p+".old", []byte("cũ 1\n"), 0600)
	_ = os.WriteFile(p, []byte("mới 2\n"), 0600)
	if got := readLogTail(p); got != "cũ 1\nmới 2\n" {
		t.Errorf("đọc kèm tệp .old: %q", got)
	}
	if readLogTail(filepath.Join(dir, "khongco.log")) != "" {
		t.Error("không có tệp thì rỗng")
	}
}

func TestStripTelLinks(t *testing.T) {
	in := `👤 Tân · 📞 <a href="tel:+84812020220">0812020220</a>` + "\n<b>x</b>"
	if got := stripTelLinks(in); got != "👤 Tân · 📞 0812020220\n<b>x</b>" {
		t.Errorf("bỏ link gọi, giữ định dạng khác: %q", got)
	}
}

func TestCfgSecretsCoversKeys(t *testing.T) {
	s := cfgSecrets(Config{Session: "sessionvalue123", TelegramToken: "1:tokenvalue", LocationID: "22127000", GeminiKey: "sealedgemini"})
	joined := strings.Join(s, "|")
	if !strings.Contains(joined, "sessionvalue123") || !strings.Contains(joined, "1:tokenvalue") || !strings.Contains(joined, "sealedgemini") || strings.Contains(joined, "22127000") {
		t.Errorf("bí mật cấu hình: %v", s)
	}
}
