package main

// 💓 Báo máy kho tắt (healthchecks.io) và 📒 Sổ tay kho (/nho).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- 💓 nhịp tim
// App gọi link healthchecks.io mỗi vòng quét (cả ngoài giờ). Máy mất điện / treo / mất mạng
// → healthchecks không thấy nhịp → TỰ nhắn Telegram cho chủ app (dịch vụ ngoài, máy chết vẫn báo được).

var hbLast time.Time

func heartbeat(cfg Config, now time.Time) {
	u := strings.TrimSpace(cfg.HeartbeatURL)
	if u == "" || now.Sub(hbLast) < 4*time.Minute {
		return
	}
	hbLast = now
	go func() {
		resp, err := (&http.Client{Timeout: 15 * time.Second}).Get(u)
		if err != nil {
			logf("[nhịp tim] Lỗi: %v", err)
			return
		}
		resp.Body.Close()
	}()
}

func validHeartbeat(u string) bool {
	u = strings.TrimSpace(u)
	return strings.HasPrefix(u, "https://") && len(u) < 300 && !strings.ContainsAny(u, " \n")
}

const heartbeatHelp = "💓 <b>BÁO KHI MÁY KHO TẮT</b>\n" +
	"Máy kho mất điện, treo hay mất mạng thì bot không nhắn được gì. Dùng dịch vụ miễn phí <b>healthchecks.io</b> canh giúp:\n" +
	"1. Vào healthchecks.io → đăng ký (miễn phí)\n" +
	"2. Tạo <b>Check</b>: Period <b>5 phút</b>, Grace <b>15 phút</b>\n" +
	"3. Mục <b>Integrations</b> → thêm <b>Telegram</b> (làm theo hướng dẫn, chọn chat với anh)\n" +
	"4. Chép link dạng <code>https://hc-ping.com/…</code> → bấm nút 💓 Nhập link bên dưới, dán vào\n" +
	"App gửi \"còn sống\" mỗi 5 phút (kể cả ngoài giờ). Quá 15 phút không thấy → healthchecks nhắn Telegram cho anh."

// ---------------------------------------------------------------- 📒 sổ tay kho

type note struct {
	Text string `json:"text"`
	At   int64  `json:"at"`
}

const (
	notesMax   = 50
	noteMaxLen = 300
)

var notesMu sync.Mutex

func notesPath() string { return filepath.Join(exeDir, "sotay.json") }

func loadNotes() []note {
	notesMu.Lock()
	defer notesMu.Unlock()
	var n []note
	if b, err := os.ReadFile(notesPath()); err == nil {
		_ = json.Unmarshal(b, &n)
	}
	return n
}

func saveNotes(n []note) {
	notesMu.Lock()
	defer notesMu.Unlock()
	if b, err := json.Marshal(n); err == nil {
		_ = writeFileAtomic(notesPath(), b)
	}
}

func notesList() string {
	n := loadNotes()
	if len(n) == 0 {
		return "📒 <b>SỔ TAY KHO</b> — chưa có gì.\nChủ app thêm bằng: <code>/nho hàng cồng kềnh để khu B</code>"
	}
	var b strings.Builder
	b.WriteString("📒 <b>SỔ TAY KHO</b>\n")
	for i, x := range n {
		b.WriteString(strconv.Itoa(i+1) + ". " + esc(x.Text) + "\n")
	}
	b.WriteString("\n<i>Hỏi bot: \"bot ơi hàng cồng kềnh để đâu?\"</i>")
	return b.String()
}

// noteCommand: /nho … (thêm) · /nho (xem) · /quen 3 (xoá mục 3). Thêm/xoá chỉ chủ app.
func noteCommand(cmd string, args []string, owner bool) string {
	if cmd == "sotay" || (cmd == "nho" && len(args) == 0) {
		return notesList()
	}
	if !owner {
		return "🔒 Chỉ chủ app sửa sổ tay. Xem: /sotay"
	}
	n := loadNotes()
	switch cmd {
	case "nho":
		t := clip(strings.Join(args, " "), noteMaxLen)
		if len(n) >= notesMax {
			return "📒 Sổ tay đầy (50 mục) — xoá bớt bằng /quen số"
		}
		n = append(n, note{Text: t, At: time.Now().UnixMilli()})
		saveNotes(n)
		return "📒 Đã nhớ (mục " + strconv.Itoa(len(n)) + "): " + esc(t)
	case "quen":
		if len(args) == 0 {
			return "Gõ <code>/quen 3</code> để xoá mục 3 (xem số mục: /sotay)"
		}
		i, err := strconv.Atoi(args[0])
		if err != nil || i < 1 || i > len(n) {
			return "❌ Không có mục " + esc(args[0]) + " — xem /sotay"
		}
		t := n[i-1].Text
		n = append(n[:i-1], n[i:]...)
		saveNotes(n)
		return "🗑 Đã quên: " + esc(t)
	}
	return ""
}

// notesAIText: sổ tay cho trợ lý AI.
func notesAIText() string {
	n := loadNotes()
	if len(n) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[SỔ TAY KHO — quy định / thông tin do chủ app ghi, ưu tiên dùng khi trả lời]\n")
	for _, x := range n {
		b.WriteString("- " + x.Text + "\n")
	}
	return b.String()
}
