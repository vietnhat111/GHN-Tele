package main

// 💬 Ngữ cảnh tin được trả lời: anh em trả lời vào 1 tin ("Theo bot" dưới tin con số may mắn) → AI phải biết tin đó nói gì,
// hiểu câu ngắn là phản hồi tin đó — không tự kể tình hình xe. Lõi thuần: replyContext.

import "strings"

const replyCtxMax = 400 // trích tin được trả lời dài tối đa (ký tự)

// replyContext: khối ngữ cảnh đưa AI ("" = không trả lời tin nào / tin không có chữ).
// fromBot: tin được trả lời là tin của chính bot. who: tên người viết tin đó (khi không phải bot).
func replyContext(text string, fromBot bool, who string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	if fromBot {
		return "[ĐANG TRẢ LỜI TIN CỦA CHÍNH EM (bot) vừa gửi: «" + clip(text, replyCtxMax) + "»]\n" +
			"Câu dưới là phản hồi / hỏi tiếp về đúng tin đó. Câu ngắn kiểu «theo bot», «ok», «hay đó», «thiệt không» là đáp lại tin đó: " +
			"trả lời ngắn, nối tiếp đúng chủ đề tin đó. KHÔNG tự kể tình hình xe / danh sách xe nếu tin đó và câu hỏi không nói về xe.\n"
	}
	if who == "" {
		who = "một người trong nhóm"
	}
	return "[ĐANG TRẢ LỜI TIN CỦA " + who + ": «" + clip(text, replyCtxMax) + "»] — hiểu câu hỏi theo ngữ cảnh tin này.\n"
}

// repliedText: chữ của tin đang được trả lời.
func repliedText(m *tgIncoming) string {
	if m == nil || m.ReplyTo == nil {
		return ""
	}
	return strings.TrimSpace(m.ReplyTo.Text + " " + m.ReplyTo.Caption)
}

// replyContextOf: ngữ cảnh từ tin Telegram đang được trả lời.
func replyContextOf(m *tgIncoming) string {
	if m == nil || m.ReplyTo == nil {
		return ""
	}
	r := m.ReplyTo
	id, _ := botIdentity()
	fromBot := r.From != nil && id != "" && rawIDString(r.From.ID) == id
	who := ""
	if r.From != nil && !fromBot {
		who = friendlyName(r.From.display())
	}
	return replyContext(r.Text+" "+r.Caption, fromBot, who)
}
