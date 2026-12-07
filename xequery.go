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
}

func (a xeAsk) any() bool { return a.Driver || a.Phone || a.Plate || a.Pkg || a.Time || a.Handover }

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
	return a
}

var (
	xeTimeRe = regexp.MustCompile(`\b(\d{1,2})\s*(?:h|g|:|giờ|gio)\s*(\d{2})?`)
	xeWordRe = regexp.MustCompile(`[\p{L}\p{N}_]+`)
)

// pickXe: chọn xe được nhắc trong câu hỏi. named = câu hỏi có chỉ rõ xe (mã / tuyến / giờ / nhóm).
func pickXe(q string, arr, up []Transport) (list []Transport, inKho map[string]bool, named bool) {
	inKho = map[string]bool{}
	for _, it := range arr {
		inKho[it.PartnerTransportationCode] = true
	}
	all := append(append([]Transport{}, arr...), up...)
	f := foldVi(q)
	words := xeWordRe.FindAllString(strings.ToUpper(q), -1)

	// 1) theo mã chuyến (nguyên mã hoặc ≥ 4 ký tự cuối / giữa, phải có chữ số)
	for _, it := range all {
		code := strings.ToUpper(it.PartnerTransportationCode)
		for _, w := range words {
			if len(w) >= 4 && strings.ContainsAny(w, "0123456789") && strings.Contains(code, w) {
				list = append(list, it)
				break
			}
		}
	}
	if len(list) > 0 {
		return list, inKho, true
	}
	// 2) theo giờ dự kiến / giờ đến: "19h30", "19:30", "19h"
	if m := xeTimeRe.FindStringSubmatch(strings.ToLower(q)); m != nil {
		h, _ := strconv.Atoi(m[1])
		want := fmt.Sprintf("%02d:", h)
		if m[2] != "" {
			want += m[2]
		}
		for _, it := range all {
			if strings.HasPrefix(fmtTimeShort(it.ExpectedArrivalTime), want) || (inKho[it.PartnerTransportationCode] && strings.HasPrefix(fmtTimeShort(it.ArrivalTime), want)) {
				list = append(list, it)
			}
		}
		if len(list) > 0 {
			return list, inKho, true
		}
	}
	// 3) theo tuyến: cả tên ("QB_HU_DN_01") hoặc 1 đoạn ("QB", "MT", "DN") — đoạn nào xe nào cũng có thì không tính
	segCount := map[string]int{}
	for _, it := range all {
		seen := map[string]bool{}
		for _, s := range strings.Split(strings.ToUpper(it.RouteScheduleName), "_") {
			if len(s) >= 2 && !seen[s] {
				seen[s] = true
				segCount[s]++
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
				list = append(list, it)
			}
		}
		return list, inKho, true
	}
	// 4) theo nhóm: trong kho / sắp đến / xe tiếp theo
	switch {
	case hasAnyFold(f, "xe tiep theo", "xe ke tiep", "xe sap toi nhat", "xe gan nhat", "chuyen tiep theo", "xe ke"):
		if s := sortedByETA(up); len(s) > 0 {
			return s[:1], inKho, true
		}
	case hasAnyFold(f, "trong kho", "da den", "da toi", "da vao", "dang o kho"):
		return arr, inKho, true
	case hasAnyFold(f, "sap den", "sap toi", "sap ve", "chua den", "chua toi", "dang ve", "dang toi"):
		return sortedByETA(up), inKho, true
	}
	return append(append([]Transport{}, arr...), sortedByETA(up)...), inKho, false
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
func xeStatus(it Transport, in bool, now time.Time) string {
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

// xeAnswer: câu trả lời cho các mục được hỏi. phoneOK=false → không đưa SĐT (chat lạ).
func xeAnswer(a xeAsk, list []Transport, inKho map[string]bool, named, phoneOK bool, now time.Time) string {
	if len(list) == 0 {
		return "Hiện không có xe nào trong kho hay sắp đến."
	}
	showPhone := (a.Driver || a.Phone) && phoneOK
	if len(list) == 1 { // 1 xe → thẻ nhỏ, mỗi mục 1 dòng
		it := list[0]
		l := []string{"🚚 <b>" + esc(it.PartnerTransportationCode) + "</b> · " + esc(routeName(it)), xeStatus(it, inKho[it.PartnerTransportationCode], now)}
		if a.Driver || a.Phone {
			l = append(l, "👤 "+xeDriverText(it, showPhone))
		}
		if a.Plate {
			l = append(l, "🚛 "+xePlateText(it))
		}
		if a.Pkg {
			l = append(l, "📦 "+xePkgText(it.WillDropOff))
		}
		return strings.Join(l, "\n")
	}
	var b strings.Builder
	if !named {
		b.WriteString(fmt.Sprintf("Đang có <b>%d</b> xe", len(list)))
		if a.Pkg {
			b.WriteString(fmt.Sprintf(" · tổng <b>%d</b> kiện", totalPkg(sumPkg(list))))
		}
		b.WriteString(":\n")
	}
	for i, it := range list {
		if i >= xeListMax {
			b.WriteString(fmt.Sprintf("… và %d xe khác — gõ /xe để xem hết\n", len(list)-i))
			break
		}
		in := inKho[it.PartnerTransportationCode]
		head := "• <b>" + esc(it.PartnerTransportationCode) + "</b> · " + esc(routeName(it))
		var p []string
		if a.Time || a.Handover || (!a.Driver && !a.Phone && !a.Plate && !a.Pkg) {
			p = append(p, xeStatus(it, in, now))
		} else if in {
			p = append(p, "🟠 trong kho")
		} else {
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
		b.WriteString(head + "\n  " + strings.Join(p, " · ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// quickXe: trả lời nhanh câu hỏi về xe ("" = không phải / không chắc → để AI trả lời).
func quickXe(q string, s snapshot, phoneOK bool, now time.Time) string {
	if s.At.IsZero() || strings.TrimSpace(q) == "" || len([]rune(q)) > 120 {
		return ""
	}
	f := " " + foldVi(q) + " "
	for _, w := range xeSkipWords {
		if strings.Contains(f, w) {
			return ""
		}
	}
	a := parseXeAsk(q)
	if !a.any() {
		return ""
	}
	list, inKho, named := pickXe(q, s.Arr, s.Up)
	// không chỉ rõ xe: chỉ trả lời khi câu rõ là hỏi về xe / kiện (tránh "mấy giờ rồi", "khi nào nghỉ")
	if !named && !a.Pkg && !a.Driver && !a.Phone && !hasAnyFold(f, " xe ", " chuyen ", " xe?", " hang ") {
		return ""
	}
	ans := xeAnswer(a, list, inKho, named, phoneOK, now)
	if age := now.Sub(s.At); age > 15*time.Minute {
		ans += "\n<i>Số liệu lúc " + s.At.Format("15:04") + "</i>"
	}
	return ans
}

// xeCard: /xe <mã|tuyến|giờ> — thẻ đầy đủ của xe khớp.
func xeCard(arg string, s snapshot, now time.Time) string {
	if s.At.IsZero() {
		return "Chưa có số liệu — app chưa quét lần nào từ lúc bật."
	}
	list, inKho, named := pickXe(arg, s.Arr, s.Up)
	if !named || len(list) == 0 {
		return "Không thấy xe nào khớp “" + esc(clip(arg, 40)) + "”. Gõ /xe để xem tất cả, rồi /xe + 4 ký tự cuối mã chuyến, tên tuyến (QB, MT…) hoặc giờ (19h30)."
	}
	all := xeAsk{Driver: true, Phone: true, Plate: true, Pkg: true, Time: true}
	var out []string
	for i, it := range list {
		if i >= xeListMax {
			out = append(out, fmt.Sprintf("… và %d xe khác", len(list)-i))
			break
		}
		out = append(out, xeAnswer(all, []Transport{it}, inKho, true, true, now))
	}
	return strings.Join(out, "\n\n")
}
