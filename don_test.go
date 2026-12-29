package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// donSample: trả lời thật của GHN 20/12 (GRLTST01), rút gọn; người nhận đã bị GHN che.
const donSample = `{"code":0,"message":"Thao tác thành công","data":{"orderCode":"GRLTST01","sss":true,"serviceTypeID":5,
"partnerAction":"DELIVER_IN_TRIP","partnerStatus":"delivered","action":"NONE","status":"DELIVERED","tags":["truck","bulky"],
"width":46,"length":79,"weight":16000,"converted_weight":29798,
"items":[{"parcelCode":"GRLTST01_1","code":"","name":"hoài nam","length":41,"width":46,"height":79,"weight":16000,"status":"ready_to_pick","action":"","current_warehouse_id":"1"}],
"orderValue":3000000,"currentId":"22127000","pickId":"1119","deliverId":"22127000","returnId":"1119",
"receiverInfo":{"receiverName":"*******","receiverPhone":"*******"}},"status":"OK","errorCode":"","time":0,"total":0}`

// trả lời thật 20/12 (rút gọn)
const (
	donCollectSample = `{"code":200,"message":"Thao tác thành công","data":{"orderCode":"GRLTST01","codAmount":2370000,"totalAmount":0,"realPayAmount":0,"senderPayAmount":0,"receiverPayAmount":2489996,"codFailedAmount":0,"collectedCodFailAmount":0},"status":"OK"}`
)

func TestDonExtrasParse(t *testing.T) {
	if cod, rcv, ok := donParseCollect(200, []byte(donCollectSample)); !ok || cod != 2370000 || rcv != 2489996 {
		t.Errorf("tiền: %d %d %v", cod, rcv, ok)
	}
	if vndVi(2489996) != "2.489.996đ" || vndVi(500) != "500đ" {
		t.Error("chữ hiển thị")
	}
}

func TestDonParseAndText(t *testing.T) {
	d, err := donParse(200, []byte(donSample))
	if err != nil {
		t.Fatal(err)
	}
	txt := plain(donText(d, "22127000"))
	for _, want := range []string{"GRLTST01 · Đã giao", "Kho gửi: 1119", "Kho giao: 22127000 (kho mình)", "đã về kho giao"} {
		if !strings.Contains(txt, want) {
			t.Errorf("thiếu %q:\n%s", want, txt)
		}
	}
	for _, bad := range []string{"hoài nam", "*******", "receiver"} {
		if strings.Contains(txt, bad) {
			t.Errorf("không được lộ %q:\n%s", bad, txt)
		}
	}
	if _, err := donParse(200, []byte(`{"code":400,"message":"Không tìm thấy đơn hàng"}`)); err == nil || !strings.Contains(err.Error(), "Không tìm thấy") {
		t.Errorf("không có đơn: %v", err)
	}
	if _, err := donParse(401, []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "phiên") {
		t.Errorf("401: %v", err)
	}
}

func TestDonIntent(t *testing.T) {
	cases := map[string]string{
		"GRLTST01 tới đâu rồi":     "GRLTST01",
		"tra giúp grltst01":        "GRLTST01",
		"mã GRLTST01 giao chưa":    "GRLTST01",
		"GRLTST01 in tem":          "", // lấy tem, không phải tra
		"xe QB tới chưa":           "",
		"hôm nay trời sao rồi bot": "",
	}
	for in, want := range cases {
		if got := strings.Join(donIntent(in), " "); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
}

func TestDonReplyCacheAndLimits(t *testing.T) {
	defer botTestDir(t)()
	hits := 0
	var body map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case donCollectPath:
			_, _ = w.Write([]byte(donCollectSample))
		case donPath:
			hits++
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(donSample))
		case orderInfoPath: // hỏi tên kho, không có tên thì /don vẫn hiện mã
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Error("không được gọi API GHN đã từ chối:", r.URL.Path)
		}
	}))
	defer srv.Close()
	old, oldInfo := intemBase, orderInfoBase
	intemBase, orderInfoBase = srv.URL, srv.URL
	tenKhoRestAt.Store(0)
	defer func() { intemBase, orderInfoBase = old, oldInfo; tenKhoRestAt.Store(0) }()
	donMu.Lock()
	donCache, donHits, donAny = map[string]donCached{}, nil, time.Time{}
	donMu.Unlock()

	cfg := Config{Session: "S", LocationID: "22127000"}
	now := time.Now()
	r := donReply(cfg, true, []string{"grltst01"}, now)
	if !strings.Contains(r, "Đã giao") || hits != 1 || body["order_code"] != "GRLTST01" {
		t.Fatalf("tra lần đầu: %q hits=%d body=%v", r, hits, body)
	}
	want := "📦 GRLTST01 · Đã giao\n📤 Kho gửi: 1119\n📥 Kho giao: 22127000 (kho mình)\n📍 Đang ở: đã về kho giao\n💰 Người nhận trả 2.489.996đ (thu hộ 2.370.000đ)\n⚖️ 16 kg (quy đổi 29,8 kg) · 41×46×79 cm · đi xe tải, cồng kềnh\nℹ️ Khai giá 3.000.000đ"
	if plain(r) != want {
		t.Errorf("5 dòng, không có phần GHN từ chối:\n%s", plain(r))
	}
	for _, want := range []string{"Người nhận trả 2.489.996đ (thu hộ 2.370.000đ)"} {
		if !strings.Contains(plain(r), want) {
			t.Errorf("thiếu %q:\n%s", want, plain(r))
		}
	}
	for _, bad := range []string{"0900000005", "View receiver", "VIEW_RECEIVER"} {
		if strings.Contains(r, bad) {
			t.Errorf("không được hiện %q", bad)
		}
	}
	if r := donReply(cfg, false, []string{"GRLTST01"}, now.Add(time.Second)); !strings.Contains(r, "Đã giao") || hits != 1 {
		t.Errorf("hỏi lại trong 10 phút: dùng kết quả cũ, không gọi GHN: hits=%d", hits)
	}
	if d, ok := donCachedOnly("GRLTST01", now.Add(time.Minute)); !ok || d.Status != "DELIVERED" {
		t.Error("AI đọc được kết quả vừa tra")
	}
	if _, ok := donCachedOnly("GRLTST01", now.Add(11*time.Minute)); ok {
		t.Error("quá 10 phút thì hết")
	}
	if r := donReply(cfg, false, []string{"GRL7AAAA"}, now.Add(2*time.Second)); !strings.Contains(r, "chờ vài giây") {
		t.Errorf("dồn dập: %q", r)
	}
	if r := donReply(cfg, false, []string{"nhom", "bat"}, now); !strings.Contains(r, "Chỉ chủ app") {
		t.Errorf("anh em không đổi cài đặt: %q", r)
	}
	b := aiToolBlock(cfg, "GRLTST01 giao chưa bot", now.Add(time.Minute))
	if !strings.Contains(b, "Đơn (bot vừa tra)") || !strings.Contains(b, "Đã giao") {
		t.Errorf("AI có số liệu đơn:\n%s", b)
	}
}

func TestDonTeamSetting(t *testing.T) {
	defer botTestDir(t)()
	old := intemMenuSync
	intemMenuSync = func(Config) {}
	defer func() { intemMenuSync = old }()
	if r := donReply(Config{}, true, []string{"nhom", "bat"}, time.Now()); !strings.Contains(r, "đang bật") || !loadCfg().DonGroup {
		t.Errorf("bật: %q", r)
	}
}

func TestDonStatusVi(t *testing.T) {
	cases := map[string]string{"FAIL_TO_DELIVER": "Giao thất bại", "DELIVERED": "Đã giao", "delivering": "Đang giao",
		"RETURN_TRANSPORTING": "Đang luân chuyển trả", "SOME_DELIVER_FAILURE_X": "Giao thất bại", "WEIRD_STATE": "Weird state", "": "không rõ"}
	for in, want := range cases {
		if got := donStatusVi(in); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
}

// GHN trả thiếu mục nào thì bỏ mục đó, không ghi «không rõ», không lộ mã tiếng Anh.
func TestDonTextSkipsUnknown(t *testing.T) {
	d := donInfo{Code: "GRLTST01", Tags: []string{"la_hoac", "bulky"}, Action: "STRANGE_ACTION", Items: []donItem{{Hub: "1"}, {Hub: ""}, {Hub: "2"}}}
	if s := plain(donText(d, "1")); s != "📦 GRLTST01\n⚖️ cồng kềnh\n🧩 3 kiện: 1 ở 1 (kho mình), 1 ở 2" {
		t.Errorf("%q", s)
	}
	d = donInfo{Code: "GRLTST01", Status: "storing", CurrentID: "1"}
	if s := plain(donText(d, "1")); s != "📦 GRLTST01 · Đang lưu kho\n📍 Đang ở: 1 (kho mình)" {
		t.Errorf("%q", s)
	}
}
