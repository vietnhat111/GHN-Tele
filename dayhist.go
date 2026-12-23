package main

// Lịch sử tổng mỗi ngày (ngay.json) để 📊 so sánh "hôm nay đông hay vắng hơn mọi ngày". Giữ 90 ngày.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const dayHistKeep = histKeepDays

var dayHistMu sync.Mutex

func dayHistPath() string { return filepath.Join(exeDir, "ngay.json") }

func loadDayHistLocked() map[string]dayTotals {
	h := map[string]dayTotals{}
	if b, err := os.ReadFile(dayHistPath()); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

// pastTotals: tối đa caCmpRecent ngày gần nhất TRƯỚC day (cũ → mới), bỏ ngày không có xe nào (nghỉ / app tắt).
func pastTotals(day time.Time) []dayTotals {
	dayHistMu.Lock()
	defer dayHistMu.Unlock()
	h := loadDayHistLocked()
	key := day.Format("2006-01-02")
	var keys []string
	for k, v := range h {
		if k < key && v.Xe > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > caCmpRecent { // so với các ngày gần đây thôi
		keys = keys[len(keys)-caCmpRecent:]
	}
	out := make([]dayTotals, 0, len(keys))
	for _, k := range keys {
		t := h[k]
		t.Day = k
		out = append(out, t)
	}
	return out
}

func recordDay(day time.Time, t dayTotals) {
	dayHistMu.Lock()
	defer dayHistMu.Unlock()
	h := loadDayHistLocked()
	h[day.Format("2006-01-02")] = t
	if len(h) > dayHistKeep {
		var keys []string
		for k := range h {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[:len(keys)-dayHistKeep] {
			delete(h, k)
		}
	}
	b, _ := json.Marshal(h)
	_ = writeFileAtomic(dayHistPath(), b)
}

// setDayRemark: nhớ lời bình đã gửi cho 1 ngày (ngày chưa có số liệu thì bỏ qua).
func setDayRemark(day time.Time, remark string) {
	if t, ok := dayTotalOf(day); ok {
		t.Remark = remark
		recordDay(day, t)
	}
}

type datedTotals struct {
	Day time.Time
	dayTotals
}

// weekTotals: 7 ngày kết thúc ở end (tính cả end), ngày nào có số liệu thì có mặt.
func weekTotals(end time.Time) []datedTotals {
	dayHistMu.Lock()
	defer dayHistMu.Unlock()
	h := loadDayHistLocked()
	var out []datedTotals
	for i := 6; i >= 0; i-- {
		d := end.AddDate(0, 0, -i)
		if t, ok := h[d.Format("2006-01-02")]; ok {
			out = append(out, datedTotals{d, t})
		}
	}
	return out
}

// dayTotalOf: tổng của 1 ngày đã ghi.
func dayTotalOf(day time.Time) (dayTotals, bool) {
	dayHistMu.Lock()
	defer dayHistMu.Unlock()
	t, ok := loadDayHistLocked()[day.Format("2006-01-02")]
	return t, ok
}
