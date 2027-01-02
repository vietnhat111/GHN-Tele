package main

// 🧠 Dạy trợ lý bằng phản hồi (2.145.0). Không chỉnh «bộ não» AI, chỉ thêm trí nhớ chủ app đã duyệt (troly.json):
//   - Bài đã dạy: bấm 👎 dưới câu trợ lý trả lời (hoặc gõ /tl sai) → bot hỏi «đúng ra em phải làm gì» → chủ app nhắn
//     1 câu → bot đọc lại bài, bấm ✅ mới nhớ. Các bài này đi kèm mỗi lượt đọc ý ([ANH ĐÃ DẠY]).
//   - Câu mẫu: bấm 👍 (hoặc /tl dung) → nhớ «câu này làm vậy là đúng». /tl thu cho AI thật đọc lại mọi câu mẫu,
//     báo câu nào giờ hiểu khác đi, để biết sau mỗi lần sửa bot khôn lên hay dở đi. Chạy thử không làm việc gì thật.
// Câu có số điện thoại thì không ghi. Lõi thuần: assistSig, assistIdle, assistGrade, assistLessonText, assistBookText.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	assistLessonsMax = 40
	assistSamplesMax = 50
	assistLessonMax  = 300 // chữ mỗi vế của 1 bài
	assistRulesMax   = 12  // số điều dặn về cách nói
	assistRuleMax    = 200 // chữ mỗi điều dặn
	assistFixWait    = 10 * time.Minute
	assistTurnsKeep  = 20
	assistSigChat    = "chuyen"
	assistSigSay     = "tra_loi"
	assistSigLook    = "xem>"
)

type assistLesson struct {
	Q  string `json:"q"`
	Do string `json:"do"`
}

type assistSample struct {
	Q   string `json:"q"`
	Sig string `json:"sig"`
}

type assistBook struct {
	Lessons []assistLesson `json:"lessons,omitempty"`
	Rules   []string       `json:"rules,omitempty"` // điều dặn về cách nói, đi kèm mọi câu trả lời của AI
	Samples []assistSample `json:"samples,omitempty"`
}

var (
	bookMu     sync.Mutex
	bookLoaded string
	bookNow    assistBook
)

func assistBookPath() string { return filepath.Join(exeDir, "troly.json") }

func bookLoadLocked() {
	if bookLoaded == assistBookPath() {
		return
	}
	bookLoaded, bookNow = assistBookPath(), assistBook{}
	if b, err := os.ReadFile(assistBookPath()); err == nil {
		_ = json.Unmarshal(b, &bookNow)
	}
}

func (b assistBook) clone() assistBook {
	return assistBook{Lessons: append([]assistLesson(nil), b.Lessons...), Samples: append([]assistSample(nil), b.Samples...), Rules: append([]string(nil), b.Rules...)}
}

// assistBookGet: bản chép sổ dạy trợ lý.
func assistBookGet() assistBook {
	bookMu.Lock()
	defer bookMu.Unlock()
	bookLoadLocked()
	return bookNow.clone()
}

// assistBookEdit: đổi sổ rồi ghi đĩa; ghi hỏng thì giữ sổ cũ.
func assistBookEdit(f func(b *assistBook)) error {
	bookMu.Lock()
	defer bookMu.Unlock()
	bookLoadLocked()
	next := bookNow.clone()
	f(&next)
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(assistBookPath(), raw); err != nil {
		return err
	}
	bookNow = next
	return nil
}

// sameAsk: thuần — hai câu coi như một (bỏ dấu, hoa thường, dấu câu cuối).
func sameAsk(a, b string) bool {
	norm := func(s string) string { return strings.Join(strings.Fields(strings.Trim(foldVi(s), " .!?")), " ") }
	return norm(a) == norm(b)
}

// addLesson / addSample: thuần — thêm (cùng câu thì thay), đầy thì bỏ cái cũ nhất. Bài mới dạy thì câu mẫu cũ của câu đó bỏ.
func (b *assistBook) addLesson(l assistLesson) {
	b.dropSample(l.Q)
	for i := range b.Lessons {
		if sameAsk(b.Lessons[i].Q, l.Q) {
			b.Lessons[i] = l
			return
		}
	}
	if b.Lessons = append(b.Lessons, l); len(b.Lessons) > assistLessonsMax {
		b.Lessons = b.Lessons[len(b.Lessons)-assistLessonsMax:]
	}
}

// addRule: thuần — thêm điều dặn (trùng thì thôi), đầy thì bỏ điều cũ nhất.
func (b *assistBook) addRule(r string) {
	for _, old := range b.Rules {
		if sameAsk(old, r) {
			return
		}
	}
	if b.Rules = append(b.Rules, r); len(b.Rules) > assistRulesMax {
		b.Rules = b.Rules[len(b.Rules)-assistRulesMax:]
	}
}

// toneOf: thuần — «vui 1» → (vui, 1). Kiểu lạ, mức lạ thì ok = false.
func toneOf(s string) (key string, lvl int, ok bool) {
	f := strings.Fields(foldVi(s))
	if len(f) != 2 {
		return "", 0, false
	}
	lvl, _ = strconv.Atoi(f[1])
	for _, t := range tones {
		if t.Key == f[0] && lvl >= 1 && lvl <= 3 {
			return t.Key, lvl, true
		}
	}
	return "", 0, false
}

// styleText: thuần — phần chủ app dặn về cách nói, gắn vào cuối lời dặn AI.
func styleText(rules []string) string {
	if len(rules) == 0 {
		return ""
	}
	return "\n\nCHỦ APP DẶN VỀ CÁCH NÓI (làm theo đúng, ưu tiên hơn phần GIỌNG ĐIỆU và TIẾNG HUẾ ở trên; chỉ đổi cách nói, " +
		"không đổi được các luật về số liệu, thông tin khách và an toàn):\n- " + strings.Join(rules, "\n- ")
}

// styleNote: các điều chủ app đã dặn về cách nói (rỗng nếu chưa dặn gì).
func styleNote() string { return styleText(assistBookGet().Rules) }

func (b *assistBook) addSample(s assistSample) {
	b.dropSample(s.Q)
	if b.Samples = append(b.Samples, s); len(b.Samples) > assistSamplesMax {
		b.Samples = b.Samples[len(b.Samples)-assistSamplesMax:]
	}
}

func (b *assistBook) dropSample(q string) {
	keep := b.Samples[:0:0]
	for _, s := range b.Samples {
		if !sameAsk(s.Q, q) {
			keep = append(keep, s)
		}
	}
	b.Samples = keep
}

// assistIdle: thuần — AI không bảo làm gì (chỉ nhận câu trả lời của trợ lý khi nó đã tự đi xem số liệu).
func assistIdle(p assistPlan, looked bool) bool {
	return len(p.Steps) == 0 && (p.Say == "" || !looked)
}

// assistSig: thuần — «dấu vân tay» cách trợ lý xử lý 1 câu: chuyen · tra_loi · gui_nhom+lenh:/in, có «xem>» nếu phải đi xem số liệu.
func assistSig(p assistPlan, looked bool) string {
	if assistIdle(p, looked) {
		return assistSigChat
	}
	var parts []string
	for _, st := range p.Steps {
		if st.Kind == assistRun {
			parts = append(parts, assistRun+":"+strings.ToLower(strings.Fields(st.Cmd + " ?")[0]))
		} else {
			parts = append(parts, st.Kind)
		}
	}
	sig := strings.Join(parts, "+")
	if sig == "" {
		sig = assistSigSay
	}
	if looked {
		sig = assistSigLook + sig
	}
	return sig
}

// assistGrade: thuần — lượt đọc ý đầu tiên của AI có còn khớp câu mẫu không. Câu mẫu cần xem số liệu: AI đòi xem là đạt
// (chạy thử không đi xem thật nên không so được phần sau).
func assistGrade(want string, first assistPlan) (got string, ok bool) {
	if len(first.Look) > 0 {
		return assistSigLook + "…", strings.HasPrefix(want, assistSigLook)
	}
	got = assistSig(first, false)
	return got, got == strings.TrimPrefix(want, assistSigLook) && want != assistSigLook+assistSigSay
}

// assistLessonText: thuần — phần [ANH ĐÃ DẠY] đưa vào mỗi lượt đọc ý.
func assistLessonText(ls []assistLesson) string {
	if len(ls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[ANH ĐÃ DẠY]\n")
	for _, l := range ls {
		b.WriteString("Khi anh nói «" + l.Q + "» → " + l.Do + "\n")
	}
	return b.String()
}

// assistSigVi: thuần — đọc dấu vân tay cho người xem.
func assistSigVi(sig string) string {
	r := strings.NewReplacer(assistSigLook, "xem số liệu rồi ", assistSigChat, "trò chuyện, trả lời thường", assistSigSay, "tự trả lời",
		assistSend, "soạn tin gửi nhóm", assistWhen, "hẹn giờ", assistRun+":", "chạy ", "+", ", ")
	return r.Replace(sig)
}

// assistBookText: thuần — /tl.
func assistBookText(b assistBook) string {
	var s strings.Builder
	s.WriteString(fmt.Sprintf("🧠 <b>DẠY TRỢ LÝ</b>\nĐiều dặn cách nói: <b>%d</b> · Bài đã dạy: <b>%d</b> · Câu mẫu: <b>%d</b>\n", len(b.Rules), len(b.Lessons), len(b.Samples)))
	for i, r := range b.Rules {
		s.WriteString(fmt.Sprintf("\n<b>D%d.</b> %s", i+1, esc(r)))
	}
	if len(b.Rules) > 0 && len(b.Lessons) > 0 {
		s.WriteString("\n")
	}
	for i, l := range b.Lessons {
		s.WriteString(fmt.Sprintf("\n<b>%d.</b> «%s» → %s", i+1, esc(clip(l.Q, 80)), esc(clip(l.Do, 120))))
	}
	s.WriteString("\n\n<i>Trợ lý hiểu sai: bấm 👎 dưới câu nó trả lời, hoặc gõ /tl sai ngay sau câu đó. Hiểu đúng: 👍 hoặc /tl dung.\n" +
		"Muốn bot đổi cách nói, anh cứ nhắn riêng: «giảm tiếng Huế lại», «nói ngắn thôi»…\n/tl bo 2: bỏ bài số 2 · /tl bo d1: bỏ điều dặn D1 · /tl thu: cho AI đọc lại các câu mẫu xem còn hiểu đúng không.</i>")
	return s.String()
}

// assistTurnRec: 1 câu trợ lý vừa xử lý (RAM), để 👍 👎 và /tl sai, /tl dung biết đang nói câu nào.
type assistTurnRec struct {
	id  int
	q   string
	sig string
}

var (
	learnMu     sync.Mutex
	assistTurns []assistTurnRec
	assistTurnN int
	assistFix   *assistFixing            // đang chờ chủ app nói «đúng ra phải làm gì»
	assistDraft = map[int]assistLesson{} // bài chờ ✅
	assistRuleW = map[int]string{}       // điều dặn chờ ✅
	assistEval  sync.Mutex               // mỗi lúc 1 lượt /tl thu
)

type assistFixing struct {
	q  string
	at time.Time
}

// assistRemember: ghi câu vừa xử lý, trả về số để gắn nút. Câu có số điện thoại thì không ghi (0).
func assistRemember(q, sig string) int {
	if phoneRe.MatchString(q) {
		return 0
	}
	learnMu.Lock()
	defer learnMu.Unlock()
	assistTurnN++
	assistTurns = append(assistTurns, assistTurnRec{id: assistTurnN, q: clip(strings.TrimSpace(q), assistLessonMax), sig: sig})
	if len(assistTurns) > assistTurnsKeep {
		assistTurns = assistTurns[len(assistTurns)-assistTurnsKeep:]
	}
	return assistTurnN
}

// assistTurnOf: câu số id; id = 0 là câu gần nhất.
func assistTurnOf(id int) (assistTurnRec, bool) {
	learnMu.Lock()
	defer learnMu.Unlock()
	for i := len(assistTurns) - 1; i >= 0; i-- {
		if id == 0 || assistTurns[i].id == id {
			return assistTurns[i], true
		}
	}
	return assistTurnRec{}, false
}

// assistVoteKeys: nút 👍 👎 dưới câu trợ lý trả lời.
func assistVoteKeys(turn int) map[string]interface{} {
	if turn == 0 {
		return nil
	}
	return kb([]btn{{"👍", fmt.Sprintf("%sup:%d", assistPrefix, turn)}, {"👎", fmt.Sprintf("%sdn:%d", assistPrefix, turn)}})
}

// assistGood: chủ app bảo câu này làm vậy là đúng → thành câu mẫu.
func assistGood(r assistTurnRec) string {
	if err := assistBookEdit(func(b *assistBook) { b.addSample(assistSample{Q: r.q, Sig: r.sig}) }); err != nil {
		logf("[trợ lý] Ghi câu mẫu lỗi: %v", err)
		return "Em chưa ghi được, anh thử lại giúp em."
	}
	return "👍 Em nhớ: câu này làm vậy là đúng."
}

// assistBad: chủ app bảo câu này trợ lý hiểu sai → hỏi lại cách làm đúng.
func assistBad(cfg Config, t chatTarget, r assistTurnRec, now time.Time) {
	learnMu.Lock()
	assistFix = &assistFixing{q: r.q, at: now}
	learnMu.Unlock()
	_ = sendTelegramAt(cfg, t, "🧠 Câu «"+esc(clip(r.q, 120))+"» em hiểu là: <i>"+esc(assistSigVi(r.sig))+"</i>.\n<b>Đúng ra em phải làm gì anh?</b> Anh nhắn 1 câu, ví dụ «soạn tin gửi nhóm», «chạy /backlog», «chỉ trả lời thôi, đừng làm gì». Nhắn «thôi» để bỏ qua.", true)
}

// assistFixTake: tin này có phải câu chủ app sửa cho trợ lý không. true = đã nhận.
func assistFixTake(cfg Config, t chatTarget, m *tgIncoming, q string, now time.Time) bool {
	learnMu.Lock()
	fix := assistFix
	if fix != nil && now.Sub(fix.at) > assistFixWait {
		fix, assistFix = nil, nil
	}
	if fix != nil {
		assistFix = nil
	}
	learnMu.Unlock()
	if fix == nil {
		return false
	}
	if _, no := assistWord(q); no {
		aiReply(cfg, t, m.MessageID, "👌 Em bỏ qua, không ghi gì.")
		return true
	}
	if phoneRe.MatchString(q) {
		aiReply(cfg, t, m.MessageID, "Câu dạy có số điện thoại nên em không ghi. Anh bấm 👎 rồi nói lại giúp em.")
		return true
	}
	l := assistLesson{Q: fix.q, Do: clip(strings.TrimSpace(q), assistLessonMax)}
	learnMu.Lock()
	assistTurnN++
	id := assistTurnN
	assistDraft = map[int]assistLesson{id: l} // mỗi lúc 1 bài chờ duyệt
	learnMu.Unlock()
	p := tgSendParams(t.chat, t.thread, "🧠 <b>Em ghi bài này nha anh:</b>\nKhi anh nói «"+esc(l.Q)+"»\n→ "+esc(l.Do), true)
	p["reply_markup"] = kb([]btn{{"✅ Nhớ", fmt.Sprintf("%sly:%d", assistPrefix, id)}, {"❌ Thôi", fmt.Sprintf("%sln:%d", assistPrefix, id)}})
	if _, err := tgCallResult(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[trợ lý] Gửi bài chờ duyệt lỗi: %v", err)
	}
	return true
}

// assistRuleOffer: đưa điều dặn về cách nói cho chủ app duyệt; bấm ✅ mới nhớ.
func assistRuleOffer(cfg Config, t chatTarget, replyTo int, rule string) {
	rule = clip(strings.TrimSpace(rule), assistRuleMax)
	if phoneRe.MatchString(rule) {
		aiReply(cfg, t, replyTo, "Điều dặn có số điện thoại nên em không ghi.")
		return
	}
	learnMu.Lock()
	assistTurnN++
	id := assistTurnN
	assistRuleW = map[int]string{id: rule} // mỗi lúc 1 điều chờ duyệt
	learnMu.Unlock()
	p := tgSendParams(t.chat, t.thread, "🗣 <b>Em hiểu anh dặn em từ nay:</b>\n<blockquote>"+esc(rule)+"</blockquote>\nBấm ✅ thì em nhớ và làm theo trong mọi câu trả lời, cả trong nhóm.", true)
	p["reply_parameters"] = map[string]interface{}{"message_id": replyTo, "allow_sending_without_reply": true}
	p["reply_markup"] = kb([]btn{{"✅ Nhớ", fmt.Sprintf("%sry:%d", assistPrefix, id)}, {"❌ Thôi", fmt.Sprintf("%srn:%d", assistPrefix, id)}})
	if _, err := tgCallResult(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[trợ lý] Gửi điều dặn chờ duyệt lỗi: %v", err)
	}
}

// assistLearnCallback: 👍 👎 và ✅ ❌ của bài chờ duyệt. Người bấm đã được kiểm là chủ app.
func assistLearnCallback(cfg Config, cb *tgCallback, kind string, id int, answer func(string), now time.Time) {
	t := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	switch kind {
	case "up", "dn":
		r, ok := assistTurnOf(id)
		if !ok || id == 0 {
			answer("Câu này cũ quá em không còn nhớ, anh thử với câu mới giúp em.")
			return
		}
		if kind == "up" {
			answer(assistGood(r))
			return
		}
		answer("")
		assistBad(cfg, t, r, now)
	case "ry", "rn":
		learnMu.Lock()
		rule, ok := assistRuleW[id]
		delete(assistRuleW, id)
		learnMu.Unlock()
		switch {
		case !ok:
			answer("Điều dặn này cũ rồi, anh nhắn lại giúp em.")
		case kind == "rn":
			answer("Em không ghi.")
			listEdit(cfg, t, int64(cb.Message.MessageID), "👌 Em không ghi điều dặn này.", nil)
		default:
			if err := assistBookEdit(func(b *assistBook) { b.addRule(rule) }); err != nil {
				logf("[trợ lý] Ghi điều dặn lỗi: %v", err)
				answer("Em chưa ghi được, anh nhắn lại giúp em.")
				return
			}
			answer("")
			listEdit(cfg, t, int64(cb.Message.MessageID), "✅ <b>Em nhớ rồi, từ giờ em làm theo:</b>\n<blockquote>"+esc(rule)+"</blockquote>\n<i>Xem và bỏ điều dặn: /tl</i>", nil)
		}
	case "ly", "ln":
		learnMu.Lock()
		l, ok := assistDraft[id]
		delete(assistDraft, id)
		learnMu.Unlock()
		switch {
		case !ok:
			answer("Bài này cũ rồi.")
		case kind == "ln":
			answer("Em không ghi.")
			listEdit(cfg, t, int64(cb.Message.MessageID), "👌 Em không ghi bài này.", nil)
		default:
			if err := assistBookEdit(func(b *assistBook) { b.addLesson(l) }); err != nil {
				logf("[trợ lý] Ghi bài lỗi: %v", err)
				answer("Em chưa ghi được, anh bấm lại giúp em.")
				learnMu.Lock()
				assistDraft[id] = l
				learnMu.Unlock()
				return
			}
			answer("")
			listEdit(cfg, t, int64(cb.Message.MessageID), "✅ <b>Em nhớ rồi:</b>\nKhi anh nói «"+esc(l.Q)+"»\n→ "+esc(l.Do)+"\n\n<i>Xem các bài: /tl</i>", nil)
		}
	}
}

// assistCommand: /tl — chủ app, chat riêng.
func assistCommand(cfg Config, t chatTarget, args []string, now time.Time) {
	say := func(s string) { _ = sendTelegramAt(cfg, t, s, true) }
	sub := ""
	if len(args) > 0 {
		sub = foldVi(args[0])
	}
	switch sub {
	case "":
		say(assistBookText(assistBookGet()))
	case "sai", "dung":
		r, ok := assistTurnOf(0)
		switch {
		case !ok:
			say("Em chưa xử lý câu nào từ lúc bật app. Anh nhắn thử 1 câu rồi gõ lại giúp em.")
		case sub == "dung":
			say(assistGood(r) + "\n«" + esc(clip(r.q, 120)) + "» → <i>" + esc(assistSigVi(r.sig)) + "</i>")
		default:
			assistBad(cfg, t, r, now)
		}
	case "bo", "xoa":
		n := 0
		if len(args) > 1 {
			n, _ = strconv.Atoi(args[1])
			if d := strings.TrimPrefix(foldVi(args[1]), "d"); d != foldVi(args[1]) { // /tl bo d1: bỏ điều dặn
				k, _ := strconv.Atoi(d)
				if k < 1 || k > len(assistBookGet().Rules) {
					say("Anh gõ số điều dặn cần bỏ, ví dụ <code>/tl bo d1</code>. Xem số: /tl")
					return
				}
				if err := assistBookEdit(func(b *assistBook) {
					if k <= len(b.Rules) {
						b.Rules = append(b.Rules[:k-1:k-1], b.Rules[k:]...)
					}
				}); err != nil {
					say("⚠️ Em chưa bỏ được: " + esc(err.Error()))
					return
				}
				say(fmt.Sprintf("🗑 Em đã bỏ điều dặn D%d.", k))
				return
			}
		}
		if n < 1 || n > len(assistBookGet().Lessons) {
			say("Anh gõ số bài cần bỏ, ví dụ <code>/tl bo 2</code>. Xem số bài: /tl")
			return
		}
		if err := assistBookEdit(func(b *assistBook) {
			if n <= len(b.Lessons) {
				b.Lessons = append(b.Lessons[:n-1:n-1], b.Lessons[n:]...)
			}
		}); err != nil {
			say("⚠️ Em chưa bỏ được: " + esc(err.Error()))
			return
		}
		say(fmt.Sprintf("🗑 Em đã bỏ bài số %d.", n))
	case "thu":
		samples := assistBookGet().Samples
		if len(samples) == 0 {
			say("Chưa có câu mẫu nào. Trợ lý làm đúng câu nào anh bấm 👍 (hoặc gõ /tl dung) để em giữ làm câu mẫu.")
			return
		}
		if !assistEval.TryLock() {
			say("Em đang chạy thử dở, anh chờ chút.")
			return
		}
		say(fmt.Sprintf("🧪 Em cho AI đọc lại %d câu mẫu, không làm việc gì thật. Xong em báo.", len(samples)))
		aiWG.Add(1)
		safeGo("trợ lý chạy thử", func() {
			defer aiWG.Done()
			defer assistEval.Unlock()
			say(assistEvalRun(freshCfg(cfg), samples, time.Now()))
		})
	default:
		say(assistBookText(assistBookGet()))
	}
}

// assistEvalRun: cho AI thật đọc lại từng câu mẫu (1 lượt, không xem số liệu, không làm gì), báo câu nào hiểu khác đi.
func assistEvalRun(cfg Config, samples []assistSample, now time.Time) string {
	menu, data, lessons := assistMenu(), assistData(cfg, now), assistLessonText(assistBookGet().Lessons)
	pass, bad := 0, []string{}
	for _, s := range samples {
		got, ok := "AI không trả lời được", false
		if ans, err := assistAI(cfg, assistPrompt(menu, data, lessons, nil, "", "", s.Q, now), now); err == nil {
			if p, parsed := assistParse(ans); parsed {
				got, ok = assistGrade(s.Sig, p)
			}
		}
		if ok {
			pass++
			continue
		}
		bad = append(bad, "• «"+esc(clip(s.Q, 80))+"»\n   mẫu: "+esc(assistSigVi(s.Sig))+"\n   giờ: "+esc(assistSigVi(got)))
	}
	head := fmt.Sprintf("🧪 <b>CHẠY THỬ TRỢ LÝ</b>\nHiểu đúng <b>%d/%d</b> câu mẫu.", pass, len(samples))
	if len(bad) == 0 {
		return head + " Ổn hết anh."
	}
	return head + "\n\n<b>Hiểu khác đi:</b>\n" + clip(strings.Join(bad, "\n"), 3000) + "\n\n<i>Câu nào giờ mới đúng thì anh nhắn lại câu đó rồi bấm 👍 để thay mẫu.</i>"
}
