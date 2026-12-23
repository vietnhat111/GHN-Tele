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
)

func TestDonExtrasParse(t *testing.T) {
	if cod, rcv, ok := donParseCollect(200, []byte(donCollectSample)); !ok || cod != 2370000 || rcv != 2489996 {
		t.Errorf("tiền: %d %d %v", cod, rcv, ok)
	}
	if trip, drv, _, st, end, ok := donParseDeliver(200, []byte(donDeliverSample)); !ok || trip != "26C22127000DHZC01" || drv != "3022131 Lê Viết Nhật" || st.IsZero() || end.IsZero() {
		t.Errorf("chuyến: %q %q %v", trip, drv, ok)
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
	for _, want := range []string{"GRLGF6A9 · Đã giao", "1119 → 22127000 (kho mình) · đã về kho giao"} {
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
	want := "📦 GRLGF6A9 · Đã giao\n📍 1119 → 22127000 (kho mình) · đã về kho giao\n💰 Người nhận trả 2.489.996đ (thu hộ 2.370.000đ)\n⚖️ 16 kg (quy đổi 29,8 kg) · 41×46×79 cm · đi xe tải, cồng kềnh\nℹ️ Khai giá 3.000.000đ\n🚚 Đã gán NV giao: 3022131 Lê Viết Nhật · xong "
	if !strings.HasPrefix(plain(r), want) || strings.Count(plain(r), "\n") != 5 {
		t.Errorf("6 dòng (2.74.0 thêm hàng hoá):\n%s", plain(r))
	}
	for _, want := range []string{"Người nhận trả 2.489.996đ (thu hộ 2.370.000đ)", "Đã gán NV giao: 3022131 Lê Viết Nhật"} {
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

// đơn đang giao (GRLGF94M 20/12): chưa có thông tin giao → lấy chuyến từ lịch sử, ưu tiên kho mình
const donHistTrips = `{"code":200,"data":{"data":[
{"createdTime":"2026-12-20T01:57:11Z","hubId":"22127000","tripCode":"26C22127000DHZC01","historyType":"ADD_TO_TRIP"},
{"createdTime":"2026-12-18T12:19:58Z","hubId":"23117000","tripCode":"","historyType":"X"},
{"createdTime":"2026-12-18T08:50:11Z","hubId":"23117000","tripCode":"26C23117000HM6893","historyType":"ADD_TO_TRIP"},
{"createdTime":"2026-12-20T05:00:00Z","hubId":"99999","tripCode":"KHOKHAC","historyType":"VIEW_RECEIVER_INFO","deviceInfo":{"uniqueId":"x"}}]}}`

func TestDonTripFromHistory(t *testing.T) {
	trip, at := donLatestTrip(200, []byte(donHistTrips), "22127000")
	if trip != "26C22127000DHZC01" || at.IsZero() {
		t.Errorf("chuyến gần nhất ở kho mình: %q %v", trip, at)
	}
	if trip, _ := donLatestTrip(200, []byte(donHistTrips), "1"); trip != "KHOKHAC" {
		t.Errorf("không có chuyến ở kho mình → lấy chuyến mới nhất: %q", trip)
	}
	if trip, _ := donLatestTrip(500, []byte(`{}`), "1"); trip != "" {
		t.Error("lỗi → rỗng")
	}
	d, _ := donParse(200, []byte(donSample))
	d.Trip, d.TripAdded = trip, time.Date(2026, 12, 20, 8, 57, 0, 0, time.Local)
	d.Trip = "26C22127000DHZC01"
	if txt := plain(donText(d, "22127000")); !strings.Contains(txt, "🚚 Đã gán vào chuyến, chưa rõ nhân viên · gán lúc 08:57 20/12") {
		t.Errorf("dòng chuyến khi đang giao:\n%s", txt)
	}
}

// trả lời thật trip-detail 20/12 (rút gọn)
const donTripSample = `{"error":0,"status":"OK","errorCode":"0","message":"Thao tác thành công","data":{"tripCode":"26C22127000MDZQ16","status":"ON_TRIP","hubId":"22127000","servicePartner":"GIAOHANGNHANH","driverId":"3198123","driverName":"Ngô Văn Thịnh","driverPhone":"0347188121","createdById":"3043494","createdByName":"Nguyễn Sĩ Đan","isReady":true,"isCollected":true,"startTime":"2026-12-20T13:54:40Z"}}`

func TestDonTripDetail(t *testing.T) {
	drv, start, ok := donParseTrip(200, []byte(donTripSample))
	if !ok || drv != "3198123 Ngô Văn Thịnh" || start.IsZero() {
		t.Fatalf("chi tiết chuyến: %q %v %v", drv, start, ok)
	}
	if _, _, ok := donParseTrip(200, []byte(`{"error":1,"data":{}}`)); ok {
		t.Error("lỗi → không dùng")
	}
	// đơn đang giao: không có thông tin giao → lịch sử ra mã chuyến → chi tiết chuyến ra nhân viên
	defer botTestDir(t)()
	var tripAsked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case donCollectPath:
			_, _ = w.Write([]byte(donCollectSample))
		case donDeliverPath:
			_, _ = w.Write([]byte(`{"code":200,"data":{}}`))
		case donHistPath:
			_, _ = w.Write([]byte(donHistTrips))
		case donTripPath:
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			tripAsked = b["trip_code"]
			_, _ = w.Write([]byte(donTripSample))
		default:
			_, _ = w.Write([]byte(donSample))
		}
	}))
	defer srv.Close()
	old := intemBase
	intemBase = srv.URL
	defer func() { intemBase = old }()
	d, err := donFetchHTTP(Config{Session: "S", LocationID: "22127000"}, "GRLGF94M")
	if err != nil || tripAsked != "26C22127000DHZC01" || d.Driver != "3198123 Ngô Văn Thịnh" {
		t.Fatalf("đang giao: %v asked=%q driver=%q", err, tripAsked, d.Driver)
	}
	txt := plain(donText(d, "22127000"))
	if !strings.Contains(txt, "🚚 Đã gán NV giao: 3198123 Ngô Văn Thịnh · đi ") || strings.Contains(txt, "0347188121") || strings.Contains(txt, "26C22127000DHZC01") {
		t.Errorf("dòng chuyến:\n%s", txt)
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

func TestGhnReasonAndHistBlock(t *testing.T) {
	if ghnReason(200, nil) != "" || !strings.Contains(ghnReason(401, []byte(`{"code":401,"message":"Invalid signature"}`)), "Invalid signature") {
		t.Error("lời GHN báo")
	}
	if !strings.Contains(ghnReason(401, []byte(`Unauthorized`)), "Unauthorized") {
		t.Error("trả chữ thường")
	}
	now := time.Now()
	donHistBlockedAt.Store(now.UnixNano())
	defer donHistBlockedAt.Store(0)
	if !donHistBlocked(now.Add(time.Minute)) || donHistBlocked(now.Add(61*time.Minute)) {
		t.Error("bị chặn thì nghỉ 1 giờ")
	}
}

func TestDonMaybeOutAndDeliverRest(t *testing.T) {
	for _, s := range []string{"delivering", "FAIL_TO_DELIVER", "storing", "waiting_to_return", "returned"} {
		if !donMaybeOut(s) {
			t.Error("cần tra NV:", s)
		}
	}
	for _, s := range []string{"ready_to_pick", "picking", "cancel", "transporting"} {
		if donMaybeOut(s) {
			t.Error("chưa tới bước giao:", s)
		}
	}
	now := time.Now()
	donDeliverBlockedAt.Store(now.UnixNano())
	defer donDeliverBlockedAt.Store(0)
	if !donRested(&donDeliverBlockedAt, now.Add(time.Minute)) || donRested(&donDeliverBlockedAt, now.Add(61*time.Minute)) {
		t.Error("nghỉ 1 giờ sau 401")
	}
}
