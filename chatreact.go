package main

// 😁 Thả cảm xúc vào tin của ANH EM trong nhóm cho vui (2.59.0). Không nhắn chữ, không gọi AI:
// chỉ dò vài kiểu câu rõ ràng (cười, xong việc, cảm ơn, than mệt, ăn mừng) rồi thả 1 biểu tượng.
// Giới hạn để không thành phiền: không phải lần nào cũng thả, mỗi người cách nhau ít nhất 30 phút,
// cả nhóm tối đa 8 lần/ngày. Tắt khi nhóm đang 🤫 "hỏi mới trả lời" hoặc chủ app gõ /camxuc tat.

import (
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	chatReactPct     = 50               // khớp kiểu câu thì thả với xác suất này (%) — không phải lần nào cũng thả
	chatReactPerUser = 30 * time.Minute // mỗi người: cách nhau ít nhất
	chatReactPerDay  = 8                // cả nhóm: tối đa mỗi ngày
	chatReactMaxLen  = 200              // tin dài (bàn chuyện nghiêm túc) thì thôi
)

// chatMoods: kiểu câu (đã bỏ dấu, chữ thường) → biểu tượng. Xét theo thứ tự, gặp cái đầu tiên thì dừng.
// Chỉ dùng biểu tượng nằm trong danh sách cảm xúc chuẩn của Telegram.
var chatMoods = []struct {
	re      *regexp.Regexp
	emoji   string
	plainOK bool // false: câu hỏi / câu phủ định ("xong chưa?", "chưa xong") thì không thả
}{
	{regexp.MustCompile(`(^| )(cam on|thanks?|tks|thank you|camon)( |$)`), "🙏", true},
	// "mệt"/"mỏi" bỏ dấu dễ trùng "mét", "mới" → chỉ nhận cụm rõ nghĩa
	{regexp.MustCompile(`(^| )(met qua|met roi|met moi|moi met|met vl|met xiu|met ghe|duoi qua|duoi roi|oai qua|ngop qua|cang qua|ra roi|ha hoi)( |$)`), "🫡", false},
	{regexp.MustCompile(`(^| )(trung roi|ve roi|thang roi|chuc mung|mung qua|len luong)( |$)`), "🎉", false},
	{regexp.MustCompile(`(^| )(xong|xong roi|xong het|het hang|sach kho|done|ngon|qua ngon|ok luon)( |$)`), "👏", false},
	// "cuối" bỏ dấu = "cuoi" → chỉ nhận cụm cười rõ ràng
	{regexp.MustCompile(`(^| )(k{3,}|(ha){2,}|(hi){2,}|(he){2,}|vl|vcl|chet cuoi|buon cuoi|mac cuoi)( |$)|😂|🤣|😆|😁|😄`), "🤣", true},
}

// reChatNeg: câu hỏi hoặc phủ định — "xong chưa", "chưa xong", "không ngon".
var reChatNeg = regexp.MustCompile(`(^| )(chua|khong|ko|k|hong|chang|dau co)( |$)`)

// chatMood: thuần — biểu tượng hợp với tin ("" = không thả).
func chatMood(text string) string {
	t := strings.TrimSpace(text)
	if t == "" || strings.HasPrefix(t, "/") || len([]rune(t)) > chatReactMaxLen {
		return ""
	}
	f := strings.ToLower(foldVi(t))
	f = strings.NewReplacer(".", " ", ",", " ", "!", " ", "?", " ", "~", " ").Replace(f)
	f = strings.Join(strings.Fields(f), " ")
	asking := strings.Contains(t, "?") || reChatNeg.MatchString(f)
	for _, m := range chatMoods {
		if !m.plainOK && asking {
			continue
		}
		if m.re.MatchString(f) || m.re.MatchString(t) {
			return m.emoji
		}
	}
	return ""
}

// chatReactGate: giới hạn tần suất (trạng thái trong bộ nhớ, khởi động lại thì đếm lại — chấp nhận được).
type chatReactGate struct {
	mu    sync.Mutex
	day   string
	count int
	last  map[string]time.Time
	roll  func() int // 0..99 — thay được khi test
}

var chatGate = &chatReactGate{roll: func() int { return rand.Intn(100) }}

// allow: có được thả cho người này lúc now không. Ghi nhận luôn nếu được.
func (g *chatReactGate) allow(user string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := now.Format("2006-01-02"); d != g.day {
		g.day, g.count, g.last = d, 0, map[string]time.Time{}
	}
	if g.count >= chatReactPerDay {
		return false
	}
	if t, ok := g.last[user]; ok && now.Sub(t) < chatReactPerUser {
		return false
	}
	if g.roll() >= chatReactPct {
		return false
	}
	g.count++
	g.last[user] = now
	return true
}

// maybeChatReact: tin thường của anh em trong nhóm (không gọi bot) → có thể thả 1 cảm xúc. Chạy nền.
func maybeChatReact(cfg Config, m *tgIncoming, now time.Time) {
	if cfg.NoChatReact || cfg.AskOnly || m == nil || m.From == nil || m.From.IsBot {
		return
	}
	chat := rawIDString(m.Chat.ID)
	if chat != cfg.TelegramChat { // chỉ trong nhóm kho, không phải chat riêng
		return
	}
	e := chatMood(m.Text + m.Caption)
	if e == "" || !chatGate.allow(rawIDString(m.From.ID), now) {
		return
	}
	id := int64(m.MessageID)
	safeGo("thả cảm xúc", func() { reactToSmall(cfg, chat, id, e) })
}

// reactToSmall: như reactTo nhưng không hiệu ứng lớn — cảm xúc cho tin của người, nhẹ nhàng hơn.
func reactToSmall(c Config, chat string, msgID int64, emoji string) {
	p := map[string]interface{}{"chat_id": chat, "message_id": msgID,
		"reaction": []map[string]string{{"type": "emoji", "emoji": emoji}}}
	if err := tgCall(c.TelegramToken, "setMessageReaction", p); err != nil {
		logf("[telegram] Không thả được %s vào tin %d: %v", emoji, msgID, err)
	}
}
