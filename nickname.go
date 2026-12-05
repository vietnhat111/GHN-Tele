package main

// Tên gọi trong nhóm. Telegram hiện tên theo DANH BẠ của người xem (anh lưu "Cuu Ghn"),
// còn bot chỉ thấy TÊN THẬT người đó tự đặt (vd. "Duẩn_0707504259") → bot gọi khác cái anh thấy.
// Cách sửa tận gốc: mỗi người tự đặt tên gọi bằng /ten, hoặc chủ app trả lời tin của người đó bằng /ten <tên>.
// Không đặt thì bot dùng tên thật đã lọc (bỏ mã NV, số điện thoại, chữ viết tắt).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

var (
	nickMu sync.Mutex
	nicks  map[string]string
)

func nickPath() string { return filepath.Join(exeDir, "tengoi.json") }

func loadNicksLocked() {
	if nicks != nil {
		return
	}
	nicks = map[string]string{}
	if b, err := os.ReadFile(nickPath()); err == nil {
		_ = json.Unmarshal(b, &nicks)
	}
}

func nickOf(uid string) string {
	nickMu.Lock()
	defer nickMu.Unlock()
	loadNicksLocked()
	return nicks[uid]
}

func setNick(uid, name string) {
	nickMu.Lock()
	defer nickMu.Unlock()
	loadNicksLocked()
	if name == "" {
		delete(nicks, uid)
	} else {
		nicks[uid] = name
	}
	b, _ := json.Marshal(nicks)
	_ = writeFileAtomic(nickPath(), b)
}

// display: tên bot dùng cho người này (tên gọi đã đặt, không thì tên thật đã lọc).
func (u *tgUser) display() string {
	if u == nil {
		return "?"
	}
	if n := nickOf(rawIDString(u.ID)); n != "" {
		return n
	}
	return friendlyName(u.name())
}

var longDigits = regexp.MustCompile(`[_\-\s]*\+?\d{6,}`)

// scrubAnswer: bỏ tên thật dạng thô / số điện thoại dính trong tên khỏi câu trả lời của AI.
func scrubAnswer(ans string, u *tgUser) string {
	if u == nil {
		return ans
	}
	raw := strings.TrimSpace(u.name())
	if d := u.display(); raw != "" && raw != d && utf8.RuneCountInString(raw) > 2 {
		ans = strings.ReplaceAll(ans, raw, d)
		if u.FirstName != "" && u.FirstName != raw && strings.ContainsAny(u.FirstName, "0123456789_") {
			ans = strings.ReplaceAll(ans, strings.TrimSpace(u.FirstName), d)
		}
	}
	return longDigits.ReplaceAllStringFunc(ans, func(s string) string {
		if strings.HasPrefix(strings.TrimSpace(s), "_") { // "Duẩn_0707504259" → "Duẩn"
			return ""
		}
		return s
	})
}

// cmdTen: /ten <tên> — tự đặt tên gọi; chủ app trả lời tin người khác bằng /ten <tên> để đặt cho họ.
func cmdTen(cfg Config, m *tgIncoming, args []string) string {
	target := m.From
	if m.ReplyTo != nil && m.ReplyTo.From != nil && !m.ReplyTo.From.IsBot && isOwner(cfg, m.From) {
		target = m.ReplyTo.From
	}
	uid := rawIDString(target.ID)
	name := strings.TrimSpace(strings.Join(args, " "))
	if name == "" {
		cur := target.display()
		return "🏷 Bot đang gọi <b>" + esc(cur) + "</b> (tên Telegram thật: " + esc(target.name()) + ").\n" +
			"Đổi: <code>/ten Cửu</code>. Chủ app trả lời tin của ai bằng <code>/ten …</code> để đặt cho người đó. Xoá: <code>/ten -</code>"
	}
	if name == "-" {
		setNick(uid, "")
		return "🏷 Đã xoá tên gọi — bot dùng lại tên Telegram: <b>" + esc(target.display()) + "</b>"
	}
	if utf8.RuneCountInString(name) > 30 || strings.ContainsAny(name, "<>@/") {
		return "❌ Tên gọi tối đa 30 ký tự, không có ký tự lạ."
	}
	setNick(uid, name)
	return "🏷 Từ giờ bot gọi <b>" + esc(name) + "</b> ✅"
}
