package main

// 👀 Xem tem trong chat riêng (2.119.0): tem có tên, SĐT, địa chỉ khách nên không hiện giữa nhóm. Bấm ở nhóm thì ảnh vào chat
// riêng của người bấm, nhóm chỉ có 1 câu báo, tự xoá. Người chưa mở bot: Telegram mở thẳng chat, bấm Start là có ảnh.
// Quyền xem / in trong chat riêng đi theo vé (peek): đúng người, hết hạn cùng lúc với ảnh.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const (
	peekPrefix = "xt:"
	peekStart  = "tem" // /start tem<vé>
	peekUsed   = peekPrefix + "xong"
	peekNote   = 2 * time.Minute // câu báo trong nhóm
	peekOld    = "Nút này hết hạn rồi. Quay lại nhóm bấm 👀 Tem lần nữa nha."
)

// peek: 1 lần bấm Xem tem.
type peek struct {
	user, code string
	from, name string // người gửi mã; tên người bấm
	group      chatTarget
	card       int64 // tin có nút ở nhóm: in từ chat riêng thì kết quả hiện ở đó
	again      bool  // lúc gửi ảnh thì hôm nay đã in rồi: nút ghi «In lại»
	at         time.Time
}

var (
	peekMu sync.Mutex
	peeks  = map[string]peek{}
)

func peekPut(p peek) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	peekMu.Lock()
	defer peekMu.Unlock()
	for k, x := range peeks {
		if p.at.Sub(x.at) >= photoLife {
			delete(peeks, k)
		}
	}
	peeks[id] = p
	return id, nil
}

// peekGet: vé còn hạn và đúng người. take = dùng luôn, lần sau không được nữa.
func peekGet(id, user string, take bool, now time.Time) (peek, bool) {
	peekMu.Lock()
	defer peekMu.Unlock()
	p, ok := peeks[id]
	if !ok || p.user != user || now.Sub(p.at) >= photoLife {
		return peek{}, false
	}
	if take {
		delete(peeks, id)
	}
	return p, true
}

// answerURL: trả lời nút bằng cách mở 1 trang; Telegram chỉ cho mở chat của chính bot.
func answerURL(cfg Config, cb *tgCallback, link string) {
	if err := tgCall(cfg.TelegramToken, "answerCallbackQuery", map[string]interface{}{"callback_query_id": cb.ID, "url": link}); err != nil {
		logf("[in] Mở chat riêng: %v", err)
	}
}

func botLink(start string) string {
	_, user := botIdentity()
	if user == "" {
		return ""
	}
	if start != "" {
		start = "?start=" + start
	}
	return "https://t.me/" + user + start
}

// groupPeek: bấm Xem tem ở nhóm (đã kiểm quyền).
func groupPeek(cfg Config, cb *tgCallback, p peek, answer func(string)) {
	if cfg.PeekGroup && peekInGroup(cfg, p, answer) {
		return
	}
	id, err := peekPut(p)
	if err != nil {
		answer("⚠️ Em gặp lỗi, bấm lại giúp em.")
		return
	}
	logf("[in] %s xem tem %s", p.name, p.code)
	who := "<b>" + esc(p.name) + "</b>"
	err = tgCall(cfg.TelegramToken, "sendChatAction", map[string]interface{}{"chat_id": p.user, "action": "upload_photo"})
	if errors.As(err, new(tgPermanent)) { // chưa từng mở bot, hoặc đã chặn
		photoFree(p.key())
		link := botLink(peekStart + id)
		if link == "" {
			answer("Mở chat riêng với em, bấm Start, rồi quay lại bấm 👀 Tem nha.")
			return
		}
		answerURL(cfg, cb, link)
		peekTell(cfg, p, "👀 "+who+" chưa mở chat riêng với em. Bấm nút dưới, rồi bấm <b>Start</b> là có ảnh tem <b>"+esc(p.code)+"</b>.", urlBtn("📩 Mở chat riêng", link))
		return
	}
	answer("👀 Em gửi ảnh vào chat riêng nha.")
	if peekSend(cfg, id, p) {
		peekTell(cfg, p, "👀 "+who+": ảnh tem <b>"+esc(p.code)+"</b> em gửi vào chat riêng rồi nha.", urlBtn("📩 Mở chat riêng", botLink("")))
	}
}

func (p peek) key() string { return p.user + "|" + p.code }

func urlBtn(text, link string) map[string]interface{} {
	if link == "" {
		return nil
	}
	return map[string]interface{}{"inline_keyboard": [][]map[string]string{{{"text": text, "url": link}}}}
}

// peekTell: câu báo ngắn ở nhóm, nằm dưới thẻ mã, không reo, tự xoá.
func peekTell(cfg Config, p peek, text string, keys map[string]interface{}) {
	m := tgSendParams(p.group.chat, p.group.thread, text, true)
	m["reply_parameters"] = map[string]interface{}{"message_id": p.card, "allow_sending_without_reply": true}
	if keys != nil {
		m["reply_markup"] = keys
	}
	r, err := tgCallResult(cfg.TelegramToken, "sendMessage", m)
	if err != nil {
		logf("[in] Báo đã gửi ảnh tem: %v", err)
		return
	}
	rememberDelAfter(p.group.chat, firstID(r), peekNote, time.Now())
}

// peekSend: gửi ảnh vào chat riêng, kèm nút in.
func peekSend(cfg Config, id string, p peek) bool {
	to := chatTarget{chat: p.user, secret: true}
	fail := func(err error) bool {
		photoFree(p.key())
		logf("[in] Ảnh tem %s vào chat riêng: %v", p.code, err)
		menuSend(cfg, to, "⚠️ <b>"+esc(p.code)+"</b>: chưa xem được ảnh tem, "+esc(err.Error()), nil)
		return false
	}
	shot, err := temGet(cfg, p.code)
	if err != nil {
		return fail(err)
	}
	now := time.Now()
	text := "🖨 In giấy"
	if len(listLeft([]string{p.code}, loadSoIn(), now)) == 0 {
		text = "🖨 In lại"
		peekMu.Lock()
		p.again = true
		peeks[id] = p
		peekMu.Unlock()
	}
	ids, err := tgSendPhotos(cfg.TelegramToken, to, []temShot{shot}, "👀 Tem <b>"+esc(p.code)+"</b>"+shot.tag()+"\n🧹 Ảnh tự xoá sau 10 phút", kb([]btn{{text, peekPrefix + id}}))
	if err != nil {
		return fail(err)
	}
	for _, m := range ids {
		rememberDelAfter(to.chat, m, photoLife, now)
	}
	return true
}

// peekOpen: người bấm Start từ nút ở nhóm. false = không phải.
func peekOpen(cfg Config, m *tgIncoming, now time.Time) bool {
	cmd, args := cmdArgs(m.Text)
	if m.From == nil || cmd != "start" || len(args) != 1 || len(args[0]) <= len(peekStart) || args[0][:len(peekStart)] != peekStart {
		return false
	}
	user := rawIDString(m.From.ID)
	if rawIDString(m.Chat.ID) != user {
		return false
	}
	id := args[0][len(peekStart):]
	p, ok := peekGet(id, user, false, now)
	menuWG.Add(1)
	safeGo("ảnh tem riêng", func() {
		defer menuWG.Done()
		cfg := freshCfg(cfg)
		if !ok || !p.allowed(cfg) {
			menuSend(cfg, chatTarget{chat: user}, peekOld, nil)
			return
		}
		if msg := photoTake(p.key(), now); msg != "" { // bấm Start 2 lần
			return
		}
		peekSend(cfg, id, p)
	})
	return true
}

// allowed: trong lúc chờ, chủ app có thể đã tắt quyền in của nhóm.
func (p peek) allowed(cfg Config) bool {
	return p.user == cfg.TelegramPersonal || cfg.PrintGroup && p.group.chat == cfg.TelegramChat
}

// peekCallback: bấm In giấy dưới ảnh trong chat riêng.
func peekCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	if cb.Data == peekUsed {
		answer("Em đưa đi in rồi, kết quả ở nhóm nha.")
		return
	}
	p, ok := peekGet(cb.Data[len(peekPrefix):], rawIDString(cb.From.ID), true, now)
	if !ok || !p.allowed(cfg) {
		answer(peekOld)
		return
	}
	if cfg.StationKey == "" {
		answer("Kho chưa có trạm in.")
		return
	}
	j := cardAt(p)
	if j == nil { // thẻ đã in xong, hoặc bot vừa mở lại
		from := p.from
		if from == "" {
			from = p.user
		}
		j = &printJob{L: listText{Codes: []string{p.code}}, Name: p.name, From: from, cfg: cfg, to: p.group, msgID: p.card, Rest: []string{p.code}}
		listPut(j, now)
	}
	if p.again { // nút ghi In lại thì mới in trùng
		listMu.Lock()
		j.again = true
		listMu.Unlock()
	}
	if msg := cardGo(cfg, j, listGo, p.group, p.user, p.name, p.user == cfg.TelegramPersonal, now); msg != "" {
		answer(msg)
		return
	}
	answer("🖨 Em nhận rồi, kết quả ở nhóm nha.")
	if err := tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{"chat_id": p.user, "message_id": cb.Message.MessageID,
		"reply_markup": kb([]btn{{"✅ Đã đưa đi in", peekUsed}})}); err != nil {
		logf("[in] Đổi nút ảnh tem riêng: %v", err)
	}
}

// cardAt: thẻ mã còn chờ bấm ở đúng tin đó.
func cardAt(p peek) *printJob {
	listMu.Lock()
	var l []*printJob
	for _, j := range listJobs {
		if j.state == jobCard && j.to.chat == p.group.chat && len(j.L.Codes) == 1 && j.L.Codes[0] == p.code {
			l = append(l, j)
		}
	}
	listMu.Unlock()
	for _, j := range l { // không giữ listMu: nơi khác khoá j.msg trước rồi mới tới listMu
		j.msg.Lock()
		same := j.msgID == p.card
		j.msg.Unlock()
		if same {
			return j
		}
	}
	return nil
}
