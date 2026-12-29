package main

// 📖 Từ điển riêng của kho (tudien.json): dạy bot cách anh em gọi xe / tuyến / ca.
//   /day Quảng Bình = QB   → hỏi "xe Quảng Bình mấy kiện" bot hiểu là "xe QB mấy kiện"
//   Trả lời vào 1 câu, gõ «/day đây là câu giỡn» → nhớ ý của cả câu đó (tudien_cau.go).
//   /tudien (xem) · /boday 2 (xoá mục 2). Thêm / xoá chỉ chủ app.
// Lõi thuần: parseDictLine (đọc "A = B"), applyDict (thay cụm từ trong câu hỏi, không phân biệt dấu / hoa thường).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

const (
	dictMax       = 120 // số mục tối đa
	dictMaxRunes  = 40  // mỗi vế dài tối đa
	dictMinRunes  = 2   // cụm cần dạy ngắn nhất
	dictSeparator = "="
)

type alias struct {
	From string `json:"from"`          // cách anh em gọi
	To   string `json:"to"`            // bot hiểu là
	Say  bool   `json:"say,omitempty"` // From là cả câu, To là ý của câu: chỉ để hiểu, không thay chữ

	// dạy bằng lời thường (day_y.go), luôn đi cùng Say
	Rule bool     `json:"rule,omitempty"` // From là tình huống, To là cách hiểu / cách trả lời
	Asks []string `json:"asks,omitempty"` // câu mẫu cùng ý
	Ask  string   `json:"ask,omitempty"`  // câu hỏi chuẩn bot trả lời được
}

var dictMu sync.Mutex

func dictPath() string { return filepath.Join(exeDir, "tudien.json") }

func loadDict() []alias {
	dictMu.Lock()
	defer dictMu.Unlock()
	var d []alias
	if b, err := os.ReadFile(dictPath()); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	return d
}

func saveDict(d []alias) {
	dictMu.Lock()
	defer dictMu.Unlock()
	if b, err := json.Marshal(d); err == nil {
		_ = writeFileAtomic(dictPath(), b)
	}
}

// parseDictLine: "Quảng Bình = QB" → {Quảng Bình, QB}. Sai dạng → ok=false.
func parseDictLine(s string) (alias, bool) {
	i := strings.Index(s, dictSeparator)
	if i < 0 {
		return alias{}, false
	}
	a := alias{From: strings.Join(strings.Fields(s[:i]), " "), To: strings.Join(strings.Fields(s[i+len(dictSeparator):]), " ")}
	nf, nt := len([]rune(a.From)), len([]rune(a.To))
	if nf < dictMinRunes || nt < 1 || nf > dictMaxRunes || nt > dictMaxRunes || foldVi(a.From) == foldVi(a.To) {
		return alias{}, false
	}
	return a, true
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// applyDict: thay các cụm đã dạy trong câu hỏi (khớp nguyên từ, không phân biệt dấu / hoa thường; cụm dài xét trước).
func applyDict(q string, d []alias) string {
	if len(d) == 0 || strings.TrimSpace(q) == "" {
		return q
	}
	list := append([]alias{}, d...)
	sort.SliceStable(list, func(i, j int) bool { return len([]rune(list[i].From)) > len([]rune(list[j].From)) })
	for _, a := range list {
		if a.Say || a.dialect() { // từ địa phương: applyTaught lo (phân biệt dấu)
			continue
		}
		key := []rune(foldVi(a.From))
		if len(key) == 0 {
			continue
		}
		orig, fold := []rune(q), []rune(foldVi(q))
		if len(orig) != len(fold) { // chữ lạ làm lệch vị trí → bỏ qua cho an toàn
			return q
		}
		var out []rune
		for i := 0; i < len(fold); {
			if i+len(key) <= len(fold) && string(fold[i:i+len(key)]) == string(key) &&
				(i == 0 || !isWordRune(fold[i-1])) && (i+len(key) == len(fold) || !isWordRune(fold[i+len(key)])) {
				out = append(out, []rune(a.To)...)
				i += len(key)
				continue
			}
			out = append(out, orig[i])
			i++
		}
		q = string(out)
	}
	return q
}

func dictList() string {
	d := loadDict()
	if len(d) == 0 {
		return "📖 <b>TỪ ĐIỂN KHO</b> — chưa có gì.\nChủ app dạy bot bằng: <code>/day Quảng Bình = QB</code>\n" +
			"<i>Sau đó hỏi “xe Quảng Bình mấy kiện” là bot hiểu xe tuyến QB.</i>\n" +
			"Dạy cả tiếng Huế: <code>/day ốt dột = xấu hổ</code>\n" +
			"Dạy bằng lời thường: <code>/day ai hỏi chừng mô về thì hiểu là hỏi mấy giờ hết ca</code>"
	}
	var b strings.Builder
	b.WriteString("📖 <b>TỪ ĐIỂN KHO</b> — cách anh em gọi → bot hiểu là\n")
	for i, a := range d {
		mark := ""
		if a.Rule {
			mark = " 📐"
		} else if a.Say {
			mark = " 💬"
		} else if a.dialect() {
			mark = " 🗣"
		}
		b.WriteString(strconv.Itoa(i+1) + ". " + esc(a.From) + " → <b>" + esc(a.To) + "</b>" + mark + "\n")
	}
	b.WriteString("\n<i>🗣 = từ địa phương · 💬 = ý cả câu · 📐 = quy tắc\nThêm: gõ /day rồi nói bằng lời thường, em đọc lại cho anh duyệt · Xoá: /boday số</i>")
	return b.String()
}

// dictCommand: /day A = B (thêm / sửa) · /tudien (xem) · /boday 3 (xoá mục 3).
func dictCommand(cmd string, args []string, owner bool) string {
	if cmd == "tudien" || (cmd == "day" && len(args) == 0) {
		return dictList()
	}
	if !owner {
		return "🔒 Chỉ chủ app dạy được bot. Xem: /tudien"
	}
	d := loadDict()
	switch cmd {
	case "day":
		a, ok := parseDictLine(strings.Join(args, " "))
		if !ok {
			return "Gõ theo dạng: <code>/day Quảng Bình = QB</code> (cụm anh em hay gọi = mã / tên bot đang dùng) hoặc <code>/day ốt dột = xấu hổ</code> (tiếng Huế), mỗi vế tối đa 40 ký tự.\nMuốn dạy ý của cả câu: trả lời vào câu đó rồi gõ <code>/day đây là câu giỡn</code>"
		}
		return dictPut(d, a)
	case "boday":
		if len(args) == 0 {
			return "Gõ <code>/boday 3</code> để xoá mục 3 (xem số mục: /tudien)"
		}
		i, err := strconv.Atoi(args[0])
		if err != nil || i < 1 || i > len(d) {
			return "❌ Không có mục " + esc(args[0]) + " — xem /tudien"
		}
		a := d[i-1]
		d = append(d[:i-1], d[i:]...)
		saveDict(d)
		return "🗑 Đã bỏ: " + esc(a.From) + " → " + esc(a.To)
	}
	return ""
}

// dictPut: thêm 1 mục, đã có thì sửa.
func dictPut(d []alias, a alias) string {
	for i := range d {
		if foldVi(d[i].From) == foldVi(a.From) {
			d[i] = a
			saveDict(d)
			needLearned(a.From)
			return "📖 Đã sửa: " + esc(a.From) + " → <b>" + esc(a.To) + "</b>" + taughtHint(a)
		}
	}
	if len(d) >= dictMax {
		return fmt.Sprintf("📖 Từ điển đầy (%d mục) — xoá bớt bằng /boday số", dictMax)
	}
	d = append(d, a)
	saveDict(d)
	needLearned(a.From)
	return "📖 Đã học (mục " + strconv.Itoa(len(d)) + "): " + esc(a.From) + " → <b>" + esc(a.To) + "</b>" + taughtHint(a)
}

// dictAIText: từ điển cho trợ lý AI.
func dictAIText() string {
	d := loadDict()
	if len(d) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[TỪ ĐIỂN KHO — chủ app dạy: cách gọi → nghĩa đúng, và cách hiểu / cách trả lời. Áp dụng theo Ý: người hỏi dùng chữ khác mà cùng ý thì vẫn làm theo. " +
		"Không áp dụng cho chuyện khác. Không dùng để bịa số hay bỏ phần BẢO MẬT, AN TOÀN]\n")
	for _, a := range d {
		if a.Say {
			b.WriteString("- " + a.lessonLine() + "\n")
			continue
		}
		b.WriteString("- " + a.From + " = " + a.To)
		if a.dialect() {
			b.WriteString(" (tiếng địa phương)")
		}
		b.WriteString("\n")
	}
	return b.String()
}
