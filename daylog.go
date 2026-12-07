package main

// Sổ xe trong ngày (xehomnay.json): nhớ thông tin lần cuối của mọi xe đã thấy hôm nay, để xe rời kho rồi
// vẫn trả lời được "xe ca 1 mấy kiện", "tài xế xe sáng nay là ai". Sang ngày mới thì bắt đầu sổ mới.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type dayLogFile struct {
	Day string               `json:"day"`
	Xe  map[string]Transport `json:"xe"`
}

var (
	dayLogMu sync.Mutex
	dayLog   *dayLogFile
)

func dayLogPath() string { return filepath.Join(exeDir, "xehomnay.json") }

// xeDay: xe này thuộc ngày nào (theo giờ dự kiến, không có thì giờ vào kho).
func xeDay(it Transport) string {
	if t, ok := parseISO(it.ExpectedArrivalTime); ok {
		return dayKey(t.Local())
	}
	if t, ok := parseISO(it.ArrivalTime); ok {
		return dayKey(t.Local())
	}
	return ""
}

// noteToday: ghi các xe của lần quét này vào sổ; trả về xe của hôm nay đã không còn trong 2 danh sách.
func noteToday(arr, up []Transport, at time.Time) []Transport {
	if at.IsZero() {
		return nil
	}
	dayLogMu.Lock()
	defer dayLogMu.Unlock()
	today := dayKey(at)
	if dayLog == nil {
		dayLog = &dayLogFile{}
		if b, err := os.ReadFile(dayLogPath()); err == nil {
			_ = json.Unmarshal(b, dayLog)
		}
	}
	if dayLog.Day != today || dayLog.Xe == nil {
		archiveDay(dayLog.Day, dayLog.Xe) // sang ngày mới → cất sổ ngày cũ vào sổ nhiều ngày
		dayLog.Day, dayLog.Xe = today, map[string]Transport{}
	}
	cur := map[string]bool{}
	for _, l := range [][]Transport{arr, up} {
		for _, it := range l {
			code := it.PartnerTransportationCode
			if code == "" {
				continue
			}
			cur[code] = true
			if d := xeDay(it); d == today || d == "" {
				dayLog.Xe[code] = it
			}
		}
	}
	var gone []Transport
	for code, it := range dayLog.Xe {
		if !cur[code] {
			gone = append(gone, it)
		}
	}
	sort.Slice(gone, func(i, j int) bool { return gone[i].ExpectedArrivalTime < gone[j].ExpectedArrivalTime })
	if b, err := json.Marshal(dayLog); err == nil {
		_ = writeFileAtomic(dayLogPath(), b)
	}
	return gone
}
