package main

// Hỏi tiếp theo mạch: vừa hỏi về 1–3 xe, vài phút sau hỏi "ai lái?", "mấy kiện?" mà không nhắc lại xe nào
// → hiểu là vẫn hỏi về (các) xe đó. Lõi thuần: xeFollowUp. Trí nhớ theo từng chat, tự hết hạn.

import (
	"strings"
	"sync"
	"time"
)

const (
	xeCtxTTL      = 5 * time.Minute // nhớ xe vừa nhắc trong bấy lâu
	xeCtxMaxXe    = 3               // chỉ nhớ khi câu trước nói về ít xe
	xeCtxMaxRunes = 40              // câu hỏi tiếp phải ngắn
)

type xeCtx struct {
	Codes []string
	At    time.Time
}

var (
	xeCtxMu  sync.Mutex
	xeCtxMap = map[string]xeCtx{}
)

// xeRemember: ghi lại (các) xe vừa trả lời trong chat này.
func xeRemember(chat string, sel xeSel, now time.Time) {
	xeCtxMu.Lock()
	defer xeCtxMu.Unlock()
	for k, c := range xeCtxMap { // dọn mục hết hạn
		if now.Sub(c.At) > xeCtxTTL {
			delete(xeCtxMap, k)
		}
	}
	if n := len(sel.List); n == 0 || n > xeCtxMaxXe {
		delete(xeCtxMap, chat)
		return
	}
	c := xeCtx{At: now}
	for _, it := range sel.List {
		c.Codes = append(c.Codes, it.PartnerTransportationCode)
	}
	xeCtxMap[chat] = c
}

// xeRecall: mã các xe vừa nhắc trong chat này (nil = không có / đã quá hạn).
func xeRecall(chat string, now time.Time) []string {
	xeCtxMu.Lock()
	defer xeCtxMu.Unlock()
	c, ok := xeCtxMap[chat]
	if !ok || now.Sub(c.At) > xeCtxTTL {
		return nil
	}
	return append([]string{}, c.Codes...)
}

// xeCtxWide: câu hỏi rộng (mọi xe) → không coi là hỏi tiếp về xe vừa nhắc.
var xeCtxWide = []string{" xe nao", " cac xe", " tat ca", " may xe", " bao nhieu xe", " nhung xe", " xe khac", " con xe"}

// xeFollowUp: câu hỏi ngắn, không chỉ rõ xe, ngay sau câu về xe → trả lời về (các) xe vừa nhắc.
func xeFollowUp(q string, a xeAsk, sel xeSel, codes []string, s snapshot) (xeSel, bool) {
	if len(codes) == 0 || sel.Named || !a.any() || len([]rune(strings.TrimSpace(q))) > xeCtxMaxRunes {
		return sel, false
	}
	f := " " + foldVi(q) + " "
	if hasAnyFold(f, xeCtxWide...) {
		return sel, false
	}
	// chỉ hỏi giờ thì phải rõ là giờ xe ("tới chưa", "trễ không") — tránh "khi nào nghỉ"
	if !a.Driver && !a.Phone && !a.Plate && !a.Pkg && !a.Handover && !hasAnyFold(f, " toi", " den", " ve ", " vao ", " tre", " bao lau") {
		return sel, false
	}
	want := map[string]bool{}
	for _, c := range codes {
		want[c] = true
	}
	out := xeSel{InKho: sel.InKho, Gone: sel.Gone, Named: true}
	for _, l := range [][]Transport{s.Gone, s.Arr, sortedByETA(s.Up)} {
		for _, it := range l {
			if want[it.PartnerTransportationCode] {
				out.List = append(out.List, it)
			}
		}
	}
	return out, len(out.List) > 0
}
