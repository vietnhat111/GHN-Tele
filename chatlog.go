package main

// Nhật ký trò chuyện TRONG NGÀY (chỉ lưu trên máy kho, sang ngày mới tự xoá) —
// để trợ lý AI hiểu ngữ cảnh nhóm và trả lời được "sáng nay xe nào trễ nhất".

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	chatLogMaxLines = 400 // mỗi nhóm / ngày
	chatLineMax     = 600 // ký tự mỗi dòng
)

type chatLine struct {
	At    int64  `json:"at"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Bot   bool   `json:"bot,omitempty"`
	Photo bool   `json:"photo,omitempty"`
}

type chatLogData struct {
	Day   string                `json:"day"`
	Chats map[string][]chatLine `json:"chats"`
	Usage map[string]int        `json:"usage"` // lượt gọi AI hôm nay theo nhà cung cấp
}

var (
	chatMu   sync.Mutex
	chatData *chatLogData
)

func chatLogPath() string { return filepath.Join(exeDir, "chatlog.json") }

// chatLoad: gọi khi đã giữ chatMu.
func chatLoad(now time.Time) *chatLogData {
	day := now.Format("2006-01-02")
	if chatData == nil {
		chatData = &chatLogData{}
		if b, err := os.ReadFile(chatLogPath()); err == nil {
			_ = json.Unmarshal(b, chatData)
		}
	}
	if chatData.Day != day { // ngày mới → xoá sạch
		chatData = &chatLogData{Day: day}
	}
	if chatData.Chats == nil {
		chatData.Chats = map[string][]chatLine{}
	}
	if chatData.Usage == nil {
		chatData.Usage = map[string]int{}
	}
	return chatData
}

func chatSave() {
	if b, err := json.Marshal(chatData); err == nil {
		_ = writeFileAtomic(chatLogPath(), b)
	}
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func chatAdd(chatID string, l chatLine, now time.Time) {
	if chatID == "" || (strings.TrimSpace(l.Text) == "" && !l.Photo) {
		return
	}
	chatMu.Lock()
	defer chatMu.Unlock()
	d := chatLoad(now)
	l.Text = clip(l.Text, chatLineMax)
	if l.At == 0 {
		l.At = now.UnixMilli()
	}
	lines := append(d.Chats[chatID], l)
	if len(lines) > chatLogMaxLines {
		lines = lines[len(lines)-chatLogMaxLines:]
	}
	d.Chats[chatID] = lines
	chatSave()
}

// chatRecent: các dòng gần nhất, tổng không quá maxChars (lấy từ cuối ngược lên).
func chatRecent(chatID string, maxLines, maxChars int, now time.Time) []chatLine {
	chatMu.Lock()
	defer chatMu.Unlock()
	lines := chatLoad(now).Chats[chatID]
	var out []chatLine
	total := 0
	for i := len(lines) - 1; i >= 0 && len(out) < maxLines; i-- {
		total += len(lines[i].Text) + len(lines[i].Name) + 10
		if total > maxChars {
			break
		}
		out = append([]chatLine{lines[i]}, out...)
	}
	return out
}

// aiUse: tăng lượt dùng nếu chưa quá giới hạn ngày. Trả về false khi hết lượt.
// Tới 80% / hết lượt thì báo chủ app (sau khi nhả khoá).
func aiUse(provider string, limit int, now time.Time) bool {
	chatMu.Lock()
	d := chatLoad(now)
	ok := d.Usage[provider] < limit
	if ok {
		d.Usage[provider]++
		chatSave()
	}
	used := d.Usage[provider]
	chatMu.Unlock()
	if used*10 >= limit*8 {
		aiQuotaWatch(provider, used, limit, now)
	}
	return ok
}

func aiUsed(provider string, now time.Time) int {
	chatMu.Lock()
	defer chatMu.Unlock()
	return chatLoad(now).Usage[provider]
}

// logBotEvent: tin công việc bot vừa gửi vào nhóm → ghi vào nhật ký nhóm (chữ thường).
func logBotEvent(cfg Config, m outMsg) {
	if !cfg.AIEnabled || cfg.TelegramChat == "" {
		return
	}
	if k, ok := kindInfo(m.Kind); !ok || k.Tech {
		return
	}
	chatAdd(cfg.TelegramChat, chatLine{Name: "🤖 Bot", Text: htmlToPlain(m.Text), Bot: true}, time.Now())
}
