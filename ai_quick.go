package main

// Trả lời nhanh KHÔNG qua AI: những câu bot tự tính được từ số liệu của nó — lịch trực, tình hình xe,
// số liệu ngày cũ — và lời sửa "sai, phải là…". Chạy trước trợ lý AI; trả true là đã xử lý xong.

import "time"

// quickAnswer: loose/topic = người hỏi đang trả lời câu bot hỏi lại sau lệnh /xe, /kien… (hiểu rộng tay theo chủ đề đó).
func quickAnswer(cfg Config, t chatTarget, m *tgIncoming, q string, loose bool, topic string, now time.Time) bool {
	chatID := t.chat
	// hỏi tình hình xe (tài xế, số kiện, giờ đến…) → trả lời bằng lời thường, số lấy thẳng từ lần quét gần nhất
	phoneOK := chatID == cfg.TelegramChat || chatID == cfg.TelegramPersonal || chatID == cfg.TechChat
	if maybeCorrection(cfg, t, m, q, now) { // chủ app sửa câu bot trả lời sai → hỏi ghi sổ tay
		return true
	}
	qx := applyDict(q, loadDict())                           // hiểu cách anh em gọi xe / tuyến (📖 /day)
	if ans := trucAnswer(loadRoster(), qx, now); ans != "" { // "tối nay ai trực" → tính từ lịch xoay vòng, không để AI đếm ngày
		chatAdd(chatID, chatLine{Name: "🤖 Bot", Text: clip(htmlToPlain(ans), 300), Bot: true}, now)
		aiReply(cfg, t, m.MessageID, ans)
		return true
	}
	if past := xePast(cfg, qx, phoneOK, now); past != "" { // "hôm qua ca 2 bao nhiêu kiện" → lấy từ lịch sử ca
		aiWG.Add(1)
		go func() {
			defer aiWG.Done()
			answerPast(cfg, t, m, q, past, now)
		}()
		return true
	}
	snap := getSnapshot()
	if wantsLucky(qx, now) { // "cho anh số coi" → xin số may mắn, để AI đưa số (không trả lời tình hình xe)
		snap = snapshot{}
	}
	a, sel, ok := xeMatch(cfg, qx, snap, now)
	if !sel.Named && !snap.At.IsZero() { // nhắc "xe <cụm lạ>" mà không khớp xe nào → ghi lại để chủ app dạy
		if ph := unknownXePhrase(qx); ph != "" {
			noteNeed(ph, q, m.From.display(), now)
		}
	}
	if fs, fok := xeFollowUp(qx, a, sel, xeRecall(chatID, now), snap); fok { // hỏi tiếp về xe vừa nhắc
		sel, ok = fs, true
	}
	if loose && !snap.At.IsZero() { // đang trả lời câu bot hỏi lại → hiểu rộng tay ("MT", "tài xế")
		a, ok = xeLoose(a, sel, ok, topic)
	}
	if ok {
		aiWG.Add(1)
		go func() {
			defer aiWG.Done()
			answerXe(cfg, t, m, q, a, sel, snap, phoneOK, now)
		}()
		return true
	}

	return false
}
