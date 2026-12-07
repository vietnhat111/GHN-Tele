package main

// 📝 Cụm từ bot chưa hiểu (canday.json): anh em hỏi "xe Đà Nẵng mấy giờ tới" mà bot không biết "Đà Nẵng" là xe nào
// → ghi lại; cuối ngày gửi chủ app danh sách để dạy bằng /day. Dạy xong thì mục đó tự mất.
// Lõi thuần: unknownXePhrase (rút cụm lạ sau chữ "xe").

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	needMax      = 20 // số cụm chờ dạy tối đa
	needMaxWords = 3  // cụm lạ dài tối đa bấy nhiêu từ
	needQClip    = 80 // trích câu hỏi dài tối đa
)

type needItem struct {
	Phrase string `json:"phrase"`
	Q      string `json:"q"`
	By     string `json:"by"`
	At     int64  `json:"at"`
	N      int    `json:"n"`              // số lần được hỏi
	Told   bool   `json:"told,omitempty"` // đã báo chủ app
}

var needMu sync.Mutex

func needPath() string { return filepath.Join(exeDir, "canday.json") }

func loadNeedLocked() []needItem {
	var n []needItem
	if b, err := os.ReadFile(needPath()); err == nil {
		_ = json.Unmarshal(b, &n)
	}
	return n
}

func saveNeedLocked(n []needItem) {
	if b, err := json.Marshal(n); err == nil {
		_ = writeFileAtomic(needPath(), b)
	}
}

// xeStopWords: từ đứng sau "xe" mà KHÔNG phải tên xe (đã bỏ dấu) — gặp là dừng.
var xeStopWords = map[string]bool{}

// xeStopExact: từ bỏ dấu thì trùng tên riêng (đã ↔ Đà, bao ↔ Bảo, nặng ↔ Nẵng…) → so nguyên chữ (thường) thay vì bỏ dấu.
var xeStopExact = map[string]bool{"đã": true, "da": true, "bao": true, "nặng": true, "nang": true, "đông": true, "dong": true, "xe": true}

func init() {
	for _, w := range strings.Fields("nao may gi toi den ve vao sap tiep ke ca hom nay dang trong co khong ko k con la ai thi sao the " +
		"roi chua khi tre it nhieu hang kien tai bien so sdt nua do kia ay vay a ha nhi bot em oi cho luc gan truoc sau " +
		"moi cu lon nho to be tang cuong nhan giao xong het duoc dc bi cua o tu ra len xuong ban minh anh chi cac nhung moi tat " +
		"mat huy ne nha ma va voi hay hoac thu chay di du kien bay gio sang trua chieu toi dem mai qua ngay tuan thang dau cuoi") {
		xeStopWords[w] = true
	}
}

// unknownXePhrase: rút cụm lạ ngay sau chữ "xe" ("xe Đà Nẵng mấy giờ tới" → "Đà Nẵng"). Không có → "".
// Bỏ qua từ có chữ số / gạch dưới (mã chuyến, giờ, tên tuyến — bot tự khớp được hoặc đơn giản là không có xe đó).
func unknownXePhrase(q string) string {
	orig, fold := strings.Fields(q), strings.Fields(foldVi(q))
	if len(orig) != len(fold) {
		return ""
	}
	for i, w := range fold {
		if w != "xe" || strings.ToLower(orig[i]) != "xe" { // "xế" bỏ dấu cũng thành "xe" → không tính
			continue
		}
		var out []string
		for j := i + 1; j < len(fold) && len(out) < needMaxWords; j++ {
			fw := strings.Trim(fold[j], ".,?!:;\"'()")
			if fw == "" || xeStopWords[fw] || xeStopExact[strings.ToLower(strings.Trim(orig[j], ".,?!:;\"'()"))] || strings.ContainsAny(fw, "0123456789_") || len([]rune(fw)) < 2 {
				break
			}
			out = append(out, strings.Trim(orig[j], ".,?!:;\"'()"))
			if fold[j] != fw { // có dấu câu sau từ này → hết cụm
				break
			}
		}
		if len(out) > 0 {
			return strings.Join(out, " ")
		}
	}
	return ""
}

// noteNeed: ghi 1 cụm bot chưa hiểu (trùng thì tăng số lần). Cụm đã có trong từ điển thì bỏ qua.
func noteNeed(phrase, q, by string, now time.Time) {
	if phrase = strings.TrimSpace(phrase); phrase == "" {
		return
	}
	key := foldVi(phrase)
	for _, a := range loadDict() {
		if strings.Contains(" "+foldVi(a.From)+" ", " "+key+" ") || strings.Contains(" "+key+" ", " "+foldVi(a.From)+" ") {
			return
		}
	}
	needMu.Lock()
	defer needMu.Unlock()
	n := loadNeedLocked()
	for i := range n {
		if foldVi(n[i].Phrase) == key {
			n[i].N++
			saveNeedLocked(n)
			return
		}
	}
	if len(n) >= needMax {
		n = n[1:]
	}
	n = append(n, needItem{Phrase: phrase, Q: clip(strings.Join(strings.Fields(q), " "), needQClip), By: by, At: now.UnixMilli(), N: 1})
	saveNeedLocked(n)
}

// needLearned: vừa dạy cụm này bằng /day → bỏ khỏi danh sách chờ.
func needLearned(from string) {
	key := " " + foldVi(from) + " "
	needMu.Lock()
	defer needMu.Unlock()
	n := loadNeedLocked()
	out := n[:0]
	for _, x := range n {
		k := " " + foldVi(x.Phrase) + " "
		if !strings.Contains(key, k) && !strings.Contains(k, key) {
			out = append(out, x)
		}
	}
	if len(out) != len(n) {
		saveNeedLocked(out)
	}
}

func needText(n []needItem, head string) string {
	var b strings.Builder
	b.WriteString(head + "\n")
	for i, x := range n {
		b.WriteString(strconv.Itoa(i+1) + ". <b>" + esc(x.Phrase) + "</b> — «" + esc(x.Q) + "»")
		if x.By != "" {
			b.WriteString(" (" + esc(x.By) + ")")
		}
		if x.N > 1 {
			b.WriteString(" · " + strconv.Itoa(x.N) + " lần")
		}
		b.WriteString("\n")
	}
	b.WriteString("\nAnh bấm nút 🎓 bên dưới để dạy em, hoặc gõ: <code>/day " + esc(n[0].Phrase) + " = mã tuyến</code> (vd. QB, MT_HU_01)\n<i>Xem lại: /canday · Bỏ hết: /canday xoa</i>")
	return b.String()
}

// needDigest: tin gửi chủ app cuối ngày — chỉ các cụm MỚI chưa báo ("" = không có gì mới), kèm chính các cụm đó.
func needDigest() (string, []needItem) {
	needMu.Lock()
	defer needMu.Unlock()
	n := loadNeedLocked()
	var fresh []needItem
	for i := range n {
		if !n[i].Told {
			fresh = append(fresh, n[i])
			n[i].Told = true
		}
	}
	if len(fresh) == 0 {
		return "", nil
	}
	saveNeedLocked(n)
	return needText(fresh, "📝 <b>EM CHƯA HIỂU MẤY CỤM NÀY</b> — anh em hỏi mà em không biết là xe nào:"), fresh
}

// needCommand: /canday (xem) · /canday xoa (bỏ hết). Chỉ chủ app.
func needCommand(args []string, owner bool) string {
	s, _ := needCommandItems(args, owner)
	return s
}

// needCommandItems: như needCommand, kèm các cụm đang chờ (để gắn nút 🎓).
func needCommandItems(args []string, owner bool) (string, []needItem) {
	if !owner {
		return "🔒 Chỉ chủ app xem được mục này.", nil
	}
	needMu.Lock()
	defer needMu.Unlock()
	if len(args) > 0 && foldVi(args[0]) == "xoa" {
		saveNeedLocked(nil)
		return "🗑 Đã bỏ hết danh sách cụm chờ dạy.", nil
	}
	n := loadNeedLocked()
	if len(n) == 0 {
		return "📝 Chưa có cụm nào em không hiểu. Anh dạy thêm bằng <code>/day cụm từ = nghĩa</code>, xem từ điển: /tudien", nil
	}
	return needText(n, "📝 <b>CỤM TỪ CHỜ ANH DẠY</b>"), n
}
