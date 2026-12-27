package main

// 🏷 Tiến độ in trong tin nhắn: 3 dòng chữ, con tem chạy trên thanh. Lõi thuần.
// (2.108.0 từng kèm hình động, bỏ ở 2.108.2: Telegram luôn kéo hình rộng hết khung tin, chiếm chỗ của nhóm.)

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	barCells = 10
	etaAfter = 3 // in xong ngần này đơn mới đoán được giờ
)

// printBar: thanh tiến độ, đầu thanh là con tem. beat đổi mỗi lần sửa tin, để danh sách dài nhìn vẫn thấy đang chạy.
func printBar(done, total, beat int) string {
	n := 0
	if total > 0 {
		n = min(done*barCells/total, barCells)
	}
	if done >= total {
		return strings.Repeat("🟧", n) + strings.Repeat("⬜", barCells-n)
	}
	head := "🏷"
	if beat%2 == 1 {
		head = "🔸"
	}
	return strings.Repeat("🟧", n) + head + strings.Repeat("⬜", barCells-n-1)
}

// printEta: còn khoảng bao lâu, làm tròn. "" = chưa đoán được.
func printEta(done, total int, spent time.Duration) string {
	if done < etaAfter || done >= total {
		return ""
	}
	left := spent / time.Duration(done) * time.Duration(total-done)
	if left < time.Minute {
		return "còn chưa tới 1 phút"
	}
	return fmt.Sprintf("còn khoảng %d phút", int(math.Ceil(left.Minutes())))
}

// printProgress: chữ của lượt đang in.
func printProgress(name string, done, total, beat int, last string, spent time.Duration) string {
	s := fmt.Sprintf("🖨 <b>Đang in cho %s</b> · %d/%d đơn\n%s", esc(name), done, total, printBar(done, total, beat))
	var l []string
	if last != "" {
		l = append(l, "<code>"+esc(last)+"</code>")
	}
	if eta := printEta(done, total, spent); eta != "" {
		l = append(l, eta)
	}
	if len(l) > 0 {
		s += "\n" + strings.Join(l, " · ")
	}
	return s
}
