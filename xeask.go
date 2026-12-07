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
)

var (
	xeExpectMu sync.Mutex
	xeExpect   = map[string]time.Time{} // chat|người → lúc bot hỏi lại
)

func xeExpectKey(chat, uid string) string { return chat + "|" + uid }

// xeExpectSet: bot vừa hỏi lại người này → chờ câu trả lời.
func xeExpectSet(chat, uid string, now time.Time) {
	xeExpectMu.Lock()
	defer xeExpectMu.Unlock()
	for k, at := range xeExpect {
		if now.Sub(at) > xeExpectTTL {
			delete(xeExpect, k)
		}
	}
	xeExpect[xeExpectKey(chat, uid)] = now
}

// xeExpectTake: người này có đang được bot hỏi lại không (lấy xong là hết chờ).
func xeExpectTake(chat, uid string, now time.Time) bool {
	xeExpectMu.Lock()
	defer xeExpectMu.Unlock()
	at, ok := xeExpect[xeExpectKey(chat, uid)]
	delete(xeExpect, xeExpectKey(chat, uid))
	return ok && now.Sub(at) <= xeExpectTTL
}

// xeLoose: hiểu rộng tay câu trả lời sau khi bot hỏi lại / phần sau lệnh /xe:
// chỉ nêu xe ("MT", "ca 2") → cho tổng quan giờ + kiện; chỉ nêu mục ("tài xế") → mọi xe đang có.
func xeLoose(a xeAsk, sel xeSel, ok bool) (xeAsk, bool) {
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
func xeAskBack(s snapshot, miss string, now time.Time) string {
	if s.At.IsZero() {
		return "Dạ, em chưa quét được lần nào từ lúc bật, anh chờ em chút rồi hỏi lại nha."
	}
	up := sortedByETA(s.Up)
	var b strings.Builder
	if miss != "" {
		b.WriteString("Dạ, em chưa thấy xe nào khớp «" + esc(clip(miss, 40)) + "». ")
	} else {
		b.WriteString("Dạ, ")
	}
	if len(s.Arr)+len(up) == 0 {
		b.WriteString(upperFirstIf(miss != "", "hiện không có xe nào trong kho hay sắp đến."))
		if len(s.Gone) > 0 {
			b.WriteString(fmt.Sprintf(" Hôm nay đã có <b>%d</b> xe rời kho — anh muốn hỏi xe nào trong đó không ạ?", len(s.Gone)))
		}
		return b.String()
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
	b.WriteString("\nAnh muốn hỏi xe nào, chuyện gì ạ — giờ tới, số kiện hay tài xế? Anh bấm nút, hoặc nhắn luôn kiểu «ca 2 thế nào», «xe MT ai lái».")
	return b.String()
}

func upperFirstIf(cond bool, s string) string {
	if cond {
		return upperFirst(s)
	}
	return s
}

// xeAskButtons: nút hỏi nhanh dưới câu hỏi lại.
func xeAskButtons(cfg Config, s snapshot) map[string]interface{} {
	var rows [][]btn
	var r1 []btn
	if len(s.Arr) > 0 {
		r1 = append(r1, btn{"🟠 Trong kho", xeAskPrefix + "kho"})
	}
	if len(s.Up) > 0 {
		r1 = append(r1, btn{"🕐 Sắp đến", xeAskPrefix + "up"}, btn{"⏭ Xe tiếp theo", xeAskPrefix + "next"})
	}
	if len(r1) > 0 {
		rows = append(rows, r1)
	}
	var r2 []btn
	for i, seg := range surgeSegs(cfg) {
		r2 = append(r2, btn{upperFirst(seg.Name), xeAskPrefix + "ca:" + strconv.Itoa(i+1)})
	}
	if len(r2) > 0 {
		rows = append(rows, r2)
	}
	rows = append(rows, []btn{{"📋 Xem hết", xeAskPrefix + "all"}})
	return kb(rows...)
}

// xeQuickQ: nút bấm → câu hỏi tương ứng ("" = nút lạ; "*" = xem hết bảng).
func xeQuickQ(data string) string {
	switch d := strings.TrimPrefix(data, xeAskPrefix); {
	case d == "kho":
		return "xe trong kho mấy kiện, tới lúc nào"
	case d == "up":
		return "xe sắp đến mấy kiện, khi nào tới"
	case d == "next":
		return "xe tiếp theo khi nào tới, mấy kiện, tài xế là ai"
	case d == "all":
		return "*"
	case strings.HasPrefix(d, "ca:"):
		if n, err := strconv.Atoi(strings.TrimPrefix(d, "ca:")); err == nil && n >= 1 && n <= 9 {
			return "xe ca " + strconv.Itoa(n) + " thế nào"
		}
	}
	return ""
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
	if a, ok = xeLoose(a, sel, ok); !ok {
		return xeAskBack(s, "", now)
	}
	return xeNatural(a, sel, phoneOK, cfg.reactHot(), xeHistOf(cfg, sel, now), now) + staleNote(s, now)
}

// handleXeCmd: lệnh /xe [câu hỏi].
func handleXeCmd(cfg Config, m *tgIncoming, args []string, now time.Time) {
	chatID := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	s := getSnapshot()
	arg := strings.TrimSpace(strings.Join(args, " "))
	phoneOK := allowedChat(cfg, chatID)
	if arg != "" && !s.At.IsZero() {
		q := applyDict(arg, loadDict())
		if !strings.Contains(" "+foldVi(q)+" ", " xe ") {
			q = "xe " + q
		}
		a, sel, ok := xeMatch(cfg, q, s, now)
		if a, ok = xeLoose(a, sel, ok); ok && (sel.Named || a.any()) {
			aiWG.Add(1)
			go func() {
				defer aiWG.Done()
				answerXe(cfg, t, m, q, a, sel, s, phoneOK, now)
			}()
			return
		}
		if ph := unknownXePhrase(q); ph != "" && m.From != nil {
			noteNeed(ph, "/xe "+arg, m.From.display(), now)
		}
	}
	p := tgSendParams(t.chat, t.thread, xeAskBack(s, arg, now), true) // trả lời lệnh: không chuông
	p["reply_parameters"] = map[string]interface{}{"message_id": m.MessageID, "allow_sending_without_reply": true}
	if !s.At.IsZero() && len(s.Arr)+len(s.Up)+len(s.Gone) > 0 {
		p["reply_markup"] = xeAskButtons(cfg, s)
		if m.From != nil {
			xeExpectSet(chatID, rawIDString(m.From.ID), now)
		}
	}
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[xe] Gửi câu hỏi lại lỗi: %v", err)
	}
}
