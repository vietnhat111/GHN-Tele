package main

// 🧠 Nhịp xe của kho — tự học khung giờ xe thường ĐẾN và ĐI (bàn giao xong / rời kho) rồi giãn nhịp quét
// vào giờ vắng. Chỉ làm THƯA đi (nhẹ tải GHN), không bao giờ quét dày hơn mức anh đặt.
// Học theo ô 30 phút, nhớ 28 ngày gần nhất (nhip.json). Lần đầu lấy vốn từ sổ xe 90 ngày (giờ đến).
// Phần quyết định là hàm thuần (nhipQuiet, scanSleep, nhipRanges) → test được.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	nhipSlotMin   = 30 // độ rộng 1 ô (phút)
	nhipSlots     = 24 * 60 / nhipSlotMin
	nhipKeepDays  = 28               // nhớ bấy nhiêu ngày
	nhipMinDays   = 7                // chưa đủ bấy nhiêu ngày thì chưa dám giãn
	nhipQuietPct  = 10               // ≤ 10% số ngày có xe quanh giờ này → coi là giờ vắng
	nhipBusyPct   = 30               // ≥ 30% số ngày có xe ở ô này → "hay có xe" (để hiển thị)
	nhipStretch   = 2                // giờ vắng: nhịp thường × 2…
	nhipMaxSleep  = 30 * time.Minute // …nhưng không thưa quá 30 phút
	nhipETAGuard  = 60 * time.Minute // còn xe dự kiến tới trong 60 phút (hoặc đang trễ) → không giãn
	nhipDayLayout = "2006-01-02"
)

// nhipDay: các ô 30 phút trong ngày có xe đến (A) / có xe đi (D).
type nhipDay struct {
	A []int `json:"a,omitempty"`
	D []int `json:"d,omitempty"`
}

type nhipStore map[string]*nhipDay // ngày → các ô

var (
	nhipMu     sync.Mutex
	nhipData   nhipStore
	nhipLoaded bool
)

func nhipPath() string { return filepath.Join(exeDir, "nhip.json") }

func nhipSlot(t time.Time) int { return (t.Hour()*60 + t.Minute()) / nhipSlotMin }

func addSlot(list []int, s int) []int {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}

// nhipSeed: vốn ban đầu từ sổ xe — giờ đến kho của các ngày đã qua.
func nhipSeed(log map[string][]xeRec) nhipStore {
	st := nhipStore{}
	for _, recs := range log {
		for _, r := range recs {
			if t, ok := parseISO(r.Arr); ok {
				t = t.Local()
				k := t.Format(nhipDayLayout)
				if st[k] == nil {
					st[k] = &nhipDay{}
				}
				st[k].A = addSlot(st[k].A, nhipSlot(t))
			}
		}
	}
	return st
}

func nhipLoadLocked() {
	if nhipLoaded {
		return
	}
	nhipLoaded = true
	nhipData = nhipStore{}
	if b, err := os.ReadFile(nhipPath()); err == nil && json.Unmarshal(b, &nhipData) == nil && nhipData != nil {
		return
	}
	xeLogMu.Lock()
	log := loadXeLogLocked()
	xeLogMu.Unlock()
	nhipData = nhipSeed(log)
}

// nhipTrim: chỉ giữ nhipKeepDays ngày gần nhất.
func nhipTrim(st nhipStore, now time.Time) {
	cut := dayStart(now).AddDate(0, 0, -nhipKeepDays).Format(nhipDayLayout)
	for k := range st {
		if k < cut {
			delete(st, k)
		}
	}
}

// nhipNote: ghi các lần xe đến / xe đi vừa thấy ở vòng quét. Gọi từ luồng quét; ghi đĩa khi có thay đổi.
func nhipNote(arrive, depart []time.Time) {
	if len(arrive) == 0 && len(depart) == 0 {
		return
	}
	nhipMu.Lock()
	defer nhipMu.Unlock()
	nhipLoadLocked()
	put := func(t time.Time, isArr bool) {
		t = t.Local()
		k := t.Format(nhipDayLayout)
		if nhipData[k] == nil {
			nhipData[k] = &nhipDay{}
		}
		if isArr {
			nhipData[k].A = addSlot(nhipData[k].A, nhipSlot(t))
		} else {
			nhipData[k].D = addSlot(nhipData[k].D, nhipSlot(t))
		}
	}
	for _, t := range arrive {
		put(t, true)
	}
	for _, t := range depart {
		put(t, false)
	}
	nhipTrim(nhipData, time.Now())
	if b, err := json.Marshal(nhipData); err == nil {
		_ = writeFileAtomic(nhipPath(), b)
	}
}

// nhipSnapshot: bản sao để tính toán ngoài khoá.
func nhipSnapshot() nhipStore {
	nhipMu.Lock()
	defer nhipMu.Unlock()
	nhipLoadLocked()
	out := nhipStore{}
	for k, v := range nhipData {
		out[k] = &nhipDay{A: append([]int(nil), v.A...), D: append([]int(nil), v.D...)}
	}
	return out
}

// nhipCounts: số ngày đã học (không tính hôm nay) và, cho mỗi ô, số ngày có xe đến / đi.
func nhipCounts(st nhipStore, now time.Time) (days int, arr, dep [nhipSlots]int) {
	today := now.Format(nhipDayLayout)
	cut := dayStart(now).AddDate(0, 0, -nhipKeepDays).Format(nhipDayLayout)
	for k, d := range st {
		if k >= today || k < cut || d == nil {
			continue
		}
		days++
		for _, s := range d.A {
			if s >= 0 && s < nhipSlots {
				arr[s]++
			}
		}
		for _, s := range d.D {
			if s >= 0 && s < nhipSlots {
				dep[s]++
			}
		}
	}
	return days, arr, dep
}

// nhipQuiet: giờ này có phải giờ vắng theo thói quen đã học? Xét từ ô trước tới 2 ô sau (≈ 30' trước → 90' tới).
// learned=false: chưa đủ ngày để kết luận.
func nhipQuiet(st nhipStore, now time.Time) (quiet, learned bool) {
	today := now.Format(nhipDayLayout)
	cut := dayStart(now).AddDate(0, 0, -nhipKeepDays).Format(nhipDayLayout)
	s := nhipSlot(now)
	near := map[int]bool{}
	for i := -1; i <= 2; i++ {
		near[(s+i+nhipSlots)%nhipSlots] = true
	}
	days, active := 0, 0
	for k, d := range st {
		if k >= today || k < cut || d == nil {
			continue
		}
		days++
		hit := false
		for _, v := range d.A {
			hit = hit || near[v]
		}
		for _, v := range d.D {
			hit = hit || near[v]
		}
		if hit {
			active++
		}
	}
	if days < nhipMinDays {
		return false, false
	}
	return active*100 <= days*nhipQuietPct, true
}

// pendingHandover: còn xe trong kho chưa bàn giao xong (đang chờ bắt lúc xong).
func pendingHandover(seen *SeenStore) bool {
	if seen == nil {
		return false
	}
	for _, k := range seen.InKho {
		if k.DoneAt == 0 {
			return true
		}
	}
	return false
}

// scanSleep: nhịp ngủ tới vòng quét sau = nextSleep, giãn ra khi (1) đang bật tự học, (2) giờ này vắng theo
// thói quen, (3) không có xe dự kiến trong 60 phút tới hay đang trễ, (4) không còn xe chờ bàn giao.
func scanSleep(cfg Config, st nhipStore, pending bool, up []Transport, now time.Time) (sleep time.Duration, stretched bool) {
	base := nextSleep(cfg, up, now)
	normal := time.Duration(cfg.liveMin()) * time.Minute
	if cfg.NoAdapt || base < normal || pending || normal >= nhipMaxSleep {
		return base, false
	}
	for _, it := range up {
		if eta, ok := parseISO(it.ExpectedArrivalTime); !ok || eta.Sub(now) <= nhipETAGuard {
			return base, false // không rõ giờ, sắp tới, hoặc đã quá giờ mà chưa vào kho
		}
	}
	if q, ok := nhipQuiet(st, now); !ok || !q {
		return base, false
	}
	long := normal * nhipStretch
	if long > nhipMaxSleep {
		long = nhipMaxSleep
	}
	return long, true
}

func slotClock(s int) string {
	m := (s % nhipSlots) * nhipSlotMin
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// nhipRanges: gộp các ô liền nhau thoả điều kiện thành "05:30–07:30, 11:00–13:00".
func nhipRanges(ok func(slot int) bool, from, to int) string {
	var out []string
	start := -1
	for s := from; s <= to; s++ {
		if s < to && ok(s) {
			if start < 0 {
				start = s
			}
			continue
		}
		if start >= 0 {
			out = append(out, slotClock(start)+"–"+slotClock(s))
			start = -1
		}
	}
	return strings.Join(out, ", ")
}

// nhipReport: tin /nhip — bot đã học được gì và đang quét thế nào.
func nhipReport(cfg Config, st nhipStore, pending bool, up []Transport, now time.Time) string {
	days, arr, dep := nhipCounts(st, now)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🧠 <b>NHỊP XE CỦA KHO</b> · học từ %d ngày\n", days))
	if days < nhipMinDays {
		b.WriteString(fmt.Sprintf("Chưa đủ dữ liệu (cần %d ngày) — bot quét theo nhịp anh đặt, chưa tự giãn.\n", nhipMinDays))
	} else {
		busy := func(c [nhipSlots]int) func(int) bool {
			return func(s int) bool { return c[s]*100 >= days*nhipBusyPct }
		}
		if r := nhipRanges(busy(arr), 0, nhipSlots); r != "" {
			b.WriteString("🚚 Xe hay đến: " + r + "\n")
		}
		if r := nhipRanges(busy(dep), 0, nhipSlots); r != "" {
			b.WriteString("✅ Xe hay xong / rời kho: " + r + "\n")
		}
		day := dayStart(now)
		quietAt := func(s int) bool {
			t := day.Add(time.Duration(s*nhipSlotMin) * time.Minute)
			q, _ := nhipQuiet(st, t)
			return q && inWatchWindow(t, cfg)
		}
		if r := nhipRanges(quietAt, 0, nhipSlots); r != "" {
			b.WriteString("😴 Giờ vắng (trong khung theo dõi): " + r + "\n")
		}
	}
	sleep, stretched := scanSleep(cfg, st, pending, up, now)
	state := "nhịp thường"
	switch {
	case stretched:
		state = "giờ vắng → quét thưa"
	case sleep < time.Duration(cfg.liveMin())*time.Minute:
		state = "có xe sắp tới → quét nhanh"
	}
	b.WriteString(fmt.Sprintf("⏱ Lúc này: %s, vòng sau cách %d phút\n", state, int(sleep.Minutes())))
	if cfg.NoAdapt {
		b.WriteString("Tự giãn nhịp: <b>đang tắt</b> · bật lại: /nhip bat")
	} else {
		b.WriteString(fmt.Sprintf("Tự giãn nhịp: <b>đang bật</b> (giờ vắng quét tối đa %d phút một lần; có xe dự kiến trong 60 phút hoặc xe chờ bàn giao thì không giãn) · tắt: /nhip tat", int(nhipMaxSleep.Minutes())))
	}
	return b.String()
}

// nhipTimes: các mốc giờ xe đến / đi của 1 vòng quét, lấy từ kết quả so sánh.
func nhipTimes(d scanDiff, now time.Time) (arrive, depart []time.Time) {
	for _, it := range d.Arrived {
		t := now
		if at, ok := parseISO(it.ArrivalTime); ok {
			t = at
		}
		arrive = append(arrive, t)
	}
	for range d.Done {
		depart = append(depart, now)
	}
	for range d.Departed {
		depart = append(depart, now)
	}
	return arrive, depart
}

// adaptNote: ghi chú ngắn cho /app.
func adaptNote(cfg Config) string {
	if cfg.NoAdapt {
		return ""
	}
	return fmt.Sprintf(", giờ vắng tới %d phút — /nhip", int(nhipMaxSleep.Minutes()))
}
