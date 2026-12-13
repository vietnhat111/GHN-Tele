package main

import (
	"strings"
	"testing"
	"time"
)

// nhipHistory: n ngày trước `now`, mỗi ngày xe đến ở các ô arr và đi ở các ô dep.
func nhipHistory(now time.Time, n int, arr, dep []int) nhipStore {
	st := nhipStore{}
	for i := 1; i <= n; i++ {
		st[now.AddDate(0, 0, -i).Format(nhipDayLayout)] = &nhipDay{A: arr, D: dep}
	}
	return st
}

func TestNhipQuietLearning(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	st := nhipHistory(day, 10, []int{nhipSlot(at(6, 0)), nhipSlot(at(12, 0))}, []int{nhipSlot(at(7, 0))})
	for _, c := range []struct {
		h, m  int
		quiet bool
	}{{6, 10, false}, {5, 10, false} /* 60' trước giờ xe hay đến */, {7, 20, false} /* giờ xe hay đi */, {9, 0, true}, {16, 0, true}, {11, 0, false}} {
		if q, ok := nhipQuiet(st, at(c.h, c.m)); !ok || q != c.quiet {
			t.Errorf("%02d:%02d quiet=%v (learned=%v), muốn %v", c.h, c.m, q, ok, c.quiet)
		}
	}
	if _, ok := nhipQuiet(nhipHistory(day, 3, nil, nil), at(9, 0)); ok {
		t.Error("3 ngày chưa đủ để kết luận")
	}
	// hôm nay và ngày quá 28 hôm không tính
	st2 := nhipStore{day.Format(nhipDayLayout): {A: []int{nhipSlot(at(9, 0))}}, day.AddDate(0, 0, -40).Format(nhipDayLayout): {A: []int{nhipSlot(at(9, 0))}}}
	for k, v := range nhipHistory(day, 8, nil, nil) {
		st2[k] = v
	}
	if q, ok := nhipQuiet(st2, at(9, 0)); !ok || !q {
		t.Error("dữ liệu hôm nay / quá cũ không được làm giờ này hết vắng")
	}
	// 1 ngày lệ trong 10 ngày (10%) vẫn coi là vắng; 2 ngày thì không
	st3 := nhipHistory(day, 10, nil, nil)
	st3[day.AddDate(0, 0, -1).Format(nhipDayLayout)] = &nhipDay{A: []int{nhipSlot(at(9, 0))}}
	if q, _ := nhipQuiet(st3, at(9, 0)); !q {
		t.Error("1/10 ngày có xe vẫn là giờ vắng")
	}
	st3[day.AddDate(0, 0, -2).Format(nhipDayLayout)] = &nhipDay{D: []int{nhipSlot(at(9, 0))}}
	if q, _ := nhipQuiet(st3, at(9, 0)); q {
		t.Error("2/10 ngày có xe thì không còn vắng")
	}
}

func TestScanSleepStretch(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	now := day.Add(9 * time.Hour)
	st := nhipHistory(day, 10, []int{nhipSlot(day.Add(6 * time.Hour))}, nil)
	cfg := Config{LiveMin: intPtr(10)}
	far := []Transport{tripAt("A", now.Add(3*time.Hour))}
	if d, s := scanSleep(cfg, st, false, far, now); !s || d != 20*time.Minute {
		t.Fatalf("giờ vắng phải giãn 20', được %v %v", d, s)
	}
	if d, s := scanSleep(Config{LiveMin: intPtr(20)}, st, false, far, now); !s || d != 30*time.Minute {
		t.Errorf("không thưa quá 30', được %v %v", d, s)
	}
	if d, s := scanSleep(Config{LiveMin: intPtr(30)}, st, false, far, now); s || d != 30*time.Minute {
		t.Errorf("nhịp thường đã 30' thì giữ nguyên, được %v %v", d, s)
	}
	for name, got := range map[string]func() (time.Duration, bool){
		"tắt tự học":          func() (time.Duration, bool) { c := cfg; c.NoAdapt = true; return scanSleep(c, st, false, far, now) },
		"còn xe chờ bàn giao": func() (time.Duration, bool) { return scanSleep(cfg, st, true, far, now) },
		"xe tới trong 45'": func() (time.Duration, bool) {
			return scanSleep(cfg, st, false, []Transport{tripAt("B", now.Add(45*time.Minute))}, now)
		},
		"xe đang trễ 2 giờ": func() (time.Duration, bool) {
			return scanSleep(cfg, st, false, []Transport{tripAt("C", now.Add(-2*time.Hour))}, now)
		},
		"xe không rõ giờ": func() (time.Duration, bool) {
			return scanSleep(cfg, st, false, []Transport{{PartnerTransportationCode: "D"}}, now)
		},
		"giờ xe hay đến":  func() (time.Duration, bool) { return scanSleep(cfg, st, false, nil, day.Add(6*time.Hour)) },
		"chưa đủ dữ liệu": func() (time.Duration, bool) { return scanSleep(cfg, nhipHistory(day, 2, nil, nil), false, nil, now) },
	} {
		if d, s := got(); s || d != 10*time.Minute {
			t.Errorf("%s: không được giãn, được %v %v", name, d, s)
		}
	}
	// quét nhanh vẫn thắng
	if d, s := scanSleep(cfg, st, false, []Transport{tripAt("E", now.Add(10*time.Minute))}, now); s || d != 5*time.Minute {
		t.Errorf("xe tới trong 10' phải quét nhanh 5', được %v %v", d, s)
	}
}

func TestNhipSeedNoteReport(t *testing.T) {
	defer botTestDir(t)()
	nhipMu.Lock()
	nhipData, nhipLoaded = nil, false
	nhipMu.Unlock()
	defer func() { nhipMu.Lock(); nhipData, nhipLoaded = nil, false; nhipMu.Unlock() }()

	now := time.Now()
	day := dayStart(now)
	seed := nhipSeed(map[string][]xeRec{"x": {{Arr: day.AddDate(0, 0, -1).Add(6 * time.Hour).Format(time.RFC3339)}, {Arr: "hỏng"}}})
	if d := seed[day.AddDate(0, 0, -1).Format(nhipDayLayout)]; d == nil || len(d.A) != 1 || d.A[0] != 12 {
		t.Fatalf("seed sai: %+v", seed)
	}
	nhipNote([]time.Time{day.Add(6 * time.Hour), day.Add(6*time.Hour + 5*time.Minute)}, []time.Time{day.Add(7 * time.Hour)})
	nhipNote(nil, nil)
	snap := nhipSnapshot()
	if d := snap[day.Format(nhipDayLayout)]; d == nil || len(d.A) != 1 || len(d.D) != 1 {
		t.Fatalf("ghi nhịp sai (cùng ô chỉ ghi 1 lần): %+v", snap)
	}
	nhipMu.Lock()
	nhipData, nhipLoaded = nil, false // đọc lại từ đĩa
	nhipMu.Unlock()
	if d := nhipSnapshot()[day.Format(nhipDayLayout)]; d == nil || len(d.A) != 1 {
		t.Fatal("không đọc lại được nhip.json")
	}

	fixed := time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local)
	st := nhipHistory(fixed, 10, []int{12, 13}, []int{14})
	cfg := Config{LiveMin: intPtr(15)}
	r := nhipReport(cfg, st, false, nil, fixed)
	for _, want := range []string{"học từ 10 ngày", "🚚 Xe hay đến: 06:00–07:00", "✅ Xe hay xong / rời kho: 07:00–07:30", "😴 Giờ vắng", "giờ vắng → quét thưa, vòng sau cách 30 phút", "đang bật"} {
		if !strings.Contains(r, want) {
			t.Errorf("thiếu %q:\n%s", want, r)
		}
	}
	cfg.NoAdapt = true
	if r := nhipReport(cfg, nhipHistory(fixed, 2, nil, nil), false, nil, fixed); !strings.Contains(r, "Chưa đủ dữ liệu") || !strings.Contains(r, "đang tắt") {
		t.Errorf("báo cáo khi ít dữ liệu / tắt:\n%s", r)
	}
	old := nhipStore{fixed.AddDate(0, 0, -60).Format(nhipDayLayout): {}, fixed.AddDate(0, 0, -1).Format(nhipDayLayout): {}}
	if nhipTrim(old, fixed); len(old) != 1 {
		t.Error("ngày quá 28 hôm phải bị dọn")
	}
}
