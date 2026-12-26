package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func resp(total int, codes ...string) *ArrivedResp {
	var l []Transport
	for _, c := range codes {
		l = append(l, trip(c, 1))
	}
	return &ArrivedResp{Status: "OK", Total: total, Data: []ArrivedData{{List: l}}}
}

func TestJudge(t *testing.T) {
	var s tabState
	if !s.judge(resp(2, "A", "B"), 5) || !s.judge(resp(0, "A"), 0) || !s.judge(resp(0), 2) {
		t.Error("đủ mà bảo thiếu")
	}
	if s.judge(resp(3, "A", "B"), 0) || s.judge(resp(3, "A", "B", "B"), 0) {
		t.Error("ít hơn tổng / có dòng trùng là thiếu")
	}
	if !s.judge(resp(3, "A", "B"), 0) {
		t.Error("lệch y hệt 3 lần liền → GHN đếm kiểu khác")
	}
	if s.judge(resp(9, "A", "B"), 0) {
		t.Error("lệch khác đi thì lại là thiếu")
	}
	s = tabState{}
	if s.judge(resp(0), 4) || !s.judge(resp(0), 4) {
		t.Error("bỗng rỗng: đợi đúng 1 lần")
	}
	more := resp(0, "A")
	if more.More = true; s.judge(more, 0) {
		t.Error("chạm trần là thiếu")
	}
}

func TestSureGone(t *testing.T) {
	in, up := trip("VAO", 1), trip("SAP", 1)
	in.ArrivalTime = "2026-12-26T08:00:00+07:00"
	list, before := []Transport{in, up, trip("CU", 1)}, []Transport{trip("CU", 1)}
	codes := func(l []Transport) (s string) {
		for _, it := range l {
			s += it.PartnerTransportationCode + " "
		}
		return
	}
	for g, want := range map[scanGap]string{{}: "VAO SAP CU ", {Up: true}: "VAO CU ", {Arr: true}: "CU "} {
		if got := codes(sureGone(list, before, g)); got != want {
			t.Errorf("%+v: %q", g, got)
		}
	}
}

func TestGapText(t *testing.T) {
	now := time.Now()
	s := snapshot{At: now, Gap: scanGap{Up: true}}
	if a := xeAskBack(s, "", topicAll, now); strings.Contains(a, "không có xe nào") || !strings.Contains(a, "sắp đến, số này có thể thiếu") {
		t.Error(a)
	}
	s.UpAt = time.Date(2026, 12, 26, 14, 5, 0, 0, time.Local)
	if a := staleNote(s, now); !strings.Contains(a, "số lúc 14:05") {
		t.Error(a)
	}
	if staleNote(snapshot{At: now}, now) != "" {
		t.Error("đủ thì không ghi chú")
	}
	var h shiftHold
	s.UpAt = time.Time{}
	if !h.hold(s, "Ca 1", now) || !h.hold(s, "Ca 1", now.Add(19*time.Minute)) || h.hold(s, "Ca 1", now.Add(21*time.Minute)) {
		t.Error("đầu ca: đợi tối đa 20 phút")
	}
	if s.UpAt = now; h.hold(s, "Ca 2", now) {
		t.Error("có số cũ thì gửi luôn")
	}
}

func TestDepartedCovers(t *testing.T) {
	now := time.Now()
	at := func(h int) flexTime { return flexTime(now.Add(time.Duration(-h) * time.Hour).Format(time.RFC3339)) }
	if covers(map[string]DepartedTrip{"A": {DepartureTime: at(1)}}, now.Add(-departedBack)) || !covers(map[string]DepartedTrip{"A": {DepartureTime: at(13)}}, now.Add(-departedBack)) {
		t.Error("covers")
	}
}

// Kịch bản cả vòng quét: từng tab lỗi, thiếu, rồi phục hồi.
func TestPollPartial(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	eta := time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.Local)
	var mu sync.Mutex
	var arr, up []Transport
	var bad string // tab đang lỗi
	short := false // tổng lớn hơn số dòng
	dep := `{"status":"OK","total":0,"data":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		tab, list := "arrived", arr
		switch {
		case strings.Contains(r.URL.Path, "transporting-list"):
			tab = "departed"
		case strings.Contains(r.URL.Path, "upcoming"):
			tab, list = "upcoming", up
		}
		if strings.Contains(bad, tab) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"status":"ERROR","message":"bận"}`))
			return
		}
		if tab == "departed" {
			_, _ = w.Write([]byte(dep))
			return
		}
		a := ArrivedResp{Status: "OK", Total: len(list), Data: []ArrivedData{{List: list}}}
		if short && tab == "arrived" {
			a.Total++
		}
		_ = json.NewEncoder(w).Encode(a)
	}))
	defer srv.Close()
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }))
	defer tg.Close()
	oa, ot := apiBase, tgBase
	apiBase, tgBase = srv.URL, tg.URL
	arrState, upState, depState = tabState{}, tabState{}, tabState{}
	dayLogMu.Lock()
	oldLog := dayLog
	dayLog = nil // sổ trong ngày của bài thử khác
	dayLogMu.Unlock()
	setSnapshot(nil, nil, time.Time{})
	defer func() {
		apiBase, tgBase = oa, ot
		arrState, upState, depState, lastGap = tabState{}, tabState{}, tabState{}, scanGap{}
		alertsClear()
		upRecovered()
		netRecovered(now)
		setSnapshot(nil, nil, time.Time{})
		dayLogMu.Lock()
		dayLog = oldLog
		dayLogMu.Unlock()
	}()
	exp := `{"expired":"` + now.Add(48*time.Hour).Format(time.RFC3339) + `"}`
	cfg := Config{Session: "h." + base64.RawURLEncoding.EncodeToString([]byte(exp)) + ".s", LocationID: "1",
		TelegramToken: "t", TelegramChat: "-1", AutoSession: boolPtr(false), Shifts: "off"}
	seen := newSeen()
	alertsClear()
	scan := func(silent bool) (a, u int, text string, ok bool) {
		x, y, m, ok := pollLive(&cfg, seen, silent)
		if ok {
			setSnapshotGap(x, y, lastGap, time.Now())
		}
		return len(x), len(y), strings.Join(texts(m), "\n"), ok
	}
	set := func(b string, f func()) { mu.Lock(); bad = b; f(); mu.Unlock() }
	want := func(step string, a, u int, text string) {
		t.Helper()
		x, y, m, ok := scan(false)
		if !ok || x != a || y != u || (text == "") != (m == "") || !strings.Contains(m, text) {
			t.Fatalf("%s: ok=%v kho=%d sắp=%d tin=%q", step, ok, x, y, m)
		}
	}
	kho := func(c string) Transport { return inWarehouse(c, now.Add(-10*time.Minute), "ARRIVED") }
	set("upcoming", func() { arr = []Transport{kho("K1")}; up = []Transport{tripAt("A", eta), tripAt("B", eta)} })
	if _, _, _, ok := scan(true); ok {
		t.Fatal("lần gốc phải đủ cả hai tab")
	}
	set("", func() {})
	if _, _, _, ok := scan(true); !ok {
		t.Fatal("lần gốc")
	}

	set("upcoming", func() {})
	for i := 0; i < 4; i++ {
		want("sắp đến lỗi: giữ 2 xe", 1, 2, "")
	}
	if s := getSnapshot(); !s.Gap.Up || !strings.Contains(statusXe(cfg, now), "chưa trả đủ danh sách xe sắp đến") || len(s.Gone) != 0 {
		t.Error("phải ghi chú là thiếu", statusXe(cfg, now))
	}
	set("upcoming", func() { arr = append(arr, kho("A")) })
	want("xe vào kho vẫn báo, bớt khỏi sắp đến", 2, 1, "ĐÃ ĐẾN KHO")
	set("", func() { up = up[1:] })
	want("có lại", 2, 1, "")

	set("", func() { short = true; arr = arr[1:] }) // GHN trả sót K1
	want("kho thiếu 1: vẫn 2", 2, 1, "")
	want("kho thiếu 2: chưa tính bàn giao", 2, 1, "")
	if _, done := seen.InKho["K1"]; !done {
		t.Error("K1 không được coi là đã rời")
	}
	set("", func() { short = false; arr = append(arr, kho("K1")) })
	want("đủ lại", 2, 1, "")

	set("departed", func() { up = nil })
	for i := 0; i < vanishGiveUp-1; i++ {
		want("chưa tra được Đã rời kho", 2, 0, "")
	}
	set("", func() {
		dep = fmt.Sprintf(`{"status":"OK","total":1,"data":[{"partnerTransportationCode":"B","arrivalTime":%q,"departureTime":%q}]}`,
			now.Add(-20*time.Minute).Format(time.RFC3339), now.Add(-5*time.Minute).Format(time.RFC3339))
	})
	want("tra được: xe đã vào rồi đi", 2, 0, "🚪 rời")

	set("", func() { up = []Transport{tripAt("C", eta)} })
	want("xe mới", 2, 1, "SẮP ĐẾN KHO")
	set("departed", func() { up = nil })
	for i := 0; i < vanishGiveUp-1; i++ {
		want("đợi", 2, 0, "")
	}
	want("đợi quá lâu", 2, 0, "chưa chắc")
	want("chỉ báo 1 lần", 2, 0, "")
}
