package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// rút gọn từ trả lời thật tracking-logs GRLTST02 20/12 (tên / SĐT GHN đã che ***)
const trackSample = `{"code":200,"message":"Success","data":{"order_info":{"order_code":"GRLTST02","to_phone":"xxxxx"},
"tracking_logs":[
{"order_code":"GRLTST02","action_code":"START_PICKING","status":"picking","executor":{"employee_id":3197154,"name":"***","phone":"***"},"action_at":"2026-12-18T08:50:00Z"},
{"order_code":"GRLTST02","action_code":"TRANSPORTING","status":"transporting","executor":{"employee_id":8888,"name":"***"},"action_at":"2026-12-18T13:00:00Z"},
{"order_code":"GRLTST02","action_code":"ADD_DELIVERY_TRIP","status":"storing","executor":{"employee_id":3026087,"name":"***"},"action_at":"2026-12-20T01:57:00Z"},
{"order_code":"GRLTST02","action_code":"START_DELIVERY","status":"delivering","executor":{"employee_id":3000001,"name":"***","phone":"***"},"action_at":"2026-12-20T01:58:00Z"}]}}`

func TestTrackDriver(t *testing.T) {
	id, at, err := trackDriver(200, []byte(trackSample))
	if err != nil || id != 3000001 || at.IsZero() {
		t.Fatalf("NV bắt đầu giao: %d %v %v", id, at, err)
	}
	if _, _, err := trackDriver(401, []byte(`{}`)); !errors.Is(err, errTrackAuth) {
		t.Errorf("401 → token hết hạn: %v", err)
	}
	none := `{"code":200,"data":{"tracking_logs":[{"action_code":"ADD_DELIVERY_TRIP","status":"storing","executor":{"employee_id":3026087},"action_at":"2026-12-20T01:57:00Z"}]}}`
	if id, _, err := trackDriver(200, []byte(none)); err != nil || id != 0 {
		t.Errorf("chưa giao → không có NV: %d %v", id, err)
	}
	fail := `{"code":200,"data":{"tracking_logs":[{"action_code":"DELIVERY_FAIL","status":"delivery_fail","executor":{"employee_id":3000002},"action_at":"2026-12-20T09:00:00Z"}]}}`
	if id, _, _ := trackDriver(200, []byte(fail)); id != 3000002 {
		t.Errorf("giao thất bại → NV của bước đó: %d", id)
	}
}

func TestEmpLabel(t *testing.T) {
	rememberEmp("3000002 Ngô Văn Mẫu")
	if empLabel(3000002) != "3000002 Ngô Văn Mẫu" || empLabel(42) != "NV 42" {
		t.Errorf("%q %q", empLabel(3000002), empLabel(42))
	}
}

func TestTokenTraCommand(t *testing.T) {
	defer botTestDir(t)()
	if r := tokenTraCommand(Config{}, []string{"74f3740b-640f-4681-9dc8-3582ae95fddd"}, false); !strings.Contains(r, "CHAT RIÊNG") || loadCfg().TrackToken != "" {
		t.Error("ngoài chat riêng → không lưu")
	}
	if r := tokenTraCommand(Config{}, []string{"ngan"}, true); !strings.Contains(r, "không đúng") {
		t.Error("token ngắn")
	}
	r := tokenTraCommand(Config{}, []string{"74f3740b-640f-4681-9dc8-3582ae95fddd"}, true)
	c := loadCfg()
	if !strings.Contains(r, "Đã lưu") || c.TrackToken == "" || strings.Contains(c.TrackToken, "74f3740b") && !strings.HasPrefix(c.TrackToken, "b64:") {
		t.Fatalf("lưu (mã hoá): %q %q", r, c.TrackToken)
	}
	if tok, err := openSecret(c.TrackToken); err != nil || tok != "74f3740b-640f-4681-9dc8-3582ae95fddd" {
		t.Errorf("mở lại: %q %v", tok, err)
	}
	if strings.Contains(r, "74f3740b") {
		t.Error("không nhắc lại token trong tin trả lời")
	}
	if r := tokenTraCommand(c, []string{"xoa"}, true); !strings.Contains(r, "Đã xoá") || loadCfg().TrackToken != "" {
		t.Error("xoá")
	}
}

func TestDonUsesTracking(t *testing.T) {
	old := trackFetch
	defer func() { trackFetch = old }()
	trackFetch = func(Config, string) (trackResult, error) {
		return trackResult{Emp: 3000001, At: time.Date(2026, 12, 20, 8, 58, 0, 0, time.Local)}, nil
	}
	d, _ := donParse(200, []byte(donSample))
	d.Driver, d.DriverAt = empLabel(3000001), time.Date(2026, 12, 20, 8, 58, 0, 0, time.Local)
	if txt := plain(donText(d, "22127000")); !strings.Contains(txt, "🚚 Đã gán NV giao: ") || !strings.Contains(txt, "3000001") || !strings.Contains(txt, "giao lúc 08:58 20/12") {
		t.Errorf("dòng NV từ tra cứu nội bộ:\n%s", txt)
	}
}

func TestDonFetchFallsBackToTracking(t *testing.T) {
	defer botTestDir(t)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case donCollectPath:
			_, _ = w.Write([]byte(donCollectSample))
		case donDeliverPath:
			_, _ = w.Write([]byte(`{"code":200,"data":{}}`))
		case donHistPath:
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"message":"Unauthorized"}`))
		default:
			_, _ = w.Write([]byte(donSample))
		}
	}))
	defer srv.Close()
	oldB, oldT := intemBase, trackFetch
	intemBase = srv.URL
	calls := 0
	trackFetch = func(Config, string) (trackResult, error) {
		calls++
		return trackResult{Emp: 3000001, At: time.Now()}, nil
	}
	defer func() { intemBase, trackFetch = oldB, oldT; donHistBlockedAt.Store(0) }()
	d, err := donFetchHTTP(Config{Session: "S", LocationID: "22127000", TrackToken: "x"}, "GRLTST02")
	if err != nil || calls != 1 || !strings.Contains(d.Driver, "3000001") {
		t.Fatalf("thiếu NV → tra cứu nội bộ: %v calls=%d driver=%q", err, calls, d.Driver)
	}
	trackFetch = func(Config, string) (trackResult, error) { return trackResult{}, errTrackAuth }
	d, _ = donFetchHTTP(Config{Session: "S", LocationID: "22127000", TrackToken: "x"}, "GRLTST02")
	if !strings.Contains(d.Note, "/tokentra") {
		t.Errorf("token hết hạn → nhắc chủ app: %q", d.Note)
	}
	calls = 0
	trackFetch = func(Config, string) (trackResult, error) { calls++; return trackResult{Emp: 1, At: time.Now()}, nil }
	_, _ = donFetchHTTP(Config{Session: "S", LocationID: "22127000"}, "GRLTST02")
	if calls != 1 {
		t.Error("chưa có token vẫn thử (bot tự tìm token trong trình duyệt máy kho)")
	}
}

func TestLsOriginAndTokens(t *testing.T) {
	if h, n := lsOriginOf("_https://tracuunoibo.ghn.vn\x00\x01ACCESS_TOKEN"); h != "tracuunoibo.ghn.vn" || n != "ACCESS_TOKEN" {
		t.Errorf("%q %q", h, n)
	}
	if h, _ := lsOriginOf("META:https://x"); h != "" {
		t.Error("khoá lạ")
	}
	toks := trackTokensIn(map[string]string{
		"theme":     "dark",
		"user":      `{"name":"A","token":"74f3740b-640f-4681-9dc8-3582ae95fddd"}`,
		"device_id": "11111111-2222-3333-4444-555555555555",
	})
	if len(toks) != 2 || toks[0] != "74f3740b-640f-4681-9dc8-3582ae95fddd" {
		t.Errorf("ưu tiên giá trị có chữ token: %v", toks)
	}
}

func TestTrackFetchAutoToken(t *testing.T) {
	defer botTestDir(t)()
	oldC, oldB := trackCall, trackBrowserTokens
	defer func() { trackCall, trackBrowserTokens = oldC, oldB; trackAutoLast.Store(0); trackDead.reset() }()
	trackAutoLast.Store(0)
	good := "74f3740b-640f-4681-9dc8-3582ae95fddd"
	var used []string
	trackCall = func(tok, code string) (trackResult, error) {
		used = append(used, tok)
		if tok == good {
			return trackResult{Emp: 3000001, At: time.Now()}, nil
		}
		return trackResult{}, errTrackAuth
	}
	trackBrowserTokens = func(Config) []string { return []string{good} }
	res, err := trackFetch(Config{}, "GRLTST02")
	if id := res.Emp; err != nil || id != 3000001 {
		t.Fatalf("tự lấy token từ trình duyệt: %d %v", res.Emp, err)
	}
	saved, _ := openSecret(loadCfg().TrackToken)
	if saved != good {
		t.Errorf("token dùng được → lưu (mã hoá): %q", saved)
	}
	// lần sau: dùng token đã lưu, không dò trình duyệt
	used, trackBrowserTokens = nil, func(Config) []string { t.Error("không cần dò lại"); return nil }
	if r2, _ := trackFetch(loadCfg(), "X"); r2.Emp != 3000001 || len(used) != 1 {
		t.Errorf("dùng token đã lưu: %d %v", r2.Emp, used)
	}
	// không có token nào trong trình duyệt
	trackAutoLast.Store(0)
	trackBrowserTokens = func(Config) []string { return nil }
	if _, err := trackFetch(Config{}, "X"); !errors.Is(err, errTrackNone) {
		t.Errorf("chưa đăng nhập tracuunoibo: %v", err)
	}
	// vừa dò xong → 5 phút sau mới dò lại
	if _, err := trackFetch(Config{}, "X"); err == nil {
		t.Error("đang nghỉ dò")
	}
}

func TestTrackParseSteps(t *testing.T) {
	sample := `{"code":200,"data":{"tracking_logs":[
{"action_code":"START_DELIVERY","status":"delivering","status_name":"Đang giao hàng","location":{"warehouse_id":22127000},"executor":{"employee_id":3000001,"name":"***"},"action_at":"2026-12-20T01:58:00Z"},
{"action_code":"TRANSPORTING","status":"transporting","location":{"warehouse_id":22110000},"executor":{"employee_id":8888},"action_at":"2026-12-19T13:00:00Z"}]}}`
	res, err := trackParse(200, []byte(sample))
	if err != nil || res.Emp != 3000001 || len(res.Steps) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if res.Steps[0].Action != "TRANSPORTING" || res.Steps[0].Emp != 0 || res.Steps[1].Emp != 3000001 || res.Steps[1].Hub != "22127000" {
		t.Errorf("xếp cũ→mới, bỏ mã hệ thống: %+v", res.Steps)
	}
	txt := plain(donStepsText(res.Steps, "22127000"))
	if !strings.Contains(txt, "Bắt đầu giao") || !strings.Contains(txt, "3000001") || !strings.Contains(txt, "kho mình") || !strings.Contains(txt, "Trung chuyển") {
		t.Errorf("văn bản bước:\n%s", txt)
	}
	if donStepsText(nil, "x") != "" {
		t.Error("không có bước → không có dòng")
	}
	many := make([]trackStep, 9)
	for i := range many {
		many[i] = trackStep{At: time.Now().Add(time.Duration(i) * time.Minute), Action: "STORING"}
	}
	if n := strings.Count(donStepsText(many, ""), "•"); n != donStepsShow {
		t.Errorf("chỉ %d bước cuối, được %d", donStepsShow, n)
	}
	if _, err := trackParse(401, []byte(`{}`)); !errors.Is(err, errTrackAuth) {
		t.Error("401")
	}
}

func TestRouteParse(t *testing.T) {
	sample := `{"code":200,"data":{"transiting_logs":[
{"warehouse_id":22110000,"warehouse_name":"(HCM) Kho A","created_at":"2026-12-18T13:00:00Z","to_name":"không đọc"},
{"warehouse_id":22110000,"warehouse_name":"(HCM) Kho A","created_at":"2026-12-18T13:05:00Z"},
{"location":{"warehouse_id":22127000},"warehouse_id":22127000,"transit_time":"2026-12-19T20:00:00Z"}]}}`
	hops, err := routeParse(200, []byte(sample))
	if err != nil || len(hops) != 3 {
		t.Fatalf("đọc đủ dòng: %+v %v", hops, err)
	}
	txt := plain(routeText(hops, "22127000"))
	if !strings.Contains(txt, "🗺 (HCM) Kho A → kho mình") || strings.Contains(txt, "không đọc") {
		t.Errorf("%q", txt)
	}
	if _, err := routeParse(401, nil); !errors.Is(err, errTrackAuth) {
		t.Error("401")
	}
	if h, _ := routeParse(200, []byte(`{"code":200,"data":[]}`)); len(h) != 0 || routeText(nil, "") != "" {
		t.Error("rỗng")
	}
}

func TestTrackRouteWired(t *testing.T) {
	old := trackRouteCall
	defer func() { trackRouteCall = old }()
	trackRouteCall = func(tok, code string) (int, []byte, error) {
		if tok != "T" {
			t.Error("dùng đúng token")
		}
		return 200, []byte(`{"data":[{"warehouse_name":"Kho B","time":"2026-12-19T01:00:00Z"}]}`), nil
	}
	if h := trackRoute("T", "X"); len(h) != 1 || h[0].Hub != "Kho B" {
		t.Errorf("%+v", h)
	}
}

func TestTrackTokensInNonUUID(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.abcdefghijklmnop.qrstuvwxyz0123"
	toks := trackTokensIn(map[string]string{
		"token":     `"` + jwt + `"`,
		"device_id": "11111111-2222-3333-4444-555555555555",
		"lang":      "vi",
	})
	if len(toks) < 2 || toks[0] != jwt {
		t.Errorf("khoá token đúng tên đứng đầu, không cần là UUID: %v", toks)
	}
}

func TestTokenTraQuet(t *testing.T) {
	defer botTestDir(t)()
	old := trackFetch
	defer func() { trackFetch = old; trackAutoLast.Store(0) }()
	trackAutoLast.Store(time.Now().UnixNano())
	if r := tokenTraCommand(Config{}, []string{"quet"}, true); !strings.Contains(r, "dò lại") || trackAutoLast.Load() != 0 {
		t.Errorf("quet mở lại việc dò: %q", r)
	}
	trackFetch = func(Config, string) (trackResult, error) { return trackResult{Emp: 3000001}, nil }
	if r := tokenTraCommand(Config{}, []string{"quét", "grqtst07"}, true); !strings.Contains(r, "3000001") || !strings.Contains(r, "GRQTST07") {
		t.Errorf("%q", r)
	}
	trackFetch = func(Config, string) (trackResult, error) { return trackResult{}, errTrackAuth }
	if r := tokenTraCommand(Config{}, []string{"quet", "X"}, true); !strings.Contains(r, "Chưa được") {
		t.Errorf("%q", r)
	}
	if r := tokenTraCommand(Config{}, []string{"quet"}, false); !strings.Contains(r, "CHAT RIÊNG") {
		t.Error("chỉ chat riêng")
	}
}

func TestTrackRejectedBacksOff(t *testing.T) {
	defer botTestDir(t)()
	oldC, oldB := trackCall, trackBrowserTokens
	defer func() { trackCall, trackBrowserTokens = oldC, oldB; trackAutoLast.Store(0); trackDead.reset() }()
	trackAutoLast.Store(0)
	calls := 0
	trackCall = func(tok, code string) (trackResult, error) { calls++; return trackResult{}, errTrackAuth }
	trackBrowserTokens = func(Config) []string { return []string{"a-token-from-chrome-aaaa"} }
	if _, err := trackFetch(Config{}, "X"); !errors.Is(err, errTrackRejected) || !errors.Is(err, errTrackAuth) {
		t.Fatalf("token Chrome bị từ chối: %v", err)
	}
	n := calls
	trackBrowserTokens = func(Config) []string { t.Error("đang nghỉ, không dò lại"); return nil }
	_, _ = trackFetch(Config{}, "X")
	if calls != n {
		t.Error("nghỉ 1 giờ: không gọi GHN nữa")
	}
	tokenTraCommand(Config{}, []string{"quet"}, true) // thử lại cả token đã bị từ chối
	trackBrowserTokens = func(Config) []string { return []string{"a-token-from-chrome-aaaa"} }
	_, _ = trackFetch(Config{}, "X")
	if calls == n {
		t.Error("quet mở lại việc dò")
	}
}

// đúng tên trường của web tracuunoibo
func TestRouteRealFields(t *testing.T) {
	sample := `{"code":200,"data":[
{"actionTime":"2026-12-19T20:00:00Z","locationId":22127000,"locationName":"(HUE) Phú Xuân","description":"Nhận kiện","packageCode":"P2","userId":"3000001","userName":"không đọc","extraInfo":"không đọc"},
{"actionTime":1797600000000,"locationId":22110000,"locationName":"(HCM) Kho A","description":"Đóng kiện","packageCode":"P1","userId":12},
{"actionTime":"2026-12-19T21:00:00Z","locationId":22127000,"locationName":"(HUE) Phú Xuân","description":"gọi 0912 345 678"}]}`
	hops, err := routeParse(200, []byte(sample))
	if err != nil || len(hops) != 3 || hops[0].Hub != "(HCM) Kho A" || hops[2].Act != "" {
		t.Fatalf("%+v %v", hops, err)
	}
	txt := plain(routeText(hops, "22127000"))
	for _, want := range []string{"🗺 (HCM) Kho A → kho mình", "Đóng kiện P1 · NV 12", "Nhận kiện P2", "3000001"} {
		if !strings.Contains(txt, want) {
			t.Errorf("thiếu %q:\n%s", want, txt)
		}
	}
	if strings.Contains(txt, "không đọc") || strings.Contains(txt, "0912") {
		t.Errorf("lộ dữ liệu:\n%s", txt)
	}
}
