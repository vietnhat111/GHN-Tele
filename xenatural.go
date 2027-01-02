package main

// 💬 Trả lời tình hình xe bằng câu nói tự nhiên (thay cho kiểu thẻ có biểu tượng).
// Lõi thuần: xeNatural tự ghép câu từ số liệu — luôn đúng, không cần AI.
// Có AI thì nhờ AI nói lại cho hợp giọng (xePhrase), nhưng mọi con số phải khớp số liệu
// (xeSaysTrue) — sai một số là bỏ, dùng câu tự ghép.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	xeAIMaxList  = 3               // nhiều xe hơn thì không nhờ AI nói lại (dễ sót, chậm)
	xeAITimeout  = 6 * time.Second // AI chậm hơn mức này → dùng câu tự ghép
	xeAIMaxRunes = 700             // câu AI dài quá mức này → bỏ
	xeAITokens   = 400
	xeCodeTail   = 4 // số ký tự cuối mã chuyến dùng để gọi tên xe
)

// xeHowWords: hỏi chung chung về một ca / nhóm xe ("ca 2 thế nào bot", "ca tối sao rồi") → trả giờ + kiện.
var xeHowWords = []string{" the nao", " sao roi", " ra sao", " tinh hinh", " sao bot", " sao em", " on khong", " on ko", " co gi", " nhu nao", " the nao roi",
	" bao cao", " bc ", " thong ke", " tong hop", " tinh trang", " cap nhat", " sao ", " nao roi", " toi dau", " den dau"}

// xeShiftOther: nhắc tới ca nhưng hỏi chuyện khác (người làm, giờ giấc, lương…) → không phải hỏi tình hình xe.
var xeShiftOther = []string{" nguoi", " ai ", " lam ", " truc", " nghi", " luong", " bat dau", " ket thuc", " tang ca", " doi ca", " may gio", " thuong", " phat"}

const xeShiftShortWords = 5 // câu chỉ nhắc ca, ngắn tới mức này ("ca 2", "ca2 bc nha") → hiểu là hỏi tình hình xe của ca

// xeOverviewQ: câu không nêu mục cụ thể (kiện / tài xế / giờ) có phải đang hỏi TỔNG QUAN về xe không.
func xeOverviewQ(f string, sel xeSel) bool {
	how := hasAnyFold(f, xeHowWords...)
	xeWord := hasAnyFold(f, " xe ", " chuyen ", " hang ")
	switch {
	case sel.Ca > 0: // "ca 2 báo cáo", "ca2", "xe ca 2"
		if xeWord {
			return true
		}
		return !hasAnyFold(f, xeShiftOther...) && (how || len(strings.Fields(f)) <= xeShiftShortWords)
	case sel.Label != "": // "xe sắp đến sao rồi"
		return how || xeWord
	}
	return how && xeWord // "xe MT thế nào", "báo cáo xe", "tình hình xe"
}

// xeMatch: câu hỏi có phải hỏi về xe không; hỏi gì (a) và về xe nào (sel).
func xeMatch(cfg Config, q string, s snapshot, now time.Time) (xeAsk, xeSel, bool) {
	var a xeAsk
	if s.At.IsZero() || strings.TrimSpace(q) == "" || len([]rune(q)) > 120 {
		return a, xeSel{}, false
	}
	f := " " + foldVi(q) + " "
	for _, w := range xeSkipWords {
		if strings.Contains(f, w) {
			return a, xeSel{}, false
		}
	}
	a = parseXeAsk(q)
	sel := pickXe(cfg, q, s, now)
	if !a.any() {
		off := hasAnyFold(f, " off ", " nghi ") // «ca 2 em off nha»: người nghỉ, không phải ca off
		if !sel.AskOff && (off || !xeOverviewQ(f, sel)) {
			return a, sel, false
		}
		a.Pkg, a.Time, a.Rate = true, true, true // "ca 2 thế nào" → giờ + kiện + nhận định ít/nhiều
	}
	// không chỉ rõ xe: chỉ trả lời khi câu rõ là hỏi về xe / kiện (tránh "mấy giờ rồi", "khi nào nghỉ")
	if !sel.Named && !a.Pkg && !a.Driver && !a.Phone && !hasAnyFold(f, " xe ", " chuyen ", " hang ") {
		return a, sel, false
	}
	return a, sel, true
}

// durVi: 87 → "1 tiếng 27 phút".
func minsVi(min int) string {
	if min < 60 {
		return strconv.Itoa(min) + " phút"
	}
	s := strconv.Itoa(min/60) + " tiếng"
	if min%60 > 0 {
		s += " " + strconv.Itoa(min%60) + " phút"
	}
	return s
}

// xeName: cách gọi 1 xe — tuyến + mấy ký tự cuối mã chuyến: "MT_HU_01 (…KG3Y)".
func xeName(it Transport) string {
	code := strings.TrimSpace(it.PartnerTransportationCode)
	r := routeName(it)
	if r == "-" {
		return "<b>" + esc(code) + "</b>"
	}
	return "<b>" + esc(r) + "</b> (" + esc(code) + ")" // mã chuyến đầy đủ, không viết tắt
}

// xeNameShort: tên ngắn cho NÚT BẤM (Telegram giới hạn độ dài): "MT_HU_01 (…KG3Y)".
func xeNameShort(it Transport) string {
	code := strings.TrimSpace(it.PartnerTransportationCode)
	r := routeName(it)
	if r == "-" {
		return code
	}
	if rs := []rune(code); len(rs) > xeCodeTail {
		code = "…" + string(rs[len(rs)-xeCodeTail:])
	}
	return r + " (" + code + ")"
}

func rateVi(n, hot int) string {
	switch {
	case n >= hot:
		return "nhiều đó 🔥"
	case n >= hot/3:
		return "mức vừa thôi"
	case n > 0:
		return "ít thôi, nhẹ nhàng 😎"
	}
	return ""
}

// pkgVi: "112 kiện, trong đó 94 cồng kềnh, 3 dễ vỡ" (bold = in đậm con số tổng).
func pkgVi(w WillDropOff, bold bool) string {
	n := totalPkg(w)
	num := strconv.Itoa(n)
	if bold {
		num = "<b>" + num + "</b>"
	}
	var p []string
	add := func(label string, v int) {
		if v > 0 {
			p = append(p, strconv.Itoa(v)+" "+label)
		}
	}
	add("cồng kềnh", w.NumOfPkgBulky)
	add("chuyển tiếp", w.NumOfPkgFwd)
	add("dễ vỡ", w.NumOfPkgFragile)
	s := num + " kiện"
	if n > 0 && len(p) > 0 {
		s += ", trong đó " + strings.Join(p, ", ")
	}
	return s
}

// xeWhen: "dự kiến 19:30 tới, còn khoảng 1 tiếng 27 phút nữa" / "vào kho từ 12:31 rồi" / "đã rời kho rồi".
func xeWhen(it Transport, in, gone, long bool, now time.Time) string {
	switch {
	case gone && !blank(it.ArrivalTime):
		return "đã rời kho (vào kho lúc " + fmtTimeShort(it.ArrivalTime) + ")"
	case gone:
		return "đã ra khỏi danh sách GHN (không thấy giờ vào kho; trước đó dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + ")"
	case in:
		s := "vào kho từ " + fmtTimeShort(it.ArrivalTime) + " rồi"
		if st := statusVi(it.StopSessionStatus); st != "-" && long {
			s += ", " + lowerFirst(esc(st))
		}
		return s
	}
	s := "dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + " tới"
	if eta, ok := parseISO(it.ExpectedArrivalTime); ok && long {
		switch d := int(eta.Sub(now).Round(time.Minute).Minutes()); {
		case d < 0:
			s = "dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + " nhưng đang trễ " + minsVi(-d) + " rồi"
		case d <= 1:
			s += ", sắp tới nơi rồi"
		default:
			s += ", còn khoảng " + minsVi(d) + " nữa"
		}
	}
	return s
}

func driverVi(it Transport, phone, askPhone bool) string {
	if blank(it.DriverName) {
		return "chưa gán tài xế"
	}
	s := "tài xế là " + esc(strings.TrimSpace(it.DriverName))
	switch {
	case phone && !blank(it.DriverPhone):
		s += ", số " + phoneLink(it.DriverPhone)
	case phone && askPhone:
		s += " (chưa có số điện thoại)"
	}
	return s
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToLower(string(r[:1])) + string(r[1:])
}

func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// xeGroupVi: phần đầu câu cho nhóm xe: "ca 2 (11:00–18:00) có 3 xe" / "có 2 xe sắp đến" / "hiện có 3 xe".
func xeGroupVi(sel xeSel, n int) string {
	cnt := "không có xe nào"
	if n > 0 {
		cnt = fmt.Sprintf("có <b>%d</b> xe", n)
	}
	switch {
	case strings.HasPrefix(sel.Label, "Xe "):
		if n == 0 {
			return "không có xe nào " + strings.TrimPrefix(sel.Label, "Xe ")
		}
		return cnt + " " + strings.TrimPrefix(sel.Label, "Xe ")
	case sel.Label != "":
		return lowerFirst(esc(sel.Label)) + " " + cnt
	case !sel.Named:
		if n == 0 {
			return "hiện không có xe nào trong kho hay sắp đến"
		}
		return "hiện " + cnt
	}
	return cnt
}

// xeNatural: câu trả lời bằng lời nói thường. phoneOK=false → không đưa SĐT (chat lạ).
// xeHist: nhận định theo lịch sử của ca được hỏi (rỗng = không hỏi theo ca / chưa đủ ngày).
type xeHist struct {
	Cmp  string // "nhiều hơn mọi ngày khoảng 30% (thường khoảng 86 kiện)"
	Rate string // ít / vừa / nhiều theo mức thường ngày của ca — thay cho mốc cố định
}

func xeNatural(a xeAsk, sel xeSel, phoneOK bool, hot int, hist xeHist, now time.Time) string {
	if !a.Pkg || sel.Ca == 0 {
		hist = xeHist{}
	}
	cmp := hist.Cmp
	rate := func(n int) string {
		if hist.Rate != "" {
			return hist.Rate
		}
		return rateVi(n, hot)
	}
	list := sel.List
	if len(list) == 0 {
		return "Dạ, " + xeGroupVi(sel, 0) + "."
	}
	showPhone := (a.Driver || a.Phone) && phoneOK
	if len(list) == 1 { // 1 xe → vài câu liền nhau
		it := list[0]
		code := it.PartnerTransportationCode
		in, gone := sel.InKho[code], sel.Gone[code]
		head := "Dạ, xe " + xeName(it) + " "
		if sel.Label != "" { // "ca 2 (11:00–18:00) có 1 xe là MT_HU_01 (…KG3Y), …"
			head = "Dạ, " + xeGroupVi(sel, 1) + " là " + xeName(it) + ", "
		}
		l := []string{head + xeWhen(it, in, gone, true, now) + "."}
		if a.Pkg {
			n := totalPkg(it.WillDropOff)
			s := "Xe chở " + pkgVi(it.WillDropOff, true)
			switch {
			case n == 0 && !in && !gone: // xe còn trên đường: GHN chưa cho số, đừng nói như xe rỗng
				s = "Chưa có số kiện"
			case n == 0:
				s = "Xe chưa có kiện nào"
			case in:
				s = "Cần nhận " + pkgVi(it.WillDropOff, true)
			}
			if r := rate(n); a.Rate && r != "" {
				s += " — " + r
			}
			if cmp != "" {
				s += ", " + cmp
			}
			l = append(l, s+".")
		}
		if a.Driver || a.Phone {
			l = append(l, upperFirst(driverVi(it, showPhone, a.Phone))+".")
		}
		if a.Plate {
			if blank(it.VehiclePlate) {
				l = append(l, "Xe chưa gán biển số.")
			} else {
				l = append(l, "Biển số "+xePlateText(it)+".")
			}
		}
		return strings.Join(l, " ")
	}
	lead, noPkg := xeLead(a, sel, rate, cmp)
	return lead + "\n" + xeRows(xeRowOpt{Ask: a, InKho: sel.InKho, Gone: sel.Gone, Phone: showPhone, NoPkg: noPkg, Max: xeListMax,
		More: "… còn %d xe nữa, gõ /xe để xem hết"}, list, now)
}

// xeLead: thuần — câu mở đầu cho nhóm nhiều xe: «Dạ, ca 3 (18:00–23:00) có 2 xe, tổng 14 kiện — ít.»
// noPkg = cả nhóm chưa có số kiện (nói 1 lần ở đây, các dòng xe khỏi ghi «0 kiện»).
func xeLead(a xeAsk, sel xeSel, rate func(int) string, cmp string) (lead string, noPkg bool) {
	var b strings.Builder
	b.WriteString("Dạ, " + xeGroupVi(sel, len(sel.List)))
	if a.Pkg {
		w := sumPkg(sel.List)
		total := totalPkg(w)
		noPkg = total == 0
		if noPkg {
			b.WriteString(", chưa có số kiện")
		} else {
			b.WriteString(fmt.Sprintf(", tổng <b>%d</b> kiện", total))
		}
		if w.NumOfPkgBulky > 0 {
			b.WriteString(fmt.Sprintf(" (%d cồng kềnh)", w.NumOfPkgBulky))
		}
		if r := rate(total); a.Rate && r != "" && !noPkg {
			b.WriteString(" — " + r)
		}
		if cmp != "" {
			b.WriteString(", " + cmp)
		}
	}
	return b.String() + ".", noPkg
}

// xeRowOpt: bảng gọn mỗi xe 1 dòng hiện những gì.
type xeRowOpt struct {
	Ask   xeAsk
	InKho map[string]bool
	Gone  map[string]bool
	Phone bool   // được đưa số điện thoại tài xế
	NoPkg bool   // cả nhóm chưa có số kiện: không ghi kiện từng xe
	Max   int    // tối đa bấy nhiêu dòng
	More  string // dòng «còn %d xe nữa»
}

// gapShort: thuần — 35 → «35p», 455 → «7g35», 120 → «2g».
func gapShort(min int) string {
	if min < 60 {
		return strconv.Itoa(min) + "p"
	}
	if min%60 == 0 {
		return strconv.Itoa(min/60) + "g"
	}
	return fmt.Sprintf("%dg%02d", min/60, min%60)
}

// pkgShort: thuần — «12 kiện (3 CK)».
func pkgShort(w WillDropOff) string {
	n := totalPkg(w)
	if n == 0 {
		return "chưa có kiện"
	}
	s := strconv.Itoa(n) + " kiện"
	if w.NumOfPkgBulky > 0 {
		s += fmt.Sprintf(" (%d CK)", w.NumOfPkgBulky)
	}
	return s
}

// xeRows: thuần — bảng gọn dùng chung cho mọi câu trả lời nhiều xe (2.146.0): giờ đứng đầu dòng, tên tuyến
// (2 xe trùng tuyến mới kèm đuôi mã chuyến), còn bao lâu, rồi tới thứ được hỏi (kiện, tài xế, biển số).
//
//	🟠 12:31 · QB_HU_01 · trong kho · 112 kiện (94 CK)
//	🔵 19:30 · MT_HU_01 · còn 7g35 · 2 kiện
func xeRows(o xeRowOpt, list []Transport, now time.Time) string {
	routes := map[string]int{}
	for _, it := range list {
		routes[routeName(it)]++
	}
	name := func(it Transport) string {
		r := routeName(it)
		if r == "-" {
			return "<b>" + esc(strings.TrimSpace(it.PartnerTransportationCode)) + "</b>"
		}
		if routes[r] > 1 { // 2 xe cùng tuyến: thêm đuôi mã chuyến cho khỏi lẫn
			return "<b>" + esc(r) + "</b>" + esc(strings.TrimPrefix(xeNameShort(it), r))
		}
		return "<b>" + esc(r) + "</b>"
	}
	a := o.Ask
	var rows []string
	for i, it := range list {
		if o.Max > 0 && i >= o.Max {
			rows = append(rows, fmt.Sprintf(o.More, len(list)-i))
			break
		}
		code := it.PartnerTransportationCode
		in, gone := o.InKho[code], o.Gone[code]
		icon, at, note := "🔵", fmtTimeShort(it.ExpectedArrivalTime), ""
		switch {
		case gone && !blank(it.ArrivalTime):
			icon, at, note = "⚪", fmtTimeShort(it.ArrivalTime), "đã rời kho"
		case gone:
			icon, note = "⚪", "không còn trong danh sách GHN"
		case in:
			icon, at, note = "🟠", fmtTimeShort(it.ArrivalTime), "trong kho"
		default:
			if eta, ok := parseISO(it.ExpectedArrivalTime); ok {
				switch d := int(eta.Sub(now).Round(time.Minute).Minutes()); {
				case d < 0:
					note = "trễ " + gapShort(-d)
				case d <= 1:
					note = "sắp tới"
				default:
					note = "còn " + gapShort(d)
				}
			}
		}
		p := []string{icon + " " + at, name(it)}
		if note != "" {
			p = append(p, note)
		}
		switch n := totalPkg(it.WillDropOff); {
		case a.Pkg && !o.NoPkg:
			p = append(p, pkgShort(it.WillDropOff))
		case !a.Pkg && !a.Driver && !a.Phone && !a.Plate && n > 0: // hỏi chung: có kiện thì ghi
			p = append(p, pkgShort(it.WillDropOff))
		}
		if a.Driver || a.Phone {
			switch {
			case blank(it.DriverName):
				p = append(p, "chưa gán tài xế")
			case o.Phone && !blank(it.DriverPhone):
				p = append(p, esc(strings.TrimSpace(it.DriverName))+" "+phoneLink(it.DriverPhone))
			default:
				p = append(p, esc(strings.TrimSpace(it.DriverName)))
			}
		}
		if a.Plate {
			if blank(it.VehiclePlate) {
				p = append(p, "chưa gán biển số")
			} else {
				p = append(p, xePlateText(it))
			}
		}
		rows = append(rows, strings.Join(p, " · "))
	}
	return strings.Join(rows, "\n")
}

// staleNote: số liệu quét đã lâu → ghi rõ giờ quét.
func staleNote(s snapshot, now time.Time) string {
	if now.Sub(s.At) > 15*time.Minute {
		return "\n<i>(Số liệu lúc " + s.At.Format("15:04") + ")</i>" + gapNote(s)
	}
	return gapNote(s)
}

var digitRunRe = regexp.MustCompile(`\d+`)

// xeSaysTrue: câu AI nói lại có giữ đúng số liệu không — mọi dãy số trong câu phải có trong số liệu gốc,
// các chữ bắt buộc (tên tài xế, biển số…) phải còn nguyên, không dài quá.
// Giờ phải khớp nguyên cụm: xe tới 00:20 mà nói 20:00 thì từng con số vẫn có trong số liệu.
func xeSaysTrue(ans, facts string, must []string) bool {
	ans = strings.TrimSpace(ans)
	if ans == "" || len([]rune(ans)) > xeAIMaxRunes {
		return false
	}
	have := map[string]bool{}
	for _, d := range digitRunRe.FindAllString(facts, -1) {
		have[d] = true
	}
	for _, d := range digitRunRe.FindAllString(ans, -1) {
		if !have[d] {
			return false
		}
	}
	if len(ungroundedClocks(ans, facts)) > 0 {
		return false
	}
	for _, m := range must {
		if m = strings.TrimSpace(m); m != "" && !strings.Contains(ans, m) {
			return false
		}
	}
	return true
}

// xeMust: những chữ câu trả lời buộc phải giữ nguyên (tuyến, tên tài xế, SĐT, biển số — tùy mục được hỏi).
func xeMust(a xeAsk, list []Transport, phoneOK bool) []string {
	var m []string
	for _, it := range list {
		if r := routeName(it); r != "-" {
			m = append(m, r)
		}
		if (a.Driver || a.Phone) && !blank(it.DriverName) {
			m = append(m, strings.TrimSpace(it.DriverName))
			if phoneOK && !blank(it.DriverPhone) {
				m = append(m, strings.TrimSpace(it.DriverPhone))
			}
		}
		if a.Plate && !blank(it.VehiclePlate) {
			m = append(m, strings.TrimSpace(it.VehiclePlate))
		}
	}
	return m
}

// xePhraseReq: lời nhờ AI nói lại câu trả lời cho tự nhiên, đúng giọng đã cài.
func xePhraseReq(cfg Config, facts, asker, q string) aiRequest {
	sys := "Em là trợ lý của kho, đang trả lời anh em trong nhóm về tình hình xe.\n" + tonePrompt(cfg) + "\n" +
		"VIỆC CẦN LÀM: nói lại phần [SỐ LIỆU] thành câu trả lời tự nhiên như người trong kho nhắn cho nhau, 1–3 câu ngắn " +
		"(nhiều xe thì mỗi xe 1 dòng ngắn). GIỮ NGUYÊN TUYỆT ĐỐI mọi con số, giờ, tên tuyến, mã xe, tên tài xế, số điện thoại, biển số — " +
		"viết bằng chữ số y như số liệu, không làm tròn, không tự tính thêm, không thêm thông tin ngoài số liệu. " +
		"Trả lời đúng điều được hỏi, không chào dài, không hỏi lại, không dùng markdown, không gạch đầu dòng bằng dấu *."
	sys += styleNote()
	p := "[SỐ LIỆU — đúng tuyệt đối]\n" + facts + "\n\n[NGƯỜI HỎI] " + callName(asker) + "\n[CÂU HỎI] " + q
	return aiRequest{System: sys, Prompt: p, Short: p, MaxToken: xeAITokens, Fast: true}
}

// xeLeadRule: nhiều xe thì AI chỉ viết câu mở đầu, bảng từng xe bot tự ghép ngay bên dưới.
const xeLeadRule = "\nRIÊNG LẦN NÀY: chỉ viết 1 hoặc 2 câu mở đầu như đang trò chuyện, nói ý chính người hỏi cần (mấy xe, tổng kiện, xe gần nhất " +
	"khi nào tới, có gì đáng để ý). KHÔNG liệt kê từng xe, KHÔNG xuống dòng: bảng từng xe đã có sẵn ngay bên dưới câu của em."

// xePhrase: nhờ AI nói lại; trả "" nếu AI lỗi, chậm quá hạn, hoặc nói sai số liệu.
func xePhrase(cfg Config, natural string, must []string, asker, q string, now time.Time) string {
	return xePhraseWith(cfg, natural, must, asker, q, false, now)
}

// xePhraseLead: AI viết câu mở đầu cho nhóm nhiều xe (số liệu = câu mở đầu tự ghép + bảng); có xuống dòng là đã liệt kê → bỏ.
func xePhraseLead(cfg Config, lead, rows, asker, q string, now time.Time) string {
	said := xePhraseWith(cfg, lead+"\n"+rows, nil, asker, q, true, now)
	if strings.Contains(said, "\n") {
		return ""
	}
	return said
}

func xePhraseWith(cfg Config, natural string, must []string, asker, q string, leadOnly bool, now time.Time) string {
	facts := htmlToPlain(natural)
	req := xePhraseReq(cfg, facts, asker, q)
	if leadOnly {
		req.System += xeLeadRule
	}
	ch := make(chan string, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logf("[ai] LỖI LẠ khi nói lại tình hình xe (đã chặn): %v", r)
				ch <- ""
			}
		}()
		ans, _, err := aiAnswer(cfg, req, q, "", now)
		if err != nil {
			ans = ""
		}
		ch <- ans
	}()
	var ans string
	select {
	case ans = <-ch:
	case <-time.After(xeAITimeout):
		logf("[ai] Nói lại tình hình xe quá %v → dùng câu tự ghép", xeAITimeout)
		return ""
	}
	ans = strings.TrimSpace(strings.ReplaceAll(ans, "**", ""))
	if !xeSaysTrue(ans, facts, must) {
		if ans != "" {
			logf("[ai] Câu nói lại lệch số liệu → dùng câu tự ghép")
		}
		return ""
	}
	return ans
}

// xeLinkPhones: SĐT tài xế trong câu (đã esc) → bấm gọi được.
func xeLinkPhones(html string, list []Transport) string {
	done := map[string]bool{}
	for _, it := range list {
		p := strings.TrimSpace(it.DriverPhone)
		if blank(p) || done[p] {
			continue
		}
		done[p] = true
		html = strings.ReplaceAll(html, esc(p), phoneLink(p))
	}
	return html
}

// xeHistOf: nhận định theo lịch sử cho ca được hỏi (rỗng = không hỏi theo ca / chưa đủ ngày để so).
func xeHistOf(cfg Config, sel xeSel, now time.Time) xeHist {
	segs := surgeSegs(cfg)
	if sel.Ca < 1 || sel.Ca > len(segs) || len(sel.List) == 0 {
		return xeHist{}
	}
	seg := segs[sel.Ca-1]
	today, past := totalPkg(sumPkg(sel.List)), pastShiftKien(seg, now)
	return shiftHist(today, past, seg.End > seg.Start && now.Hour()*60+now.Minute() < seg.End)
}

// shiftHist: thuần. Ca chưa hết mà số kiện còn ít hơn mọi ngày → không nói «ít hơn X%» (xe còn tới / chưa quét),
// chỉ nêu mức thường ngày. Chưa có kiện nào → không so.
const shiftNotDone = "ca chưa hết nên còn có thể thêm"

func shiftHist(today int, past []int, ongoing bool) xeHist {
	usual, ok := usualKien(past)
	if !ok || today <= 0 {
		if ok && ongoing {
			return xeHist{Cmp: fmt.Sprintf("mức thường ngày của ca này là khoảng %d kiện", usual), Rate: shiftNotDone}
		}
		return xeHist{}
	}
	if ongoing && today < usual {
		return xeHist{Cmp: fmt.Sprintf("mức thường ngày của ca này là khoảng %d kiện", usual), Rate: shiftNotDone}
	}
	h := xeHist{Cmp: shiftCompare(today, past), Rate: shiftRate(today, past)}
	if ongoing && h.Cmp != "" { // ca chưa hết giờ thì còn có thể thêm xe → nói rõ là số tính tới lúc này
		h.Cmp = "tính tới giờ thì " + h.Cmp
	}
	return h
}

// lostLine: thuần — xe của ca được hỏi đã mất khỏi danh sách GHN. "" = không có.
func lostLine(sel xeSel) string {
	if len(sel.Lost) == 0 {
		return ""
	}
	var l []string
	for i, it := range sel.Lost {
		if i >= xeListMax {
			l = append(l, fmt.Sprintf("và %d xe khác", len(sel.Lost)-i))
			break
		}
		l = append(l, "<b>"+esc(routeName(it))+"</b> ("+fmtTimeShort(it.ExpectedArrivalTime)+")")
	}
	return "\n❌ " + strings.Join(l, ", ") + " đã mất khỏi danh sách GHN."
}

const (
	offAfter = 60 // phút từ đầu ca mà vẫn không có xe nào → ca đó off (chủ app dặn: quá 12h là ca 2 off)
	offFresh = 30 // lần quét gần nhất phải sau đầu ca ít nhất bấy nhiêu phút mới dám nói off
)

// shiftOff: thuần — ca này hôm nay off: đã qua đầu ca offAfter phút, không có xe nào vào hay sắp tới, số liệu đủ và còn mới.
func shiftOff(segs []surgeSeg, i int, s snapshot, now time.Time) bool {
	if i < 0 || i >= len(segs) || s.Gap.any() || dayKey(s.At) != dayKey(now) {
		return false
	}
	min := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	if min(now) < segs[i].Start+offAfter || min(s.At) < segs[i].Start+offFresh {
		return false
	}
	have, _ := shiftTrucks(segs, i, s, now)
	return len(have) == 0
}

// shiftTrucks: thuần — xe của 1 ca: have = đã vào kho hoặc sắp tới, lost = mất khỏi danh sách GHN trước khi tới.
func shiftTrucks(segs []surgeSeg, i int, s snapshot, now time.Time) (have, lost []Transport) {
	for _, l := range [][]Transport{s.Arr, s.Up, s.Gone} {
		for _, it := range l {
			if segOf(segs, it, now) != i || inList(have, it) || inList(lost, it) {
				continue
			}
			if blank(it.ArrivalTime) && inList(s.Gone, it) && !inList(s.Up, it) && !inList(s.Arr, it) {
				lost = append(lost, it)
			} else {
				have = append(have, it)
			}
		}
	}
	return have, lost
}

func inList(l []Transport, it Transport) bool {
	for _, x := range l {
		if x.PartnerTransportationCode == it.PartnerTransportationCode {
			return true
		}
	}
	return false
}

// offAIText: cho AI biết ca nào hôm nay off, khỏi tự suy.
func offAIText(cfg Config, s snapshot, now time.Time) string {
	segs, b := surgeSegs(cfg), ""
	for i, seg := range segs {
		if shiftOff(segs, i, s, now) {
			b += seg.Name + " hôm nay OFF (quá đầu ca 1 tiếng mà không có xe nào). Ai hỏi thì nói thẳng là off, không vòng vo.\n"
		}
	}
	return b
}

// nextTruck: thuần — «Xe kế tiếp: MT_HU_01, dự kiến 19:30 (ca 3).»; không còn xe nào → "".
func nextTruck(segs []surgeSeg, ca int, s snapshot, now time.Time) string {
	up := sortedByETA(s.Up)
	if len(up) == 0 {
		return ""
	}
	next := up[0]
	when := fmtTimeShort(next.ExpectedArrivalTime)
	if t, ok := parseISO(next.ExpectedArrivalTime); ok && dayKey(t.Local()) != dayKey(now) {
		when = fmtTime(next.ExpectedArrivalTime)
	}
	out := "Xe kế tiếp: <b>" + esc(routeName(next)) + "</b>, dự kiến " + when
	if i := segOf(segs, next, now); i >= 0 && i != ca {
		out += " (" + segs[i].Name + ")"
	}
	return out + "."
}

// xeEmptyShift: ca được hỏi không có xe nào → nói thẳng «off» hay «chưa có», kèm xe kế tiếp.
// Không phải trường hợp này → "".
func xeEmptyShift(cfg Config, sel xeSel, s snapshot, now time.Time) string {
	segs := surgeSegs(cfg)
	if sel.Ca < 1 || sel.Ca > len(segs) || len(sel.List) > 0 {
		return ""
	}
	seg := segs[sel.Ca-1]
	var out string
	switch m := now.Hour()*60 + now.Minute(); {
	case shiftOff(segs, sel.Ca-1, s, now) && sel.AskOff:
		out = "Dạ đúng, " + seg.Name + " hôm nay <b>off</b>, không có xe."
	case shiftOff(segs, sel.Ca-1, s, now):
		out = "Dạ, " + seg.Name + " hôm nay <b>off</b>, không có xe."
	case seg.End > seg.Start && m < seg.End: // ca chưa hết → còn có thể có xe
		out = "Dạ, " + seg.label() + " chưa có xe nào."
		if at := seg.Start + offAfter; sel.AskOff && m < at {
			out += fmt.Sprintf(" Tới %02d:%02d mà vẫn chưa có thì mới tính là off.", at/60, at%60)
		}
	default:
		out = "Dạ, " + seg.label() + " không có xe nào."
	}
	if next := nextTruck(segs, sel.Ca-1, s, now); next != "" {
		out += " " + next
	} else if len(s.Arr) > 0 {
		out += fmt.Sprintf(" Hiện trong kho đang có <b>%d</b> xe.", len(s.Arr))
	}
	return out
}
