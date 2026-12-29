package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFindVanishedNeedsTwoScans(t *testing.T) {
	s := newSeen()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.Local)
	a := tripAt("A", now.Add(time.Hour))
	diffScan(s, nil, []Transport{a}, now, true, 30)

	if g := vanishNow(s, nil, nil, now); len(g) != 0 {
		t.Fatal("mất 1 lần chưa được tính là biến mất")
	}
	// hiện lại → đếm lại từ đầu
	diffScan(s, nil, []Transport{a}, now, false, 30)
	if g := vanishNow(s, nil, []Transport{a}, now); len(g) != 0 || s.Missing["A"] != 0 {
		t.Fatal("hiện lại phải xoá bộ đếm")
	}
	vanishNow(s, nil, nil, now)
	g := vanishNow(s, nil, nil, now)
	if len(g) != 1 || g[0].PartnerTransportationCode != "A" {
		t.Fatalf("mất 2 lần liên tiếp → biến mất: %+v", g)
	}
	if _, ok := s.Gone["A"]; !ok {
		t.Error("biến mất phải ghi vào danh sách ❔")
	}
	// GHN hiện lại chuyến → không báo 🔵 lại
	if d := diffScan(s, nil, []Transport{a}, now, false, 30); len(d.NewTrips) != 0 || len(d.Back) != 1 {
		t.Error("chuyến đã chốt không được báo 🔵 lại, chỉ nói là đã có lại")
	} else if m := diffMessages(d, now); len(m) != 1 || !strings.Contains(m[0].Text, "✅ Xe <b>A</b> đã có lại, dự kiến 11:00") || m[0].Kind != "mat" {
		t.Errorf("%+v", m)
	}
	if d := diffScan(s, nil, []Transport{a}, now, false, 30); len(d.Back) != 0 {
		t.Error("chỉ nói có lại 1 lần")
	}
}

func TestFindVanishedSkipsOtherDays(t *testing.T) {
	s := newSeen()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.Local)
	tomorrow := tripAt("T", now.Add(20*time.Hour))
	diffScan(s, nil, []Transport{tomorrow}, now, true, 30)
	vanishNow(s, nil, nil, now)
	if g := vanishNow(s, nil, nil, now); len(g) != 0 {
		t.Error("chuyến dự kiến ngày khác (đổi lịch) không tính là biến mất")
	}
}

func TestVanishOverHTTP(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	logPath = exeDir + "/test.log"
	defer func() { exeDir = old }()

	now := time.Now()
	eta := time.Date(now.Year(), now.Month(), now.Day(), 23, 0, 0, 0, time.Local) // trong hôm nay
	mk := func(code string) Transport {
		t := tripAt(code, eta)
		t.RouteScheduleName = "QB_HU_01"
		return t
	}
	var mu sync.Mutex
	up := []Transport{mk("FAST"), mk("HUY")}
	var depQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.Contains(r.URL.Path, "transportation-transporting-list"):
			depQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"status":"OK","total":1,"data":[{"partnerTransportationCode":"FAST","arrivalTime":"2026-11-22T06:44:00+07:00","departureTime":1795302000000}]}`))
		case strings.Contains(r.URL.Path, "upcoming"):
			_ = json.NewEncoder(w).Encode(ArrivedResp{Status: "OK", Data: []ArrivedData{{List: up}}})
		default:
			_ = json.NewEncoder(w).Encode(ArrivedResp{Status: "OK", Data: []ArrivedData{{List: nil}}})
		}
	}))
	defer srv.Close()
	oa := apiBase
	apiBase = srv.URL
	defer func() { apiBase = oa }()

	exp := `{"expired":"` + now.Add(48*time.Hour).Format(time.RFC3339) + `"}`
	cfg := Config{Session: "h." + base64.RawURLEncoding.EncodeToString([]byte(exp)) + ".s",
		LocationID: "22127000", TelegramToken: "t", TelegramChat: "-1", AutoSession: boolPtr(false), Shifts: "off"}
	seen := newSeen()
	alertsClear()

	if _, _, _, ok := pollLive(&cfg, seen, true); !ok {
		t.Fatal("lần gốc lỗi")
	}
	mu.Lock()
	up = nil // cả 2 chuyến biến khỏi Sắp đến, không qua Đã đến
	mu.Unlock()
	_, _, msgs, _ := pollLive(&cfg, seen, false)
	if len(msgs) != 0 {
		t.Fatalf("mất 1 lần chưa báo: %v", texts(msgs))
	}
	_, _, msgs, _ = pollLive(&cfg, seen, false)
	all := strings.Join(texts(msgs), "\n---\n")
	if len(msgs) != 2 {
		t.Fatalf("phải 1 tin 🟠 + 1 tin ❔, được %d:\n%s", len(msgs), all)
	}
	if !strings.Contains(msgs[0].Text, "XE ĐÃ ĐẾN KHO") || msgs[0].Quiet ||
		!strings.Contains(msgs[0].Text, "🕐 <b>06:44 ngày 22/11") || !strings.Contains(msgs[0].Text, "🚪 rời ") {
		t.Errorf("tin 🟠 cho chuyến sót sai:\n%s", msgs[0].Text)
	}
	if !strings.Contains(msgs[1].Text, "HUY") || !msgs[1].Quiet {
		t.Errorf("tin ❔ phải im lặng và có mã HUY:\n%s", msgs[1].Text)
	}
	for _, want := range []string{"locationId=22127000", "locationType=GHN_HUB", "getTotal=true", "source=INSIDE_WEB_APP"} {
		if !strings.Contains(depQuery, want) {
			t.Errorf("tham số tab Đã rời kho thiếu %q: %s", want, depQuery)
		}
	}
	if seen.Day.Arrived["FAST"] == 0 && len(seen.Day.Arrived) != 1 {
		t.Errorf("tổng kết phải đếm chuyến sót: %+v", seen.Day.Arrived)
	}
	// vòng sau không báo lại
	_, _, msgs, _ = pollLive(&cfg, seen, false)
	if len(msgs) != 0 {
		t.Errorf("không được báo lại: %v", texts(msgs))
	}
}

func TestGoneThenArrivesStillReports(t *testing.T) {
	s := newSeen()
	now := time.Date(2026, 11, 28, 5, 0, 0, 0, time.Local)
	a := tripAt("E261126WRE4VF6I", now.Add(85*time.Minute))
	diffScan(s, nil, []Transport{a}, now, true, 30)
	vanishNow(s, nil, nil, now)
	if g := vanishNow(s, nil, nil, now.Add(5*time.Minute)); len(g) != 1 {
		t.Fatal("phải bị coi là biến mất")
	}
	// GHN đưa xe vào tab Đã đến kho lúc 06:02
	in := a
	in.ArrivalTime = now.Add(62 * time.Minute).Format(time.RFC3339)
	in.WillDropOff = WillDropOff{NumOfPkg: 198, NumOfPkgBulky: 19}
	d := diffScan(s, []Transport{in}, nil, now.Add(65*time.Minute), false, 30)
	if len(d.Arrived) != 1 {
		t.Fatal("xe từng báo ❔ mà vào kho thật vẫn phải báo 🟠")
	}
	if _, g := s.Gone["E261126WRE4VF6I"]; g {
		t.Error("vào kho rồi thì bỏ khỏi danh sách ❔")
	}
}

func TestGoneThenReappearsNoDuplicateBlue(t *testing.T) {
	s := newSeen()
	now := time.Date(2026, 11, 28, 5, 0, 0, 0, time.Local)
	a := tripAt("B", now.Add(3*time.Hour))
	diffScan(s, nil, []Transport{a}, now, true, 30)
	vanishNow(s, nil, nil, now)
	vanishNow(s, nil, nil, now)
	if d := diffScan(s, nil, []Transport{a}, now.Add(10*time.Minute), false, 30); len(d.NewTrips) != 0 {
		t.Error("hiện lại sau ❔ thì theo dõi tiếp, không báo 🔵 lần nữa")
	}
	a.WillDropOff.NumOfPkg = 9
	if d := diffScan(s, nil, []Transport{a}, now.Add(15*time.Minute), false, 30); len(d.Changes) != 1 {
		t.Error("theo dõi tiếp → vẫn báo 🔄 khi đổi kiện")
	}
}

// Ca thật 27–28/11: E261126WRE4VF6I (Giao và lấy) vào kho tối 27/11, sáng 28/11 GHN
// dùng lại đúng mã cho lượt về → phải báo 🔵, 🔄 và 🟠 lại từ đầu.
func TestSameCodeReturnsNextDay(t *testing.T) {
	s := newSeen()
	code := "E261126WRE4VF6I"
	y := time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local)
	a := tripAt(code, time.Date(2026, 11, 27, 19, 50, 0, 0, time.Local))
	diffScan(s, nil, []Transport{a}, y, true, 30)
	in := a
	in.ArrivalTime = time.Date(2026, 11, 27, 20, 5, 0, 0, time.Local).Format(time.RFC3339)
	t1 := time.Date(2026, 11, 27, 20, 6, 0, 0, time.Local)
	if d := diffScan(s, []Transport{in}, nil, t1, false, 30); len(d.Arrived) != 1 {
		t.Fatal("lượt đi phải báo 🟠")
	}
	// GHN còn để chuyến vừa đến ở Sắp đến với giờ cũ → không được báo lại
	if d := diffScan(s, []Transport{in}, []Transport{a}, t1.Add(5*time.Minute), false, 30); len(d.NewTrips)+len(d.Arrived) != 0 {
		t.Fatal("chuyến vừa đến còn sót ở Sắp đến không được báo lại")
	}
	if d := diffScan(s, nil, []Transport{a}, t1.Add(40*time.Minute), false, 30); len(d.NewTrips) != 0 {
		t.Fatal("giờ dự kiến cũ (trước lúc vào kho) → không phải lượt mới")
	}
	// rời kho; sáng 28/11 hiện lại ở Sắp đến, dự kiến 06:25, 3 kiện
	m := time.Date(2026, 11, 28, 5, 0, 0, 0, time.Local)
	b := tripAt(code, time.Date(2026, 11, 28, 6, 25, 0, 0, time.Local))
	b.WillDropOff = WillDropOff{NumOfPkg: 3}
	if d := diffScan(s, nil, []Transport{b}, m, false, 30); len(d.NewTrips) != 1 {
		t.Fatal("lượt về phải báo 🔵")
	}
	b.WillDropOff = WillDropOff{NumOfPkg: 198, NumOfPkgBulky: 19}
	if d := diffScan(s, nil, []Transport{b}, m.Add(30*time.Minute), false, 30); len(d.Changes) != 1 {
		t.Fatal("lượt về đổi 3→217 kiện phải báo 🔄")
	}
	in2 := b
	in2.ArrivalTime = time.Date(2026, 11, 28, 6, 2, 0, 0, time.Local).Format(time.RFC3339)
	if d := diffScan(s, []Transport{in2}, nil, m.Add(65*time.Minute), false, 30); len(d.Arrived) != 1 {
		t.Fatal("lượt về vào kho phải báo 🟠")
	}
}

// Lượt về vào thẳng tab Đã đến (máy tắt / xe tới nhanh, không kịp thấy ở Sắp đến).
func TestSameCodeReturnsStraightToArrived(t *testing.T) {
	s := newSeen()
	code := "RET"
	in := tripAt(code, time.Date(2026, 11, 27, 19, 50, 0, 0, time.Local))
	in.ArrivalTime = time.Date(2026, 11, 27, 20, 5, 0, 0, time.Local).Format(time.RFC3339)
	t1 := time.Date(2026, 11, 27, 20, 6, 0, 0, time.Local)
	if d := diffScan(s, []Transport{in}, nil, t1, false, 30); len(d.Arrived) != 1 {
		t.Fatal("lượt đi phải báo 🟠")
	}
	trackHandover(s, []Transport{in}, t1, false, 90, true)
	// xe ở liên tục trong kho qua đêm (ngoài khung giờ) → sáng không báo lại
	m := time.Date(2026, 11, 28, 5, 0, 0, 0, time.Local)
	if d := diffScan(s, []Transport{in}, nil, m, false, 30); len(d.Arrived) != 0 {
		t.Fatal("xe còn trong kho từ hôm qua không được báo 🟠 lại")
	}
	trackHandover(s, []Transport{in}, m, false, 90, true)
	// rời kho (2 lần quét không thấy)
	diffScan(s, nil, nil, m.Add(5*time.Minute), false, 30)
	trackHandover(s, nil, m.Add(5*time.Minute), false, 90, true)
	diffScan(s, nil, nil, m.Add(10*time.Minute), false, 30)
	trackHandover(s, nil, m.Add(10*time.Minute), false, 90, true)
	// tối 28/11 quay lại, vào thẳng Đã đến
	back := tripAt(code, time.Date(2026, 11, 28, 19, 0, 0, 0, time.Local))
	back.ArrivalTime = time.Date(2026, 11, 28, 18, 55, 0, 0, time.Local).Format(time.RFC3339)
	if d := diffScan(s, []Transport{back}, nil, time.Date(2026, 11, 28, 19, 0, 0, 0, time.Local), false, 30); len(d.Arrived) != 1 {
		t.Fatal("lượt về vào thẳng tab Đã đến phải báo 🟠")
	}
}

func TestDepartedOldLegIgnored(t *testing.T) {
	prev := time.Date(2026, 11, 27, 20, 30, 0, 0, time.Local).UnixMilli()
	old := DepartedTrip{ArrivalTime: flexTime(time.Date(2026, 11, 27, 20, 5, 0, 0, time.Local).Format(time.RFC3339))}
	if departedFresh(old, prev) {
		t.Error("dòng Đã rời kho của lượt hôm qua không được coi là lượt hôm nay")
	}
	nw := DepartedTrip{ArrivalTime: flexTime(time.Date(2026, 11, 28, 6, 2, 0, 0, time.Local).Format(time.RFC3339))}
	if !departedFresh(nw, prev) || !departedFresh(old, 0) {
		t.Error("lượt mới / chuyến thường phải nhận")
	}
}

func TestParseISONoZoneIsLocal(t *testing.T) {
	got, ok := parseISO("2026-11-28 06:02:00")
	if !ok || got.Hour() != 6 || got.Location() != time.Local {
		t.Errorf("giờ không ghi múi phải hiểu là giờ máy: %v", got)
	}
}

// vanishNow: tìm rồi chốt luôn, như khi đã tra xong «Đã rời kho».
func vanishNow(s *SeenStore, arr, up []Transport, now time.Time) []Transport {
	l := findVanished(s, arr, up, now)
	for _, it := range l {
		settleGone(s, it.PartnerTransportationCode, now)
	}
	return l
}
