package main

import (
	"strings"
	"testing"
	"time"
)

func TestDohinhParse(t *testing.T) {
	m, u, b, err := dohinhParse([]string{"POST", "https://fe-nhanh-api.ghn.vn/api/x", `{"hub_ids":[{kho}]}`}, "22127000")
	if err != nil || m != "POST" || u == "" || b == nil {
		t.Fatalf("parse lỗi: %v %v %v %v", m, u, b, err)
	}
	if bm := b.(map[string]interface{}); bm["hub_ids"].([]interface{})[0].(float64) != 22127000 {
		t.Fatalf("chưa thay {kho}: %v", b)
	}
	if m, _, _, err = dohinhParse([]string{"https://inside-prd-api.ghn.vn/a"}, "1"); err != nil || m != "GET" {
		t.Fatalf("mặc định GET: %v %v", m, err)
	}
	if m, _, _, err = dohinhParse([]string{"https://inside-prd-api.ghn.vn/a", `{"a":1}`}, "1"); err != nil || m != "POST" {
		t.Fatalf("có payload mặc định POST: %v %v", m, err)
	}
	for _, bad := range [][]string{
		nil,
		{"http://fe-nhanh-api.ghn.vn/a"},
		{"https://evil.example.com/a"},
		{"https://fe-nhanh-api.ghn.vn.evil.com/a"},
		{"https://user:pw@fe-nhanh-api.ghn.vn/a"},
		{"POST", "https://fe-nhanh-api.ghn.vn/a", "{hỏng"},
		{"GET", "https://fe-nhanh-api.ghn.vn/a", `{"a":1}`},
	} {
		if _, _, _, err := dohinhParse(bad, "1"); err == nil {
			t.Errorf("phải từ chối %v", bad)
		}
	}
}

func TestDohinhShapeMask(t *testing.T) {
	data := []byte(`{"token":"abc.def.ghi","rows":[{"to_phone":"0912345678","code":"E26121234567","count":5,"to_name":"Nguyen Van A"}],"total":3}`)
	out := dohinhReport("GET", "https://fe-nhanh-api.ghn.vn/a", 200, data)
	for _, leak := range []string{"abc.def", "0912345678", "Nguyen Van A"} {
		if strings.Contains(out, leak) {
			t.Fatalf("lộ %q: %s", leak, out)
		}
	}
	if !strings.Contains(out, "[1 dòng]") || !strings.Contains(out, "count: 5") || !strings.Contains(out, "total: 3") {
		t.Fatalf("thiếu cấu trúc: %s", out)
	}
	if !strings.Contains(out, "E2***") && strings.Contains(out, "E26121234567") {
		t.Fatalf("mã dài chưa che: %s", out)
	}
	if r := dohinhReport("GET", "u", 502, []byte("<html>bad</html>")); !strings.Contains(r, "Không phải JSON") {
		t.Fatalf("phải báo không phải JSON: %s", r)
	}
	big := `{"a":[` + strings.Repeat(`{"x":1},`, 5) + `{"x":1}]}`
	if r := dohinhReport("GET", "u", 200, []byte(big)); len([]rune(r)) > dohinhMaxReply+10 {
		t.Fatal("tin quá dài")
	}
}

func TestDohinhRateLimitAndCall(t *testing.T) {
	calls := 0
	old := dohinhDo
	dohinhDo = func(method, target string, h map[string]string, body interface{}) (int, []byte, error) {
		calls++
		if h["Authorization"] != "Bearer SES" || h["X-WarehouseId"] != "22127000" {
			t.Errorf("thiếu header: %v", h)
		}
		return 200, []byte(`{"ok":true}`), nil
	}
	defer func() { dohinhDo = old; dohinhLast = time.Time{}; dohinhRes = "" }()
	dohinhLast = time.Time{}
	cfg := Config{Session: "SES", LocationID: "22127000"}
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.Local)
	args := []string{"https://fe-nhanh-api.ghn.vn/a"}
	if r := dohinhCommand(cfg, args, now); !strings.Contains(r, "ok: true") || calls != 1 {
		t.Fatalf("lần 1: %s (calls=%d)", r, calls)
	}
	if r := dohinhCommand(cfg, args, now.Add(30*time.Second)); !strings.Contains(r, "chờ thêm") || calls != 1 {
		t.Fatalf("lần 2 trong 2 phút phải dùng bản nhớ: %s (calls=%d)", r, calls)
	}
	if dohinhCommand(cfg, args, now.Add(3*time.Minute)); calls != 2 {
		t.Fatalf("sau 2 phút phải gọi lại, calls=%d", calls)
	}
	if r := dohinhCommand(Config{}, args, now); !strings.Contains(r, "SESSION") {
		t.Fatalf("thiếu session: %s", r)
	}
	if r := dohinhCommand(cfg, nil, now); !strings.Contains(r, "/dohinh") {
		t.Fatalf("thiếu hướng dẫn: %s", r)
	}
}

func TestDohinhBraceNumAndRows(t *testing.T) {
	_, _, b, err := dohinhParse([]string{"POST", "https://fe-nhanh-api.ghn.vn/a", `{"hub_ids":["{22127000}"],"n":[{22127000}]}`}, "1")
	if err != nil || b == nil {
		t.Fatalf("phải chấp nhận {số}: %v", err)
	}
	data := []byte(`{"data":[{"g":[{"order_type":"PICK","inv":[{"a":1,"b":2}]},{"order_type":"DELIVER","inv":[{"a":3}]}]}],"message":"` + strings.Repeat("x", 100) + `"}`)
	out := dohinhReport("POST", "https://fe-nhanh-api.ghn.vn/a", 200, data)
	if !strings.Contains(out, "PICK") || !strings.Contains(out, "DELIVER") {
		t.Fatalf("phải thấy cả hai dòng: %s", out)
	}
	if !strings.Contains(out, "a: 1, b: 2") {
		t.Fatalf("phải thấy tên trường tầng sâu: %s", out)
	}
	if strings.Contains(out, "…") {
		t.Fatalf("message 100 ký tự không được bị cắt: %s", out)
	}
}
