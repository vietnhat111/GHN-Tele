package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// rút gọn từ trả lời thật tracking-logs GRLGF94M 20/12 (tên / SĐT GHN đã che ***)
const trackSample = `{"code":200,"message":"Success","data":{"order_info":{"order_code":"GRLGF94M","to_phone":"xxxxx"},
"tracking_logs":[
{"order_code":"GRLGF94M","action_code":"START_PICKING","status":"picking","executor":{"employee_id":3197154,"name":"***","phone":"***"},"action_at":"2026-12-18T08:50:00Z"},
{"order_code":"GRLGF94M","action_code":"TRANSPORTING","status":"transporting","executor":{"employee_id":8888,"name":"***"},"action_at":"2026-12-18T13:00:00Z"},
{"order_code":"GRLGF94M","action_code":"ADD_DELIVERY_TRIP","status":"storing","executor":{"employee_id":3026087,"name":"***"},"action_at":"2026-12-20T01:57:00Z"},
{"order_code":"GRLGF94M","action_code":"START_DELIVERY","status":"delivering","executor":{"employee_id":3022131,"name":"***","phone":"***"},"action_at":"2026-12-20T01:58:00Z"}]}}`

func TestTrackDriver(t *testing.T) {
	id, at, err := trackDriver(200, []byte(trackSample))
	if err != nil || id != 3022131 || at.IsZero() {
		t.Fatalf("NV bắt đầu giao: %d %v %v", id, at, err)
	}
	if _, _, err := trackDriver(401, []byte(`{}`)); !errors.Is(err, errTrackAuth) {
		t.Errorf("401 → token hết hạn: %v", err)
	}
	none := `{"code":200,"data":{"tracking_logs":[{"action_code":"ADD_DELIVERY_TRIP","status":"storing","executor":{"employee_id":3026087},"action_at":"2026-12-20T01:57:00Z"}]}}`
	if id, _, err := trackDriver(200, []byte(none)); err != nil || id != 0 {
		t.Errorf("chưa giao → không có NV: %d %v", id, err)
	}
	fail := `{"code":200,"data":{"tracking_logs":[{"action_code":"DELIVERY_FAIL","status":"delivery_fail","executor":{"employee_id":3198123},"action_at":"2026-12-20T09:00:00Z"}]}}`
	if id, _, _ := trackDriver(200, []byte(fail)); id != 3198123 {
		t.Errorf("giao thất bại → NV của bước đó: %d", id)
	}
}

func TestEmpLabel(t *testing.T) {
	rememberEmp("3198123 Ngô Văn Thịnh")
	if empLabel(3198123) != "3198123 Ngô Văn Thịnh" || empLabel(42) != "NV 42" {
		t.Errorf("%q %q", empLabel(3198123), empLabel(42))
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
	trackFetch = func(Config, string) (int64, time.Time, error) {
		return 3022131, time.Date(2026, 12, 20, 8, 58, 0, 0, time.Local), nil
	}
	d, _ := donParse(200, []byte(donSample))
	d.Driver, d.DriverAt = empLabel(3022131), time.Date(2026, 12, 20, 8, 58, 0, 0, time.Local)
	if txt := plain(donText(d, "22127000")); !strings.Contains(txt, "🚚 Đã gán NV giao: ") || !strings.Contains(txt, "3022131") || !strings.Contains(txt, "giao lúc 08:58 20/12") {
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
	trackFetch = func(Config, string) (int64, time.Time, error) { calls++; return 3022131, time.Now(), nil }
	defer func() { intemBase, trackFetch = oldB, oldT; donHistBlockedAt.Store(0) }()
	d, err := donFetchHTTP(Config{Session: "S", LocationID: "22127000", TrackToken: "x"}, "GRLGF94M")
	if err != nil || calls != 1 || !strings.Contains(d.Driver, "3022131") {
		t.Fatalf("thiếu NV → tra cứu nội bộ: %v calls=%d driver=%q", err, calls, d.Driver)
	}
	trackFetch = func(Config, string) (int64, time.Time, error) { return 0, time.Time{}, errTrackAuth }
	d, _ = donFetchHTTP(Config{Session: "S", LocationID: "22127000", TrackToken: "x"}, "GRLGF94M")
	if !strings.Contains(d.Note, "/tokentra") {
		t.Errorf("token hết hạn → nhắc chủ app: %q", d.Note)
	}
	calls = 0
	trackFetch = func(Config, string) (int64, time.Time, error) { calls++; return 1, time.Now(), nil }
	_, _ = donFetchHTTP(Config{Session: "S", LocationID: "22127000"}, "GRLGF94M")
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
	defer func() { trackCall, trackBrowserTokens = oldC, oldB; trackAutoLast.Store(0) }()
	trackAutoLast.Store(0)
	good := "74f3740b-640f-4681-9dc8-3582ae95fddd"
	var used []string
	trackCall = func(tok, code string) (int64, time.Time, error) {
		used = append(used, tok)
		if tok == good {
			return 3022131, time.Now(), nil
		}
		return 0, time.Time{}, errTrackAuth
	}
	trackBrowserTokens = func(Config) []string { return []string{good} }
	id, _, err := trackFetch(Config{}, "GRLGF94M")
	if err != nil || id != 3022131 {
		t.Fatalf("tự lấy token từ trình duyệt: %d %v", id, err)
	}
	saved, _ := openSecret(loadCfg().TrackToken)
	if saved != good {
		t.Errorf("token dùng được → lưu (mã hoá): %q", saved)
	}
	// lần sau: dùng token đã lưu, không dò trình duyệt
	used, trackBrowserTokens = nil, func(Config) []string { t.Error("không cần dò lại"); return nil }
	if id, _, _ := trackFetch(loadCfg(), "X"); id != 3022131 || len(used) != 1 {
		t.Errorf("dùng token đã lưu: %d %v", id, used)
	}
	// không có token nào trong trình duyệt
	trackAutoLast.Store(0)
	trackBrowserTokens = func(Config) []string { return nil }
	if _, _, err := trackFetch(Config{}, "X"); !errors.Is(err, errTrackNone) {
		t.Errorf("chưa đăng nhập tracuunoibo: %v", err)
	}
	// vừa dò xong → 5 phút sau mới dò lại
	if _, _, err := trackFetch(Config{}, "X"); err == nil {
		t.Error("đang nghỉ dò")
	}
}
