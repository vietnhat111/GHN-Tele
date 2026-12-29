package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Cấu trúc giả: chưa thấy đủ trả lời thật, nên thử cả 2 kiểu hay gặp và các bẫy tên người.
const orderInfoFake = `{"status":"OK","data":[{"extraField":{"weight":0.1},"opsOrder":{
"pickWarehouseId":"1119","pickWarehouseName":"1119 - Bưu cục Mẫu 1",
"returnWarehouse":{"id":1220,"name":"Bưu cục Mẫu 2"},
"sender":{"id":"1119","name":"Người Gửi Mẫu","phone":"0900000001"},
"clientId":"1119","clientName":"Shop Mẫu","deliverWarehouseId":"22127000","deliverWarehouseName":"Kho Mẫu 3"}}],"message":"ok"}`

func TestKhoNamesIn(t *testing.T) {
	m := tenKhoNamesIn([]byte(orderInfoFake), []string{"1119", "1220"})
	if len(m) != 2 || m["1119"] != "Bưu cục Mẫu 1" || m["1220"] != "Bưu cục Mẫu 2" {
		t.Error("không được lấy nhầm tên người, tên shop:", m)
	}
	if m := tenKhoNamesIn([]byte(`{"sender":{"id":"1119","name":"Người Gửi Mẫu"},"clientId":"1119","clientName":"Shop"}`), []string{"1119"}); len(m) != 0 {
		t.Error(m)
	}
	if len(tenKhoNamesIn([]byte("<html>"), []string{"1"})) != 0 {
		t.Error("trả lời lạ")
	}
	s := jsonShape([]byte(orderInfoFake), donInfo{PickID: "1119", DeliverID: "22127000"})
	if !strings.Contains(s, "pickWarehouseId: chữ = kho gửi") || !strings.Contains(s, "deliverWarehouseId: chữ = kho giao") {
		t.Error(s)
	}
	for _, bad := range []string{"Mẫu", "0900", "1119", "0.1"} {
		if strings.Contains(s, bad) {
			t.Errorf("lộ giá trị %q:\n%s", bad, s)
		}
	}
}

func TestKhoLines(t *testing.T) {
	defer botTestDir(t)()
	_ = tenKhoSet(map[string]string{"1119": "Bưu cục Mẫu 1"}, true)
	for want, d := range map[string]donInfo{
		"📤 Kho gửi: Bưu cục Mẫu 1 (1119)|📥 Kho giao: 1 (kho mình)|📍 Đang ở: đã về kho giao": {PickID: "1119", DeliverID: "1", CurrentID: "1"},
		"📤 Kho gửi: Bưu cục Mẫu 1 (1119)|📥 Kho giao: 1 (kho mình)|📍 Đang ở: còn ở kho gửi":  {PickID: "1119", DeliverID: "1", CurrentID: "1119"},
		"📥 Kho giao: 7|📍 Đang ở: 1 (kho mình)":                                              {DeliverID: "7", CurrentID: "1"},
		"": {CurrentID: "0"},
	} {
		if s := strings.Join(tenKhoLines(d, "1"), "|"); s != want {
			t.Errorf("%q", s)
		}
	}
}

func TestKhoCommand(t *testing.T) {
	defer botTestDir(t)()
	run := func(owner bool, s string) string { return tenKhoCommand(strings.Fields(s), owner) }
	if s := run(false, "1119 = X"); !strings.Contains(s, "Chỉ chủ app") || tenKhoName("1119") != "" {
		t.Error(s)
	}
	if s := run(true, "1119 = Kho <Mẫu>"); !strings.Contains(s, "Kho &lt;Mẫu&gt;") {
		t.Error(s)
	}
	_ = tenKhoSet(map[string]string{"1119": "tự học", "1220": "tự học 2"}, false)
	tenKhoLoaded = "" // như vừa bật lại app
	if tenKhoName("1119") != "Kho <Mẫu>" || tenKhoName("1220") != "tự học 2" {
		t.Error("tên anh dạy phải được giữ:", tenKhoName("1119"), tenKhoName("1220"))
	}
	if s := run(false, ""); !strings.Contains(s, "2 kho") || !strings.Contains(s, "• 1220 · tự học 2") {
		t.Error(s)
	}
	if run(true, "1119 xoá"); tenKhoName("1119") != "" {
		t.Error("xoá")
	}
	for _, bad := range []string{"abc = X", "1119 =", "= X"} {
		if s := run(true, bad); strings.Contains(s, "Đã nhớ") {
			t.Error(bad, s)
		}
	}
}

func TestKhoLearn(t *testing.T) {
	defer botTestDir(t)()
	hits, st, body := 0, 200, orderInfoFake
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Method != "GET" || r.URL.Path != orderInfoPath || r.URL.Query().Get("orderCode") != "GRLTST01" {
			t.Error("chỉ được đọc:", r.Method, r.URL)
		}
		w.WriteHeader(st)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := orderInfoBase
	orderInfoBase = srv.URL
	tenKhoRestAt.Store(0)
	defer func() { orderInfoBase = old; tenKhoRestAt.Store(0) }()
	cfg, now := Config{Session: "S", LocationID: "22127000"}, time.Now()
	d := donInfo{Code: "GRLTST01", PickID: "1119", ReturnID: "1119", DeliverID: "22127000", CurrentID: "22127000"}
	tenKhoLearn(cfg, d, now)
	tenKhoLearn(cfg, d, now)
	if hits != 1 || tenKhoName("1119") != "Bưu cục Mẫu 1" {
		t.Error("biết tên rồi thì không hỏi nữa:", hits, tenKhoName("1119"))
	}
	if b, _ := os.ReadFile(tenKhoPath()); strings.Contains(string(b), "Người Gửi") || strings.Contains(string(b), "0900") {
		t.Error("lộ người gửi:", string(b))
	}
	st, body, d.PickID = 401, `{}`, "5555"
	tenKhoLearn(cfg, d, now)
	tenKhoLearn(cfg, d, now.Add(time.Hour))
	if hits != 2 {
		t.Error("bị từ chối thì nghỉ:", hits)
	}
	if tenKhoLearn(cfg, d, now.Add(tenKhoRest+time.Minute)); hits != 3 {
		t.Error("hết giờ nghỉ thì thử lại:", hits)
	}
}
