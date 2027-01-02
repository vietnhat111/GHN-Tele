package main

// ❓ Gõ lệnh /xe: bot hiểu là đang hỏi về xe và HỎI LẠI cho rõ (kèm nút bấm nhanh), thay vì đổ cả bảng.
//   /xe            → tóm tắt 1 câu + "anh muốn hỏi xe nào, chuyện gì?" + nút: Trong kho / Sắp đến / Ca 1… / Xem hết
//   /xe MT ai lái  → trả lời luôn bằng lời thường (như hỏi "bot ơi xe MT ai lái")
//   /xe zzz        → không khớp xe nào → kể các xe đang có rồi hỏi lại
// Sau khi bot hỏi lại, tin kế tiếp của người đó (trong 3 phút) được hiểu là câu trả lời — không cần gọi "bot ơi".
// Lõi thuần: xeAskBack, xeLoose, xeQuickQ.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	xeExpectTTL      = 3 * time.Minute // chờ người hỏi nói rõ trong bấy lâu
	xeExpectMaxRunes = 60              // câu trả lời lại dài hơn mức này → coi như chuyện khác
	xeAskPrefix      = "xq:"           // tiền tố dữ liệu nút hỏi nhanh
	xeAskNames       = 4               // kể tên tối đa bấy nhiêu xe khi hỏi lại
	xeAskCarMax      = 6               // số nút chọn từng xe tối đa
	xeAskCarPerRow   = 2
	tgCallbackMax    = 64 // Telegram giới hạn dữ liệu nút 64 byte
)

// Chủ đề của lệnh: /xe (chung) · /kien (số kiện) · /taixe (tài xế) · /caxe (theo ca).
const (
	topicAll    = "g"
	topicBrief  = "b"   // nút dưới bảng gọn của /xe trơn
	xeBriefBack = "sum" // nút về bảng gọn
	topicKien   = "k"
	topicDriver = "t"
	topicCa     = "c"
)

// xeCmdTopic: lệnh nào → chủ đề nào.
var xeCmdTopic = map[string]string{"xe": topicAll, "kien": topicKien, "taixe": topicDriver, "caxe": topicCa}

// topicAsk: chủ đề → mục cần trả lời khi người hỏi không nói rõ.
func topicAsk(topic string) xeAsk {
	switch topic {
	case topicKien:
		return xeAsk{Pkg: true, Rate: true}
	case topicDriver:
		return xeAsk{Driver: true, Phone: true}
	}
	return xeAsk{}
}

// topicSuffix: phần thêm vào câu hỏi để bot hiểu đúng chủ đề.
func topicSuffix(topic string) string {
	switch topic {
	case topicKien:
		return " mấy kiện, nhiều không"
	case topicDriver:
		return " tài xế là ai"
	}
	return ""
}

type xeWait struct {
	At    time.Time
	Topic string
}

var (
	xeExpectMu sync.Mutex
	xeExpect   = map[string]xeWait{} // chat|người → bot đang hỏi lại chuyện gì
)

func xeExpectKey(chat, uid string) string { return chat + "|" + uid }

// xeExpectSet: bot vừa hỏi lại người này → chờ câu trả lời.
func xeExpectSet(chat, uid, topic string, now time.Time) {
	xeExpectMu.Lock()
	defer xeExpectMu.Unlock()
	for k, w := range xeExpect {
		if now.Sub(w.At) > xeExpectTTL {
			delete(xeExpect, k)
		}
	}
	xeExpect[xeExpectKey(chat, uid)] = xeWait{At: now, Topic: topic}
}

// xeExpectTake: người này có đang được bot hỏi lại không (lấy xong là hết chờ).
func xeExpectTake(chat, uid string, now time.Time) (topic string, ok bool) {
	xeExpectMu.Lock()
	defer xeExpectMu.Unlock()
	w, ok := xeExpect[xeExpectKey(chat, uid)]
	delete(xeExpect, xeExpectKey(chat, uid))
	return w.Topic, ok && now.Sub(w.At) <= xeExpectTTL
}

// xeLoose: hiểu rộng tay câu trả lời sau khi bot hỏi lại / phần sau lệnh /xe:
// chỉ nêu xe ("MT", "ca 2") → cho tổng quan giờ + kiện; chỉ nêu mục ("tài xế") → mọi xe đang có.
// topic: lệnh đã gõ (/kien, /taixe) → không nói rõ mục thì trả lời theo chủ đề đó.
func xeLoose(a xeAsk, sel xeSel, ok bool, topic string) (xeAsk, bool) {
	if ta := topicAsk(topic); ta.any() && !a.any() {
		return ta, sel.Named // "/kien" rồi nhắn "MT" → số kiện xe MT; nhắn chuyện khác → thôi
	}
	switch {
	case ok:
		return a, true
	case sel.Named && !a.any():
		a.Pkg, a.Time, a.Rate = true, true, sel.Label != ""
		return a, true
	case a.any():
		return a, true
	}
	return a, false
}

// xeAskBack: câu hỏi lại. miss = phần người dùng gõ mà không khớp xe nào ("" = gõ /xe trơn).
func xeAskBack(s snapshot, miss, topic string, now time.Time) string {
	if s.At.IsZero() {
		return "Dạ, em chưa quét được lần nào từ lúc bật, anh chờ em chút rồi hỏi lại nha."
	}
	return xeAskBackText(s, miss, topic, now) + gapNote(s)
}

func xeAskBackText(s snapshot, miss, topic string, now time.Time) string {
	up := sortedByETA(s.Up)
	var b strings.Builder
	if miss != "" {
		b.WriteString("Dạ, em chưa thấy xe nào khớp «" + esc(clip(miss, 40)) + "». ")
	} else {
		b.WriteString("Dạ, ")
	}
	if len(s.Arr)+len(up) == 0 {
		none := "hiện không có xe nào trong kho hay sắp đến."
		if s.Gap.any() {
			none = "em chưa thấy xe nào, nhưng số liệu chưa đủ."
		}
		b.WriteString(upperFirstIf(miss != "", none))
		if len(s.Gone) > 0 {
			b.WriteString(fmt.Sprintf(" Hôm nay đã có <b>%d</b> xe rời kho — anh muốn hỏi xe nào trong đó không ạ?", len(s.Gone)))
		}
		return b.String()
	}
	if miss == "" && (topic == topicAll || topic == "") { // /xe trơn → bảng gọn, mỗi xe 1 dòng (2.145.2)
		return xeBrief(s.Arr, up, now)
	}
	var parts []string
	if n := len(s.Arr); n > 0 {
		parts = append(parts, fmt.Sprintf("<b>%d</b> xe trong kho", n))
	}
	if n := len(up); n > 0 {
		p := fmt.Sprintf("<b>%d</b> xe sắp đến", n)
		if n == 1 {
			p += " (" + xeName(up[0]) + ", " + xeWhen(up[0], false, false, false, now) + ")"
		} else {
			p += " (gần nhất " + xeName(up[0]) + ", " + xeWhen(up[0], false, false, false, now) + ")"
		}
		parts = append(parts, p)
	}
	b.WriteString(upperFirstIf(miss != "", "hiện có "+strings.Join(parts, " và ")+"."))
	if miss != "" { // kể tên để người hỏi chọn
		var names []string
		for i, it := range append(append([]Transport{}, s.Arr...), up...) {
			if i >= xeAskNames {
				names = append(names, "…")
				break
			}
			names = append(names, xeName(it))
		}
		b.WriteString(" Đang có: " + strings.Join(names, ", ") + ".")
	}
	switch topic {
	case topicKien:
		if in, upc := totalPkg(sumPkg(s.Arr)), totalPkg(sumPkg(up)); in+upc > 0 {
			b.WriteString(fmt.Sprintf(" Trong kho cần nhận <b>%d</b> kiện, sắp đến <b>%d</b> kiện.", in, upc))
		}
		b.WriteString("\nAnh muốn xem số kiện xe nào, ca nào ạ? Anh bấm nút, hoặc nhắn luôn kiểu «MT», «ca 2», «19h30».")
	case topicDriver:
		b.WriteString("\nAnh cần tài xế xe nào ạ? Anh bấm nút, hoặc nhắn luôn kiểu «MT», «xe 19h30», «ca 2».")
	case topicCa:
		b.WriteString("\nAnh muốn xem ca nào ạ? Anh bấm nút, hoặc nhắn «ca 2», «ca tối», «ca này».")
	default:
		b.WriteString("\nAnh muốn hỏi xe nào, chuyện gì ạ — giờ tới, số kiện hay tài xế? Anh bấm nút, hoặc nhắn luôn kiểu «ca 2 thế nào», «xe MT ai lái».")
	}
	return b.String()
}

func upperFirstIf(cond bool, s string) string {
	if cond {
		return upperFirst(s)
	}
	return s
}

// xeAskButtons: nút hỏi nhanh dưới câu hỏi lại (dữ liệu nút: xq:<chủ đề>:<nhóm xe>).
func xeAskButtons(cfg Config, s snapshot, topic string) map[string]interface{} {
	pre := xeAskPrefix + topic + ":"
	var rows [][]btn
	if topic != topicCa {
		var r1 []btn
		if len(s.Arr) > 0 {
			r1 = append(r1, btn{"🟠 Trong kho", pre + "kho"})
		}
		if len(s.Up) > 0 {
			r1 = append(r1, btn{"🕐 Sắp đến", pre + "up"}, btn{"⏭ Xe tiếp theo", pre + "next"})
		}
		if len(r1) > 0 {
			rows = append(rows, r1)
		}
	}
	var r2 []btn
	for i, seg := range surgeSegs(cfg) {
		r2 = append(r2, btn{upperFirst(seg.Name), pre + "ca:" + strconv.Itoa(i+1)})
	}
	if len(r2) > 0 {
		rows = append(rows, r2)
	}
	if topic != topicCa { // mỗi xe đang có 1 nút (trong kho trước, rồi theo giờ đến)
		var row []btn
		for i, it := range append(append([]Transport{}, s.Arr...), sortedByETA(s.Up)...) {
			code := strings.TrimSpace(it.PartnerTransportationCode)
			if i >= xeAskCarMax || code == "" || len(pre)+2+len(code) > tgCallbackMax {
				continue
			}
			row = append(row, btn{"🚚 " + xeNameShort(it), pre + "x:" + code})
			if len(row) == xeAskCarPerRow {
				rows, row = append(rows, row), nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	rows = append(rows, []btn{{"📋 Xem hết", pre + "all"}})
	return kb(rows...)
}

// xeBriefButtons: nút dưới bảng gọn của /xe trơn: các ca + xem hết (back = thêm nút về bảng gọn). Bấm thì SỬA tin đang có.
func xeBriefButtons(cfg Config, back bool) map[string]interface{} {
	pre := xeAskPrefix + topicBrief + ":"
	var rows [][]btn
	var ca []btn
	for i, seg := range surgeSegs(cfg) {
		ca = append(ca, btn{upperFirst(seg.Name), pre + "ca:" + strconv.Itoa(i+1)})
	}
	if len(ca) > 0 {
		rows = append(rows, ca)
	}
	last := []btn{{"📋 Xem hết", pre + "all"}}
	if back {
		last = append([]btn{{"🚚 Tóm tắt", pre + xeBriefBack}}, last...)
	}
	return kb(append(rows, last)...)
}

// xeBriefPress: bấm nút dưới bảng gọn → sửa chính tin đó (nhóm đỡ trôi), giữ nút để bấm tiếp.
func xeBriefPress(cfg Config, cb *tgCallback, now time.Time) {
	var html string
	back := !strings.HasSuffix(cb.Data, ":"+xeBriefBack)
	if back {
		html = xeQuickAnswer(cfg, cb.Data, true, now)
	} else {
		html = xeAskBack(getSnapshot(), "", topicAll, now)
	}
	if html == "" {
		return
	}
	t := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	listEdit(cfg, t, int64(cb.Message.MessageID), html, xeBriefButtons(cfg, back))
}

// xeQuickQ: nút bấm → câu hỏi tương ứng ("" = nút lạ; "*" = xem hết bảng).
func xeQuickQ(data string) string {
	d := strings.TrimPrefix(data, xeAskPrefix)
	topic := topicAll
	if i := strings.IndexByte(d, ':'); i == 1 { // có chủ đề đứng trước
		topic, d = d[:1], d[2:]
	}
	who := ""
	switch {
	case d == "all":
		return "*"
	case d == "kho":
		who = "xe trong kho"
	case d == "up":
		who = "xe sắp đến"
	case d == "next":
		who = "xe tiếp theo"
	case strings.HasPrefix(d, "ca:"):
		if n, err := strconv.Atoi(strings.TrimPrefix(d, "ca:")); err == nil && n >= 1 && n <= 9 {
			who = "xe ca " + strconv.Itoa(n)
		}
	case strings.HasPrefix(d, "x:"): // 1 xe cụ thể theo mã chuyến
		if code := strings.TrimPrefix(d, "x:"); len(code) >= 4 {
			who = "xe " + code
			if topic == topicAll || topic == topicCa {
				return who + " khi nào tới, mấy kiện, tài xế là ai, biển số"
			}
		}
	}
	if who == "" {
		return ""
	}
	if sfx := topicSuffix(topic); sfx != "" {
		return who + sfx
	}
	switch d {
	case "kho":
		return who + " mấy kiện, tới lúc nào"
	case "up":
		return who + " mấy kiện, khi nào tới"
	case "next":
		return who + " khi nào tới, mấy kiện, tài xế là ai"
	}
	return who + " thế nào"
}

// xeQuickAnswer: câu trả lời (lời thường) cho 1 nút hỏi nhanh.
func xeQuickAnswer(cfg Config, data string, phoneOK bool, now time.Time) string {
	q := xeQuickQ(data)
	switch q {
	case "":
		return ""
	case "*":
		return statusXe(cfg, now)
	}
	s := getSnapshot()
	a, sel, ok := xeMatch(cfg, q, s, now)
	if a, ok = xeLoose(a, sel, ok, ""); !ok {
		return xeAskBack(s, "", topicAll, now)
	}
	if e := xeEmptyShift(cfg, sel, s, now); e != "" {
		return e + lostLine(sel) + staleNote(s, now)
	}
	return xeNatural(a, sel, phoneOK, cfg.reactHot(), xeHistOf(cfg, sel, now), now) + lostLine(sel) + staleNote(s, now)
}

// xeCmdQuestion: phần gõ sau lệnh → câu hỏi đầy đủ ("/kien MT" → "xe MT mấy kiện, nhiều không"; "/caxe 2" → "xe ca 2").
func xeCmdQuestion(arg, topic string) string {
	q := strings.TrimSpace(arg)
	if topic == topicCa && isDigits(q) {
		q = "ca " + q
	}
	if !strings.Contains(" "+foldVi(q)+" ", " xe ") {
		q = "xe " + q
	}
	if !parseXeAsk(q).any() { // người hỏi chưa nói rõ mục → thêm theo chủ đề của lệnh
		q += topicSuffix(topic)
	}
	return q
}

// handleXeCmd: lệnh /xe · /kien · /taixe · /caxe [câu hỏi]. Có câu hỏi thì trả lời bằng lời thường, không thì hỏi lại cho rõ.
func handleXeCmd(cfg Config, m *tgIncoming, args []string, topic string, now time.Time) {
	chatID := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	s := getSnapshot()
	arg := strings.TrimSpace(strings.Join(args, " "))
	phoneOK := allowedChat(cfg, chatID)
	if arg != "" && !s.At.IsZero() {
		q := xeCmdQuestion(applyDict(dialectVi(applyTaught(arg, loadDict())), loadDict()), topic)
		a, sel, ok := xeMatch(cfg, q, s, now)
		if a, ok = xeLoose(a, sel, ok, topic); ok && sel.Named {
			aiWG.Add(1)
			go func() {
				defer aiWG.Done()
				answerXe(cfg, t, m, q, a, sel, s, phoneOK, now)
			}()
			return
		}
		if ok && topic == topicAll && a.any() { // "/xe mấy kiện" → mọi xe đang có
			aiWG.Add(1)
			go func() {
				defer aiWG.Done()
				answerXe(cfg, t, m, q, a, sel, s, phoneOK, now)
			}()
			return
		}
		if ph := unknownXePhrase(q); ph != "" && m.From != nil {
			noteNeed(ph, "/"+cmdOfTopic(topic)+" "+arg, m.From.display(), now)
		}
	}
	p := tgSendParams(t.chat, t.thread, xeAskBack(s, arg, topic, now), true) // trả lời lệnh: không chuông
	p["reply_parameters"] = map[string]interface{}{"message_id": m.MessageID, "allow_sending_without_reply": true}
	if !s.At.IsZero() && len(s.Arr)+len(s.Up)+len(s.Gone) > 0 {
		p["reply_markup"] = xeAskButtons(cfg, s, topic)
		if arg == "" && topic == topicAll && len(s.Arr)+len(s.Up) > 0 { // bảng gọn: ít nút, bấm thì sửa tin
			p["reply_markup"] = xeBriefButtons(cfg, false)
		}
		if m.From != nil {
			xeExpectSet(chatID, rawIDString(m.From.ID), topic, now)
		}
	}
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[xe] Gửi câu hỏi lại lỗi: %v", err)
	}
}

func cmdOfTopic(topic string) string {
	for c, t := range xeCmdTopic {
		if t == topic {
			return c
		}
	}
	return "xe"
}

const xeBareMax = 8 // /xe trơn: kể tối đa bấy nhiêu xe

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

// xeBrief: thuần — bảng gọn của /xe trơn. Giờ đứng đầu dòng, tên tuyến (trùng tuyến mới kèm đuôi mã chuyến),
// còn bao lâu; số kiện chỉ ghi khi có, không xe nào có thì 1 dòng «Chưa có số kiện» thay cho «0 kiện» từng xe.
//
//	🚚 1 xe trong kho · 2 xe sắp đến
//	🟠 12:31 · QB_HU_01 · trong kho · 112 kiện
//	🔵 19:30 · MT_HU_01 · còn 7g35
func xeBrief(arr, up []Transport, now time.Time) string {
	var head []string
	if n := len(arr); n > 0 {
		head = append(head, fmt.Sprintf("<b>%d</b> xe trong kho", n))
	}
	if n := len(up); n > 0 {
		head = append(head, fmt.Sprintf("<b>%d</b> xe sắp đến", n))
	}
	routes := map[string]int{}
	for _, it := range append(append([]Transport{}, arr...), up...) {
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
	var b strings.Builder
	b.WriteString("🚚 " + strings.Join(head, " · "))
	n, pkgs := 0, 0
	line := func(it Transport, in bool) {
		k := totalPkg(sumPkg([]Transport{it}))
		pkgs += k
		if n >= xeBareMax {
			return
		}
		n++
		icon, at, note := "🔵", fmtTimeShort(it.ExpectedArrivalTime), ""
		if in {
			icon, at, note = "🟠", fmtTimeShort(it.ArrivalTime), "trong kho"
		} else if eta, ok := parseISO(it.ExpectedArrivalTime); ok {
			switch d := int(eta.Sub(now).Round(time.Minute).Minutes()); {
			case d < 0:
				note = "trễ " + gapShort(-d)
			case d <= 1:
				note = "sắp tới"
			default:
				note = "còn " + gapShort(d)
			}
		}
		b.WriteString("\n" + icon + " " + at + " · " + name(it))
		if note != "" {
			b.WriteString(" · " + note)
		}
		if k > 0 {
			b.WriteString(fmt.Sprintf(" · %d kiện", k))
		}
	}
	for _, it := range arr {
		line(it, true)
	}
	for _, it := range up {
		line(it, false)
	}
	if rest := len(arr) + len(up) - n; rest > 0 {
		b.WriteString(fmt.Sprintf("\n… và %d xe nữa (bấm «Xem hết»)", rest))
	}
	if pkgs == 0 {
		b.WriteString("\n<i>Chưa có số kiện.</i>")
	}
	return b.String()
}
