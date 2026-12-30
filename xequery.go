package main

// 🔎 Hỏi thông tin xe — lõi thuần (không mạng, không AI): hiểu câu hỏi "tài xế xe 19h30 là ai",
// "xe QB mấy kiện", "xe MT tới chưa"… rồi trả lời thẳng từ số liệu lần quét gần nhất.
// Nhanh (~1 giây), không bịa số, không tốn lượt AI. Không hiểu → trả "" để chuyển cho AI.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const xeListMax = 5 // hỏi chung mà nhiều xe → liệt kê tối đa bấy nhiêu

// xeAsk: người hỏi muốn biết gì.
type xeAsk struct {
	Driver, Phone, Plate, Pkg, Time, Handover bool
	Where                                     bool // «tới đâu rồi», «định vị xe»
	Rate                                      bool // "ít hay nhiều" → kèm nhận định
}

func (a xeAsk) any() bool {
	return a.Driver || a.Phone || a.Plate || a.Pkg || a.Time || a.Handover || a.Where
}

var xeAskWords = []struct {
	set   func(*xeAsk)
	words []string
}{
	{func(a *xeAsk) { a.Driver = true }, []string{"tai xe", "ai cho", "ai lai", "ai chay", "lai xe la ai", "bac tai"}},
	{func(a *xeAsk) { a.Phone = true }, []string{"sdt", "so dien thoai", "so dt", "so phone", "so may", "goi cho ai", "lien he tai"}},
	{func(a *xeAsk) { a.Plate = true }, []string{"bien so", "bien kiem soat", "so xe", "xe gi", "tai trong"}},
	{func(a *xeAsk) { a.Pkg = true }, []string{"kien", "may bao", "bao nhieu bao", "cong kenh", "bao ra", "bao nhieu hang", "hang nhieu", "chuyen tiep"}},
	{func(a *xeAsk) { a.Time = true }, []string{"may gio toi", "may gio den", "may gio ve", "may gio xe", "khi nao", "bao gio", "toi chua", "den chua",
		"ve chua", "vao chua", "con bao lau", "du kien", "gio den", "gio toi", "tre khong", "tre ko", "co tre"}},
	{func(a *xeAsk) { a.Handover = true }, []string{"ban giao"}},
	{func(a *xeAsk) { a.Pkg, a.Rate = true, true }, []string{"it hay nhieu", "nhieu hay it", "nhieu khong", "nhieu ko", "nhieu k ", "it khong", "it ko",
		"nhieu hang", "it hang", "dong khong", "dong ko", "nang khong", "nang ko", "co nhieu"}},
}

// xeSkipWords: câu về chuyện khác / cần lịch sử / cần tính toán → để AI lo.
var xeSkipWords = []string{"hom qua", "hom kia", "tuan", "thang", "tong ket", "trung binh", "so sanh", "tang cuong", "vi sao", "tai sao",
	"gia ", "thoi tiet", "con so", "so dep", "xo so"}

func parseXeAsk(q string) xeAsk {
	f := " " + foldVi(q) + " "
	var a xeAsk
	for _, w := range xeAskWords {
		for _, k := range w.words {
			if strings.Contains(f, k) {
				w.set(&a)
				break
			}
		}
	}
	a.Where = whereAsk(f)
	return a
}

var (
	xeTimeRe = regexp.MustCompile(`\b(\d{1,2})\s*(?:h|g|:|giờ|gio)\s*(\d{2})?`)
	xeWordRe = regexp.MustCompile(`[\p{L}\p{N}_]+`)
)

// xeSel: các xe được chọn theo câu hỏi.
type xeSel struct {
	List   []Transport
	InKho  map[string]bool
	Gone   map[string]bool // đã rời kho / không còn trong danh sách (vẫn nhớ trong ngày)
	Named  bool            // câu hỏi có chỉ rõ xe (mã / tuyến / giờ / ca / nhóm)
	Label  string          // vd. "Ca 2 (11:00–18:00)"
	Ca     int             // hỏi theo ca: số thứ tự ca (1, 2, …); 0 = không
	AskOff bool            // hỏi / nói ca này có off không
	Lost   []Transport     // hỏi theo ca: xe của ca đã mất khỏi danh sách GHN mà không thấy vào kho — không tính vào List
}

// "ca 2" — khớp trên chữ gốc để không nhầm với "cả 2 xe".
var xeCaRe = regexp.MustCompile(`(?:^|[^\p{L}])ca\s*(\d)(?:[^\d]|$)`)

// shiftIndex: câu hỏi nhắc ca nào (-1 = không). "ca 2", "ca sáng", "ca trưa/chiều", "ca tối/đêm", "ca này".
func shiftIndex(lower, folded string, segs []surgeSeg, now time.Time) int {
	n := len(segs)
	if n == 0 {
		return -1
	}
	if m := xeCaRe.FindStringSubmatch(lower); m != nil {
		if i, _ := strconv.Atoi(m[1]); i >= 1 && i <= n {
			return i - 1
		}
		return -1
	}
	switch {
	case hasAnyFold(folded, "ca sang", "ca dau"):
		return 0
	case hasAnyFold(folded, "ca toi", "ca dem", "ca cuoi"):
		return n - 1
	case hasAnyFold(folded, "ca trua", "ca chieu", "ca giua"):
		return n / 2
	case hasAnyFold(folded, "ca nay", "ca hien tai", "ca bay gio"):
		m := now.Hour()*60 + now.Minute()
		for i := n - 1; i >= 0; i-- {
			if m >= segs[i].Start {
				return i
			}
		}
		return 0
	case hasAnyFold(folded, "ca sau", "ca toi day", "ca ke"):
		m := now.Hour()*60 + now.Minute()
		for i := 0; i < n; i++ {
			if segs[i].Start > m {
				return i
			}
		}
	}
	return -1
}

// offAskRe: «ca 2 off phải ko», «ca 2 hôm nay nghỉ à» (câu đã bỏ dấu). Chữ off phải đi liền tên ca:
// «ca 2 em off nha», «ca 2 ai off» là chuyện người nghỉ.
var offAskRe = regexp.MustCompile(`\bca ?(?:\d+|nay|sang|trua|chieu|toi|dem)(?: (?:hom nay|bua ni|ni|thi|la|coi nhu|tinh la|chac|duoc))* (?:off|nghi)\b`)

// pickXe: chọn xe được nhắc trong câu hỏi (mã → ca → giờ → tuyến → nhóm). Không chỉ rõ → mọi xe đang có.
func pickXe(cfg Config, q string, s snapshot, now time.Time) xeSel {
	sel := xeSel{InKho: map[string]bool{}, Gone: map[string]bool{}}
	for _, it := range s.Arr {
		sel.InKho[it.PartnerTransportationCode] = true
	}
	for _, it := range s.Gone {
		sel.Gone[it.PartnerTransportationCode] = true
	}
	cur := append(append([]Transport{}, s.Arr...), sortedByETA(s.Up)...)
	all := append(append([]Transport{}, s.Gone...), cur...) // cả xe đã rời kho trong ngày
	f := " " + foldVi(q) + " "
	words := xeWordRe.FindAllString(strings.ToUpper(q), -1)

	// 1) theo mã chuyến (nguyên mã hoặc ≥ 4 ký tự, phải có chữ số)
	for _, it := range all {
		code := strings.ToUpper(it.PartnerTransportationCode)
		for _, w := range words {
			if len(w) >= 4 && strings.ContainsAny(w, "0123456789") && strings.Contains(code, w) {
				sel.List = append(sel.List, it)
				break
			}
		}
	}
	if len(sel.List) > 0 {
		sel.Named = true
		return sel
	}
	// 2) theo ca: "xe ca 2", "ca tối"
	segs := surgeSegs(cfg)
	if i := shiftIndex(strings.ToLower(q), f, segs, now); i >= 0 {
		for _, it := range all {
			if segOf(segs, it, now) != i {
				continue
			}
			if sel.Gone[it.PartnerTransportationCode] && blank(it.ArrivalTime) {
				sel.Lost = append(sel.Lost, it)
				continue
			}
			sel.List = append(sel.List, it)
		}
		sel.Named, sel.Ca, sel.AskOff = true, i+1, offAskRe.MatchString(f)
		sel.Label = strings.ToUpper(segs[i].Name[:1]) + segs[i].label()[1:]
		return sel
	}
	// 3) theo giờ dự kiến / giờ đến: "19h30", "19:30", "19h"
	if m := xeTimeRe.FindStringSubmatch(strings.ToLower(q)); m != nil {
		h, _ := strconv.Atoi(m[1])
		want := fmt.Sprintf("%02d:", h)
		if m[2] != "" {
			want += m[2]
		}
		for _, it := range all {
			if strings.HasPrefix(fmtTimeShort(it.ExpectedArrivalTime), want) || (!blank(it.ArrivalTime) && strings.HasPrefix(fmtTimeShort(it.ArrivalTime), want)) {
				sel.List = append(sel.List, it)
			}
		}
		if len(sel.List) > 0 {
			sel.Named = true
			return sel
		}
	}
	// 4) theo tuyến: cả tên ("QB_HU_DN_01") hoặc 1 đoạn ("QB", "MT", "DN") — đoạn nào xe nào cũng có thì không tính
	segCount := map[string]int{}
	for _, it := range all {
		seen := map[string]bool{}
		for _, sg := range strings.Split(strings.ToUpper(it.RouteScheduleName), "_") {
			if len(sg) >= 2 && !seen[sg] {
				seen[sg] = true
				segCount[sg]++
			}
		}
	}
	best := 0
	score := map[string]int{}
	for _, it := range all {
		r := strings.ToUpper(it.RouteScheduleName)
		if r == "" {
			continue
		}
		sc := 0
		for _, w := range words {
			switch {
			case w == r:
				sc += 10
			case len(w) >= 2 && !isDigits(w) && segCount[w] > 0 && segCount[w] < len(all) && hasSeg(r, w):
				sc++
			}
		}
		score[it.PartnerTransportationCode] = sc
		if sc > best {
			best = sc
		}
	}
	if best > 0 {
		for _, it := range all {
			if score[it.PartnerTransportationCode] == best {
				sel.List = append(sel.List, it)
			}
		}
		sel.Named = true
		return sel
	}
	// 5) theo nhóm: trong kho / sắp đến / xe tiếp theo / đã rời kho
	switch {
	case hasAnyFold(f, "xe tiep theo", "xe ke tiep", "xe sap toi nhat", "xe gan nhat", "chuyen tiep theo", "xe ke "):
		if u := sortedByETA(s.Up); len(u) > 0 {
			sel.List, sel.Named = u[:1], true
			return sel
		}
	case hasAnyFold(f, "da roi", "da di", "roi kho", "xe truoc", "xe vua roi"):
		sel.List, sel.Named, sel.Label = s.Gone, true, "Xe đã rời kho hôm nay"
		return sel
	case hasAnyFold(f, "trong kho", "da den", "da toi", "da vao", "dang o kho"):
		sel.List, sel.Named, sel.Label = s.Arr, true, "Xe đang trong kho"
		return sel
	case hasAnyFold(f, "sap den", "sap toi", "sap ve", "chua den", "chua toi", "dang ve", "dang toi"):
		sel.List, sel.Named, sel.Label = sortedByETA(s.Up), true, "Xe sắp đến"
		return sel
	}
	sel.List = cur
	return sel
}

func hasAnyFold(folded string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(folded, w) {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func hasSeg(route, seg string) bool {
	for _, s := range strings.Split(route, "_") {
		if s == seg {
			return true
		}
	}
	return false
}

func sortedByETA(l []Transport) []Transport {
	out := append([]Transport{}, l...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ExpectedArrivalTime < out[j].ExpectedArrivalTime })
	return out
}

// xeStatus: "🟠 Trong kho từ 12:31" / "🕐 Dự kiến 19:30 · còn 1h27p" / "⏰ trễ 20p".
func xeStatus(it Transport, in, gone bool, now time.Time) string {
	if gone {
		if !blank(it.ArrivalTime) {
			return "✅ Đã rời kho (đến lúc " + fmtTimeShort(it.ArrivalTime) + ")"
		}
		return "❔ Không còn trong danh sách (dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + ")"
	}
	if in {
		s := "🟠 Trong kho từ " + fmtTimeShort(it.ArrivalTime)
		if st := statusVi(it.StopSessionStatus); st != "-" {
			s += " · " + esc(st)
		}
		return s
	}
	s := "🕐 Dự kiến " + fmtTimeShort(it.ExpectedArrivalTime)
	if eta, ok := parseISO(it.ExpectedArrivalTime); ok {
		switch d := int(eta.Sub(now).Round(time.Minute).Minutes()); {
		case d < 0:
			s += " · ⏰ trễ " + shortDur(-d)
		default:
			s += " · còn " + shortDur(d)
		}
	}
	return s
}

func xePkgText(w WillDropOff) string {
	n := totalPkg(w)
	s := "<b>" + strconv.Itoa(n) + "</b> kiện"
	var p []string
	add := func(label string, v int) {
		if v > 0 {
			p = append(p, label+" "+strconv.Itoa(v))
		}
	}
	add("rã", w.NumOfPkg)
	add("kềnh", w.NumOfPkgBulky)
	add("chuyển tiếp", w.NumOfPkgFwd)
	add("dễ vỡ", w.NumOfPkgFragile)
	if n > 0 && len(p) > 0 {
		s += " (" + strings.Join(p, " · ") + ")"
	}
	return s
}

func xeDriverText(it Transport, phone bool) string {
	name := "chưa gán"
	if !blank(it.DriverName) {
		name = esc(strings.TrimSpace(it.DriverName))
	}
	if phone && !blank(it.DriverPhone) {
		name += " · 📞 " + phoneLink(it.DriverPhone)
	}
	return name
}

func xePlateText(it Transport) string {
	if blank(it.VehiclePlate) {
		return "chưa gán"
	}
	v := esc(strings.TrimSpace(it.VehiclePlate))
	if kg := kgStr(it.Capacity); kg != "" {
		v += " (" + kg + ")"
	}
	return v
}

// kienRate: nhận định ít / vừa / nhiều theo mốc "nhiều kiện" trong cài đặt (mặc định 150).
func kienRate(n, hot int) string {
	switch {
	case n >= hot:
		return "🔥 NHIỀU"
	case n >= hot/3:
		return "⚡ vừa"
	case n > 0:
		return "😎 ít"
	}
	return "🥱 chưa có kiện"
}

// xeAnswer: câu trả lời cho các mục được hỏi. phoneOK=false → không đưa SĐT (chat lạ).
func xeAnswer(a xeAsk, sel xeSel, phoneOK bool, hot int, now time.Time) string {
	list := sel.List
	if len(list) == 0 {
		if sel.Label != "" {
			return sel.Label + ": không có xe nào."
		}
		return "Hiện không có xe nào trong kho hay sắp đến."
	}
	showPhone := (a.Driver || a.Phone) && phoneOK
	pkg := func(w WillDropOff) string {
		s := xePkgText(w)
		if a.Rate {
			s += " → " + kienRate(totalPkg(w), hot)
		}
		return s
	}
	if len(list) == 1 && sel.Label == "" { // 1 xe → thẻ nhỏ, mỗi mục 1 dòng
		it := list[0]
		code := it.PartnerTransportationCode
		l := []string{"🚚 <b>" + esc(code) + "</b> · " + esc(routeName(it)), xeStatus(it, sel.InKho[code], sel.Gone[code], now)}
		if a.Driver || a.Phone {
			l = append(l, "👤 "+xeDriverText(it, showPhone))
		}
		if a.Plate {
			l = append(l, "🚛 "+xePlateText(it))
		}
		if a.Pkg {
			l = append(l, "📦 "+pkg(it.WillDropOff))
		}
		return strings.Join(l, "\n")
	}
	var b strings.Builder
	total := totalPkg(sumPkg(list))
	head := sel.Label
	if head == "" && !sel.Named {
		head = "Đang có"
	}
	if head != "" {
		b.WriteString(fmt.Sprintf("%s: <b>%d</b> xe", head, len(list)))
		if a.Pkg {
			b.WriteString(fmt.Sprintf(" · tổng <b>%d</b> kiện", total))
			if w := sumPkg(list); w.NumOfPkgBulky > 0 {
				b.WriteString(fmt.Sprintf(" (kềnh %d)", w.NumOfPkgBulky))
			}
			if a.Rate {
				b.WriteString(" → " + kienRate(total, hot))
			}
		}
		b.WriteString("\n")
	}
	for i, it := range list {
		if i >= xeListMax {
			b.WriteString(fmt.Sprintf("… và %d xe khác — gõ /xe để xem hết\n", len(list)-i))
			break
		}
		code := it.PartnerTransportationCode
		in, gone := sel.InKho[code], sel.Gone[code]
		var p []string
		switch {
		case a.Time || a.Handover || (!a.Driver && !a.Phone && !a.Plate && !a.Pkg):
			p = append(p, xeStatus(it, in, gone, now))
		case gone:
			p = append(p, "✅ đã rời kho")
		case in:
			p = append(p, "🟠 trong kho")
		default:
			p = append(p, "🕐 "+fmtTimeShort(it.ExpectedArrivalTime))
		}
		if a.Pkg {
			p = append(p, "📦 "+xePkgText(it.WillDropOff))
		}
		if a.Driver || a.Phone {
			p = append(p, "👤 "+xeDriverText(it, showPhone))
		}
		if a.Plate {
			p = append(p, "🚛 "+xePlateText(it))
		}
		b.WriteString("• <b>" + esc(code) + "</b> · " + esc(routeName(it)) + "\n  " + strings.Join(p, " · ") + "\n")
	}
	if a.Rate && head != "" {
		b.WriteString(fmt.Sprintf("<i>Mốc: nhiều từ %d kiện, vừa từ %d.</i>\n", hot, hot/3))
	}
	return strings.TrimRight(b.String(), "\n")
}

// quickXe: trả lời nhanh câu hỏi về xe ("" = không phải / không chắc → để AI trả lời).
func quickXe(cfg Config, q string, s snapshot, phoneOK bool, now time.Time) string {
	a, sel, ok := xeMatch(cfg, q, s, now)
	if !ok {
		return ""
	}
	ans := xeAnswer(a, sel, phoneOK, cfg.reactHot(), now)
	if age := now.Sub(s.At); age > 15*time.Minute {
		ans += "\n<i>Số liệu lúc " + s.At.Format("15:04") + "</i>"
	}
	return ans
}

// xeCard: /xe <mã|tuyến|giờ|ca> — thẻ đầy đủ của xe khớp.
func xeCard(cfg Config, arg string, s snapshot, now time.Time) string {
	if s.At.IsZero() {
		return "Chưa có số liệu — app chưa quét lần nào từ lúc bật."
	}
	sel := pickXe(cfg, arg, s, now)
	if len(sel.List) == 0 && len(sel.Lost) > 0 {
		return xeEmptyShift(cfg, sel, s, now) + lostLine(sel)
	}
	if !sel.Named || len(sel.List) == 0 {
		return "Không thấy xe nào khớp “" + esc(clip(arg, 40)) + "”. Gõ /xe để xem tất cả, rồi /xe + 4 ký tự cuối mã chuyến, tên tuyến (QB, MT…), giờ (19h30) hoặc ca (ca 2)."
	}
	all := xeAsk{Driver: true, Phone: true, Plate: true, Pkg: true, Time: true}
	var out []string
	if sel.Label != "" {
		out = append(out, fmt.Sprintf("<b>%s</b>: %d xe · %d kiện", sel.Label, len(sel.List), totalPkg(sumPkg(sel.List))))
	}
	for i, it := range sel.List {
		if i >= xeListMax {
			out = append(out, fmt.Sprintf("… và %d xe khác", len(sel.List)-i))
			break
		}
		one := xeSel{List: []Transport{it}, InKho: sel.InKho, Gone: sel.Gone, Named: true}
		out = append(out, xeAnswer(all, one, true, cfg.reactHot(), now))
	}
	if l := lostLine(sel); l != "" {
		out = append(out, strings.TrimSpace(l))
	}
	return strings.Join(out, "\n\n")
}
