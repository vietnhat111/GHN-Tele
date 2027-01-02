package main

// 👍 Câu mẫu cho lời bình (maubinh.json, 2.79.0): câu chủ app bấm "Giọng này hay" được giữ làm mẫu giọng cho AI,
// thay dần các câu mẫu viết sẵn. /loibinh mau (xem) · /loibinh boqua 2 (bỏ câu 2). Lõi thuần: remarkSamples, addLiked.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	likedMax      = 6 // giữ tối đa bấy nhiêu câu, câu mới đẩy câu cũ nhất ra
	remarkSampleN = 3 // số câu mẫu tối thiểu đưa AI (thiếu thì lấy thêm câu viết sẵn)
)

// Câu viết sẵn: mỗi câu một kiểu mở, một kiểu chốt, để AI không học thành 1 khuôn.
var remarkDefaults = []string{
	"Cả ngày thong thả, ai dè tối xe về một lượt. Thôi xong rồi, về ăn miếng cơm nóng đã anh em.",
	"Bao thì ít mà kềnh thì nhiều, mai ai đi chậm một nhịp em cũng hiểu.",
	"Lâu lắm mới có bữa vắng xe như ri, cứ tận hưởng đi hí. Mai đầu tuần em báo xe tới tấp cho coi.",
	"Ủa, bữa ni xe tới đúng giờ răm rắp, có ai cúng chi mà êm rứa anh em?",
	"Ca trưa gánh gần hết phần nặng của cả ngày, ai đứng ca đó bữa ni xứng đáng được khen một tiếng.",
	"Chà, thứ Bảy mà hàng về như ngày thường, kho mình coi bộ không biết cuối tuần là chi.",
}

var likedMu sync.Mutex

func likedPath() string { return filepath.Join(exeDir, "maubinh.json") }

func loadLikedLocked() []string {
	var l []string
	if b, err := os.ReadFile(likedPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func loadLiked() []string {
	likedMu.Lock()
	defer likedMu.Unlock()
	return loadLikedLocked()
}

// editLiked: đọc – sửa – ghi trong 1 lần khoá.
func editLiked(f func([]string) []string) {
	likedMu.Lock()
	defer likedMu.Unlock()
	if b, err := json.Marshal(f(loadLikedLocked())); err == nil {
		if err := writeFileAtomic(likedPath(), b); err != nil {
			logf("[ai] Không ghi được câu mẫu lời bình: %v", err)
		}
	}
}

// addLiked: thuần — thêm câu mới lên đầu, bỏ trùng, giữ likedMax câu.
func addLiked(l []string, s string) []string {
	out := []string{s}
	for _, x := range l {
		if x != s && len(out) < likedMax {
			out = append(out, x)
		}
	}
	return out
}

// remarkSamples: thuần — remarkSampleN câu mẫu cho lượt viết này: câu đã thích trước, thiếu mới bù câu viết sẵn.
// Mỗi lượt (turn) xoay sang câu khác, để AI không bám mãi vào 1 câu mẫu.
func remarkSamples(liked []string, turn int) []string {
	turn = max(turn, 0)
	var out []string
	for i := 0; i < len(liked) && len(out) < remarkSampleN; i++ {
		out = append(out, liked[(turn+i)%len(liked)])
	}
	for i := 0; i < len(remarkDefaults) && len(out) < remarkSampleN; i++ {
		if d := remarkDefaults[(turn+i)%len(remarkDefaults)]; !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// likedCommand: /loibinh mau · /loibinh boqua 2. ok = false nếu không phải lệnh con này.
func likedCommand(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch foldVi(args[0]) {
	case "mau":
		l := loadLiked()
		if len(l) == 0 {
			return "👍 Chưa có câu mẫu nào. Gõ /loibinh, gặp câu ưng thì bấm <b>👍 Giọng này hay</b>.", true
		}
		var b strings.Builder
		b.WriteString("👍 <b>CÂU MẪU LỜI BÌNH</b>\n")
		for i, s := range l {
			b.WriteString(strconv.Itoa(i+1) + ". <i>" + esc(s) + "</i>\n")
		}
		b.WriteString("\nBỏ một câu: <code>/loibinh boqua 2</code>")
		return b.String(), true
	case "boqua":
		n := 0
		if len(args) > 1 {
			n, _ = strconv.Atoi(args[1])
		}
		gone := ""
		editLiked(func(l []string) []string {
			if n < 1 || n > len(l) {
				return l
			}
			gone = l[n-1]
			return append(l[:n-1:n-1], l[n:]...)
		})
		if gone == "" {
			return "❌ Không có câu số đó, xem: /loibinh mau", true
		}
		return "🗑 Đã bỏ câu mẫu: <i>" + esc(gone) + "</i>", true
	}
	return "", false
}
