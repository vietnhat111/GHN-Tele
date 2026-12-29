package main

// Độ đủ của một lần quét (2.102.0). GHN có lúc lỗi một tab, trả thiếu dòng hoặc trả rỗng trong chốc lát. Thiếu thì nói là
// thiếu: không đếm thành 0 xe, không kết luận xe biến mất hay đã rời kho.

import (
	"sort"
	"sync"
	"time"
)

const (
	gapTrust     = 3               // lệch với tổng của GHN y hệt từng này lần liền → GHN đếm kiểu khác, không phải thiếu
	emptySure    = 3               // đang theo dõi từ ngần này xe mà danh sách bỗng rỗng → đợi thêm 1 lần cho chắc
	vanishGiveUp = 3               // ngần này lần quét không thấy xe mà vẫn không tra được «Đã rời kho» thì báo, ghi rõ là chưa chắc
	upAlertAfter = 5 * time.Minute // tab Sắp đến lỗi lâu hơn mới báo
	shiftHoldMax = 20 * time.Minute
)

// scanGap: tab nào của lần quét này không lấy được đủ.
type scanGap struct{ Arr, Up bool }

func (g scanGap) any() bool { return g.Arr || g.Up }

// tabState: nhớ giữa các lần quét của 1 tab để phân biệt thiếu thật với cách đếm của GHN.
type tabState struct {
	gap   int // lần trước lệch bao nhiêu
	times int
	empty bool // lần trước đã rỗng bất thường
}

// judge: danh sách lấy về có đủ không. known = số xe đang theo dõi ở tab này.
func (s *tabState) judge(r *ArrivedResp, known int) (full bool) {
	list := r.list()
	if len(list) == 0 && known >= emptySure && !s.empty {
		s.empty = true
		return false
	}
	if len(list) > 0 {
		s.empty = false
	}
	if r != nil && r.More {
		return false
	}
	if r == nil {
		return s.trust(0)
	}
	return s.trust(r.Total - uniqueTrips(list))
}

// trust: lệch gap dòng so với tổng của GHN thì có coi là đủ không.
func (s *tabState) trust(gap int) bool {
	if gap <= 0 {
		s.gap, s.times = 0, 0
		return true
	}
	if gap != s.gap {
		s.gap, s.times = gap, 0
	}
	s.times++
	return s.times >= gapTrust
}

// uniqueTrips: số dòng, bỏ dòng trùng mã (danh sách trôi giữa hai trang thì có xe lặp, có xe sót).
func uniqueTrips(l []Transport) int {
	seen, n := map[string]bool{}, 0
	for _, it := range l {
		if c := it.PartnerTransportationCode; c == "" || !seen[c] {
			seen[c] = true
			n++
		}
	}
	return n
}

// chỉ luồng theo dõi dùng
var (
	arrState, upState, depState tabState

	lastGap scanGap // độ đủ của lần quét vừa xong
)

// knownUp: xe sắp đến hôm nay đang theo dõi (nhớ cả qua lần khởi động lại), theo giờ dự kiến.
func knownUp(seen *SeenStore, now time.Time) []Transport {
	var out []Transport
	for code, it := range seen.Last {
		if _, ok := seen.Sig[code]; ok && etaToday(it, now) {
			out = append(out, it)
		}
	}
	return sortedByETA(out)
}

func etaToday(it Transport, now time.Time) bool {
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return !ok || dayKey(eta.In(now.Location())) == dayKey(now)
}

// keepKnown: danh sách thiếu → thêm các xe đang theo dõi mà lần này không thấy. skip = xe đang ở tab kia.
func keepKnown(fresh, known, skip []Transport) []Transport {
	have := map[string]bool{}
	for _, l := range [][]Transport{fresh, skip} {
		for _, it := range l {
			have[it.PartnerTransportationCode] = true
		}
	}
	out := append([]Transport{}, fresh...)
	for _, it := range known {
		if !have[it.PartnerTransportationCode] {
			out = append(out, it)
		}
	}
	return out
}

// knownIn: xe đang trong kho theo sổ bàn giao.
func knownIn(seen *SeenStore) []Transport {
	var out []Transport
	for _, k := range seen.InKho {
		out = append(out, k.Last)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ArrivalTime != b.ArrivalTime {
			return a.ArrivalTime < b.ArrivalTime
		}
		return a.PartnerTransportationCode < b.PartnerTransportationCode
	})
	return out
}

// sureGone: lần quét thiếu → chỉ giữ các xe chắc chắn đã rời: đã biết từ trước, hoặc từng vào kho mà tab Đã đến vẫn đủ.
func sureGone(gone, before []Transport, g scanGap) []Transport {
	if !g.any() {
		return gone
	}
	was := map[string]bool{}
	for _, it := range before {
		was[it.PartnerTransportationCode] = true
	}
	var out []Transport
	for _, it := range gone {
		if was[it.PartnerTransportationCode] || !g.Arr && !blank(it.ArrivalTime) {
			out = append(out, it)
		}
	}
	return out
}

// gapText: lời thường, nói danh sách nào đang thiếu. "" = đủ cả.
func gapText(s snapshot) string {
	one := func(what string, at time.Time) string {
		if at.IsZero() {
			return "GHN chưa trả đủ danh sách xe " + what + ", số này có thể thiếu."
		}
		return "GHN chưa trả đủ danh sách xe " + what + ", em đang dùng số lúc " + at.Format("15:04") + "."
	}
	switch {
	case s.Gap.Arr && s.Gap.Up:
		return one("trong kho và sắp đến", s.ArrAt)
	case s.Gap.Up:
		return one("sắp đến", s.UpAt)
	case s.Gap.Arr:
		return one("trong kho", s.ArrAt)
	}
	return ""
}

// gapNote: dòng ghi chú dưới tin / câu trả lời.
func gapNote(s snapshot) string {
	if t := gapText(s); t != "" {
		return "\n<i>⚠️ " + t + "</i>"
	}
	return ""
}

// upDown: tab Sắp đến lỗi liên tiếp.
var upDown struct {
	mu    sync.Mutex
	since time.Time
	n     int
}

func upFailed(now time.Time) (time.Duration, bool) {
	upDown.mu.Lock()
	defer upDown.mu.Unlock()
	if upDown.n == 0 {
		upDown.since = now
	}
	upDown.n++
	d := now.Sub(upDown.since)
	return d, upDown.n >= netAlertAfter && d >= upAlertAfter
}

func upRecovered() {
	upDown.mu.Lock()
	upDown.n = 0
	upDown.mu.Unlock()
}

func upAlertMsg(d time.Duration) string {
	return "⚠️ <b>GHN chưa trả danh sách xe sắp đến</b> (đã " + durVi(d) + ")\n" +
		"Xe vào kho em vẫn báo bình thường. Có lại danh sách là em báo bù xe mới."
}

// shiftHold: tới đầu ca mà chưa từng có danh sách sắp đến thì đợi, quá shiftHoldMax thì gửi kèm ghi chú.
type shiftHold struct {
	name  string
	since time.Time
}

func (h *shiftHold) hold(s snapshot, name string, now time.Time) bool {
	if !s.Gap.Up || !s.UpAt.IsZero() || len(s.Up) > 0 {
		return false
	}
	if h.name != name {
		h.name, h.since = name, now
	}
	return now.Sub(h.since) < shiftHoldMax
}
