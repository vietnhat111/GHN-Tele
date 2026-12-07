package main

// ✍️ Sửa bot bằng cách trả lời vào tin của bot: chủ app nhắn "sai, phải là …" → bot hỏi có ghi vào sổ tay không
// (2 nút). Bấm ✅ thì ghi vào 📒 sổ tay (/nho) để lần sau trả lời đúng. Lõi thuần: parseCorrection.

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	fixMinRunes = 4              // phần đính chính ngắn hơn mức này thì không tính
	fixTTL      = 24 * time.Hour // lời đề nghị ghi nhớ chờ bấm nút trong bấy lâu
	fixMaxWait  = 20             // tối đa bấy nhiêu lời đề nghị đang chờ
	fixWrongMax = 80             // trích câu bot trả lời sai dài tối đa
	fixPrefix   = "sx:"          // tiền tố dữ liệu nút bấm
)

// fixOpeners: mở đầu câu chê sai (đã bỏ dấu). fixMarkers: sau các chữ này là phần đúng.
var (
	fixOpeners = []string{"sai roi", "sai", "khong dung", "ko dung", "k dung", "chua dung", "nham roi", "nham", "khong phai", "ko phai"}
	fixMarkers = []string{"phai la", "dung ra la", "dung la", "ma la", "chinh xac la"}
)

// parseCorrection: "sai rồi, xe QB là xe Quảng Bình" → "xe QB là xe Quảng Bình". Không phải câu sửa → ok=false.
func parseCorrection(text string) (string, bool) {
	text = strings.TrimSpace(text)
	orig, fold := []rune(text), []rune(foldVi(text))
	if len(orig) != len(fold) {
		return "", false
	}
	f := string(fold)
	open := -1
	for _, o := range fixOpeners {
		if strings.HasPrefix(f, o) && (len(f) == len(o) || !isWordRune(fold[len([]rune(o))])) {
			open = len([]rune(o))
			break
		}
	}
	if open < 0 {
		return "", false
	}
	start := open
	for _, m := range fixMarkers { // có "phải là …" thì lấy phần sau đó
		if i := strings.Index(f, m); i >= 0 {
			start = len([]rune(f[:i])) + len([]rune(m))
			break
		}
	}
	fix := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(string(orig[start:])), ",.:;!-–— "))
	if len([]rune(fix)) < fixMinRunes {
		return "", false
	}
	return fix, true
}

// fixNote: nội dung ghi vào sổ tay — phần đúng, kèm trích câu bot từng trả lời sai để AI biết đang sửa chuyện gì.
func fixNote(fix, wrong string) string {
	fix = upperFirst(fix)
	if w := strings.Join(strings.Fields(wrong), " "); w != "" {
		fix += " (đính chính câu bot từng trả lời: «" + clip(w, fixWrongMax) + "»)"
	}
	return clip(fix, noteMaxLen)
}

type fixWait struct {
	Note string
	At   time.Time
}

var (
	fixMu   sync.Mutex
	fixSeq  int
	fixPend = map[string]fixWait{}
)

func fixPut(note string, now time.Time) string {
	fixMu.Lock()
	defer fixMu.Unlock()
	for k, w := range fixPend {
		if now.Sub(w.At) > fixTTL || len(fixPend) >= fixMaxWait {
			delete(fixPend, k)
		}
	}
	fixSeq++
	id := strconv.Itoa(fixSeq)
	fixPend[id] = fixWait{Note: note, At: now}
	return id
}

func fixTake(id string, now time.Time) (string, bool) {
	fixMu.Lock()
	defer fixMu.Unlock()
	w, ok := fixPend[id]
	delete(fixPend, id)
	return w.Note, ok && now.Sub(w.At) <= fixTTL
}

// fixAskCooldown: mỗi người (không phải chủ app) góp ý cách nhau tối thiểu bấy lâu — tránh dội tin vào chat chủ app.
const fixAskCooldown = time.Minute

var fixLastAsk = map[string]time.Time{} // người góp ý → lần gần nhất (dùng chung fixMu)

func fixAllowAsk(uid string, now time.Time) bool {
	fixMu.Lock()
	defer fixMu.Unlock()
	if last, ok := fixLastAsk[uid]; ok && now.Sub(last) < fixAskCooldown {
		return false
	}
	for k, at := range fixLastAsk {
		if now.Sub(at) > fixTTL {
			delete(fixLastAsk, k)
		}
	}
	fixLastAsk[uid] = now
	return true
}

func fixButtons(key string) map[string]interface{} {
	return kb([]btn{{"✅ Ghi nhớ", fixPrefix + "ok:" + key}, {"❌ Thôi", fixPrefix + "no:" + key}})
}

// maybeCorrection: trả lời vào tin của bot để sửa ("sai, phải là …"). true = đã xử lý.
//   - chủ app → bot hỏi ngay có ghi sổ tay không (2 nút);
//   - anh em khác → bot ghi nhận và chuyển về chat riêng của chủ app để duyệt (2 nút).
func maybeCorrection(cfg Config, t chatTarget, m *tgIncoming, q string, now time.Time) bool {
	id, _ := botIdentity()
	if m.ReplyTo == nil || m.ReplyTo.From == nil || id == "" || rawIDString(m.ReplyTo.From.ID) != id {
		return false
	}
	fix, ok := parseCorrection(q)
	if !ok {
		return false
	}
	note := fixNote(fix, m.ReplyTo.Text+m.ReplyTo.Caption)
	if isOwner(cfg, m.From) {
		p := tgSendParams(t.chat, t.thread, "Dạ em xin lỗi, em trả lời sai 🙏 Anh có muốn em ghi vào 📒 sổ tay để lần sau trả lời đúng không?\n\n<i>"+esc(note)+"</i>")
		p["reply_parameters"] = map[string]interface{}{"message_id": m.MessageID, "allow_sending_without_reply": true}
		p["reply_markup"] = fixButtons(fixPut(note, now))
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[sotay] Gửi hỏi ghi nhớ lỗi: %v", err)
			return false
		}
		return true
	}
	// anh em góp ý → chủ app duyệt
	boss, ok := cfg.techTarget()
	if !ok || !fixAllowAsk(rawIDString(m.From.ID), now) {
		return false // không có nơi duyệt / góp ý dồn dập → để AI trả lời như thường
	}
	p := tgSendParams(boss.chat, boss.thread, "✍️ <b>"+esc(friendlyName(m.From.display()))+"</b> góp ý sửa câu em trả lời. Anh duyệt thì em ghi vào 📒 sổ tay:\n\n<i>"+esc(note)+"</i>")
	p["reply_markup"] = fixButtons(fixPut(note, now))
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[sotay] Chuyển góp ý cho chủ app lỗi: %v", err)
		return false
	}
	aiReply(cfg, t, m.MessageID, "Dạ em ghi nhận 🙏 Em chuyển anh chủ app duyệt, duyệt xong là lần sau em trả lời theo đó ạ.")
	return true
}

// fixCallback: bấm ✅ / ❌ dưới lời đề nghị ghi nhớ. Trả về chữ hiện thay cho tin đó.
func fixCallback(data string, owner bool, now time.Time) (toast, text string) {
	if !owner {
		return "🔒 Chỉ chủ app dạy được bot.", ""
	}
	parts := strings.Split(strings.TrimPrefix(data, fixPrefix), ":")
	if len(parts) != 2 {
		return "", ""
	}
	note, ok := fixTake(parts[1], now)
	switch {
	case !ok:
		return "Hết hạn rồi anh — gõ /nho … để ghi tay nha.", "⌛ Lời đề nghị đã hết hạn. Anh ghi tay bằng <code>/nho …</code> nha."
	case parts[0] != "ok":
		return "Dạ, em không ghi.", "👌 Dạ, em không ghi vào sổ tay."
	}
	r := noteCommand("nho", []string{note}, true)
	return "Đã ghi vào sổ tay", r + "\n<i>Xem / xoá: /sotay · /quen số</i>"
}
