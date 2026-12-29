package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tripETA(code string, t time.Time) Transport {
	return Transport{PartnerTransportationCode: code, ExpectedArrivalTime: t.Format(time.RFC3339), RouteScheduleName: "QB_HU_01"}
}

func TestSurgeSegs(t *testing.T) {
	segs := surgeSegs(Config{})
	if len(segs) != 3 || segs[0].label() != "ca 1 (05:00–08:00)" || segs[2].label() != "ca 3 (18:00–21:00)" {
		t.Fatalf("chia ca theo giờ bắt đầu tin đầu ca: %+v", segs)
	}
	two := surgeSegs(Config{Shifts: "05:00-13:00,13:00-21:00"})
	if len(two) != 2 || two[1].label() != "ca 2 (13:00–21:00)" {
		t.Fatalf("%+v", two)
	}
	if s := surgeSegs(Config{Shifts: "tat"}); len(s) != 1 || s[0].Name != "cả ngày" {
		t.Fatalf("tắt ca → đếm cả ngày: %+v", s)
	}
	d := time.Date(2026, 11, 28, 0, 0, 0, 0, time.Local)
	if segOf(two, tripETA("a", d.Add(4*time.Hour+30*time.Minute)), d.Add(4*time.Hour)) != 0 {
		t.Error("xe tới sớm trước ca 1 → tính ca 1")
	}
	if segOf(two, tripETA("a", d.Add(14*time.Hour)), d.Add(4*time.Hour)) != 1 {
		t.Error("14:00 → ca 2")
	}
	if segOf(two, tripETA("a", d.Add(30*time.Hour)), d.Add(4*time.Hour)) != -1 {
		t.Error("ngày mai → không tính hôm nay")
	}
}

func TestSurgeLearnAndAlert(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	cfg := Config{Shifts: "05:00-13:00,13:00-21:00"}
	start := time.Date(2026, 11, 20, 5, 0, 0, 0, time.Local)
	// 6 ngày: ca 1 có 1 xe, ca 2 có 1 xe (1 ngày ca 1 có 2 xe — lệch lẻ không làm sai mức bình thường)
	for i := 0; i < 6; i++ {
		day := start.AddDate(0, 0, i)
		up := []Transport{tripETA("A"+day.Format("02"), day.Add(2*time.Hour)), tripETA("B"+day.Format("02"), day.Add(10*time.Hour))}
		if i == 3 {
			up = append(up, tripETA("X"+day.Format("02"), day.Add(3*time.Hour)))
		}
		if n := surgeNotes(cfg, nil, up, up, day); len(n) != 0 && i < 5 {
			t.Fatalf("chưa học đủ 5 ngày không được báo (ngày %d): %v", i, n)
		}
	}
	today := start.AddDate(0, 0, 6)
	a := tripETA("E1", today.Add(1*time.Hour+40*time.Minute))
	n := surgeNotes(cfg, nil, []Transport{a}, []Transport{a}, today)
	if len(n) != 0 {
		t.Fatalf("1 xe như mọi ngày → không phải tăng cường: %v", n)
	}
	b := tripETA("E2", today.Add(3*time.Hour))
	n = surgeNotes(cfg, nil, []Transport{a, b}, []Transport{b}, today)
	if !strings.Contains(n["E2"], "XE TĂNG CƯỜNG") || !strings.Contains(n["E2"], "ca 1 (05:00–13:00) hôm nay có <b>2</b> xe — thường chỉ 1 xe") {
		t.Fatalf("xe thứ 2 của ca 1 → tăng cường: %v", n)
	}
	msg := firstMsgNote(b, today, n["E2"])
	if !strings.Contains(msg, "XE TĂNG CƯỜNG SẮP ĐẾN KHO") || !strings.Contains(msg, "thường chỉ 1 xe") {
		t.Errorf("tin 🔵 phải ghi rõ:\n%s", msg)
	}
	if s := surgeSummary(cfg, today); s != "➕ Xe tăng cường: ca 1 thêm <b>1</b> xe (2 xe, thường 1)" {
		t.Errorf("tin đầu ca: %q", s)
	}
	if s := surgeSummary(cfg, dayStart(today).Add(14*time.Hour)); s != "" {
		t.Errorf("đầu ca 2 không nhắc lại xe tăng cường của ca 1 đã qua: %q", s)
	}
	if !strings.Contains(surgeAIText(cfg, today), "hôm nay 2 xe, bình thường 1 xe") {
		t.Error("AI biết số xe theo ca")
	}
	// đổi giờ ca → học lại, không báo nhầm
	cfg2 := Config{Shifts: "06:00-14:00,14:00-21:00"}
	if n := surgeNotes(cfg2, nil, []Transport{a, b}, []Transport{b}, today); len(n) != 0 {
		t.Error("đổi ca thì học lại từ đầu")
	}
}

func TestNotesCommands(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	if r := noteCommand("nho", []string{"hàng", "cồng", "kềnh", "để", "khu", "B"}, false); !strings.Contains(r, "Chỉ chủ app") {
		t.Error("người khác không sửa sổ tay")
	}
	noteCommand("nho", []string{"hàng cồng kềnh để khu B"}, true)
	noteCommand("nho", []string{"SĐT điều phối 0901"}, true)
	if l := noteCommand("sotay", nil, false); !strings.Contains(l, "1. hàng cồng kềnh để khu B") || !strings.Contains(l, "2. SĐT") {
		t.Errorf("ai cũng xem được:\n%s", l)
	}
	if !strings.Contains(notesAIText(""), "hàng cồng kềnh để khu B") {
		t.Error("AI đọc sổ tay")
	}
	noteCommand("quen", []string{"1"}, true)
	if l := noteCommand("nho", nil, true); strings.Contains(l, "khu B") || !strings.Contains(l, "1. SĐT") {
		t.Errorf("xoá mục 1:\n%s", l)
	}
	if r := noteCommand("quen", []string{"9"}, true); !strings.Contains(r, "Không có mục") {
		t.Error(r)
	}
}

func TestHeartbeat(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&n, 1) }))
	defer srv.Close()
	hbLast = time.Time{}
	now := time.Now()
	cfg := Config{HeartbeatURL: srv.URL}
	heartbeat(cfg, now)
	heartbeat(cfg, now.Add(time.Minute)) // chưa đủ 4 phút
	heartbeat(cfg, now.Add(5*time.Minute))
	time.Sleep(300 * time.Millisecond)
	if atomic.LoadInt32(&n) != 2 {
		t.Errorf("gửi nhịp mỗi ≥ 4 phút: %d", n)
	}
	if !validHeartbeat("https://hc-ping.com/abc") || validHeartbeat("http://x") || validHeartbeat("hc-ping.com") {
		t.Error("validHeartbeat")
	}
}
