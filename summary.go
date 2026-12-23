package main

// 📊 Tổng kết cuối ngày (lõi: chỉ tính và trình bày, không gửi / không lưu).
//
//   📊 TỔNG KẾT NGÀY 06/12 (Chủ nhật)
//   🕐 05:00 → 21:01 · Kho 22127000
//
//   🚚 Xe vào kho: 3 xe
//   📦 Tổng kiện: 303 kiện
//      • Cồng kềnh: 129
//      • Bao, kiện thường: 174
//   🏆 Nhiều nhất: E261205MLFD158S · 155 kiện
//   ✅ Bàn giao xong: 3/3 xe
//      • Trung bình 38p · nhanh nhất 30p · lâu nhất 45p
//   ⏰ Xe trễ: 0
//   📈 So với 7 ngày qua: kiện cao hơn 12% · xe ngang mức thường
//
//   💬 lời bình AI (summary_ai.go)
//   😴 Bot nghỉ, quét lại lúc 05:00

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	sumPendingShow = 6  // số mã chuyến chưa bàn giao in ra tối đa
	sumCompareDays = 7  // so với trung bình bao nhiêu ngày trước
	sumCompareMin  = 3  // cần ít nhất bấy nhiêu ngày lịch sử mới so
	sumSamePct     = 10 // lệch dưới 10% coi như "ngang mức thường"
)

type dayTotals struct {
	Xe     int            `json:"xe"`
	Kien   int            `json:"kien"`
	Bulky  int            `json:"bulky,omitempty"`
	Late   int            `json:"late,omitempty"`
	AvgMin int            `json:"avgMin,omitempty"` // bàn giao trung bình (phút), 0 = không rõ
	Timed  int            `json:"timed,omitempty"`  // số xe có thời gian bàn giao
	LateBy map[string]int `json:"lateBy,omitempty"` // tuyến → số lần trễ
	Bl     *blTotals      `json:"bl,omitempty"`     // backlog lúc tổng kết (nil = không lấy được)
	Remark string         `json:"remark,omitempty"` // lời bình đã gửi (để hôm sau không viết lặp)
	Facts  string         `json:"facts,omitempty"`  // dữ kiện đưa AI, để /loibinh viết thử lại sau tổng kết
	Day    string         `json:"-"`                // ngày (2006-01-02) — pastTotals điền, không ghi đĩa
}

// totalsOf: tổng của 1 ngày để lưu lịch sử.
func totalsOf(d DayStats) dayTotals {
	s := daySums(d)
	t := dayTotals{Xe: s.Xe, Kien: s.Kien, Bulky: s.Bulky, Late: d.Late, AvgMin: s.AvgMin, Timed: s.TimedDone}
	if len(d.LateBy) > 0 {
		t.LateBy = map[string]int{}
		for k, v := range d.LateBy {
			t.LateBy[k] = v
		}
	}
	return t
}

// sumNumbers: các con số của ngày (dùng chung cho bảng tổng kết và lời bình AI).
type sumNumbers struct {
	Xe, Kien, Bulky   int
	TopCode           string
	TopKien           int
	Done, Pend        int
	AvgMin, MinMin    int
	MaxMin, TimedDone int
	Pending           []string
}

func daySums(d DayStats) sumNumbers {
	var s sumNumbers
	s.Xe = len(d.Arrived)
	codes := make([]string, 0, len(d.Arrived))
	for c := range d.Arrived {
		codes = append(codes, c)
	}
	sort.Strings(codes) // thứ tự cố định → kết quả ổn định
	sum := 0
	for _, c := range codes {
		n := d.Arrived[c]
		s.Kien += n
		s.Bulky += d.Bulky[c]
		if n > s.TopKien {
			s.TopKien, s.TopCode = n, c
		}
		m, ok := d.Done[c]
		if !ok {
			s.Pending = append(s.Pending, c)
			continue
		}
		s.Done++
		if m >= 0 {
			if s.TimedDone == 0 || m < s.MinMin {
				s.MinMin = m
			}
			if m > s.MaxMin {
				s.MaxMin = m
			}
			sum += m
			s.TimedDone++
		}
	}
	if s.TimedDone > 0 {
		s.AvgMin = (sum + s.TimedDone/2) / s.TimedDone
	}
	s.Pend = len(s.Pending)
	return s
}

// yesterdayLine: so với ĐÚNG ngày hôm qua — "↕️ So với hôm qua: kiện tăng 12% (735 → 823) · xe 6 → 5".
// "" nếu hôm qua bot không có số liệu (không chạy, hoặc không có xe).
func yesterdayLine(today dayTotals, day time.Time, past []dayTotals) string {
	if len(past) == 0 {
		return ""
	}
	y := past[len(past)-1]
	if y.Day == "" || y.Day != day.AddDate(0, 0, -1).Format("2006-01-02") || y.Kien <= 0 {
		return ""
	}
	p := (today.Kien - y.Kien) * 100 / y.Kien
	word := "bằng hôm qua"
	switch {
	case p > 0:
		word = fmt.Sprintf("tăng %d%%", p)
	case p < 0:
		word = fmt.Sprintf("giảm %d%%", -p)
	}
	return fmt.Sprintf("↕️ So với hôm qua: kiện <b>%s</b> (%s → %s) · xe %d → %d", word, thousands(y.Kien), thousands(today.Kien), y.Xe, today.Xe)
}

// trendLine: xu hướng số kiện trong tổng kết, mỗi dòng ngắn vừa màn hình điện thoại (~36 ký tự):
//
//	📈 Kiện tăng 11% so với hôm qua (735)
//	   • cao hơn 25% so với 7 ngày qua      ← chỉ hiện khi LỆCH RÕ so với mức thường
//
// Không có số hôm qua → chỉ còn vế trung bình ("➖ Kiện ngang mức 7 ngày qua"). Thiếu cả hai → "".
func trendLine(today dayTotals, day time.Time, past []dayTotals) string {
	head := ""
	if n := len(past); n > 0 {
		if y := past[n-1]; y.Day != "" && y.Day == day.AddDate(0, 0, -1).Format("2006-01-02") && y.Kien > 0 {
			switch p := (today.Kien - y.Kien) * 100 / y.Kien; {
			case p > 0:
				head = fmt.Sprintf("🔺 Kiện <b>tăng %d%%</b> so với hôm qua (%s)", p, thousands(y.Kien))
			case p < 0:
				head = fmt.Sprintf("🔻 Kiện <b>giảm %d%%</b> so với hôm qua (%s)", -p, thousands(y.Kien))
			default:
				head = fmt.Sprintf("➖ Kiện gần bằng hôm qua (%s)", thousands(y.Kien))
			}
		}
	}
	if len(past) < sumCompareMin {
		return head
	}
	recent := past
	if len(recent) > sumCompareDays {
		recent = recent[len(recent)-sumCompareDays:]
	}
	kien := 0
	for _, p := range recent {
		kien += p.Kien
	}
	w := pctWord(float64(today.Kien), float64(kien)/float64(len(recent)))
	switch {
	case head != "" && w == sameWord:
		return head // ngày bình thường: vế trung bình không thêm thông tin → bỏ cho gọn
	case head != "":
		return head + fmt.Sprintf("\n   • %s so với %d ngày qua", w, len(recent))
	case w == sameWord:
		return fmt.Sprintf("➖ Kiện ngang mức %d ngày qua", len(recent))
	case strings.HasPrefix(w, "cao hơn"):
		return fmt.Sprintf("🔺 Kiện %s so với %d ngày qua", w, len(recent))
	}
	return fmt.Sprintf("🔻 Kiện %s so với %d ngày qua", w, len(recent))
}

// compareLine: so hôm nay với trung bình các ngày trước ("" nếu chưa đủ lịch sử).
func compareLine(today dayTotals, past []dayTotals) string {
	if len(past) < sumCompareMin {
		return ""
	}
	if len(past) > sumCompareDays {
		past = past[len(past)-sumCompareDays:]
	}
	var xe, kien int
	for _, p := range past {
		xe += p.Xe
		kien += p.Kien
	}
	avgXe, avgKien := float64(xe)/float64(len(past)), float64(kien)/float64(len(past))
	return fmt.Sprintf("📈 So với %d ngày qua: kiện %s · xe %s", len(past), pctWord(float64(today.Kien), avgKien), pctWord(float64(today.Xe), avgXe))
}

const sameWord = "ngang mức thường"

func pctWord(v, avg float64) string {
	if avg <= 0 {
		if v > 0 {
			return "cao hơn hẳn"
		}
		return "ngang mức thường"
	}
	p := int((v - avg) / avg * 100)
	switch {
	case p >= sumSamePct:
		return fmt.Sprintf("cao hơn %d%%", p)
	case p <= -sumSamePct:
		return fmt.Sprintf("thấp hơn %d%%", -p)
	}
	return "ngang mức thường"
}

// summaryMsg: bảng 📊 (không có lời bình). past = tổng các ngày trước (cũ → mới), có thể rỗng.
func summaryMsg(cfg Config, d DayStats, now time.Time) string {
	return summaryMsgWith(cfg, d, now, nil, roster{})
}

func summaryMsgWith(cfg Config, d DayStats, now time.Time, past []dayTotals, r roster) string {
	return summaryMsgFull(cfg, d, now, past, r, "")
}

// shiftSplitLines: "   • Ca 1 (05:00-08:00): 2 xe · 368 kiện" — xe vào kho chia theo ca (theo giờ vào kho).
// Xe vào ngoài mọi ca gom vào dòng "Ngoài ca". Không đủ dữ liệu giờ (bản cũ) hoặc chỉ 1 ca → không in.
func shiftSplitLines(cfg Config, d DayStats) string {
	shifts := parseShifts(cfg.shiftsRaw())
	if cfg.shiftsOff() || len(shifts) < 2 || len(d.At) == 0 {
		return ""
	}
	xe, kien := make([]int, len(shifts)+1), make([]int, len(shifts)+1)
	for code, n := range d.Arrived {
		ms, ok := d.At[code]
		if !ok {
			return "" // thiếu giờ của một xe → không chia, tránh số lệch với tổng
		}
		t := time.UnixMilli(ms)
		nm, idx := t.Hour()*60+t.Minute(), len(shifts)
		for i, sh := range shifts {
			if inSpan(nm, sh.Start, sh.End) {
				idx = i
				break
			}
		}
		xe[idx]++
		kien[idx] += n
	}
	var b strings.Builder
	for i, sh := range shifts {
		b.WriteString(fmt.Sprintf("   • Ca %d (%s): <b>%d</b> xe · %d kiện\n", i+1, shiftShort(sh.Start, sh.End), xe[i], kien[i]))
	}
	if xe[len(shifts)] > 0 {
		b.WriteString(fmt.Sprintf("   • Ngoài ca: <b>%d</b> xe · %d kiện\n", xe[len(shifts)], kien[len(shifts)]))
	}
	return b.String()
}

// summaryMsgFull: extra = dòng thêm (vd. 📦 tồn đọng) chèn trước lịch trực; "" thì bỏ.
func summaryMsgFull(cfg Config, d DayStats, now time.Time, past []dayTotals, r roster, extra string) string {
	s := daySums(d)
	day := now
	if d.From > 0 {
		day = time.UnixMilli(d.From)
	}
	var b strings.Builder
	b.WriteString("📊 <b>TỔNG KẾT NGÀY " + day.Format("02/01") + "</b> (" + weekdayVi(day) + ")\n")

	if s.Xe == 0 {
		b.WriteString("🚚 Hôm nay không có xe nào vào kho.\n")
	} else {
		// Bố cục theo nhóm: tổng → loại kiện → theo ca → điểm nhấn → so sánh → backlog
		b.WriteString(fmt.Sprintf("🚚 <b>%d</b> xe · 📦 <b>%s</b> kiện\n", s.Xe, thousands(s.Kien)))
		if s.Bulky > 0 && s.Bulky < s.Kien {
			b.WriteString(fmt.Sprintf("   • Cồng kềnh <b>%s</b> · bao <b>%s</b>\n", thousands(s.Bulky), thousands(s.Kien-s.Bulky)))
		} else if s.Bulky > 0 {
			b.WriteString(fmt.Sprintf("   • Toàn bộ cồng kềnh\n"))
		}
		if sp := shiftSplitLines(cfg, d); sp != "" {
			b.WriteString("🕐 Theo ca\n" + sp)
		}
		if s.Xe > 1 && s.TopKien > 0 {
			top := s.TopCode // dòng này chỉ ghi TÊN TUYẾN cho vừa một dòng trên điện thoại; không có tuyến mới ghi mã (đầy đủ)
			if rt := strings.TrimSpace(d.Routes[s.TopCode]); rt != "" {
				top = rt
			}
			b.WriteString(fmt.Sprintf("🏆 Nhiều nhất: %s (<b>%d</b>)\n", esc(top), s.TopKien)) // "(204)" thay "· 204 kiện": vừa 1 dòng
		}
		if s.Pend > 0 { // chỉ nhắc khi còn xe CHƯA bàn giao xong (thời gian bàn giao không báo nữa)
			shown, more := s.Pending, ""
			if len(shown) > sumPendingShow {
				shown, more = shown[:sumPendingShow], fmt.Sprintf(" +%d xe", s.Pend-sumPendingShow)
			}
			for i := range shown {
				name := shown[i] // có tên tuyến thì ghi tuyến cho ngắn, không thì mã đầy đủ
				if rt := strings.TrimSpace(d.Routes[name]); rt != "" {
					name = rt
				}
				shown[i] = esc(name)
			}
			b.WriteString("⏳ Chưa bàn giao: " + strings.Join(shown, ", ") + more + "\n")
		}
	}
	if cfg.lateMin() > 0 && d.Late > 0 { // chỉ nhắc khi CÓ xe đến trễ
		b.WriteString(fmt.Sprintf("⏰ Xe trễ: <b>%d</b>\n", d.Late))
	}
	if d.LastUp > 0 {
		line := fmt.Sprintf("🔵 Còn chưa đến: <b>%d</b> xe", d.LastUp)
		if d.LateNow > 0 {
			line += fmt.Sprintf(" (trễ %d)", d.LateNow)
		}
		b.WriteString(line + "\n")
	}
	if tl := trendLine(dayTotals{Xe: s.Xe, Kien: s.Kien}, day, past); tl != "" {
		b.WriteString(tl + "\n")
	}
	if extra != "" {
		b.WriteString(extra + "\n")
	}
	if g := r.groupOn(day); g > 0 { // 📅 lịch trực: hôm nay + ngày mai
		tm := dayStart(day).AddDate(0, 0, 1)
		// tên để riêng 1 dòng: nhóm 3–4 người vẫn gọn, điện thoại không cắt ngang giữa "nhóm" và tên
		g2 := r.groupOn(tm)
		b.WriteString(fmt.Sprintf("\n📅 Trực hôm nay: <b>nhóm %d</b>\n   %s\n", g, esc(r.members(g))))
		b.WriteString(fmt.Sprintf("🔔 Trực ngày mai (%s): <b>nhóm %d</b>\n   %s\n", strings.ToLower(weekdayVi(tm)), g2, esc(r.members(g2))))
	}
	out := strings.TrimRight(b.String(), "\n")
	if !fullDay(cfg) {
		out += "\n\n😴 Bot nghỉ, quét lại lúc " + cfg.watchFrom()
	}
	return out
}

// shiftShort: khung giờ ca viết gọn cho vừa dòng: 05:00-08:00 → "05–08h"; lẻ phút → "05:30–08:00".
func shiftShort(startMin, endMin int) string {
	if startMin%60 == 0 && endMin%60 == 0 {
		return fmt.Sprintf("%02d–%02dh", startMin/60, endMin/60)
	}
	return fmt.Sprintf("%02d:%02d–%02d:%02d", startMin/60, startMin%60, endMin/60, endMin%60)
}
