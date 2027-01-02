package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCarSay(t *testing.T) {
	if km := kmBetween(16.4637, 107.5909, 16.0544, 108.2022); km < 77 || km > 82 { // Huế → Đà Nẵng
		t.Error(km)
	}
	home := khoInfo{Lat: 16.46, Lng: 107.59}
	for want, p := range map[string]carPos{
		"đang ở ngay gần kho":               {Lat: 16.461, Lng: 107.591, OK: true},
		"còn cách kho khoảng 3 km, sắp tới": {Lat: 16.487, Lng: 107.59, OK: true},
		"còn cách kho khoảng 79 km":         {Lat: 16.0544, Lng: 108.2022, OK: true},
		"":                                  {},
	} {
		if s := htmlToPlain(carSay(p, home)); s != want {
			t.Errorf("%q ≠ %q", s, want)
		}
	}
	if carSay(carPos{Lat: 16, Lng: 107, OK: true}, khoInfo{}) != "" {
		t.Error("chưa biết toạ độ kho thì không nói số km")
	}
	at := time.Date(2026, 12, 30, 11, 20, 0, 0, time.Local)
	if s := carLine(carPos{At: at}, home); s != "📍 GHN chưa có vị trí xe này · hỏi lúc 11:20" {
		t.Error(s)
	}
}

func TestWhereAsk(t *testing.T) {
	for q, want := range map[string]bool{
		"xe trưa tới đâu rồi": true, "xe MT đang ở đâu": true, "định vị xe QB": true, "xe còn bao xa": true, "xe đến đâu rồi em": true, "xe tới đâu": true,
		"xe tới đầu tiên": false, "xe tới đầu ca 2": false, "để xe ở đâu": false, "xe mấy kiện": false, "gửi xe ở đâu": false,
	} {
		if parseXeAsk(q).Where != want {
			t.Error(q)
		}
	}
}

func TestCarButtonFlow(t *testing.T) {
	defer botTestDir(t)()
	var mu sync.Mutex
	var out []string
	hits, body := 0, `{"status":"OK","data":[{"latitude":16.0544,"longitude":108.2022}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "get-vehicle-location") {
			hits++
			_, _ = w.Write([]byte(body))
			return
		}
		out = append(out, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]+"|"+string(b))
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":31}}`))
	}))
	defer srv.Close()
	oa, ot := apiBase, tgBase
	apiBase, tgBase = srv.URL, srv.URL
	clean := func() {
		carMu.Lock()
		carLast = map[string]carPos{}
		carMu.Unlock()
		sentMu.Lock()
		sentRefs = nil
		sentMu.Unlock()
		dsKhoMu.Lock()
		dsKhoLoaded = ""
		dsKhoMu.Unlock()
		setSnapshot(nil, nil, time.Time{})
	}
	clean()
	defer func() { apiBase, tgBase = oa, ot; clean() }()
	now := time.Now()
	b, _ := json.Marshal(khoList{At: now, Hubs: map[string]khoInfo{"1": {Name: "Mẫu", Lat: 16.46, Lng: 107.59}}})
	_ = writeFileAtomic(dsKhoPath(), b)
	cfg := Config{TelegramToken: "T", TelegramChat: "-100", TelegramPersonal: "42", Session: "S", LocationID: "1"}
	_ = saveCfg(cfg)
	since := func(f func()) string {
		mu.Lock()
		n := len(out)
		mu.Unlock()
		f()
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(out[n:], "\n")
	}
	press := func(chat, code string) string {
		return since(func() {
			handleCallback(cfg, &tgCallback{ID: "1", From: user("7"), Data: carPrefix + code, Message: &tgIncoming{MessageID: 31, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		})
	}
	it := tripAt("E1XE", now.Add(time.Hour))
	it.VehiclePlate = "75C-000.00"
	msgs := diffMessages(scanDiff{NewTrips: []Transport{it}}, now)
	if len(msgs) != 1 || msgs[0].Car != "E1XE" {
		t.Fatalf("%+v", msgs)
	}
	if two := diffMessages(scanDiff{NewTrips: []Transport{it, it}}, now); two[0].Car != "" {
		t.Error("tin gộp nhiều xe thì không gắn nút 1 xe")
	}
	if m := newOutboxItem(msgs[0]).msg(); m.Car != "E1XE" { // qua hàng đợi trên đĩa vẫn còn nút
		t.Error(m)
	}
	s := since(func() { _, _ = sendOne(cfg, chatTarget{chat: "-100"}, msgs[0], 0) })
	if !strings.Contains(s, "vt:E1XE") || !strings.Contains(s, "Xe ở đâu") {
		t.Fatal(s)
	}
	setSnapshot(nil, []Transport{it}, now)
	sentMu.Lock()
	sentRefs = nil // bot mở lại: đọc từ đĩa
	sentMu.Unlock()
	s = press("-100", "E1XE")
	if !strings.Contains(s, "editMessageText") || !strings.Contains(s, "XE SẮP ĐẾN KHO") || !strings.Contains(s, "79 km") || !strings.Contains(s, "maps.google.com") || strings.Contains(s, "sendMessage") {
		t.Error(s)
	}
	if s = press("-100", "E1XE"); hits != 1 || !strings.Contains(s, "vài phút nữa") || strings.Count(s, "79 km") != 1 {
		t.Error("bấm lại ngay thì dùng vị trí cũ, không nối thêm dòng:", hits, s)
	}
	if s = press("999", "E1XE"); strings.Contains(s, "km") {
		t.Error("chat lạ:", s)
	}
	if s = press("42", "E1XE"); !strings.Contains(s, "show_alert") || strings.Contains(s, "editMessageText") {
		t.Error("không nhớ tin thì hiện bảng nổi:", s)
	}
	// hỏi bằng lời
	a, sel, ok := xeMatch(cfg, "xe E1XE tới đâu rồi", getSnapshot(), now)
	if !ok || !a.Where {
		t.Fatal(a, ok)
	}
	if s = carAnswer(cfg, a, sel, now); !strings.Contains(htmlToPlain(s), "Còn cách kho khoảng 79 km") || !strings.Contains(s, "maps.google.com") {
		t.Error(s)
	}
	sel.InKho["E1XE"] = true
	if carAnswer(cfg, a, sel, now) != "" {
		t.Error("xe trong kho rồi thì không tra vị trí")
	}
	// GHN không có vị trí
	mu.Lock()
	body = `{"status":"ERROR"}`
	mu.Unlock()
	carMu.Lock()
	carLast = map[string]carPos{}
	carMu.Unlock()
	if s = press("-100", "E1XE"); !strings.Contains(s, "chưa có vị trí") || strings.Contains(s, "maps.google.com") {
		t.Error(s)
	}
	// còn ở Sắp đến: giữ nút; vào kho: gỡ nút, 1 lần
	if s = since(func() { carSweep(cfg, []Transport{it}, now) }); s != "" {
		t.Error(s)
	}
	setSnapshot([]Transport{it}, nil, now)
	if s = press("-100", "E1XE"); !strings.Contains(s, "vào kho rồi") {
		t.Error(s)
	}
	if s = since(func() { carSweep(cfg, nil, now) }); !strings.Contains(s, "editMessageReplyMarkup") {
		t.Error(s)
	}
	if s = since(func() { carSweep(cfg, nil, now) }); s != "" {
		t.Error("gỡ rồi thì thôi:", s)
	}
}

// Không có vị trí thì phải phân biệt được vì sao: GHN không có định vị, GHN trả lời lạ, hay có dòng mà thiếu toạ độ.
func TestCarNoPositionReasons(t *testing.T) {
	defer botTestDir(t)()
	reply, code := `{"status":"OK","data":[]}`, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	cfg := Config{Session: "S"}
	if p, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err != nil || p.OK {
		t.Error("danh sách rỗng: không lỗi, không vị trí", err)
	}
	reply = `{"status":"OK","data":[{"latitude":0,"longitude":0,"vehiclePlate":"75C-000.00"}]}`
	if p, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err != nil || p.OK {
		t.Error("toạ độ 0:", err)
	}
	reply, code = `{"status":"ERROR","message":"Hệ thống bận"}`, 500
	if _, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err == nil || !strings.Contains(err.Error(), "đang lỗi") || strings.Contains(err.Error(), "http") {
		t.Error("GHN lỗi thật phải báo dễ hiểu:", err)
	}
	reply = `{"status":"ERROR","message":"Không tìm thấy vị trí của xe","data":null}` // GHN dùng http 500 để nói xe không có định vị
	if p, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err != nil || p.OK {
		t.Error("không tìm thấy vị trí: không phải lỗi, chỉ là chưa có vị trí:", err)
	}
	calls := 0
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(code)
		_, _ = w.Write([]byte(reply))
	})
	carLast = map[string]carPos{}
	for i := 0; i < 3; i++ { // bấm dồn: chỉ hỏi GHN 1 lần, lần sau dùng lại kết quả
		if p, _, err := carLocate(cfg, "75C-000.01", time.Now()); err != nil || p.OK {
			t.Error(err)
		}
	}
	if calls != 1 || !strings.Contains(carLine(carPos{At: time.Now()}, khoInfo{}), "GHN chưa có vị trí xe này") {
		t.Error("gọi GHN", calls, "lần")
	}
	reply, code = `{"status":"ERROR","message":"Phiên lạ"}`, 400
	if _, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err == nil || !strings.Contains(err.Error(), "http 400") {
		t.Error("mã lạ khác vẫn báo rõ số:", err)
	}
	code = 200
	if s := carWhy(nil, "OK", "", 20); !strings.Contains(s, "không có định vị") {
		t.Error(s)
	}
	if s := carWhy(nil, "FAIL", "x", 20); !strings.Contains(s, `"FAIL"`) {
		t.Error(s)
	}
	for raw, want := range map[string][2]float64{
		`{"status":"OK","data":{"latitude":16.46,"longitude":107.59}}`:                 {16.46, 107.59},
		`{"status":"OK","data":[{"lat":"16.46","lng":"107.59"}]}`:                      {16.46, 107.59},
		`{"status":"OK","data":[{"Latitude":16.46,"Longitude":107.59}]}`:               {16.46, 107.59},
		`{"status":"OK","data":[{"plate":"x","location":{"lat":16.46,"lon":107.59}}]}`: {16.46, 107.59},
		`{"status":"OK","data":"chuỗi lạ"}`:                                            {0, 0},
		`{"status":"OK","data":null}`:                                                  {0, 0},
	} {
		reply, code = raw, 200
		if p, err := fetchVehiclePos(cfg, "75C-000.00", time.Now()); err != nil || p.Lat != want[0] || p.Lng != want[1] || p.OK != (want[0] != 0) {
			t.Errorf("%s → %+v %v", raw, p, err)
		}
	}
	if s := carRow(map[string]json.RawMessage{"latitude": json.RawMessage("0"), "b": nil, "a": nil}); s != "các mục: a, b, latitude" {
		t.Error(s)
	}
	if carSaid([]byte(`{"message":"Hệ thống bận"}`)) != " — GHN: Hệ thống bận" || carSaid([]byte("x")) != "" {
		t.Error("carSaid")
	}
}
