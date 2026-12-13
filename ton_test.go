package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const tonSample = `{"data":[{"general_infos":[
{"index_number":1,"order_type":"PICK","total_order":11,"total_weight":6270,"order_inventories":[{"duration":"24_36","total_order":1,"total_weight":2000},{"duration":"0_6","total_order":10,"total_weight":4270}]},
{"index_number":2,"order_type":"DELIVER","total_order":1042,"total_weight":57771,"order_inventories":[{"duration":"0_6","total_order":12,"total_weight":15296},{"duration":"72","total_order":3,"total_weight":1}]},
{"index_number":3,"order_type":"DELIVER_PRIORITY","total_order":4,"total_weight":50860,"deadline_shift_groups":[{"shift":"MORNING","total_order":0},{"shift":"AFTERNOON","total_order":4}],"order_inventories":[]},
{"index_number":4,"order_type":"RETURN","total_order":0,"total_weight":0,"order_inventories":[]}],"hub_id":"22127000"}],
"errorCode":"","message":"ok","status":"OK","total":1}`

func TestTonAsk(t *testing.T) {
	for _, q := range []string{"tồn bao nhiêu", "Tồn đọng sao rồi?", "còn tồn không", "hàng tồn nhiều không", "tồn giao mấy đơn", "tồn", "backlog bao nhiêu rồi", "Backlog?"} {
		if !tonAsk(q) {
			t.Errorf("phải hiểu là hỏi tồn: %q", q)
		}
	}
	for _, q := range []string{"xe MT tới chưa", "nó còn tồn tại không", "ca 2 thế nào", "mái tôn hỏng rồi"} {
		if tonAsk(q) {
			t.Errorf("không phải hỏi tồn: %q", q)
		}
	}
}

func TestTonParseAndMsg(t *testing.T) {
	g, err := tonParse(200, []byte(tonSample))
	if err != nil || len(g) != 4 {
		t.Fatalf("parse: %v %d", err, len(g))
	}
	msg := tonMsg(g, time.Date(2026, 12, 13, 11, 51, 0, 0, time.Local), false)
	for _, want := range []string{"11:51", "📥 Lấy: <b>11</b> đơn · 6,3 kg", "24–36 giờ: 1 ⚠️", "0–6 giờ: 10\n",
		"🚚 Giao: <b>1.042</b> đơn · 57,8 kg", "trên 72 giờ: 3 ⚠️", "⚡ Giao ưu tiên: <b>4</b> đơn", "Hạn theo ca: chiều 4", "↩️ Trả: <b>0</b> đơn"} {
		if !strings.Contains(msg, want) {
			t.Errorf("thiếu %q trong:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "sáng") || strings.Contains(msg, "dùng lại") {
		t.Errorf("không được có ca 0 đơn / ghi chú bản nhớ:\n%s", msg)
	}
	if _, err := tonParse(401, []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "hết hạn") {
		t.Errorf("401 phải báo hết hạn: %v", err)
	}
	if _, err := tonParse(400, []byte(`{"status":"","message":"bad"}`)); err == nil {
		t.Error("status khác OK phải lỗi")
	}
	if _, err := tonParse(502, []byte(`<html>`)); err == nil {
		t.Error("không phải JSON phải lỗi")
	}
	if m := tonMsg(nil, time.Now(), false); !strings.Contains(m, "không trả số liệu") {
		t.Errorf("rỗng: %s", m)
	}
}

func TestTonReplyRateLimit(t *testing.T) {
	calls, fail := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer SES" || r.URL.Path != tonPath {
			t.Errorf("request sai: %s %v", r.URL.Path, r.Header)
		}
		if fail {
			w.WriteHeader(500)
			return
		}
		_, _ = w.Write([]byte(tonSample))
	}))
	defer srv.Close()
	old := tonBase
	tonBase = srv.URL
	reset := func() { tonCache, tonAt, tonTried = nil, time.Time{}, time.Time{} }
	reset()
	defer func() { tonBase = old; reset() }()
	cfg := Config{Session: "SES", LocationID: "22127000"}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local)
	if r := tonReply(cfg, now); !strings.Contains(r, "TỒN ĐỌNG") || calls != 1 {
		t.Fatalf("lần 1: %s calls=%d", r, calls)
	}
	if r := tonReply(cfg, now.Add(time.Minute)); !strings.Contains(r, "dùng lại") || !strings.Contains(r, "12:00") || calls != 1 {
		t.Fatalf("trong 2 phút phải dùng bản nhớ: %s calls=%d", r, calls)
	}
	fail = true
	if r := tonReply(cfg, now.Add(3*time.Minute)); !strings.Contains(r, "Chưa lấy được") || !strings.Contains(r, "Số gần nhất") || calls != 2 {
		t.Fatalf("lỗi phải kèm số cũ: %s calls=%d", r, calls)
	}
	if tonReply(cfg, now.Add(4*time.Minute)); calls != 2 {
		t.Fatalf("lỗi xong cũng không gọi dồn, calls=%d", calls)
	}
	if r := tonReply(Config{}, now.Add(10*time.Minute)); !strings.Contains(r, "chưa có phiên") {
		t.Fatalf("thiếu session: %s", r)
	}
}

func TestTonSortShiftKg(t *testing.T) {
	g := []tonGroup{{OrderType: "DELIVER", TotalOrder: 1490, TotalWeight: 3614700,
		Buckets: []tonBucket{{Duration: "24_36", TotalOrder: 3}, {Duration: "0_6", TotalOrder: 1478}, {Duration: "72_96", TotalOrder: 2}, {Duration: "12_24", TotalOrder: 1}},
		Shifts:  []tonShift{{Shift: "in_day", TotalOrder: 2}, {Shift: "some_new", TotalOrder: 1}}}}
	msg := tonMsg(g, time.Now(), false)
	if !strings.Contains(msg, "3.614,7 kg") {
		t.Errorf("kg phải có dấu ngăn nghìn:\n%s", msg)
	}
	i0, i12, i24, i72 := strings.Index(msg, "0–6 giờ"), strings.Index(msg, "12–24 giờ"), strings.Index(msg, "24–36 giờ"), strings.Index(msg, "72–96 giờ")
	if !(i0 < i12 && i12 < i24 && i24 < i72) {
		t.Errorf("nhóm giờ phải xếp tăng dần:\n%s", msg)
	}
	if !strings.Contains(msg, "Hạn theo ca: trong ngày 2 · some new 1") || strings.Contains(msg, "in_day") {
		t.Errorf("ca phải dịch sang tiếng Việt:\n%s", msg)
	}
	if tonKg(6270) != "6,3 kg" || tonKg(0) != "0,0 kg" {
		t.Errorf("tonKg: %s %s", tonKg(6270), tonKg(0))
	}
}
