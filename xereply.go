package main

import (
	"strings"
	"time"
)

// Gửi câu trả lời về xe: câu tự ghép từ số liệu, nhờ AI nói lại cho tự nhiên khi được (đã kiểm số).

// answerXe: trả lời câu hỏi tình hình xe. Có AI (và chưa hỏi dồn dập) thì nhờ AI nói lại cho tự nhiên;
// AI lỗi / chậm / lệch số → dùng câu tự ghép từ số liệu.
func answerXe(cfg Config, t chatTarget, m *tgIncoming, q string, a xeAsk, sel xeSel, s snapshot, phoneOK bool, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			logf("[ai] LỖI LẠ khi trả lời tình hình xe (đã chặn): %v", r)
		}
	}()
	xeRemember(t.chat, sel, now)
	hist := xeHistOf(cfg, sel, now)
	html := xeNatural(a, sel, phoneOK, cfg.reactHot(), hist, now)
	e := xeEmptyShift(cfg, sel, s, now)
	if e != "" { // ca không có xe → nói rõ, kèm xe sắp đến gần nhất
		html = e
	}
	// có mức thường ngày của ca: để nguyên câu tự ghép, AI từng nói lại thành «còn 81 kiện có thể xếp thêm»
	switch {
	case e != "" || hist.Cmp != "" || len(sel.List) == 0:
	case len(sel.List) == 1: // 1 xe: AI nói lại cả câu
		html = xeSay(cfg, t, m, q, html, xeMust(a, sel.List, phoneOK), sel.List, now)
	default: // nhiều xe: AI chỉ viết câu mở đầu, bảng gọn bên dưới giữ nguyên
		if lead, rows, ok := strings.Cut(html, "\n"); ok {
			if said := xeSayLead(cfg, t, m, q, lead, rows, now); said != "" {
				html = said + "\n" + rows
			}
		}
	}
	if sel.AskOff && len(sel.List) > 0 {
		html = "Không off đâu anh em ơi. " + html
	}
	html += carAnswer(freshCfg(cfg), a, sel, now) + guessLine(a, sel, habits().Hs, now) + lostLine(sel) + staleNote(s, now)
	chatAdd(t.chat, chatLine{Name: "🤖 Bot", Text: clip(htmlToPlain(html), 300), Bot: true}, now)
	aiReply(cfg, t, m.MessageID, html)
}

// xeSay: nhờ AI nói lại câu tự ghép cho tự nhiên (đang bật AI, chưa tắt trong cài đặt, người hỏi không hỏi dồn dập).
// Không được / AI lệch số liệu → trả lại nguyên câu tự ghép.
func xeSay(cfg Config, t chatTarget, m *tgIncoming, q, html string, must []string, phones []Transport, now time.Time) string {
	if !cfg.AIEnabled || cfg.XePlain || aiRate(rawIDString(m.From.ID), now) != 0 {
		return html
	}
	stop := aiTyping(cfg, t)
	said := xePhrase(cfg, html, must, m.From.display(), q, now)
	close(stop)
	if said == "" {
		return html
	}
	return xeLinkPhones(esc(scrubAnswer(fixReplyStart(said), m.From)), phones)
}

// xeSayLead: nhờ AI viết câu mở đầu cho nhóm nhiều xe. Không được → "" (dùng câu tự ghép).
func xeSayLead(cfg Config, t chatTarget, m *tgIncoming, q, lead, rows string, now time.Time) string {
	if !cfg.AIEnabled || cfg.XePlain || aiRate(rawIDString(m.From.ID), now) != 0 {
		return ""
	}
	stop := aiTyping(cfg, t)
	said := xePhraseLead(cfg, lead, rows, m.From.display(), q, now)
	close(stop)
	if said == "" {
		return ""
	}
	return esc(scrubAnswer(fixReplyStart(said), m.From))
}

// answerPast: trả lời câu hỏi về số xe / số kiện của ngày đã qua (từ lịch sử ca).
func answerPast(cfg Config, t chatTarget, m *tgIncoming, q, html string, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			logf("[ai] LỖI LẠ khi trả lời số liệu ngày cũ (đã chặn): %v", r)
		}
	}()
	html = xeSay(cfg, t, m, q, html, nil, nil, now)
	chatAdd(t.chat, chatLine{Name: "🤖 Bot", Text: clip(htmlToPlain(html), 300), Bot: true}, now)
	aiReply(cfg, t, m.MessageID, html)
}
