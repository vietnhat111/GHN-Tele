package main

// 💓 Báo máy kho tắt (healthchecks.io) và 📒 Sổ tay kho (/nho).

import (
	"encoding/json"
	"fmt"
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
	Src  string `json:"src,omitempty"` // tên tài liệu, hoặc srcChat; rỗng = ghi tay
}

const (
	notesMax   = 300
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

const notesShow = 30 // /sotay hiện tối đa bấy nhiêu mục mới nhất; nhiều hơn thì tìm bằng từ khoá

// notesList: /sotay (mới nhất) · /sotay từ khoá (tìm).
func notesList(find string) string {
	n := loadNotes()
	if len(n) == 0 {
		return "📒 <b>SỔ TAY KHO</b> — chưa có gì.\nChủ app thêm bằng: <code>/nho hàng cồng kềnh để khu B</code>\n" +
			"Hoặc gửi ảnh thông báo, tệp PDF, Word kèm chữ <code>/nho</code>, em đọc rồi ghi."
	}
	var b strings.Builder
	b.WriteString("📒 <b>SỔ TAY KHO</b>")
	pick := make([]int, 0, len(n))
	if find != "" {
		pick = notesRank(n, find, notesShow)
		b.WriteString(" — tìm «" + esc(find) + "»")
	} else {
		for i := max(0, len(n)-notesShow); i < len(n); i++ {
			pick = append(pick, i)
		}
		if len(n) > notesShow {
			b.WriteString(fmt.Sprintf(" — %d mục, đây là %d mục mới nhất", len(n), notesShow))
		}
	}
	b.WriteString("\n")
	if len(pick) == 0 {
		b.WriteString("Không thấy mục nào khớp.\n")
	}
	src := ""
	for _, i := range pick {
		if n[i].Src != src && n[i].Src != "" {
			b.WriteString("📄 <i>" + esc(n[i].Src) + "</i>\n")
		}
		src = n[i].Src
		b.WriteString(strconv.Itoa(i+1) + ". " + esc(n[i].Text) + "\n")
	}
	b.WriteString("\n<i>Hỏi bot: \"bot ơi hàng cồng kềnh để đâu?\" · Tìm: /sotay từ khoá · Xoá: /quen 3 hoặc /quen 3-9</i>")
	return b.String()
}

// noteCommand: /nho … (thêm) · /nho (xem) · /quen 3, /quen 3-9 (xoá). Thêm/xoá chỉ chủ app.
func noteCommand(cmd string, args []string, owner bool) string {
	if cmd == "sotay" || (cmd == "nho" && len(args) == 0) {
		return notesList(strings.Join(args, " "))
	}
	if !owner {
		return "🔒 Chỉ chủ app sửa sổ tay. Xem: /sotay"
	}
	n := loadNotes()
	switch cmd {
	case "nho":
		t := clip(strings.Join(args, " "), noteMaxLen)
		if len(n) >= notesMax {
			return fmt.Sprintf("📒 Sổ tay đầy (%d mục) — xoá bớt bằng /quen số", notesMax)
		}
		n = append(n, note{Text: t, At: time.Now().UnixMilli()})
		saveNotes(n)
		return "📒 Đã nhớ (mục " + strconv.Itoa(len(n)) + "): " + esc(t)
	case "quen":
		if len(args) == 0 {
			return "Gõ <code>/quen 3</code> để xoá mục 3, <code>/quen 3-9</code> để xoá từ 3 tới 9 (xem số mục: /sotay)"
		}
		a, z, ranged := strings.Cut(strings.Join(args, ""), "-")
		if !ranged {
			a, z = args[0], args[0]
		}
		from, e1 := strconv.Atoi(a)
		to, e2 := strconv.Atoi(z)
		if e1 != nil || e2 != nil || from < 1 || to > len(n) || from > to {
			return "❌ Không có mục " + esc(strings.Join(args, " ")) + " — xem /sotay"
		}
		t := n[from-1].Text
		n = append(n[:from-1], n[to:]...)
		saveNotes(n)
		if to > from {
			return fmt.Sprintf("🗑 Đã quên %d mục (từ %d tới %d)", to-from+1, from, to)
		}
		return "🗑 Đã quên: " + esc(t)
	}
	return ""
}

// notesAdd: ghi các mục đã duyệt. Cùng tên tài liệu thì bản mới thay bản cũ; mục trùng thì bỏ qua.
func notesAdd(add []note) string {
	if len(add) == 0 {
		return ""
	}
	var n []note
	old := 0
	for _, x := range loadNotes() {
		if add[0].Src != "" && add[0].Src != srcChat && foldVi(x.Src) == foldVi(add[0].Src) {
			old++
			continue
		}
		n = append(n, x)
	}
	if len(n)+len(add) > notesMax {
		return fmt.Sprintf("📒 Sổ tay chỉ còn chỗ cho %d mục mà bài này có %d mục. Anh xoá bớt bằng /quen rồi gửi lại nha.", max(0, notesMax-len(n)), len(add))
	}
	for _, x := range add {
		if !noteKnown(n, x.Text) {
			n = append(n, x)
		}
	}
	saveNotes(n)
	s := fmt.Sprintf("📒 Đã ghi %d mục vào sổ tay.", len(add))
	if old > 0 {
		s += fmt.Sprintf(" Bỏ %d mục của bản cũ.", old)
	}
	return s + "\n<i>Xem: /sotay · Xoá: /quen số</i>"
}

// notesAIText: sổ tay cho trợ lý AI — ít thì đưa hết, nhiều thì chỉ đưa mục liên quan tới câu hỏi q và mục mới ghi tay.
func notesAIText(q string) string {
	n := notesFor(loadNotes(), q)
	if len(n) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[SỔ TAY KHO — quy định / thông tin do chủ app ghi, ưu tiên dùng khi trả lời]\n")
	for _, x := range n {
		b.WriteString("- " + x.Text)
		if x.Src != "" && x.Src != srcChat {
			b.WriteString(" (theo: " + x.Src + ")")
		}
		b.WriteString("\n")
	}
	return b.String()
}
