package main

// Lịch sử số kiện theo từng ca (cahist.json, giữ 30 ngày) — để trả lời "ca 2 hôm nay nhiều hay ít so với mọi ngày".
// Lõi thuần: shiftLoads (gom kiện theo ca), shiftCompare (câu so sánh). Phần ghi file chỉ chạy ở luồng quét.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	caHistKeep    = 30 // số ngày giữ lại
	caCmpMinDays  = 3  // ít ngày hơn mức này thì chưa so sánh
	caCmpSamePct  = 10 // lệch dưới mức này (%) coi như ngang mọi ngày
	caCmpManyFold = 2  // gấp từ mức này trở lên thì nói "gấp N lần"
)

// caLoad: tải của 1 ca trong 1 ngày.
type caLoad struct {
	Xe   int `json:"xe"`
	Kien int `json:"kien"`
}

type caHistFile map[string]map[string]caLoad // ngày → phút bắt đầu ca → tải

var (
	caHistMu   sync.Mutex
	caHistLast string // nội dung hôm nay lần ghi trước (không đổi thì khỏi ghi đĩa)
)

func caHistPath() string { return filepath.Join(exeDir, "cahist.json") }

func caKey(seg surgeSeg) string { return strconv.Itoa(seg.Start) }

// shiftLoads: gom xe hôm nay theo ca (khoá = phút bắt đầu ca → đổi giờ ca thì không lẫn số cũ).
func shiftLoads(segs []surgeSeg, all []Transport, now time.Time) map[string]caLoad {
	out := map[string]caLoad{}
	for _, it := range all {
		i := segOf(segs, it, now)
		if i < 0 {
			continue
		}
		l := out[caKey(segs[i])]
		l.Xe++
		l.Kien += totalPkg(it.WillDropOff)
		out[caKey(segs[i])] = l
	}
	return out
}

func loadCaHistLocked() caHistFile {
	h := caHistFile{}
	if b, err := os.ReadFile(caHistPath()); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

// noteShiftLoads: ghi tải từng ca của hôm nay sau mỗi lần quét (chỉ ghi đĩa khi số thay đổi).
func noteShiftLoads(cfg Config, s snapshot) {
	if s.At.IsZero() {
		return
	}
	all := append(append(append([]Transport{}, s.Gone...), s.Arr...), s.Up...)
	today := shiftLoads(surgeSegs(cfg), all, s.At)
	b, _ := json.Marshal(today)
	day := dayKey(s.At)
	caHistMu.Lock()
	defer caHistMu.Unlock()
	if sig := day + string(b); sig == caHistLast {
		return
	} else {
		caHistLast = sig
	}
	h := loadCaHistLocked()
	h[day] = today
	if len(h) > caHistKeep {
		var keys []string
		for k := range h {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[:len(keys)-caHistKeep] {
			delete(h, k)
		}
	}
	if out, err := json.Marshal(h); err == nil {
		_ = writeFileAtomic(caHistPath(), out)
	}
}

// pastShiftKien: số kiện của ca này ở các ngày TRƯỚC day (bỏ ngày ca đó không có xe).
func pastShiftKien(seg surgeSeg, day time.Time) []int {
	caHistMu.Lock()
	defer caHistMu.Unlock()
	h := loadCaHistLocked()
	key := dayKey(day)
	var out []int
	for d, m := range h {
		if l := m[caKey(seg)]; d < key && l.Xe > 0 {
			out = append(out, l.Kien)
		}
	}
	return out
}

// shiftCompare: "nhiều hơn mọi ngày khoảng 30% (thường 86 kiện)". Chưa đủ ngày để so → "".
func shiftCompare(today int, past []int) string {
	if len(past) < caCmpMinDays {
		return ""
	}
	sum := 0
	for _, v := range past {
		sum += v
	}
	avg := sum / len(past)
	if avg <= 0 {
		return ""
	}
	usual := fmt.Sprintf(" (thường khoảng %d kiện)", avg)
	pct := (today - avg) * 100 / avg
	switch {
	case today >= avg*caCmpManyFold:
		return fmt.Sprintf("gấp khoảng %d lần mọi ngày", today/avg) + usual
	case pct >= caCmpSamePct:
		return fmt.Sprintf("nhiều hơn mọi ngày khoảng %d%%", pct) + usual
	case pct <= -caCmpSamePct:
		return fmt.Sprintf("ít hơn mọi ngày khoảng %d%%", -pct) + usual
	}
	return "ngang mọi ngày" + usual
}
