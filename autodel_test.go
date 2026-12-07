package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAutoDelete(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	cfg := Config{TelegramToken: "t", TelegramChat: "-100", AutoDelHours: 24}
	rememberDel(cfg, "moi", "-100", 1, now.Add(-25*time.Hour))                          // đến hạn
	rememberDel(cfg, "ai", "-100", 2, now.Add(-30*time.Hour))                           // đến hạn
	rememberDel(cfg, "tre", "-100", 3, now.Add(-2*time.Hour))                           // còn giữ
	rememberDel(cfg, "ca", "-100", 4, now.Add(-50*time.Hour))                           // quá 48h → bỏ
	rememberDel(cfg, "den", "-100", 5, now.Add(-30*time.Hour))                          // xe đến kho → không bao giờ dọn
	rememberDel(cfg, "moi", "42", 6, now.Add(-30*time.Hour))                            // chat riêng → không dọn
	rememberDel(Config{TelegramChat: "-100"}, "moi", "-100", 7, now.Add(-30*time.Hour)) // đang tắt → không ghi
	var got [][]interface{}
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/deleteMessages") {
			var p map[string]interface{}
			_ = json.Unmarshal(b, &p)
			got = append(got, p["message_ids"].([]interface{}))
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	sweepOld(cfg, now)
	if len(got) != 1 || len(got[0]) != 2 || got[0][0].(float64) != 1 || got[0][1].(float64) != 2 {
		t.Fatalf("phải xoá đúng tin 1, 2: %v", got)
	}
	delMu.Lock()
	left := loadDelLocked()
	delMu.Unlock()
	if len(left) != 1 || left[0].ID != 3 {
		t.Fatalf("chỉ còn giữ tin 3: %+v", left)
	}
	got = nil
	sweepOld(cfg, now.Add(23*time.Hour))
	if len(got) != 1 || got[0][0].(float64) != 3 {
		t.Fatalf("tới hạn thì xoá tin 3: %v", got)
	}
}

func TestWeeklySummary(t *testing.T) {
	defer botTestDir(t)()
	sun := time.Date(2026, 12, 6, 21, 0, 0, 0, time.Local)
	for i, k := range []int{120, 300, 0, 520, 280, 250, 303} {
		x := 3
		if k == 0 {
			x = 0
		}
		lb := map[string]int{}
		if i%2 == 0 {
			lb["QB_HU_01"] = 1
		}
		recordDay(sun.AddDate(0, 0, i-6), dayTotals{Xe: x, Kien: k, Bulky: k / 3, Late: len(lb), AvgMin: 40, Timed: x, LateBy: lb})
	}
	r := roster{Groups: [][]string{{"An"}, {"Dũng"}, {"Hải"}, {"Minh"}}, Anchor: "2026-12-07", AnchorGroup: 2}
	m := plain(weeklyMsg(Config{}, weekTotals(sun), r))
	if strings.Contains(m, "Bàn giao") || strings.Contains(m, "ngày có xe") {
		t.Errorf("tổng kết tuần không còn thời gian bàn giao:\n%s", m)
	}
	if m0 := weeklyMsg(Config{}, weekTotals(sun), roster{}); strings.Contains(m0, "Lịch trực") {
		t.Error("chưa khai lịch trực thì không có mục này")
	}
	for _, w := range []string{"TỔNG KẾT TUẦN 30/11 – 06/12\n\n🚚 Xe vào kho: 18 xe · TB 3 xe/ngày",
		"Tổng kiện: 1.773 · TB 296 kiện/ngày", "Cồng kềnh: 590", "Đông nhất: Thứ năm 03/12 · 520 kiện",
		"Vắng nhất: Thứ hai 30/11 · 120 kiện", "Xe trễ: 3 · hay trễ nhất: QB_HU_01 (3 lần)",
		"📅 Lịch trực tuần tới\n   T2 07/12 · nhóm 2\n   T3 08/12 · nhóm 3\n   T4 09/12 · nhóm 4\n   T5 10/12 · nhóm 1\n   T6 11/12 · nhóm 2\n   T7 12/12 · nhóm 3\n   CN 13/12 · nhóm 4"} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	if !weeklyDue(sun) || weeklyDue(sun.AddDate(0, 0, -1)) {
		t.Error("chỉ gửi Chủ nhật")
	}
	if weeklyMsg(Config{}, weekTotals(sun.AddDate(0, 0, 30)), roster{}) != "" {
		t.Error("không có số liệu thì không gửi")
	}
}

func TestTopRouteInSummary(t *testing.T) {
	d := newDay()
	a := trip("E1", 155)
	a.RouteScheduleName = "QB_HU_DN_01"
	d.noteArrived(a)
	d.noteArrived(trip("E2", 10))
	m := plain(summaryMsg(Config{}, d, time.Now()))
	if !strings.Contains(m, "🏆 Nhiều nhất: QB_HU_DN_01 (E1) · 155 kiện") {
		t.Errorf("thiếu tuyến xe nhiều nhất:\n%s", m)
	}
}
