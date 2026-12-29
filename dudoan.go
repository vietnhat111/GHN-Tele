package main

// 🔮 Học thói quen xe từ từ (2.128.0): từ sổ xe 90 ngày (xelog.json) mà bot vẫn tự ghi mỗi ngày, tính xe nào hay trễ bao lâu,
// ca nào thứ mấy hay off, thứ mấy nhiều hàng. Tự chấm điểm: đoán lại từng chuyến đã qua chỉ bằng các chuyến TRƯỚC nó,
// chỉ được nói ra khi đoán sát hơn lịch GHN. Chưa đủ chuyến thì im, mỗi ngày thêm số là giỏi dần.
// Lõi thuần: learnHabits, guessArrive, offHabits, dayHabits, habitText. Không gọi GHN, không tốn lượt AI.

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	habitMinTrips  = 8   // ít chuyến hơn thì chưa dám đoán
	habitWarm      = 5   // tự chấm điểm từ chuyến thứ mấy
	habitRecent    = 30  // chỉ tính bấy nhiêu chuyến gần nhất của tuyến
	habitMinShift  = 5   // lệch ít hơn bấy nhiêu phút thì coi như đúng lịch, khỏi nói
	habitMaxLate   = 360 // lệch quá mức này (phút) là số lạ, bỏ
	habitMinDays   = 4   // cùng một thứ trong tuần phải có bấy nhiêu ngày số liệu
	habitOffPct    = 60  // off từ mức này (%) số ngày mới gọi là hay off
	habitBusyPct   = 20  // nhiều hơn mức chung từ bấy nhiêu % mới gọi là ngày nhiều hàng
	habitShowRoute = 10
)

// habit: thói quen của 1 tuyến.
type habit struct {
	N      int     // số chuyến có đủ giờ dự kiến và giờ tới
	Late   int     // thường tới lệch bấy nhiêu phút so với lịch (âm = sớm)
	Tested int     // số chuyến đã tự chấm
	ErrGHN float64 // lịch GHN lệch trung bình (phút)
	ErrBot float64 // bot đoán lệch trung bình (phút)
}

// sure: đủ chuyến và đoán sát hơn lịch GHN.
func (h habit) sure() bool { return h.N >= habitMinTrips && h.Tested > 0 && h.ErrBot < h.ErrGHN }

func (h habit) useful() bool {
	return h.sure() && (h.Late >= habitMinShift || h.Late <= -habitMinShift)
}

func median(l []int) int {
	if len(l) == 0 {
		return 0
	}
	s := append([]int(nil), l...)
	sort.Ints(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// lateOf: xe này tới lệch lịch mấy phút.
func lateOf(r xeRec) (int, bool) {
	e, ok1 := parseISO(r.ETA)
	a, ok2 := parseISO(r.Arr)
	if !ok1 || !ok2 {
		return 0, false
	}
	m := int(a.Sub(e).Minutes())
	return m, absInt(m) <= habitMaxLate
}

func sortedDays(log map[string][]xeRec) []string {
	days := make([]string, 0, len(log))
	for d := range log {
		days = append(days, d)
	}
	sort.Strings(days)
	return days
}

// learnHabits: thói quen từng tuyến, kèm điểm tự chấm.
func learnHabits(log map[string][]xeRec) map[string]habit {
	late := map[string][]int{}
	for _, d := range sortedDays(log) {
		recs := append([]xeRec(nil), log[d]...)
		sort.SliceStable(recs, func(i, j int) bool { return recs[i].ETA < recs[j].ETA })
		for _, r := range recs {
			if m, ok := lateOf(r); ok && !blank(r.Route) {
				late[r.Route] = append(late[r.Route], m)
			}
		}
	}
	out := map[string]habit{}
	for route, l := range late {
		h := habit{N: len(l), Late: median(l[max(0, len(l)-habitRecent):])}
		ghn, bot := 0, 0
		for i := habitWarm; i < len(l); i++ {
			ghn += absInt(l[i])
			bot += absInt(l[i] - median(l[max(0, i-habitRecent):i]))
			h.Tested++
		}
		if h.Tested > 0 {
			h.ErrGHN, h.ErrBot = float64(ghn)/float64(h.Tested), float64(bot)/float64(h.Tested)
		}
		out[route] = h
	}
	return out
}

// guessArrive: đoán giờ tới của xe sắp đến. ok=false: chưa đủ căn cứ, hoặc giờ đoán đã qua.
func guessArrive(it Transport, hs map[string]habit, now time.Time) (time.Time, habit, bool) {
	h := hs[it.RouteScheduleName]
	e, ok := parseISO(it.ExpectedArrivalTime)
	if !ok || !h.useful() || !blank(it.ArrivalTime) {
		return time.Time{}, h, false
	}
	at := e.Local().Add(time.Duration(h.Late) * time.Minute)
	return at, h, at.After(now)
}

// wdCount: trong Days ngày thứ X có số liệu thì Hit ngày xảy ra.
type wdCount struct{ Hit, Days int }

// offHabits: mỗi ca, mỗi thứ trong tuần: bao nhiêu ngày không có xe nào. Ngày có xe của ca đó mà không rõ giờ tới thì không tính.
func offHabits(log map[string][]xeRec, segs []surgeSeg) [][7]wdCount {
	out := make([][7]wdCount, len(segs))
	for d, recs := range log {
		day, err := time.ParseInLocation(dayFmtISO, d, time.Local)
		if err != nil || len(recs) == 0 {
			continue
		}
		for i := range segs {
			came, unsure := false, false
			for _, r := range recs {
				it := fromRec(r)
				if segOf(segs, it, day) != i {
					continue
				}
				if blank(r.Arr) {
					unsure = true
				} else {
					came = true
				}
			}
			if unsure && !came {
				continue
			}
			c := &out[i][day.Weekday()]
			c.Days++
			if !came {
				c.Hit++
			}
		}
	}
	return out
}

const dayFmtISO = "2006-01-02"

// offOften: thứ này ca này có hay off không.
func (c wdCount) offOften() bool { return c.Days >= habitMinDays && c.Hit*100 >= c.Days*habitOffPct }

// dayHabits: số kiện trung bình theo thứ (0 = chưa đủ ngày) và mức chung.
func dayHabits(log map[string][]xeRec) (avg [7]int, all int) {
	var sum, n [7]int
	total, days := 0, 0
	for d, recs := range log {
		day, err := time.ParseInLocation(dayFmtISO, d, time.Local)
		if err != nil {
			continue
		}
		k := 0
		for _, r := range recs {
			if !blank(r.Arr) {
				k += totalPkg(r.Pkg)
			}
		}
		if k == 0 {
			continue
		}
		sum[day.Weekday()] += k
		n[day.Weekday()]++
		total += k
		days++
	}
	for i := range avg {
		if n[i] >= habitMinDays {
			avg[i] = sum[i] / n[i]
		}
	}
	if days > 0 {
		all = total / days
	}
	return avg, all
}

// ---------------------------------------------------------------- đọc sổ (nhớ sẵn, sổ đổi mới tính lại)

type habitCache struct {
	Key string
	Log map[string][]xeRec
	Hs  map[string]habit
}

var (
	habitMu  sync.Mutex
	habitNow habitCache
)

func habits() habitCache {
	key := xeLogPath()
	if st, err := os.Stat(key); err == nil {
		key += fmt.Sprint(st.ModTime().UnixNano(), st.Size())
	}
	habitMu.Lock()
	defer habitMu.Unlock()
	if habitNow.Key != key {
		xeLogMu.Lock()
		log := loadXeLogLocked()
		xeLogMu.Unlock()
		habitNow = habitCache{Key: key, Log: log, Hs: learnHabits(log)}
	}
	return habitNow
}

func lateVi(m int) string {
	if m < 0 {
		return fmt.Sprintf("sớm khoảng %d phút", -m)
	}
	return fmt.Sprintf("trễ khoảng %d phút", m)
}

const guessMax = 3 // hỏi nhiều xe hơn thì khỏi đoán từng xe

// guessLine: thêm dưới câu trả lời giờ xe tới. "" = chưa đủ căn cứ.
func guessLine(a xeAsk, sel xeSel, hs map[string]habit, now time.Time) string {
	if len(sel.List) > guessMax || a.Driver || a.Phone || a.Plate || a.Pkg && !a.Time {
		return ""
	}
	out := ""
	for _, it := range sel.List {
		c := it.PartnerTransportationCode
		if sel.InKho[c] || sel.Gone[c] {
			continue
		}
		if at, h, ok := guessArrive(it, hs, now); ok {
			out += fmt.Sprintf("\n🔮 %s hay %s so với lịch (%d chuyến), em đoán cỡ <b>%s</b> tới.", esc(routeName(it)), lateVi(h.Late), h.N, at.Format("15:04"))
		}
	}
	return out
}

// guessAIText: cho AI biết thói quen đã học.
func guessAIText(cfg Config, s snapshot, now time.Time) string {
	h, out := habits(), ""
	for _, it := range s.Up {
		if at, hb, ok := guessArrive(it, h.Hs, now); ok {
			out += fmt.Sprintf("- %s hay %s so với lịch, bot đoán tới khoảng %s\n", routeName(it), lateVi(hb.Late), at.Format("15:04"))
		}
	}
	segs := surgeSegs(cfg)
	for i, w := range offHabits(h.Log, segs) {
		if c := w[now.Weekday()]; c.offOften() {
			out += fmt.Sprintf("- %s %s hay off: %d/%d ngày gần đây không có xe\n", segs[i].Name, strings.ToLower(weekdayVi(now)), c.Hit, c.Days)
		}
	}
	if out == "" {
		return ""
	}
	return "THÓI QUEN bot tự học từ sổ xe (chỉ là dự đoán, nói rõ là đoán khi dùng):\n" + out
}

// habitText: thuần — /dudoan.
func habitText(log map[string][]xeRec, hs map[string]habit, segs []surgeSeg) string {
	days := sortedDays(log)
	if len(days) == 0 {
		return "🔮 <b>THÓI QUEN XE</b>\nEm chưa có ngày số liệu nào. Mỗi ngày em tự ghi thêm, khoảng 2 tuần là bắt đầu đoán được."
	}
	first, _ := time.ParseInLocation(dayFmtISO, days[0], time.Local)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🔮 <b>THÓI QUEN XE EM HỌC ĐƯỢC</b>\nĐã gom %d ngày, từ %s.\n", len(days), first.Format("02/01")))
	routes := make([]string, 0, len(hs))
	for r := range hs {
		routes = append(routes, r)
	}
	sort.Slice(routes, func(i, j int) bool {
		if hs[routes[i]].N != hs[routes[j]].N {
			return hs[routes[i]].N > hs[routes[j]].N
		}
		return routes[i] < routes[j]
	})
	b.WriteString("\n🚚 <b>Giờ tới so với lịch</b>\n")
	for i, r := range routes {
		if i >= habitShowRoute {
			b.WriteString(fmt.Sprintf("… và %d tuyến khác\n", len(routes)-i))
			break
		}
		h := hs[r]
		s := "• " + esc(r) + ": "
		switch {
		case h.N < habitMinTrips:
			s += fmt.Sprintf("mới %d chuyến, cần thêm %d chuyến", h.N, habitMinTrips-h.N)
		case !h.sure():
			s += fmt.Sprintf("%d chuyến, giờ tới thất thường, em chưa dám đoán", h.N)
		case !h.useful():
			s += fmt.Sprintf("%d chuyến, thường đúng lịch", h.N)
		default:
			s += fmt.Sprintf("hay %s (%d chuyến) · lịch lệch %.0fp, em đoán lệch %.0fp", lateVi(h.Late), h.N, h.ErrGHN, h.ErrBot)
		}
		b.WriteString(s + "\n")
	}
	off := ""
	for i, w := range offHabits(log, segs) {
		for k := 1; k <= 7; k++ { // thứ hai trước, chủ nhật cuối
			if c := w[k%7]; c.offOften() {
				off += fmt.Sprintf("• %s %s: off %d/%d ngày\n", segs[i].Name, weekShort[k%7], c.Hit, c.Days)
			}
		}
	}
	if off != "" {
		b.WriteString("\n🚫 <b>Ca hay off</b>\n" + off)
	}
	avg, all := dayHabits(log)
	busy := ""
	for k := 1; k <= 7; k++ {
		if v := avg[k%7]; all > 0 && v*100 >= all*(100+habitBusyPct) {
			busy += fmt.Sprintf("• %s: khoảng %s kiện, mọi ngày %s\n", weekShort[k%7], thousands(v), thousands(all))
		}
	}
	if busy != "" {
		b.WriteString("\n📦 <b>Ngày nhiều hàng</b>\n" + busy)
	}
	b.WriteString("\n<i>Em chỉ nói giờ đoán khi đã đoán sát hơn lịch GHN. Mỗi ngày em gom thêm số.</i>")
	return b.String()
}

var weekShort = [7]string{"chủ nhật", "thứ hai", "thứ ba", "thứ tư", "thứ năm", "thứ sáu", "thứ bảy"}
