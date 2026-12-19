package main

// Cài đặt trên điện thoại cần GÕ chữ (API key, PIN mới, tên quản lý):
// bấm nút trong /caidat (chat riêng) → bot chờ tin tiếp theo của chủ app → xoá tin đó ngay.

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

type pendingIn struct {
	What  string // gemini | claude | pin1 | pin2 | quanly
	Until time.Time
	Chat  string
	PIN1  string
}

var (
	pendMu  sync.Mutex
	pending = map[string]pendingIn{}
)

func setPending(uid string, p pendingIn) {
	pendMu.Lock()
	defer pendMu.Unlock()
	if p.What == "" {
		delete(pending, uid)
		return
	}
	pending[uid] = p
}

func getPending(uid string, now time.Time) (pendingIn, bool) {
	pendMu.Lock()
	defer pendMu.Unlock()
	p, ok := pending[uid]
	if ok && now.After(p.Until) {
		delete(pending, uid)
		return p, false
	}
	return p, ok
}

var pendPrompt = map[string]string{
	"gemini": "🔑 <b>Dán API key Gemini vào đây.</b>\nLấy key (miễn phí): aistudio.google.com/apikey\n" +
		"Tin chứa key sẽ bị xoá ngay sau khi em đọc. Huỷ: /huy",
	"groq": "🔑 <b>Dán API key Groq vào đây.</b>\nLấy key (miễn phí, không cần thẻ): console.groq.com/keys\n" +
		"Tin chứa key sẽ bị xoá ngay sau khi em đọc. Huỷ: /huy",
	"claude": "🔑 <b>Dán API key Claude vào đây.</b>\nLấy key: console.anthropic.com → API keys (cần nạp tiền)\n" +
		"Tin chứa key sẽ bị xoá ngay sau khi em đọc. Huỷ: /huy",
	"tavily": "🔎 <b>Dán API key Tavily vào đây</b> (dạng tvly-…).\nLấy key (miễn phí 1.000 lượt/tháng, không cần thẻ): app.tavily.com\n" +
		"Tin chứa key sẽ bị xoá ngay sau khi em đọc. Huỷ: /huy",
	"pin1":     "🔒 <b>Gõ PIN mới</b> (4–8 chữ số). Tin sẽ bị xoá ngay. Huỷ: /huy",
	"pin2":     "🔒 <b>Gõ lại PIN mới</b> để xác nhận. Huỷ: /huy",
	"quanly":   "👤 <b>Gõ tên người quản lý bot</b> (hiện trong /gioithieu, tin lỗi…). Huỷ: /huy",
	"tinmoi":   "✏️ <b>Gõ nội dung \"có gì mới\" gửi nhóm</b> (mỗi ý 1 dòng, bot tự thêm tiêu đề). Huỷ: /huy",
	"saoluu":   "💾 <b>Gõ PIN dừng app</b> để tạo bản sao lưu (tin chứa PIN sẽ bị xoá ngay). Huỷ: /huy",
	"khoiphuc": "♻️ <b>Gõ PIN của bản sao lưu</b> để khôi phục (tin chứa PIN sẽ bị xoá ngay). Huỷ: /huy",
	"hb":       "💓 <b>Dán link healthchecks</b> dạng <code>https://hc-ping.com/…</code>. Huỷ: /huy",
}

// startPending: bấm nút cần gõ chữ. Chỉ chat riêng — không ai được dán key/PIN vào nhóm.
func startPending(cfg Config, cb *tgCallback, what string, now time.Time) string {
	chatID := rawIDString(cb.Message.Chat.ID)
	if chatID != cfg.TelegramPersonal {
		return "🔐 Mở /caidat trong CHAT RIÊNG với bot để làm việc này (không gõ key/PIN trong nhóm)."
	}
	setPending(rawIDString(cb.From.ID), pendingIn{What: what, Until: now.Add(5 * time.Minute), Chat: chatID})
	_ = sendTelegramAt(cfg, chatTarget{chat: chatID}, pendPrompt[what], true)
	return ""
}

// handlePending: tin tiếp theo của chủ app khi bot đang chờ nhập. true = đã xử lý.
func handlePending(cfg Config, m *tgIncoming, now time.Time) bool {
	if m.From == nil || !isOwner(cfg, m.From) {
		return false
	}
	uid := rawIDString(m.From.ID)
	p, ok := getPending(uid, now)
	chatID := rawIDString(m.Chat.ID)
	if !ok || chatID != p.Chat {
		return false
	}
	text := strings.TrimSpace(m.Text)
	t := chatTarget{chat: chatID}
	say := func(s string) { _ = sendTelegramAt(cfg, t, s, true) }
	if c, _ := cmdArgs(text); c != "" {
		setPending(uid, pendingIn{})
		if c == "huy" {
			if strings.HasPrefix(p.What, "ck") {
				ckFeed("") // dừng lần đăng nhập đang chờ
			}
			say("↩️ Đã huỷ.")
			return true
		}
		return false // gõ lệnh khác → huỷ chờ, chạy lệnh đó
	}
	if p.What != "quanly" { // key / PIN: xoá ngay khỏi lịch sử chat
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
	}
	switch p.What {
	case "ckapi":
		setPending(uid, pendingIn{})
		say(saveCkAPI(text))
	case "ckpw", "ckcode":
		setPending(uid, pendingIn{})
		if !ckFeed(text) {
			say("⌛ Lần đăng nhập đã kết thúc. Thử lại: /checkin dangnhap")
		}
	case "gemini", "claude", "groq":
		setPending(uid, pendingIn{})
		key := strings.Join(strings.Fields(text), "")
		say("⏳ Đang thử key " + maskKey(key) + "…")
		safeGo("nhập key", func() { say(saveAIKey(p.What, key)) })
	case "tavily":
		setPending(uid, pendingIn{})
		key := strings.Join(strings.Fields(text), "")
		say("⏳ Đang thử key " + maskKey(key) + "…")
		safeGo("nhập key", func() { say(saveSearchKey(key)) })
	case "pin1":
		if !validNewPIN(text) {
			say("❌ PIN phải là 4–8 chữ số. Gõ lại, hoặc /huy")
			return true
		}
		p.What, p.PIN1, p.Until = "pin2", text, now.Add(5*time.Minute)
		setPending(uid, p)
		say(pendPrompt["pin2"])
	case "pin2":
		setPending(uid, pendingIn{})
		if text != p.PIN1 {
			say("❌ Hai lần không khớp — giữ PIN cũ.")
			return true
		}
		c := loadCfg()
		cBase := cloneCfg(c)
		c.PinHash = hashPIN(text)
		rememberBackupKey(&c, text)
		c.BackupPin = c.PinHash
		_ = saveCfgEdit(cBase, c)
		say("✅ Đã đổi PIN dừng app.")
	case "saoluu":
		setPending(uid, pendingIn{})
		say("⏳ Đang tạo bản sao lưu…")
		safeGo("sao lưu", func() {
			if r := doBackupWithPIN(cfg, text, time.Now()); r != "" {
				say(r)
			}
		})
	case "khoiphuc":
		setPending(uid, pendingIn{})
		say("⏳ Đang giải mã…")
		safeGo("khôi phục", func() { say(restoreWithPIN(uid, text, time.Now())) })
	case "tinmoi":
		setPending(uid, pendingIn{})
		upd.mu.Lock()
		v := upd.prepVer
		upd.mu.Unlock()
		if v == "" {
			say("ℹ️ Không có bản nào đang chờ cài.")
			return true
		}
		lines := strings.Split(strings.TrimSpace(m.Text), "\n")
		for i, l := range lines {
			l = strings.TrimSpace(l)
			if l != "" && !strings.HasPrefix(l, "•") && !strings.HasPrefix(l, "-") {
				l = "• " + l
			}
			lines[i] = l
		}
		setOverride(v, noteOverride{Team: strings.Join(lines, "\n")})
		say("✅ Đã sửa tin gửi nhóm cho bản v" + v + ". Xem lại bên dưới rồi bấm cài:")
		sendApprove(cfg)
		return true
	case "hb":
		setPending(uid, pendingIn{})
		if !validHeartbeat(text) {
			say("❌ Link phải bắt đầu bằng https:// (vd. https://hc-ping.com/…). Bấm nhập lại trong /caidat.")
			return true
		}
		c := loadCfg()
		cBase := cloneCfg(c)
		c.HeartbeatURL = strings.TrimSpace(text)
		_ = saveCfgEdit(cBase, c)
		say("✅ Đã lưu link. App gửi \"còn sống\" mỗi 5 phút — vào healthchecks.io sẽ thấy check chuyển sang <b>up</b> trong vài phút.")
		return true
	case "quanly":
		setPending(uid, pendingIn{})
		r, notify := runCommand(loadCfg(), "quanly", strings.Fields(text), m.From, true, now)
		say(r)
		if notify != "" {
			enqueue(quiet(notify).as("caidat"))
		}
	}
	return true
}

// saveAIKey: dò model (cũng là kiểm tra key) → mã hoá → lưu → bật AI.
func saveAIKey(provider, key string) string {
	if len(key) < 20 {
		return "❌ Key có vẻ không đúng (quá ngắn). Bấm nhập lại trong /caidat → 🤖 Trợ lý AI."
	}
	var model string
	var err error
	switch provider {
	case "gemini":
		model, err = geminiPickModel(key)
	case "groq":
		model, err = groqPickModel(key)
	default:
		model, err = claudePickModel(key)
	}
	if err != nil {
		var he aiHTTPError
		if errors.As(err, &he) && (he.Code == 400 || he.Code == 401 || he.Code == 403) {
			return "❌ Key bị từ chối (" + esc(he.Msg) + "). Kiểm tra lại key rồi nhập lại."
		}
		return "❌ Chưa thử được key: " + esc(clip(err.Error(), 150)) + "\nKiểm tra mạng máy kho rồi nhập lại."
	}
	sealed, err := sealSecret(key)
	if err != nil {
		return "❌ Không mã hoá được key trên máy kho: " + esc(err.Error())
	}
	c := loadCfg()
	cBase := cloneCfg(c)
	name := "Gemini"
	switch provider {
	case "gemini":
		c.GeminiKey, c.GeminiModel = sealed, model
	case "groq":
		c.GroqKey, c.GroqModel, name = sealed, model, "Groq"
	default:
		c.ClaudeKey, c.ClaudeModel, name = sealed, model, "Claude"
	}
	c.AIEnabled = true
	if err := saveCfgEdit(cBase, c); err != nil {
		return "❌ Không lưu được: " + esc(err.Error())
	}
	return "✅ Đã lưu key " + name + " <code>" + maskKey(key) + "</code> (mã hoá trên máy kho)\n" +
		"🧠 Model: <code>" + esc(model) + "</code>\n🤖 Trợ lý AI: <b>BẬT</b> — thử gõ trong nhóm: <i>bot ơi hôm nay bao nhiêu xe?</i>"
}

// ---------------------------------------------------------------- trang /caidat

func aiStatusLine(label, sealed, model string, used, limit int) string {
	if sealed == "" {
		return label + ": ⬜ chưa có key"
	}
	k, err := openSecret(sealed)
	if err != nil {
		return label + ": ⚠️ key không đọc được trên máy này — nhập lại"
	}
	return label + ": ✅ <code>" + maskKey(k) + "</code> · " + esc(model) + " · hôm nay " + strconv.Itoa(used) + "/" + strconv.Itoa(limit)
}

func aiSettingsView(cfg Config, now time.Time) (string, map[string]interface{}) {
	_, user := botIdentity()
	mention := "@tênbot"
	if user != "" {
		mention = "@" + user
	}
	state := "⏸ TẮT"
	if cfg.AIEnabled {
		state = "▶️ BẬT"
	}
	gm, cm := cfg.GeminiModel, cfg.ClaudeModel
	if gm == "" {
		gm = defGeminiModel
	}
	if cm == "" {
		cm = defClaudeModel
	}
	txt := "🤖 <b>TRỢ LÝ AI — " + state + "</b>\n" +
		aiStatusLine("💬 Câu dễ → Gemini", cfg.GeminiKey, gm, aiUsed("gemini", now), cfg.geminiDaily()) + "\n" +
		aiStatusLine("⚡ Dự phòng → Groq", cfg.GroqKey, groqModelOr(cfg), aiUsed("groq", now), cfg.groqDaily()) + "\n" +
		aiStatusLine("🧠 Câu khó, ảnh → Claude", cfg.ClaudeKey, cm, aiUsed("claude", now), cfg.claudeDaily()) + "\n" +
		webStatusLine(cfg) + "\n" +
		"<i>Thứ tự: câu dễ Gemini → Groq → Claude · câu khó Claude → Gemini → Groq. AI nào quá tải thì tự chuyển ngay.</i>\n\n" +
		"Gọi bot: nhắc " + mention + ", trả lời tin của bot, hoặc bắt đầu bằng <i>bot ơi</i>. Ép dùng: /gemini … hoặc /claude …\n" +
		"Bot đọc trò chuyện trong ngày để hiểu ngữ cảnh (sang ngày mới tự xoá). Muốn bot đọc được mọi tin trong nhóm: cho bot làm <b>quản trị nhóm</b>.\n" +
		"Nhập key: mở /caidat trong chat riêng với bot."
	toggle := btn{"▶️ Bật trợ lý AI", "cd:set:ai:1"}
	if cfg.AIEnabled {
		toggle = btn{"⏸ Tắt trợ lý AI", "cd:set:ai:0"}
	}
	lim := func(prefix, key string, cur int, opts []int) []btn {
		var r []btn
		for _, n := range opts {
			r = append(r, pick(prefix+strconv.Itoa(n), "cd:set:"+key+":"+strconv.Itoa(n), cur == n))
			prefix = ""
		}
		return r
	}
	return txt, kb(
		[]btn{toggle},
		[]btn{{"🎭 Giọng: " + cfg.toneLabel(), "cd:giong"}},
		[]btn{pick("📊 Tổng kết có lời bình AI", "cd:set:aitk:"+map[bool]string{true: "1", false: "0"}[cfg.NoAISummary], !cfg.NoAISummary)},
		[]btn{{"🔑 Key Gemini", "cd:key:gemini"}, {"🗑 Xoá key Gemini", "cd:set:delkey:gemini"}},
		[]btn{{"🔑 Key Groq", "cd:key:groq"}, {"🗑 Xoá key Groq", "cd:set:delkey:groq"}},
		[]btn{{"🔑 Key Claude", "cd:key:claude"}, {"🗑 Xoá key Claude", "cd:set:delkey:claude"}},
		[]btn{{"🔎 Key tra web (Tavily)", "cd:key:tavily"}, {"🗑 Xoá key tra web", "cd:set:delkey:tavily"}},
		lim("Claude/ngày: ", "cldaily", cfg.claudeDaily(), []int{20, 40, 100}),
		lim("Gemini/ngày: ", "gmdaily", cfg.geminiDaily(), []int{200, 400, 1000}),
		lim("Groq/ngày: ", "gqdaily", cfg.groqDaily(), []int{300, 1000, 3000}),
		[]btn{{"🧪 Hỏi thử AI", "cd:aitest"}, {"📊 Thống kê 7 ngày", "cd:aistat"}},
		backRow())
}

func applyAISetting(cfg Config, key, val string) string {
	base := cloneCfg(cfg) // bản lúc đầu lệnh — chỉ lưu những mục đổi so với bản này
	switch key {
	case "ai":
		if val == "1" && cfg.GeminiKey == "" && cfg.ClaudeKey == "" && cfg.GroqKey == "" {
			return "🔑 Nhập ít nhất một API key trước"
		}
		cfg.AIEnabled = val == "1"
		_ = saveCfgEdit(base, cfg)
		if cfg.AIEnabled {
			return "▶️ Đã bật trợ lý AI"
		}
		return "⏸ Đã tắt trợ lý AI"
	case "delkey":
		switch val {
		case "tavily":
			cfg.TavilyKey = ""
			_ = saveCfgEdit(base, cfg)
			return "🗑 Đã xoá key tra web"
		case "gemini":
			cfg.GeminiKey, cfg.GeminiModel = "", ""
		case "groq":
			cfg.GroqKey, cfg.GroqModel = "", ""
		default:
			cfg.ClaudeKey, cfg.ClaudeModel = "", ""
		}
		if cfg.GeminiKey == "" && cfg.ClaudeKey == "" && cfg.GroqKey == "" {
			cfg.AIEnabled = false
		}
		_ = saveCfgEdit(base, cfg)
		return "🗑 Đã xoá key"
	case "xeai":
		cfg.XePlain = val != "1"
		_ = saveCfgEdit(base, cfg)
		if cfg.XePlain {
			return "💬 Đã tắt: bot trả lời về xe tức thì bằng câu tự ghép"
		}
		return "💬 Đã bật: AI nói lại câu trả lời về xe cho tự nhiên"
	case "askonly":
		cfg.AskOnly = val == "1"
		_ = saveCfgEdit(base, cfg)
		if cfg.AskOnly {
			return "🤫 Đã bật: bot im lặng trong nhóm, hỏi mới trả lời"
		}
		return "📣 Đã tắt: nhóm nhận tin như trước"
	case "autodel":
		n, _ := strconv.Atoi(val)
		if n != 0 && n != 12 && n != 24 && n != 36 {
			n = 0
		}
		cfg.AutoDelHours = n
		_ = saveCfgEdit(base, cfg)
		return "🧹 Tự dọn tin cũ: " + autoDelLabel(cfg)
	case "react":
		cfg.NoReact = val != "1"
		_ = saveCfgEdit(base, cfg)
		if cfg.NoReact {
			return "😀 Đã tắt thả cảm xúc"
		}
		return "😀 Đã bật thả cảm xúc"
	case "reacthot":
		n, _ := strconv.Atoi(val)
		if n < 20 || n > 2000 {
			n = defReactHot
		}
		cfg.ReactHot = n
		_ = saveCfgEdit(base, cfg)
		return "🔥 Xe từ " + strconv.Itoa(n) + " kiện trở lên là nhiều"
	case "aitk":
		cfg.NoAISummary = val != "1"
		_ = saveCfgEdit(base, cfg)
		if cfg.NoAISummary {
			return "📊 Tổng kết: không có lời bình AI"
		}
		return "📊 Tổng kết: có lời bình AI"
	case "tone":
		cfg.AITone = toneByKey(val).Key
		_ = saveCfgEdit(base, cfg)
		return "🎭 Giọng: " + cfg.toneLabel()
	case "tonelvl":
		n, _ := strconv.Atoi(val)
		if n < 1 || n > 3 {
			n = 2
		}
		cfg.AIToneLvl = n
		_ = saveCfgEdit(base, cfg)
		return "🎭 Giọng: " + cfg.toneLabel()
	case "cldaily", "gmdaily", "gqdaily":
		n, _ := strconv.Atoi(val)
		switch key {
		case "cldaily":
			cfg.ClaudeDaily = n
		case "gqdaily":
			cfg.GroqDaily = n
		default:
			cfg.GeminiDaily = n
		}
		_ = saveCfgEdit(base, cfg)
		return "✅ Giới hạn: " + val + " lượt/ngày"
	case "noinhan":
		cfg.NotifyMode = val
		_ = saveCfgEdit(base, cfg)
		return "✅ Tin công việc gửi tới: " + cfg.groupLabel()
	}
	return ""
}

// aiTest: hỏi thử cả hai AI.
func aiTest(cfg Config, chatID string, now time.Time) {
	t := chatTarget{chat: chatID}
	var b strings.Builder
	b.WriteString("🧪 <b>HỎI THỬ AI</b>\n")
	for _, force := range []string{"gemini", "groq", "claude"} {
		list, err := aiProviders(cfg, "", false, force)
		if err != nil || len(list) == 0 || strings.ToLower(list[0].p.name()) != force {
			b.WriteString("\n" + map[string]string{"gemini": "Gemini", "claude": "Claude", "groq": "Groq"}[force] + ": ⬜ chưa có key\n")
			continue
		}
		c := list[0]
		ans, err := askRobust(c.p, aiRequest{System: aiSystemPrompt(cfg), MaxToken: 300,
			Prompt: "Chào cả nhóm kho bằng một câu đúng giọng điệu của bạn, dưới 25 chữ."}, false)
		if errors.Is(err, errModelGone) {
			if p2, ok := refreshModel(c.p); ok {
				ans, err = p2.ask(aiRequest{System: aiSystemPrompt(cfg), MaxToken: 300, Prompt: "Chào cả nhóm kho bằng một câu đúng giọng điệu của bạn, dưới 25 chữ."})
			}
		}
		if err != nil {
			b.WriteString("\n" + c.p.name() + ": ❌ " + esc(clip(err.Error(), 150)) + "\n")
		} else {
			_ = aiUse(force, c.limit, now)
			b.WriteString("\n" + c.p.name() + ": ✅ " + esc(clip(fixReplyStart(ans), 300)) + "\n")
		}
	}
	_ = sendTelegramAt(cfg, t, b.String(), true)
}

func groqModelOr(cfg Config) string {
	if cfg.GroqModel != "" {
		return cfg.GroqModel
	}
	return defGroqModel
}

// toneView: trang 🎭 Giọng điệu — chọn kiểu + mức.
func toneView(cfg Config) (string, map[string]interface{}) {
	t, l := cfg.tone()
	var b strings.Builder
	b.WriteString("🎭 <b>GIỌNG ĐIỆU CỦA BOT</b>\nĐang dùng: <b>" + esc(cfg.toneLabel()) + "</b>\n<i>" + esc(t.Desc[l-1]) + "</i>\n\n")
	b.WriteString("Chọn kiểu, rồi chọn mức. Áp dụng ngay từ câu trả lời tiếp theo. Bấm 🧪 Hỏi thử để nghe giọng mới.")
	var kinds []btn
	for _, x := range tones {
		kinds = append(kinds, pick(x.Label, "cd:set:tone:"+x.Key, x.Key == t.Key))
	}
	var lv []btn
	for i, name := range t.Lvl {
		lv = append(lv, pick(strconv.Itoa(i+1)+" · "+name, "cd:set:tonelvl:"+strconv.Itoa(i+1), i+1 == l))
	}
	return b.String(), kb(kinds, lv, []btn{{"🧪 Hỏi thử AI", "cd:aitest"}}, []btn{{"‹ Về AI", "cd:ai"}})
}

func webStatusLine(cfg Config) string {
	if cfg.TavilyKey == "" {
		return "🔎 Tra web → Tavily: ⬜ chưa có key (thiếu thì bot không tra được giá vàng, tin tức…)"
	}
	k, err := openSecret(cfg.TavilyKey)
	if err != nil {
		return "🔎 Tra web → Tavily: ⚠️ key không đọc được trên máy này — nhập lại"
	}
	st := "✅"
	if webOff("tavily", time.Now()) {
		st = "⏳ hết lượt tháng này"
	}
	return "🔎 Tra web → Tavily: " + st + " <code>" + maskKey(k) + "</code> · miễn phí 1.000 lượt/tháng"
}
