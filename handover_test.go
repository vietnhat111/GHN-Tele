package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func inWarehouse(code string, arrived time.Time, status string) Transport {
	t := trip(code, 10)
	t.ArrivalTime = arrived.Format(time.RFC3339)
	t.StopSessionStatus = status
	t.DriverPhone = "0900000011"
	return t
}

func TestHandoverStuckOnce(t *testing.T) {
	s := newSeen()
	t0 := time.Date(2026, 11, 22, 12, 55, 0, 0, time.Local)
	a := inWarehouse("A", t0, "ARRIVED")
	s.Day.Arrived["A"] = 10

	if st := trackHandover(s, []Transport{a}, t0.Add(30*time.Minute), false, 60, true); len(st) != 0 {
		t.Fatal("30 phút chưa kẹt")
	}
	a.StopSessionStatus = "TRANSFERRING"
	st := trackHandover(s, []Transport{a}, t0.Add(61*time.Minute), false, 60, true)
	if len(st) != 1 || s.Day.Stuck != 1 {
		t.Fatalf("quá 60 phút đang bàn giao → báo kẹt: %v", st)
	}
	if st := trackHandover(s, []Transport{a}, t0.Add(80*time.Minute), false, 60, true); len(st) != 0 {
		t.Error("chỉ báo kẹt 1 lần")
	}
	a.StopSessionStatus = "TRANSFERRED"
	trackHandover(s, []Transport{a}, t0.Add(85*time.Minute), false, 60, true)
	if s.Day.Done["A"] != 85 {
		t.Errorf("thời gian bàn giao phải 85 phút, được %d", s.Day.Done["A"])
	}
	trackHandover(s, nil, t0.Add(100*time.Minute), false, 60, true) // rời kho
	trackHandover(s, nil, t0.Add(105*time.Minute), false, 60, true) // 2 lần liên tiếp mới chốt
	if _, ok := s.InKho["A"]; ok || s.Day.Done["A"] != 85 {
		t.Error("rời kho: xoá theo dõi, giữ thời gian đã ghi")
	}
}

func TestHandoverLeaveCountsAsDone(t *testing.T) {
	s := newSeen()
	t0 := time.Date(2026, 11, 22, 8, 0, 0, 0, time.Local)
	s.Day.Arrived["B"] = 5
	trackHandover(s, []Transport{inWarehouse("B", t0, "TRANSFERRING")}, t0.Add(20*time.Minute), false, 60, true)
	trackHandover(s, nil, t0.Add(40*time.Minute), false, 60, true) // biến khỏi Đã đến kho
	trackHandover(s, nil, t0.Add(45*time.Minute), false, 60, true)
	if s.Day.Done["B"] != 40 {
		t.Errorf("rời tab Đã đến = bàn giao xong (40 phút), được %d", s.Day.Done["B"])
	}
}

func TestHandoverSilentAndOff(t *testing.T) {
	s := newSeen()
	t0 := time.Now().Add(-3 * time.Hour)
	if st := trackHandover(s, []Transport{inWarehouse("C", t0, "ARRIVED")}, time.Now(), true, 60, true); len(st) != 0 {
		t.Error("lần gốc không báo")
	}
	s2 := newSeen()
	if st := trackHandover(s2, []Transport{inWarehouse("C", t0, "ARRIVED")}, time.Now(), false, 0, true); len(st) != 0 {
		t.Error("handoverMin=0 là tắt")
	}
	// đã bàn giao xong trước khi app thấy → không tính thời gian
	s3 := newSeen()
	s3.Day.Arrived["D"] = 1
	trackHandover(s3, []Transport{inWarehouse("D", t0, "TRANSFERRED")}, time.Now(), false, 60, true)
	if s3.Day.Done["D"] != -1 {
		t.Errorf("không rõ thời gian → -1, được %d", s3.Day.Done["D"])
	}
}

func TestHandoverSummaryLines(t *testing.T) {
	d := newDay()
	for _, c := range []string{"E1", "E2", "E3", "E261122XYZ99", "E261122ABC12"} {
		d.Arrived[c] = 10
	}
	d.Done["E1"], d.Done["E2"], d.Done["E3"] = 30, 45, -1
	s := daySums(d)
	if s.Done != 3 || s.AvgMin != 38 || s.MinMin != 30 || s.MaxMin != 45 || strings.Join(s.Pending, ",") != "E261122ABC12,E261122XYZ99" {
		t.Errorf("số liệu bàn giao sai: %+v", s)
	}
	all := newDay()
	all.Arrived["A"], all.Done["A"] = 1, 20
	if strings.Contains(plain(summaryMsg(Config{}, all, time.Now())), "Chưa bàn giao") {
		t.Error("xong hết thì không có dòng chưa bàn giao")
	}
	m := plain(summaryMsg(Config{LocationID: "1"}, DayStats{Pending: true, From: time.Now().Add(-8 * time.Hour).UnixMilli(),
		Arrived: d.Arrived, Done: d.Done, Late: 3, LastUp: 1}, time.Now()))
	if !strings.Contains(m, "🚚 5 xe · 📦 ") || strings.Contains(m, "Bàn giao xong: 3/5 xe") || strings.Contains(m, "Trung bình") || !strings.Contains(m, "⏳ Chưa bàn giao: E261122ABC12, E261122XYZ99") || !strings.Contains(m, "⏰ Xe trễ: 3") {
		t.Errorf("📊 vừa phải:\n%s", m)
	}
}

func TestStuckMessages(t *testing.T) {
	now := time.Date(2026, 11, 22, 14, 20, 0, 0, time.Local)
	a := inWarehouse("E261122BWA53MVY", now.Add(-85*time.Minute), "TRANSFERRING")
	m := plain(stuckMsg(a, now, 60))
	for _, want := range []string{"⏳ KẸT BÀN GIAO · 1h25p\n", "Vào kho 12:55 · Đang bàn giao", "📞 0900000011"} {
		if !strings.Contains(m, want) {
			t.Errorf("thiếu %q:\n%s", want, m)
		}
	}
	msgs := diffMessages(scanDiff{Stuck: []Transport{a, a}, StuckMin: 60}, now)
	if len(msgs) != 1 || msgs[0].Quiet || !strings.Contains(msgs[0].Text, "2 XE KẸT BÀN GIAO</b> · quá 60p") {
		t.Errorf("nhiều xe kẹt → 1 tin có chuông: %v", msgs)
	}
}

func TestHandoverDefault90(t *testing.T) {
	if (Config{}).handoverMin() != 90 {
		t.Error("mặc định 90 phút")
	}
	if (Config{HandoverMin: intPtr(0)}).handoverMin() != 0 {
		t.Error("0 = tắt")
	}
}

func TestHandoverGlitchNoDoubleStuck(t *testing.T) {
	s := newSeen()
	t0 := time.Date(2026, 11, 22, 8, 0, 0, 0, time.Local)
	s.Day.Arrived["G"] = 5
	a := inWarehouse("G", t0, "ARRIVED")
	if st := trackHandover(s, []Transport{a}, t0.Add(95*time.Minute), false, 90, true); len(st) != 1 {
		t.Fatal("quá 90 phút phải báo ⏳")
	}
	trackHandover(s, nil, t0.Add(100*time.Minute), false, 90, true) // GHN trả thiếu 1 lần
	if st := trackHandover(s, []Transport{a}, t0.Add(105*time.Minute), false, 90, true); len(st) != 0 {
		t.Error("GHN trả thiếu 1 lần rồi hiện lại không được báo ⏳ lần 2")
	}
	if _, done := s.Day.Done["G"]; done {
		t.Error("chưa rời kho thật thì chưa tính bàn giao xong")
	}
}

func TestStuckMsgCompact(t *testing.T) {
	now := time.Date(2026, 12, 14, 20, 56, 0, 0, time.Local)
	it := Transport{PartnerTransportationCode: "E261213WFCEQ6T0", RouteScheduleName: "MT_HU_01", TypeOps: "DELIVER",
		ArrivalTime: now.Add(-95 * time.Minute).Format(time.RFC3339), StopSessionStatus: "TRANSFERRING",
		DriverName: "Năm Thắng Minh Khang", DriverPhone: "0900000012", WillDropOff: WillDropOff{NumOfPkg: 20, NumOfPkgBulky: 212}}
	m := plain(stuckMsg(it, now, 90))
	want := "⏳ KẸT BÀN GIAO · 1h35p\n🚚 MT_HU_01 (E261213WFCEQ6T0)\n🕐 Vào kho 19:21 · Đang bàn giao\n👤 Năm Thắng Minh Khang · 📞 0900000012\n📦 232 kiện · bao 20 · cồng kềnh 212"
	if m != want {
		t.Fatalf("tin kẹt bàn giao:\n%s\n--- muốn ---\n%s", m, want)
	}
	if strings.Count(m, "\n") != 4 {
		t.Error("phải gọn 5 dòng")
	}
	it.DriverName, it.DriverPhone, it.WillDropOff = "", "", WillDropOff{NumOfPkgBulky: 7}
	m = plain(stuckMsg(it, now, 90))
	if strings.Contains(m, "👤") || !strings.HasSuffix(m, "📦 7 kiện") {
		t.Errorf("thiếu tài xế thì bỏ dòng; chỉ 1 loại kiện thì khỏi tách:\n%s", m)
	}
}

func TestStuckThenDoneNotices(t *testing.T) {
	defer botTestDir(t)()
	at := time.Date(2026, 12, 19, 20, 43, 0, 0, time.Local).UnixMilli()
	stuck := doneHit{Code: "E261218PFTG1BUH", Route: "MT_HU_01", At: at, Mins: 117, Stuck: true}
	normal := doneHit{Code: "E2612186WX1AG5N", Route: "QB_HU_DN_01", At: at, Mins: 30}
	rememberSent("E2612186WX1AG5N", chatTarget{chat: "-1"}, 11, "🟠 XE ĐÃ ĐẾN KHO\n📋 Đang bàn giao", time.Now())
	rememberSent("E261218PFTG1BUH", chatTarget{chat: "-1"}, 12, "🟠 XE ĐÃ ĐẾN KHO\n📋 Đang bàn giao", time.Now())
	rememberSent(stuckRef("E261218PFTG1BUH"), chatTarget{chat: "-1"}, 13, "⏳ KẸT BÀN GIAO · 1h38p", time.Now())
	got := doneNotice([]doneHit{stuck, normal})
	if len(got) != 1 || got[0].Code != stuck.Code {
		t.Fatalf("chỉ xe từng kẹt mới có dòng báo riêng (xe kia đã có tin để sửa): %+v", got)
	}
	if m := plain(doneMsg(got)); m != "✅ MT_HU_01 (E261218PFTG1BUH) hết kẹt: bàn giao xong 20:43 · 1h57p" {
		t.Errorf("dòng báo hết kẹt: %q", m)
	}
	// sửa tin: cả tin 🟠 lẫn tin ⏳ của xe kẹt
	var edited []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		edited = append(edited, string(b))
		w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()
	old, oldDelay := tgBase, editDelay
	tgBase, editDelay = srv.URL, 0
	defer func() { tgBase, editDelay = old, oldDelay }()
	editDone(Config{TelegramToken: "x"}, []doneHit{stuck})
	if len(edited) != 2 || !strings.Contains(edited[1], `"message_id":13`) || !strings.Contains(edited[1], "Đã bàn giao xong 20:43") {
		t.Fatalf("phải sửa 2 tin (xe đến + kẹt): %v", edited)
	}
}
