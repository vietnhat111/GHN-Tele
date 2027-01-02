package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- nhận tin & trả lời

var botSelf struct {
	sync.Mutex
	ID, User string
}

func loadBotSelf(token string) {
	code, data, err := httpJSON("GET", tgBase+"/bot"+token+"/getMe", nil, nil)
	if err != nil || code != 200 {
		return
	}
	var r struct {
		Result struct {
			ID       json.Number `json:"id"`
			Username string      `json:"username"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &r) == nil {
		botSelf.Lock()
		botSelf.ID, botSelf.User = r.Result.ID.String(), r.Result.Username
		botSelf.Unlock()
	}
}

func botIdentity() (string, string) {
	botSelf.Lock()
	defer botSelf.Unlock()
	return botSelf.ID, botSelf.User
}

// Gọi bot: đầu câu "bot …", "bot ơi" ở đâu cũng được, "bot" cuối câu, hoặc ", bot," giữa câu.
// "bot" nằm giữa câu kể (vd. "bot báo sai rồi") thì KHÔNG coi là gọi — tránh trả lời lung tung.
var (
	callAnyRe = regexp.MustCompile(`(?i)(^|[\s,.!?])bot\s*(ơi|oi)([\s,.!?]|$)`)
	callEndRe = regexp.MustCompile(`(?i)[\s,]+bot[\s!?.~…]*$`)
	callMidRe = regexp.MustCompile(`(?i),\s*bot\s*(,|\?|!)`)
)

func wordRe(w string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[\s,.!?:;"'(])` + w + `($|[\s,.!?:;"')])`)
}

var callRe = regexp.MustCompile(`(?i)^\s*(ê\s+|ơi\s+|hey\s+)?bot\s*(ơi|oi)?([\s,:!?.]+|$)`)

// aiTrigger: tin này có gọi bot không → câu hỏi (đã bỏ phần gọi tên) + ép AI nào.
func aiTrigger(cfg Config, m *tgIncoming) (string, string, bool) {
	text := strings.TrimSpace(m.Text + m.Caption)
	id, user := botIdentity()
	private := rawIDString(m.Chat.ID) == cfg.TelegramPersonal && m.Chat.Type == "private"
	force := ""
	if c, args := cmdArgs(text); c == "hoi" || c == "gemini" || c == "claude" || c == "groq" {
		if c != "hoi" {
			force = c
		}
		return strings.Join(args, " "), force, true
	}
	if strings.HasPrefix(text, "/") {
		return "", "", false
	}
	called := private
	if user != "" && strings.Contains(strings.ToLower(text), "@"+strings.ToLower(user)) {
		called = true
		text = regexp.MustCompile(`(?i)@`+regexp.QuoteMeta(user)).ReplaceAllString(text, "")
	}
	if m.ReplyTo != nil && m.ReplyTo.From != nil && id != "" && rawIDString(m.ReplyTo.From.ID) == id {
		called = true
	}
	if loc := callRe.FindStringIndex(text); loc != nil {
		called = true
		text = text[loc[1]:]
	} else if callAnyRe.MatchString(text) { // "… bot ơi …" ở bất kỳ đâu
		called = true
		text = callAnyRe.ReplaceAllString(text, "$1")
	} else if loc := callEndRe.FindStringIndex(text); loc != nil { // "… nghỉ đi bot", "mày nghĩ sao bot?"
		called = true
		text = text[:loc[0]]
	} else if callMidRe.MatchString(text) { // "…, bot, …" gọi giữa câu có dấu phẩy
		called = true
	} else if wordRe("bot").MatchString(text) && wordRe("mày").MatchString(text) { // "thì mày nghỉ đi bot để…"
		called = true
	}
	return strings.TrimSpace(text), force, called
}

// aiImageOf: ảnh trong tin, hoặc trong tin được trả lời.
func aiImageOf(cfg Config, m *tgIncoming) (*aiImage, error) {
	for _, x := range []*tgIncoming{m, m.ReplyTo} {
		if x == nil {
			continue
		}
		fileID, mime := "", "image/jpeg"
		if len(x.Photo) > 0 {
			best := x.Photo[0]
			for _, p := range x.Photo { // ảnh lớn nhất còn dưới giới hạn
				if p.FileSize <= aiMaxImage && p.Width >= best.Width {
					best = p
				}
			}
			fileID = best.FileID
		} else if x.Document != nil && strings.HasPrefix(x.Document.MimeType, "image/") {
			if x.Document.FileSize > aiMaxImage {
				return nil, errors.New("ảnh quá lớn (tối đa 4 MB)")
			}
			fileID, mime = x.Document.FileID, x.Document.MimeType
		}
		if fileID != "" {
			b, err := tgDownload(cfg.TelegramToken, fileID, aiMaxImage)
			if err != nil {
				return nil, err
			}
			return &aiImage{Mime: mime, Data: b}, nil
		}
	}
	return nil, nil
}

var (
	aiSem = make(chan struct{}, aiMaxConcurrent)
	aiWG  sync.WaitGroup // các câu AI đang trả lời (test chờ xong hết)
)

// recordChat: ghi mọi tin chữ / ảnh trong nhóm & chat riêng chủ app vào nhật ký ngày.
func recordChat(cfg Config, m *tgIncoming, now time.Time) {
	if !cfg.AIEnabled || m == nil || m.From == nil {
		return
	}
	chatAdd(rawIDString(m.Chat.ID), chatLine{Name: m.From.display(), Text: m.Text + m.Caption,
		Photo: len(m.Photo) > 0 || (m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/")),
		Bot:   m.From.IsBot}, now)
}

// maybeAI: tin gọi bot → trả lời bằng AI (chạy nền, không chặn vòng nghe lệnh).
func maybeAI(cfg Config, m *tgIncoming, now time.Time) bool { return maybeAIWith(cfg, m, now, true) }

// xeForMe: câu hỏi tình hình xe cho chính mình («báo cáo xe», «ca 2 mấy kiện») → trả lời thẳng từ số liệu như trước,
// khỏi qua trợ lý. Có ý gửi nhóm («báo cáo xe cho nhóm») thì vẫn qua trợ lý.
func xeForMe(cfg Config, q string, now time.Time) bool {
	if assistSendish(q) || assistPending(now) != nil {
		return false
	}
	_, _, ok := xeMatch(cfg, dialectVi(q), getSnapshot(), now)
	return ok
}

// isTeach: câu dạy bot («dạy em nè: …») đã có đường riêng.
func isTeach(q string) bool { _, teach := teachIntent(q); return teach }

// maybeAIPlain: như maybeAI nhưng không hỏi trợ lý làm việc nữa (nó vừa xem rồi, không phải việc của nó).
func maybeAIPlain(cfg Config, m *tgIncoming, now time.Time) bool {
	return maybeAIWith(cfg, m, now, false)
}

func maybeAIWith(cfg Config, m *tgIncoming, now time.Time, assist bool) bool {
	if m.From == nil || m.From.IsBot {
		return false
	}
	q, force, ok := aiTrigger(cfg, m)
	chatID := rawIDString(m.Chat.ID)
	// bot vừa hỏi lại "anh muốn hỏi xe nào?" → tin kế tiếp của người đó là câu trả lời, không cần gọi "bot ơi"
	loose, viaExpect, topic := false, false, "" // viaExpect: không gọi bot, chỉ vì đang được bot hỏi lại
	if txt := strings.TrimSpace(m.Text); txt != "" && !strings.HasPrefix(txt, "/") && force == "" && len([]rune(txt)) <= xeExpectMaxRunes {
		if tp, waiting := xeExpectTake(chatID, rawIDString(m.From.ID), now); waiting {
			loose, topic = true, tp
			if !ok {
				q, ok, viaExpect = txt, true, true
			}
		}
	}
	// nói thường "GRL7TST4 in mã này" → như /in GRL7TST4. Trong nhóm kho (đã /in nhom bat) không cần gọi "bot ơi".
	if txt := strings.TrimSpace(m.Text); !strings.HasPrefix(txt, "/") {
		if args := intemIntent(txt); args != nil {
			owner := isOwner(cfg, m.From)
			team := cfg.PrintGroup && chatID == cfg.TelegramChat
			if team || (owner && ok) {
				handleIntem(cfg, intemWho{chat: chatTarget{chat: chatID, thread: m.MessageThreadID}, owner: owner, inTeam: team, ask: team, name: friendlyName(m.From.display()), from: rawIDString(m.From.ID)}, args)
				return true
			}
		}
		if codes := donIntent(txt); codes != nil { // "GRLTST01 tới đâu rồi" → như /don GRLTST01
			owner := isOwner(cfg, m.From)
			team := cfg.DonGroup && chatID == cfg.TelegramChat
			if team || (owner && ok) {
				handleDon(cfg, chatTarget{chat: chatID, thread: m.MessageThreadID}, owner, codes, m.MessageID)
				return true
			}
		}
	}
	if !ok {
		return false
	}
	// 🤝 chat riêng chủ app: câu có ý sai bảo (gửi nhóm, bật tắt, dặn cách nói) thì qua trợ lý đọc ý; không có việc gì để làm thì nó trả về đây (maybeAIPlain)
	if assist && !viaExpect && force == "" && cfg.AIEnabled && isOwner(cfg, m.From) && chatID == cfg.TelegramPersonal &&
		len(m.Photo) == 0 && m.Document == nil && !taskIntent(q) && !isTeach(q) && !xeForMe(cfg, q, now) && assistTake(cfg, m, q, now) {
		return true
	}
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	said := q // câu gốc, để AI nghe đúng giọng người hỏi
	noteAsk(chatID, rawIDString(m.From.ID), said, repliedText(m), m.ReplyTo != nil && m.ReplyTo.From != nil && m.ReplyTo.From.IsBot, now)
	if !viaExpect && force == "" && cfg.AIEnabled && isOwner(cfg, m.From) && taskIntent(q) { // "mỗi thứ 7 17h nhắc dọn kho"
		startTask(cfg, t, m.MessageID, q, now)
		return true
	}
	if lsn, teach := teachIntent(q); teach && !viaExpect && force == "" && cfg.AIEnabled && (isOwner(cfg, m.From) || hasAnyFold(" "+foldVi(lsn)+" ", " thi ")) { // "dạy em nè: …", "từ nay … thì …"
		startTeach(cfg, t, m, lsn, now)
		return true
	}
	taught := loadDict()
	q = dialectVi(applyTaught(q, taught)) // tiếng Huế: "ngày ni số chi", "ca 2 răng rồi", "xe tới mô rồi"
	known, isKnown := lessonExact(said, taught)
	if isKnown && known.Ask != "" { // chủ app đã dạy câu này là hỏi gì → trả lời như câu hỏi chuẩn
		q = known.Ask
	}
	uid := rawIDString(m.From.ID)
	hasImg := len(m.Photo) > 0 || (m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/")) ||
		(m.ReplyTo != nil && (len(m.ReplyTo.Photo) > 0 || m.ReplyTo.Document != nil))
	joke := sayJoke(said, taught) // chủ app dạy là câu giỡn: không tra xe, không tra web
	self := selfAsk(said)         // hỏi về chính bot («em viết bằng ngôn ngữ gì»): không tra web
	if force == "" && !hasImg && q != "" && !joke && !(isKnown && known.Ask == "" && known.Rule) && quickAnswer(cfg, t, m, q, loose, topic, now) {
		return true // đã trả lời thẳng từ số liệu (lịch trực, xe, ngày cũ) hoặc đã nhận lời sửa
	}
	if viaExpect { // không phải câu trả lời về xe → coi như anh em nói chuyện khác, bot không chen vào
		return false
	}
	if !cfg.AIEnabled {
		return false
	}
	if q == "" && !hasImg { // chỉ gọi tên → chào ngay, không tốn lượt AI
		aiReply(cfg, t, m.MessageID, "Dạ em đây! 🙋 Hỏi em chuyện xe, chuyện kho hay chuyện trên trời dưới đất gì cũng được nha anh 😄")
		return true
	}
	switch aiRate(uid, now) {
	case 1:
		aiReply(cfg, t, m.MessageID, "😅 Từ từ thôi anh ơi, em trả lời không kịp! Chờ em chút rồi hỏi tiếp nha.")
		return true
	case 2:
		return true // đã nhắc rồi → im lặng
	}
	aiWG.Add(1)
	go func() {
		defer aiWG.Done()
		defer func() { // lỗi lạ khi trả lời → chỉ hỏng câu này, app vẫn chạy
			if r := recover(); r != nil {
				logf("[ai] LỖI LẠ (đã chặn): %v", r)
				aiReply(cfg, t, m.MessageID, "🤕 Em vấp não rồi, hỏi lại em câu khác nha!")
			}
		}()
		// mỗi người: trả lời lần lượt theo thứ tự hỏi (không bỏ câu nào)
		um := aiUserLock(uid)
		um.Lock()
		defer um.Unlock()
		stop := aiTyping(cfg, t) // hiện "đang nhập…" suốt lúc chờ AI
		defer close(stop)
		select { // tối đa vài câu cùng lúc cho cả nhóm — quá thì CHỜ, không từ chối
		case aiSem <- struct{}{}:
			defer func() { <-aiSem }()
		case <-time.After(2 * time.Minute):
			aiReply(cfg, t, m.MessageID, "😵‍💫 Nhiều người hỏi quá em xử lý không kịp, hỏi lại em sau chút nha!")
			return
		}
		img, err := aiImageOf(cfg, m)
		if err != nil {
			aiReply(cfg, t, m.MessageID, "📷 Em không mở được ảnh: "+esc(err.Error()))
			return
		}
		if q == "" {
			q = "Xem ảnh này giúp em."
		}
		owner := isOwner(cfg, m.From)
		start := time.Now()
		req := aiRequest{System: aiSystemPrompt(cfg), Prompt: aiPrompt(cfg, chatID, m.From.display(), owner, q, start),
			Short: aiPromptN(cfg, chatID, m.From.display(), owner, q, start, groqChatChars), Image: img, MaxToken: 1500,
			Search: !joke && !self && needsLive(q), MustWeb: !joke && !self && needsWeb(q)}
		if self {
			req.Prompt, req.Short = selfNote(owner && chatID == cfg.TelegramPersonal)+req.Prompt, selfNote(owner && chatID == cfg.TelegramPersonal)+req.Short
		}
		hn := hueNote(said, q, taught)
		if hn != "" { // tiếng Huế / viết tắt → kèm câu gốc và nghĩa từng chữ
			req.Prompt, req.Short = req.Prompt+hn, req.Short+hn
		}
		gripe := false
		if rc := replyContextOf(m); rc != "" { // đang trả lời 1 tin → AI phải biết tin đó nói gì
			req.Prompt, req.Short = rc+req.Prompt, rc+req.Short
			if gn := gripeNote(said, m.ReplyTo.From != nil && m.ReplyTo.From.IsBot); gn != "" {
				gripe = true
				req.Prompt, req.Short = gn+req.Prompt, gn+req.Short
			}
		}
		webQ, lean := q, false
		if lq := lottoResultQ(q, start); lq != "" {
			webQ = lq // "hôm nay về con gì" sau giờ quay → tra kết quả xổ số
			req.Search, req.MustWeb = true, true
		}
		lucky := false
		if lb := luckyBlock(q, m.From.display(), start); lb != "" {
			lucky = true
			// xin "con số đẹp" cho vui → đưa số may mắn, không đi tra kết quả xổ số
			req.Prompt, req.Short = lb+"\n"+req.Prompt, lb+"\n"+req.Short
			req.Search, req.MustWeb = false, false
		}
		if isWeatherQ(q) {
			if wb := weatherBlock(cfg, start); wb != "" {
				req.Prompt, req.Short = wb+"\n"+req.Prompt, wb+"\n"+req.Short
			}
		}
		// đọc ý câu hỏi rồi mới quyết có tra web không; giá vàng, xổ số… đã có câu tìm viết sẵn thì khỏi
		turn := webTurn{cfg: cfg, q: q, said: said, hue: hn, force: force, now: start, order: force == "" && searchOrder(said), replied: repliedText(m), rc: replyContextOf(m),
			askLine: aiAskLine(m.From.display(), owner, q), near: chatRecent(chatID, planChatLines, planChatChars, start)}
		if turn.fits(joke || self || gripe || lucky || webQ != q || img != nil) {
			turn.taught = taught
			req = turn.before(req)
			if a := turn.lesson; a.Ask != "" && !isKnown && turn.plan.Ask != "" && !hasImg && quickAnswer(cfg, t, m, turn.plan.Ask, false, "", now) {
				logf("[ai] Câu này cùng ý bài đã dạy → trả lời như «%s»", turn.plan.Ask)
				return
			}
			lean = turn.found != nil
		} else if !joke && !self && (req.Search && !isWeatherQ(q) || req.MustWeb) {
			// bot tự tra web (Tavily) → AI chỉ việc đọc kết quả, khỏi cần AI tự tra
			wb, note := webLookup(cfg, webQ, start)
			if wb != "" {
				// câu tra web: chỉ đưa kết quả tìm + câu hỏi (bỏ dữ liệu kho, lịch sử chat) → AI đọc ít, trả lời nhanh
				leanP := "[Bây giờ: " + start.Format("15:04") + " " + weekdayVi(start) + " " + start.Format("02/01/2006") + "]\n" + wb +
					aiAskLine(m.From.display(), owner, q)
				req.Prompt, req.Short = leanP, leanP
				req.Search, req.MustWeb, req.Fast = false, false, true
				lean = true
			} else if note != "" {
				req.PreNote = note
			}
		}
		var st *aiStreamer
		if !cfg.NoAIStream {
			st = newAIStreamer(cfg, t, m.MessageID, start)
			req.OnText = st.OnText
			defer st.stop() // lỗi lạ giữa chừng → vẫn dừng luồng đẩy
		}
		reply := func(html string) { // có tin đang hiện dần trong nhóm → sửa thành bản cuối; không thì gửi mới
			if st != nil && st.finish(cfg, html) {
				return
			}
			aiReply(cfg, t, m.MessageID, html)
		}
		ans, who, err := aiAnswer(cfg, req, q, force, start)
		if err == nil && !lean && !isWeatherQ(q) {
			ans = recheckClocks(cfg, req, q, force, start, ans)
		}
		if err == nil {
			ans, who = turn.after(req, ans, who)
		}
		if err == nil && hn != "" && turn.found == nil {
			ans = hueRecheck(cfg, req, q, said, force, start, ans)
		}
		switch {
		case errors.Is(err, errAILimit):
			reply("🔋 Hôm nay em nói nhiều quá hết pin rồi 😅 Mai em lại tám tiếp nha!")
		case err != nil:
			logf("[ai] Không trả lời được sau %v: %v", time.Since(start).Round(time.Second), err)
			msg := "🤕 Em đang bị lag não, chưa trả lời được. Hỏi lại em chút nữa nha!"
			if owner && chatID == cfg.TelegramPersonal { // chỉ chủ app (chat riêng) thấy lý do
				msg += "\n\n🔧 <i>" + esc(clip(err.Error(), 300)) + "</i>"
			}
			reply(msg)
		default:
			ans = dropSources(dropTail(dropPromises(scrubAnswer(fixReplyStart(strings.ReplaceAll(ans, "**", "")), m.From)))) // Telegram không hiểu **đậm** kiểu markdown
			aiRecordUser(m.From.name(), start)
			noteDunno(said, ans, start)
			chatAdd(chatID, chatLine{Name: "🤖 Bot", Text: ans, Bot: true}, time.Now())
			logf("[ai] %s trả lời %s sau %v (%d ký tự)", who, m.From.name(), time.Since(start).Round(100*time.Millisecond), len(ans))
			out := esc(ans)
			if m.heard != "" { // trả lời tin thoại: ghi lại em nghe được gì
				out = "🎤 <i>«" + esc(clip(m.heard, 200)) + "»</i>\n" + out
			}
			reply(out)
		}
	}()
	return true
}

var (
	aiUserMu    sync.Mutex
	aiUserLocks = map[string]*sync.Mutex{}
	aiRateLog   = map[string][]time.Time{}
	aiRateWarn  = map[string]time.Time{}
)

func aiUserLock(uid string) *sync.Mutex {
	aiUserMu.Lock()
	defer aiUserMu.Unlock()
	if l, ok := aiUserLocks[uid]; ok {
		return l
	}
	l := &sync.Mutex{}
	aiUserLocks[uid] = l
	return l
}

// aiRate: 0 = được hỏi · 1 = quá nhanh, nhắc 1 câu · 2 = quá nhanh, đã nhắc → im.
// Mỗi người tối đa aiPerMinute câu / phút.
func aiRate(uid string, now time.Time) int {
	aiUserMu.Lock()
	defer aiUserMu.Unlock()
	var keep []time.Time
	for _, t := range aiRateLog[uid] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= aiPerMinute {
		aiRateLog[uid] = keep
		if now.Sub(aiRateWarn[uid]) < time.Minute {
			return 2
		}
		aiRateWarn[uid] = now
		return 1
	}
	aiRateLog[uid] = append(keep, now)
	return 0
}

// aiTyping: gửi "đang nhập…" mỗi 4 giây tới khi đóng kênh trả về.
func aiTyping(cfg Config, t chatTarget) chan struct{} {
	stop := make(chan struct{})
	aiWG.Add(1) // tính vào việc AI đang làm: lúc dừng app (và trong bài thử) chờ nó xong hẳn
	go func() {
		defer aiWG.Done()
		p := map[string]interface{}{"chat_id": t.chat, "action": "typing"}
		if t.thread > 0 {
			p["message_thread_id"] = t.thread
		}
		for {
			_ = tgCall(cfg.TelegramToken, "sendChatAction", p)
			select {
			case <-stop:
				return
			case <-time.After(4 * time.Second):
			}
		}
	}()
	return stop
}

func aiReply(cfg Config, t chatTarget, replyTo int, html string) {
	aiSendSlot(t.chat) // nhường tin báo xe, giãn cách trong nhóm
	p := tgSendParams(t.chat, t.thread, clip(html, 3800))
	if replyTo > 0 {
		p["reply_parameters"] = map[string]interface{}{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	res, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
	if err != nil {
		logf("[ai] Gửi trả lời lỗi: %v", err)
		return
	}
	var r struct {
		ID int64 `json:"message_id"`
	}
	if json.Unmarshal(res, &r) == nil {
		rememberDel(cfg, "ai", t.chat, r.ID, time.Now())
	}
}

// weekdayVi: "Chủ nhật", "Thứ hai"…
func weekdayVi(t time.Time) string {
	return []string{"Chủ nhật", "Thứ hai", "Thứ ba", "Thứ tư", "Thứ năm", "Thứ sáu", "Thứ bảy"}[t.Weekday()]
}

func (r aiRequest) note(format string, a ...interface{}) {
	msg := fmt.Sprintf(format, a...)
	logf("[ai] %s", msg)
	if r.Diag != nil {
		*r.Diag = append(*r.Diag, msg)
	}
}

var (
	webDiagMu   sync.Mutex
	webDiagLast time.Time
)

// webDiagReport: câu cần tra web mà không AI nào tra được → báo chủ app lý do (tối đa 10 phút/lần).
func webDiagReport(cfg Config, q string, notes []string, now time.Time) {
	webDiagMu.Lock()
	if now.Sub(webDiagLast) < 10*time.Minute {
		webDiagMu.Unlock()
		return
	}
	webDiagLast = now
	webDiagMu.Unlock()
	if len(notes) == 0 {
		notes = []string{"không có AI nào tra web được"}
	}
	if cfg.TavilyKey == "" {
		notes = append(notes, "Cách sửa: thêm key tra web miễn phí trong /caidat → 🤖 Trợ lý AI → 🔎 Key tra web (Tavily)")
	}
	_ = sendKind(cfg, "kythuat", "🔎 <b>Bot chưa tra web được</b> cho câu: <i>"+esc(clip(q, 80))+"</i>\n• "+esc(strings.Join(notes, "\n• ")))
}

// noWebAnswer: câu cần số liệu trên mạng mà không AI nào tra được → nói thật, KHÔNG đưa con số (AI không tra web hay bịa số + bịa nguồn).
const noWebAnswer = "Dạ, câu này cần tin mới trên mạng mà hiện em chưa tra web được, nên em không dám nói đại kẻo sai 😅"

// AI nào không tra web được (gói miễn phí, tài khoản không có model) → nghỉ thử 6 tiếng cho đỡ tốn lượt.
var (
	webOffMu    sync.Mutex
	webOffUntil = map[string]time.Time{}
)

func webOff(key string, now time.Time) bool {
	webOffMu.Lock()
	defer webOffMu.Unlock()
	return now.Before(webOffUntil[key])
}

func setWebOff(key string, now time.Time) {
	webOffMu.Lock()
	webOffUntil[key] = now.Add(6 * time.Hour)
	webOffMu.Unlock()
}
