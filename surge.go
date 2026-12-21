package main

// Xe tăng cường: mỗi ca bình thường có bao nhiêu xe (tự học 14 ngày), hôm nay ca đó
// có thêm xe → tin 🔵 ghi "➕ XE TĂNG CƯỜNG". Chỉ lưu MÃ CHUYẾN theo ca theo ngày (rất nhỏ).
//
// Ca để đếm xe lấy theo giờ BẮT ĐẦU các ca trong /ca (tin đầu ca): ca 1 từ giờ bắt đầu
// ca 1 tới giờ bắt đầu ca 2… ca cuối tới hết khung giờ theo dõi.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	surgeKeepDays = 14
	surgeMinDays  = 5 // học đủ 5 ngày mới bắt đầu báo
)

type surgeSeg struct {
	Name       string // "ca 1"
	Start, End int    // phút trong ngày; End có thể nhỏ hơn Start (qua đêm) — khung ĐẾM xe (tới đầu ca sau)
	ShowEnd    int    // giờ hết ca anh đặt trong /ca (chỉ để hiển thị); 0 = dùng End
}

// label: "ca 2 (11:00–14:00)" — giờ ca đúng như /ca, dù khung đếm xe kéo tới đầu ca sau.
func (s surgeSeg) label() string {
	end := s.End
	if s.ShowEnd > 0 {
		end = s.ShowEnd
	}
	return fmt.Sprintf("%s (%02d:%02d–%02d:%02d)", s.Name, s.Start/60, s.Start%60, end/60, end%60)
}

// surgeSegs: chia ngày thành các ca đếm xe theo giờ bắt đầu các ca.
func surgeSegs(cfg Config) []surgeSeg {
	var starts []int
	showEnd := map[int]int{}
	if !cfg.shiftsOff() {
		for _, sh := range parseShifts(cfg.shiftsRaw()) {
			starts = append(starts, sh.Start)
			showEnd[sh.Start] = sh.End
		}
	}
	sort.Ints(starts)
	end := hhmmToMin(cfg.watchTo())
	if end < 0 || fullDay(cfg) {
		end = 24*60 - 1
	}
	if len(starts) == 0 {
		from := hhmmToMin(cfg.watchFrom())
		if from < 0 {
			from = 0
		}
		return []surgeSeg{{Name: "cả ngày", Start: from, End: end}}
	}
	var out []surgeSeg
	for i, st := range starts {
		en := end
		if i+1 < len(starts) {
			en = starts[i+1]
		}
		out = append(out, surgeSeg{Name: fmt.Sprintf("ca %d", i+1), Start: st, End: en, ShowEnd: showEnd[st]})
	}
	return out
}

// segOf: chuyến thuộc ca nào (theo giờ dự kiến, không có thì giờ vào kho). -1 = không thuộc ca nào / không phải hôm nay.
func segOf(segs []surgeSeg, it Transport, now time.Time) int {
	t, ok := parseISO(it.ExpectedArrivalTime)
	if !ok {
		if t, ok = parseISO(it.ArrivalTime); !ok {
			return -1
		}
	}
	t = t.Local()
	if dayKey(t) != dayKey(now) {
		return -1
	}
	m := t.Hour()*60 + t.Minute()
	// trước giờ bắt đầu ca 1 (xe tới sớm) → tính vào ca 1
	if len(segs) > 0 && m < segs[0].Start {
		return 0
	}
	for i := len(segs) - 1; i >= 0; i-- {
		if m >= segs[i].Start {
			return i
		}
	}
	return -1
}

type surgeData struct {
	Sig  string                         `json:"sig"`  // cách chia ca — đổi ca thì học lại
	Days map[string]map[string][]string `json:"days"` // ngày → số ca → mã chuyến
}

var surgeMu sync.Mutex

func surgePath() string { return filepath.Join(exeDir, "tangcuong.json") }

func surgeSig(segs []surgeSeg) string {
	var p []string
	for _, s := range segs {
		p = append(p, fmt.Sprintf("%d-%d", s.Start, s.End))
	}
	return strings.Join(p, ",")
}

func surgeLoad(sig string) *surgeData {
	d := &surgeData{}
	if b, err := os.ReadFile(surgePath()); err == nil {
		_ = json.Unmarshal(b, d)
	}
	if d.Sig != sig || d.Days == nil {
		d = &surgeData{Sig: sig, Days: map[string]map[string][]string{}}
	}
	return d
}

func surgeSave(d *surgeData) {
	if len(d.Days) > surgeKeepDays+1 {
		var days []string
		for k := range d.Days {
			days = append(days, k)
		}
		sort.Strings(days)
		for _, k := range days[:len(days)-surgeKeepDays-1] {
			delete(d.Days, k)
		}
	}
	if b, err := json.Marshal(d); err == nil {
		_ = writeFileAtomic(surgePath(), b)
	}
}

// surgeRecord: ghi các chuyến hôm nay (đang trong kho + sắp đến) vào ca của nó.
// Trả về số xe hôm nay theo ca và mức bình thường (-1 = chưa học đủ).
func surgeRecord(cfg Config, arr, up []Transport, now time.Time) (today []int, normal []int) {
	segs := surgeSegs(cfg)
	surgeMu.Lock()
	defer surgeMu.Unlock()
	d := surgeLoad(surgeSig(segs))
	key := dayKey(now)
	day := d.Days[key]
	if day == nil {
		day = map[string][]string{}
		d.Days[key] = day
	}
	changed := false
	for _, it := range append(append([]Transport{}, arr...), up...) {
		s := segOf(segs, it, now)
		if s < 0 {
			continue
		}
		k := fmt.Sprint(s)
		code := it.PartnerTransportationCode
		found := false
		for _, c := range day[k] {
			found = found || c == code
		}
		if !found {
			day[k] = append(day[k], code)
			changed = true
		}
	}
	if changed || len(day) == 0 {
		surgeSave(d)
	}
	today = make([]int, len(segs))
	normal = make([]int, len(segs))
	for i := range segs {
		today[i] = len(day[fmt.Sprint(i)])
		normal[i] = surgeNormal(d, i, key)
	}
	return today, normal
}

// surgeNormal: số xe gặp nhiều nhất của ca này trong các ngày trước (hoà → lấy số lớn hơn, báo ít mà chắc).
func surgeNormal(d *surgeData, seg int, todayKey string) int {
	count := map[int]int{}
	days := 0
	for k, day := range d.Days {
		if k >= todayKey {
			continue
		}
		days++
		count[len(day[fmt.Sprint(seg)])]++
	}
	if days < surgeMinDays {
		return -1
	}
	best, bestN := 0, -1
	for v, n := range count {
		if n > bestN || (n == bestN && v > best) {
			best, bestN = v, n
		}
	}
	return best
}

func normalText(n int) string {
	if n == 0 {
		return "thường không có xe"
	}
	return fmt.Sprintf("thường chỉ %d xe", n)
}

// surgeNotes: dòng "➕ XE TĂNG CƯỜNG" cho các chuyến mới làm ca vượt mức bình thường.
func surgeNotes(cfg Config, arr, up, newTrips []Transport, now time.Time) map[string]string {
	today, normal := surgeRecord(cfg, arr, up, now)
	if len(newTrips) == 0 {
		return nil
	}
	segs := surgeSegs(cfg)
	out := map[string]string{}
	for _, it := range newTrips {
		s := segOf(segs, it, now)
		if s < 0 || normal[s] < 0 || today[s] <= normal[s] {
			continue
		}
		out[it.PartnerTransportationCode] = fmt.Sprintf("➕ <b>XE TĂNG CƯỜNG</b>: %s hôm nay có <b>%d</b> xe — %s",
			segs[s].label(), today[s], normalText(normal[s]))
	}
	return out
}

// surgeSummary: một dòng cho tin đầu ca / AI: các ca hôm nay có xe tăng cường.
func surgeSummary(cfg Config, now time.Time) string {
	segs := surgeSegs(cfg)
	surgeMu.Lock()
	d := surgeLoad(surgeSig(segs))
	surgeMu.Unlock()
	day := d.Days[dayKey(now)]
	var p []string
	m := now.Hour()*60 + now.Minute()
	for i, s := range segs {
		if s.End > s.Start && m >= s.End { // ca đã qua → không nhắc lại ở đầu ca sau
			continue
		}
		n, norm := len(day[fmt.Sprint(i)]), surgeNormal(d, i, dayKey(now))
		if norm >= 0 && n > norm {
			p = append(p, fmt.Sprintf("%s thêm <b>%d</b> xe (%d xe, thường %d)", s.Name, n-norm, n, norm))
		}
	}
	if len(p) == 0 {
		return ""
	}
	return "➕ Xe tăng cường: " + strings.Join(p, " · ")
}

// surgeAIText: số xe bình thường theo ca — cho trợ lý AI.
func surgeAIText(cfg Config, now time.Time) string {
	segs := surgeSegs(cfg)
	surgeMu.Lock()
	d := surgeLoad(surgeSig(segs))
	surgeMu.Unlock()
	day := d.Days[dayKey(now)]
	var b strings.Builder
	for i, s := range segs {
		norm := surgeNormal(d, i, dayKey(now))
		ns := "chưa đủ dữ liệu"
		if norm >= 0 {
			ns = fmt.Sprintf("bình thường %d xe", norm)
		}
		b.WriteString(fmt.Sprintf("- %s: hôm nay %d xe, %s\n", s.label(), len(day[fmt.Sprint(i)]), ns))
	}
	return b.String()
}
