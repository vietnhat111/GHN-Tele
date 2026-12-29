package main

import (
	"strings"
	"testing"
	"time"
)

func holdTrip(code string, eta time.Time, n int) Transport {
	it := tripAt(code, eta)
	it.WillDropOff = WillDropOff{NumOfPkg: n}
	it.RouteScheduleName = "R_" + code
	return it
}

func TestNextShiftStart(t *testing.T) {
	cfg := Config{Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"}
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	for _, c := range []struct{ h, m, want, addDay int }{{6, 0, 11, 0}, {9, 30, 11, 0}, {11, 0, 18, 0}, {20, 0, 5, 1}, {4, 59, 5, 0}} {
		got, ok := nextShiftStart(day.Add(time.Duration(c.h)*time.Hour+time.Duration(c.m)*time.Minute), cfg)
		want := day.AddDate(0, 0, c.addDay).Add(time.Duration(c.want) * time.Hour)
		if !ok || !got.Equal(want) {
			t.Errorf("%02d:%02d → %v, muốn %v", c.h, c.m, got, want)
		}
	}
	if _, ok := nextShiftStart(day, Config{Shifts: "off"}); ok {
		t.Error("tắt ca thì không có ca kế")
	}
}

func TestBigChangesOnlyAccumulates(t *testing.T) {
	told := map[string]string{}
	it := Transport{PartnerTransportationCode: "A"}
	sig := func(n int) string { return pkgSig(WillDropOff{NumOfPkg: n}) }
	if got := bigChangesOnly(told, []pkgChange{{It: it, Old: sig(10), New: sig(30)}}); len(got) != 0 {
		t.Fatal("tăng 20 không báo")
	}
	if got := bigChangesOnly(told, []pkgChange{{It: it, Old: sig(30), New: sig(45)}}); len(got) != 0 {
		t.Fatal("cộng dồn 35 chưa tới mức")
	}
	got := bigChangesOnly(told, []pkgChange{{It: it, Old: sig(45), New: sig(65)}})
	if len(got) != 1 || got[0].Old != sig(10) || got[0].New != sig(65) {
		t.Fatalf("cộng dồn 55 phải báo 10 → 65, được %+v", got)
	}
	if got := bigChangesOnly(told, []pkgChange{{It: it, Old: sig(65), New: sig(80)}}); len(got) != 0 {
		t.Fatal("sau khi báo, mốc là 65 → +15 không báo")
	}
	// giảm rồi tăng lại: mốc theo số thấp
	bigChangesOnly(told, []pkgChange{{It: it, Old: sig(80), New: sig(20)}})
	if got := bigChangesOnly(told, []pkgChange{{It: it, Old: sig(20), New: sig(75)}}); len(got) != 1 || got[0].Old != sig(20) {
		t.Fatalf("giảm xong tăng 55 phải báo từ 20, được %+v", got)
	}
}

func TestHoldOffShift(t *testing.T) {
	cfg := Config{Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"}
	now := time.Date(2026, 12, 13, 6, 0, 0, 0, time.Local) // đang ca 1, ca kế 11:00
	seen := newSeen()
	inShift := holdTrip("NOW", now.Add(time.Hour), 5)     // 07:00 — ca này
	between := holdTrip("MID", now.Add(3*time.Hour), 5)   // 09:00 — trước tin đầu ca 2 → vẫn báo ngay
	later := holdTrip("LATER", now.Add(6*time.Hour), 5)   // 12:00 — ca 2 → chờ
	goneNow := holdTrip("GN", now.Add(30*time.Minute), 5) // huỷ xe ca này → báo ngay
	goneLater := holdTrip("GL", now.Add(13*time.Hour), 5) // huỷ xe ca 3 → chờ
	d := scanDiff{NewTrips: []Transport{inShift, between, later}, Gone: []Transport{goneNow, goneLater}}
	holdOffShift(cfg, seen, &d, now)
	if len(d.NewTrips) != 2 || d.NewTrips[0].PartnerTransportationCode != "NOW" || d.NewTrips[1].PartnerTransportationCode != "MID" {
		t.Fatalf("xe mới báo ngay sai: %+v", d.NewTrips)
	}
	if len(d.Gone) != 1 || d.Gone[0].PartnerTransportationCode != "GN" {
		t.Fatalf("xe huỷ báo ngay sai: %+v", d.Gone)
	}
	if _, ok := seen.HeldNew["LATER"]; !ok || len(seen.HeldGone) != 1 {
		t.Fatalf("phải cất LATER và GL: %v %v", seen.HeldNew, seen.HeldGone)
	}

	// tin đầu ca 2: đánh dấu 🆕 + dòng không còn
	fresh, gone := heldView(seen, nil, []Transport{later})
	msg := shiftMsgHeld(Config{LocationID: "1"}, "11:00-14:00", nil, []Transport{later}, fresh, gone)
	if !strings.Contains(msg, freshNote) || !strings.Contains(msg, "❌ Không còn: <b>R_GL</b> (dự kiến 19:00)") {
		t.Fatalf("tin đầu ca thiếu mục dồn:\n%s", msg)
	}
	heldClear(seen)
	if f, g := heldView(seen, nil, []Transport{later}); len(f) != 0 || len(g) != 0 {
		t.Error("báo xong phải hết mục chờ")
	}

	// xe mới đang chờ mà biến mất: còn xa giờ tới → tin đầu ca vẫn có dòng ❌
	seen = newSeen()
	d = scanDiff{NewTrips: []Transport{later}}
	holdOffShift(cfg, seen, &d, now)
	d = scanDiff{Gone: []Transport{later}}
	holdOffShift(cfg, seen, &d, now.Add(10*time.Minute))
	if len(d.Gone) != 0 || len(seen.HeldNew) != 0 || len(seen.HeldGone) != 1 {
		t.Fatalf("xe mới thêm rồi mất phải để tin đầu ca nhắc: %+v %v %v", d.Gone, seen.HeldNew, seen.HeldGone)
	}

	// đúng ca ngày 29/12: 10:55, xe ca 2 dự kiến 11:30 mất → báo ngay, không đợi tin đầu ca 11:00
	near := now.Add(4*time.Hour + 55*time.Minute)
	for _, held := range []bool{false, true} {
		seen = newSeen()
		if held {
			seen.HeldNew = map[string]int64{"SOON": near.UnixMilli()}
		}
		d = scanDiff{Gone: []Transport{holdTrip("SOON", now.Add(5*time.Hour+30*time.Minute), 5)}}
		holdOffShift(cfg, seen, &d, near)
		if len(d.Gone) != 1 || len(seen.HeldGone) != 0 || len(seen.HeldNew) != 0 {
			t.Fatalf("xe sắp tới mà mất phải báo ngay (mới thêm=%v): %+v %v", held, d.Gone, seen.HeldGone)
		}
	}

	// chuyến "huỷ" xuất hiện lại → không ghi ❌
	seen = newSeen()
	d = scanDiff{Gone: []Transport{goneLater}}
	holdOffShift(cfg, seen, &d, now)
	if _, g := heldView(seen, nil, []Transport{goneLater}); len(g) != 0 {
		t.Error("chuyến có lại thì không báo huỷ")
	}

	// mất rồi có lại khi chưa ai được báo → im; đã báo mất thì phải nói là có lại
	d = scanDiff{Back: []Transport{goneLater, goneNow}}
	holdOffShift(cfg, seen, &d, now)
	if len(d.Back) != 1 || d.Back[0].PartnerTransportationCode != "GN" || len(seen.HeldGone) != 0 {
		t.Errorf("có lại: %+v %v", d.Back, seen.HeldGone)
	}

	// tắt chia ca → không dồn
	d = scanDiff{NewTrips: []Transport{later}, Gone: []Transport{goneLater}}
	holdOffShift(Config{Shifts: "off"}, newSeen(), &d, now)
	if len(d.NewTrips) != 1 || len(d.Gone) != 1 {
		t.Error("tắt ca phải báo ngay như cũ")
	}

	// mục chờ quá cũ bị dọn
	seen = newSeen()
	seen.HeldNew = map[string]int64{"OLD": now.Add(-48 * time.Hour).UnixMilli()}
	d = scanDiff{}
	holdOffShift(cfg, seen, &d, now)
	if len(seen.HeldNew) != 0 {
		t.Error("mục chờ 48 giờ phải bị dọn")
	}
}

func TestSummaryShiftSplitAndTon(t *testing.T) {
	cfg := Config{LocationID: "1", Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"}
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	at := func(h int) int64 { return day.Add(time.Duration(h) * time.Hour).UnixMilli() }
	d := DayStats{From: at(5), Arrived: map[string]int{"A": 204, "B": 164, "C": 220, "D": 50},
		At: map[string]int64{"A": at(6), "B": at(7), "C": at(12), "D": at(9)}, Done: map[string]int{}}
	msg := summaryMsgFull(cfg, d, day.Add(21*time.Hour), nil, roster{}, "📦 Tồn đọng: lấy <b>11</b>")
	for _, want := range []string{"Ca 1 (05–08h): <b>2</b> xe · 368 kiện", "Ca 2 (11–14h): <b>1</b> xe · 220 kiện",
		"Ca 3 (18–21h): <b>0</b> xe · 0 kiện", "Ngoài ca: <b>1</b> xe · 50 kiện", "📦 Tồn đọng: lấy <b>11</b>"} {
		if !strings.Contains(msg, want) {
			t.Errorf("thiếu %q:\n%s", want, msg)
		}
	}
	delete(d.At, "D") // thiếu giờ 1 xe (dữ liệu bản cũ) → không chia ca
	if m := summaryMsgFull(cfg, d, day.Add(21*time.Hour), nil, roster{}, ""); strings.Contains(m, "Ca 1") || strings.Contains(m, "Tồn đọng") {
		t.Errorf("thiếu giờ thì không chia ca, không dòng tồn:\n%s", m)
	}
	g, _ := tonParse(200, []byte(tonSample))
	if s := tonShort(g); s != "📌 Backlog: lấy <b>11</b>, giao <b>1.042</b>, trả <b>0</b>" {
		t.Errorf("tonShort: %s", s)
	}
	if tonShort(nil) != "" {
		t.Error("không có số thì không có dòng")
	}
}
