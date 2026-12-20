package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// donSample: trả lời thật của GHN 20/12 (GRLGF6A9), rút gọn; người nhận đã bị GHN che.
const donSample = `{"code":0,"message":"Thao tác thành công","data":{"orderCode":"GRLGF6A9","sss":true,"serviceTypeID":5,
"partnerAction":"DELIVER_IN_TRIP","partnerStatus":"delivered","action":"NONE","status":"DELIVERED","tags":["truck","bulky"],
"width":46,"length":79,"weight":16000,"converted_weight":29798,
"items":[{"parcelCode":"GRLGF6A9_1","code":"","name":"hoài nam","length":41,"width":46,"height":79,"weight":16000,"status":"ready_to_pick","action":"","current_warehouse_id":"1"}],
"orderValue":3000000,"currentId":"22127000","pickId":"1119","deliverId":"22127000","returnId":"1119",
"receiverInfo":{"receiverName":"*******","receiverPhone":"*******"}},"status":"OK","errorCode":"","time":0,"total":0}`

// trả lời thật 20/12 (rút gọn)
const (
	donCollectSample = `{"code":200,"message":"Thao tác thành công","data":{"orderCode":"GRLGF6A9","codAmount":2370000,"totalAmount":0,"realPayAmount":0,"senderPayAmount":0,"receiverPayAmount":2489996,"codFailedAmount":0,"collectedCodFailAmount":0},"status":"OK"}`
	donDeliverSample = `{"code":200,"message":"Thao tác thành công","data":{"orderCode":"GRLGF6A9","driverId":"3022131","driverName":"Lê Viết Nhật","driverPhone":"0774563211","tripCode":"26C22127000DHZC01","hubId":"22127000","type":"DELIVER","startedAt":"2026-12-20T01:57:16.123Z","finishedAt":"2026-12-20T13:13:08.063Z"},"status":"OK"}`
	donHistSample    = `{"code":200,"message":"Thao tác thành công","data":{"data":[
{"createdById":"3026087","createdByName":"Hoàng Minh Dũng","createdTime":"2026-12-20T13:21:40Z","data":"null","historyType":"VIEW_RECEIVER_INFO","hubId":"22127000","orderCode":"GRLGF6A9","tripCode":"","deviceInfo":{"appVersion":""}},
{"createdById":"3022131","createdByName":"Lê Viết Nhật","createdTime":"2026-12-20T01:50:00Z","historyType":"ADD_TO_TRIP","hubId":"22127000","orderCode":"GRLGF6A9","tripCode":"26C22127000DHZC01"}]}}`
)

func TestDonExtrasParse(t *testing.T) {
	if cod, rcv, ok := donParseCollect(200, []byte(donCollectSample)); !ok || cod != 2370000 || rcv != 2489996 {
		t.Errorf("tiền: %d %d %v", cod, rcv, ok)
	}
	if trip, drv, _, st, end, ok := donParseDeliver(200, []byte(donDeliverSample)); !ok || trip != "26C22127000DHZC01" || drv != "Lê Viết Nhật" || st.IsZero() || end.IsZero() {
		t.Errorf("chuyến: %q %q %v", trip, drv, ok)
	}
	h, ok := donParseHist(200, []byte(donHistSample))
	if !ok || len(h) != 1 || h[0].Type != "ADD_TO_TRIP" {
		t.Errorf("lịch sử phải bỏ thao tác xem người nhận: %+v", h)
	}
	if donHistVi("SOME_NEW_TYPE") != "Some new type" || vndVi(2489996) != "2.489.996đ" || vndVi(500) != "500đ" {
		t.Error("chữ hiển thị")
	}
}

func TestDonParseAndText(t *testing.T) {
	d, err := donParse(200, []byte(donSample))
	if err != nil {
		t.Fatal(err)
	}
	txt := plain(donText(d, "22127000"))
	for _, want := range []string{"GRLGF6A9 · Đã giao (nằm trong chuyến giao)", "Lấy 1119 → Giao 22127000 (kho mình)",
		"Đang ở: 22127000 (kho mình)", "16kg (quy đổi 29,8kg)", "xe tải, cồng kềnh"} {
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
		"GRLGF6A9 tới đâu rồi":     "GRLGF6A9",
		"tra giúp grlgf6a9":        "GRLGF6A9",
		"mã GRLGF6A9 giao chưa":    "GRLGF6A9",
		"GRLGF6A9 in tem":          "", // lấy tem, không phải tra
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
		case donDeliverPath:
			_, _ = w.Write([]byte(donDeliverSample))
		case donHistPath:
			_, _ = w.Write([]byte(donHistSample))
		default:
			hits++
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(donSample))
		}
	}))
	defer srv.Close()
	old := intemBase
	intemBase = srv.URL
	defer func() { intemBase = old }()
	donMu.Lock()
	donCache, donHits, donAny = map[string]donCached{}, nil, time.Time{}
	donMu.Unlock()

	cfg := Config{Session: "S", LocationID: "22127000"}
	now := time.Now()
	r := donReply(cfg, true, []string{"grlgf6a9"}, now)
	if !strings.Contains(r, "Đã giao") || hits != 1 || body["order_code"] != "GRLGF6A9" {
		t.Fatalf("tra lần đầu: %q hits=%d body=%v", r, hits, body)
	}
	for _, want := range []string{"Người nhận trả 2.489.996đ (thu hộ 2.370.000đ)", "Chuyến 26C22127000DHZC01 · Lê Viết Nhật", "Lịch sử", "Gán vào chuyến"} {
		if !strings.Contains(plain(r), want) {
			t.Errorf("thiếu %q:\n%s", want, plain(r))
		}
	}
	for _, bad := range []string{"0774563211", "View receiver", "VIEW_RECEIVER"} {
		if strings.Contains(r, bad) {
			t.Errorf("không được hiện %q", bad)
		}
	}
	if r := donReply(cfg, false, []string{"GRLGF6A9"}, now.Add(time.Second)); !strings.Contains(r, "Đã giao") || hits != 1 {
		t.Errorf("hỏi lại trong 10 phút: dùng kết quả cũ, không gọi GHN: hits=%d", hits)
	}
	if d, ok := donCachedOnly("GRLGF6A9", now.Add(time.Minute)); !ok || d.Status != "DELIVERED" {
		t.Error("AI đọc được kết quả vừa tra")
	}
	if _, ok := donCachedOnly("GRLGF6A9", now.Add(11*time.Minute)); ok {
		t.Error("quá 10 phút thì hết")
	}
	if r := donReply(cfg, false, []string{"GRL7AAAA"}, now.Add(2*time.Second)); !strings.Contains(r, "chờ vài giây") {
		t.Errorf("dồn dập: %q", r)
	}
	if r := donReply(cfg, false, []string{"nhom", "bat"}, now); !strings.Contains(r, "Chỉ chủ app") {
		t.Errorf("anh em không đổi cài đặt: %q", r)
	}
	b := aiToolBlock(cfg, "GRLGF6A9 giao chưa bot", now.Add(time.Minute))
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
